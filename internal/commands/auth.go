package commands

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/outplane/cli/internal/clierr"
	"github.com/outplane/cli/internal/config"
	"github.com/outplane/cli/internal/core"
	"github.com/outplane/cli/internal/output"
	"github.com/outplane/cli/internal/skills"
	"github.com/pkg/browser"
	"golang.org/x/term"
)

func init() {
	register("login", login)
	register("logout", logout)
	register("whoami", whoami)
}

// consoleTokensPath is where a user creates a token. Deriving the console host
// from the API host means a local or self-hosted deployment sends people to its
// own console rather than to production.
const consoleTokensPath = "/settings/api-tokens"

// login stores a token against the organization it belongs to.
//
// One request. A token is opaque, so nothing in it says which organization it
// acts for; the API does, and the answer is stored beside the token so that no
// later command has to ask before it knows which credential to use. The same
// request is also the check that the token works at all, which is worth having
// on the command a new user runs first: a token pasted with a character missing
// fails here, with a message about signing in, rather than on their first
// deploy.
func login(ctx context.Context, req Request) (output.Table, error) {
	cli := req.CLI

	token, err := readToken(ctx, req)
	if err != nil {
		return output.Table{}, err
	}

	org, err := core.CurrentOrganization(ctx, cli.ClientWithToken(token))
	if err != nil {
		return output.Table{}, err
	}
	if org.Slug == "" {
		// Every organization has a slug, and the credential store is keyed by
		// it. An answer without one is not something this CLI can file.
		return output.Table{}, clierr.New(clierr.KindInternal,
			"the API did not report this token's organization")
	}

	existing, alreadyStored := config.FindCredential(org.Slug)
	changed := !alreadyStored || existing.Token != token

	if err := config.StoreCredential(config.Credential{
		Token:   token,
		OrgID:   org.ID,
		OrgSlug: org.Slug,
		Name:    defaultTokenName(),
	}); err != nil {
		return output.Table{}, clierr.New(clierr.KindInternal, "could not store the token: %v", err)
	}

	cli.Out.Note("Signed in to %s.", org.Slug)
	suggestSkill(req)

	return output.Table{
		Single:  true,
		Columns: []string{"orgSlug", "orgId", "changed"},
		Total:   1,
		Rows: []map[string]any{{
			"orgSlug": org.Slug,
			"orgId":   org.ID,
			"changed": changed,
		}},
	}, nil
}

// readToken obtains the token, by whichever route the environment allows.
func readToken(ctx context.Context, req Request) (string, error) {
	// An explicit flag wins, though the help text discourages it: argv is
	// visible in process lists and CI logs.
	if v := strings.TrimSpace(req.Flags.String("token")); v != "" {
		return v, nil
	}

	if req.Flags.Bool("token-stdin") {
		return readTokenFromStdin()
	}

	// The console can hand the token over directly, which is the whole point:
	// nobody copies a secret, so nobody leaves one in a clipboard or a
	// scrollback. --no-browser opts out, and so does a machine with no browser
	// to open.
	//
	// Tried before the terminal is required, because it needs no terminal. The
	// order used to be the other way round, which meant an agent was turned
	// away with auth.no_terminal without the browser ever being offered, even
	// on a desktop where it would have worked and where somebody was watching.
	if !req.Flags.Bool("no-browser") && req.CLI.Exec.CanOpenBrowser() {
		token, err := waitForBrowser(ctx, req)
		if err != nil {
			return "", err
		}
		if token != "" {
			return token, nil
		}
		// Falling through is deliberate, and only useful where there is somebody
		// to paste: a browser that opened behind the terminal, or a tab somebody
		// closed, should not end the command while the console is still showing
		// the token page. Where there is no terminal the next check ends it, and
		// that is the right ending rather than a missed one.
	}

	// Everything left asks somebody to type. Without a terminal there is nobody
	// to prompt, so say that rather than hanging on a read that never returns.
	if !req.CLI.Exec.Interactive() {
		return "", clierr.New(clierr.KindUsage, "no terminal available to prompt for a token").
			WithCode("auth.no_terminal").
			WithHint("Signing in needs a browser on this machine, a terminal, or an explicit token.").
			WithStep("pipe a token in", "cat", "token.txt", "|", "outplane", "login", "--token-stdin").
			WithStep("or skip signing in entirely", "OUTPLANE_TOKEN=<TOKEN>", "outplane", "app", "list")
	}

	_ = openConsole(req, "")
	return promptForToken(req.CLI.Out)
}

// waitForBrowser signs in through the console, with no copying.
//
// Three outcomes rather than two. A token is success. An error is the caller's
// to return, and there is one: a cancelled wait, which used to be swallowed and
// then reported as "no terminal available", so a command somebody interrupted
// on purpose blamed their environment. Everything else returns nothing at all
// and means "try the other way": a port that will not open, a browser that
// never came back, a tab that was closed. Each prints its own line first.
func waitForBrowser(ctx context.Context, req Request) (string, error) {
	// The console is the only page allowed to deliver, and which console that
	// is follows the configured API address rather than being assumed.
	listener, err := core.Listen(consoleURL(req.CLI.Config.APIURL.Value))
	if err != nil {
		req.CLI.Out.Note("%v", clierr.AsError(err).Message)
		return "", nil
	}
	defer listener.Close()

	// A launcher that reported failure did not raise anything, so there is
	// nothing on its way back and no reason to hold the port. Waiting out the
	// full deadline for a browser that never started is the whole deadline
	// spent on a certainty.
	if !openConsole(req, browserQuery(listener)) {
		req.CLI.Out.Note("No browser could be opened. Use the address above.")
		return "", nil
	}

	timeout := core.LoopbackTimeout
	if req.CLI.Exec.AgentHarness != "" {
		timeout = core.AgentLoopbackTimeout
	}
	req.CLI.Out.Note("Waiting for the browser, up to %.0f seconds. Approve there, and this "+
		"finishes by itself.", timeout.Seconds())

	token, err := listener.WaitFor(ctx, timeout)
	if err != nil {
		e := clierr.AsError(err)
		if e != nil && e.Kind == clierr.KindInterrupted {
			return "", err
		}
		req.CLI.Out.Note("The browser did not answer.")
		return "", nil
	}
	return token, nil
}

// browserQuery is what the console needs to answer this process rather than
// another one, and to name the machine in what it shows.
func browserQuery(listener *core.Loopback) string {
	values := url.Values{}
	values.Set("cli_callback", listener.CallbackURL())
	values.Set("state", listener.State())
	values.Set("cli_name", defaultTokenName())
	return "?" + values.Encode()
}

// readTokenFromStdin reads a token piped in, tolerating a trailing newline.
func readTokenFromStdin() (string, error) {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", clierr.New(clierr.KindUsage, "could not read the token from standard input: %v", err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", clierr.New(clierr.KindUsage, "no token was supplied on standard input").
			WithCode("auth.token_missing")
	}
	return token, nil
}

// openConsole points the user at the page where tokens are created.
//
// The URL is always printed, and printed BEFORE the browser is opened. Two
// common failures make that worth the extra line: the browser opens in a
// profile signed in as somebody else, or it opens behind the terminal and the
// user never sees it. In both cases a visible URL is the only recovery.
// openConsole prints the address and raises a browser at it, reporting whether
// the browser was actually launched.
func openConsole(req Request, query string) bool {
	target := consoleURL(req.CLI.Config.APIURL.Value) + consoleTokensPath + query

	if query == "" {
		req.CLI.Out.Note("Create a token here, then paste it below:")
	} else {
		req.CLI.Out.Note("Approve the sign-in here:")
	}
	req.CLI.Out.Note("  %s", target)
	req.CLI.Out.Note("")

	if req.Flags.Bool("no-browser") || !req.CLI.Exec.CanOpenBrowser() {
		return false
	}
	// A browser that will not open is not an error: the URL is already on
	// screen and the user can open it themselves.
	//
	// The result is reported anyway. When no launcher exists at all the answer
	// is immediate and certain, and waiting three minutes for a browser that
	// was never raised is three minutes of a caller's turn spent on nothing.
	return browser.OpenURL(target) == nil
}

// consoleURL derives the console host from the API host, so that a local or
// self-hosted deployment sends people to its own console.
//
// Falls back to production when the API URL is not one we recognise, because a
// wrong-looking link is more useful than no link.
func consoleURL(apiURL string) string {
	const production = "https://console.outplane.com"

	trimmed := strings.TrimPrefix(strings.TrimPrefix(apiURL, "https://"), "http://")
	host, _, _ := strings.Cut(trimmed, "/")

	switch {
	case strings.HasPrefix(host, "api."):
		return "https://console." + strings.TrimPrefix(host, "api.")
	case strings.HasPrefix(host, "localhost"), strings.HasPrefix(host, "127.0.0.1"):
		return "http://localhost:5173"
	default:
		return production
	}
}

// promptForToken reads the token without echoing it.
//
// Echo is disabled so the token does not end up in a screen recording, a
// screen share, or a scrollback buffer that someone later pastes into an issue.
func promptForToken(out *output.Writer) (string, error) {
	fmt.Fprint(out.Err, "Token: ")

	raw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(out.Err)
	if err != nil {
		return "", clierr.New(clierr.KindUsage, "could not read the token: %v", err)
	}

	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", clierr.New(clierr.KindUsage, "no token was entered").
			WithCode("auth.token_missing")
	}
	return token, nil
}

// defaultTokenName labels the credential with the machine it lives on, so that
// a console showing three tokens says which laptop each belongs to, and losing
// a machine makes it obvious which one to revoke.
func defaultTokenName() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "cli"
	}
	// Strip a trailing .local, which macOS adds and nobody wants to read.
	return "cli: " + strings.TrimSuffix(host, ".local")
}

func logout(_ context.Context, req Request) (output.Table, error) {
	all := req.Flags.Bool("all")

	var removed []string
	if all {
		for _, c := range config.SignedInOrgs() {
			removed = append(removed, c.OrgSlug)
		}
		if err := config.ForgetCredential(""); err != nil {
			return output.Table{}, clierr.New(clierr.KindInternal, "could not remove the credentials: %v", err)
		}
	} else {
		slug := req.CLI.Config.OrgSlug.Value
		if slug == "" {
			slug = config.ActiveOrgSlug()
		}
		if slug == "" {
			// Nothing to do is not a failure. Logging out twice should be
			// quiet, so that a teardown script can run unconditionally.
			req.CLI.Out.Note("Not signed in; nothing to remove.")
			return logoutResult(nil), nil
		}
		removed = []string{slug}
		if err := config.ForgetCredential(slug); err != nil {
			return output.Table{}, clierr.New(clierr.KindInternal, "could not remove the credential: %v", err)
		}
	}

	if len(removed) > 0 {
		req.CLI.Out.Note("Removed the stored credential for %s.", strings.Join(removed, ", "))
		req.CLI.Out.Note("The token itself is still valid. Revoke it in the console to disable it.")
	}
	return logoutResult(removed), nil
}

func logoutResult(removed []string) output.Table {
	if removed == nil {
		removed = []string{}
	}
	return output.Table{
		Single:  true,
		Columns: []string{"removed", "changed"},
		Total:   1,
		Rows: []map[string]any{{
			"removed": removed,
			"changed": len(removed) > 0,
		}},
	}
}

// whoami reports the active credential.
//
// A stored credential answers without touching the network: "which organization
// am I about to act as" is exactly the question worth asking when something is
// already going wrong, including when the API is unreachable. A token supplied
// through the environment was never stored, so its organization is asked of the
// API, which also tells a pipeline whether its token still works.
func whoami(ctx context.Context, req Request) (output.Table, error) {
	if req.CLI.Config.OrgError != nil {
		return output.Table{}, req.CLI.SignInError()
	}

	orgID, slug, err := req.CLI.Organization(ctx)
	if err != nil {
		return output.Table{}, err
	}
	cred, _ := config.FindCredential(slug)

	return output.Table{
		Single:  true,
		Columns: []string{"orgSlug", "orgId", "tokenName", "source"},
		Total:   1,
		Rows: []map[string]any{{
			"orgSlug":   slug,
			"orgId":     orgID,
			"tokenName": nilIfEmpty(cred.Name),
			"source":    string(req.CLI.Config.Token.Source),
		}},
	}, nil
}

// nilIfEmpty renders an absent value as JSON null rather than an empty string,
// so that a consumer can tell "absent" from "empty".
func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// suggestSkill mentions the agent skill once, to somebody who just signed in.
//
// Signing in is the moment a person is setting the CLI up, and it is the only
// moment they are certain to pass through whichever way they installed it. The
// note is a suggestion and never an action: writing into somebody's coding tool
// because they signed in would be a surprise, and a surprise in a home directory
// is the kind users do not forgive.
//
// Silent when there is no coding tool to teach, when the skill is already
// installed, and when --quiet was asked for. Out.Note already writes to stderr,
// so this cannot corrupt a piped result.
func suggestSkill(req Request) {
	if req.CLI.Exec.CI || req.CLI.Exec.AgentHarness != "" {
		return
	}
	agents := skills.Detect()
	if len(agents) == 0 {
		return
	}
	for _, agent := range agents {
		dir, err := agent.SkillsDir(false)
		if err != nil {
			continue
		}
		// Installed anywhere is enough. Somebody who already has it does not
		// need telling again because a second tool is also on the machine.
		if _, installed := skills.Installed(dir); installed {
			return
		}
	}
	req.CLI.Out.Note("Teach your coding agent to use Out Plane: outplane skills install")
}
