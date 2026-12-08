// Package cli assembles everything a command needs to run.
//
// It sits between the cobra front end and the domain layer, and it exists so
// that no command has to know how a token is found, how an organization is
// resolved, or which renderer the user's terminal deserves. A command receives
// a ready Context and returns data.
package cli

import (
	"context"
	"errors"
	"io"
	"runtime"
	"strings"

	"github.com/outplane/cli/internal/api"
	"github.com/outplane/cli/internal/clierr"
	"github.com/outplane/cli/internal/config"
	"github.com/outplane/cli/internal/core"
	"github.com/outplane/cli/internal/execctx"
	"github.com/outplane/cli/internal/output"
)

// Context is the resolved environment for one invocation.
type Context struct {
	Exec   execctx.Context
	Config config.Resolved
	Out    *output.Writer

	// Fields is --fields, already split. Empty means every field.
	Fields []string

	// DryRun is --dry-run.
	DryRun bool

	version string
}

// Build resolves configuration and prepares the output writer.
//
// It does not require a credential: whether one is needed is a per-command
// decision, and `schema`, `version` and `help` must work on a machine that has
// never logged in.
func Build(exec execctx.Context, ov config.Overrides, version string, out, errw io.Writer) (*Context, error) {
	resolved, err := config.Resolve(ov)
	if err != nil {
		return nil, clierr.New(clierr.KindInternal, "%v", err)
	}
	return &Context{
		Exec:    exec,
		Config:  resolved,
		Out:     output.New(out, errw, exec),
		version: version,
	}, nil
}

// APIClient returns a client for the Out Plane API, or an actionable error
// explaining how to authenticate.
//
// The error is written carefully: an agent that receives it should be able to
// act without asking a human, and a human should not have to search the docs.
func (c *Context) APIClient() (*api.Client, error) {
	if c.Config.OrgError != nil {
		return nil, signInError(c.Config.OrgError)
	}

	client := c.ClientWithToken(c.Config.Token.Value)

	// COLLISION 1, for a supplied token this machine has not stored: --org
	// named an organization, and only the API can say whether it is the
	// token's own. Asked here, before the command's first request, so that a
	// mismatch stops the command before it acts on anything. A token that IS
	// stored was checked without a request; see config.resolveOrgAndToken.
	if c.Config.RequestedOrg != "" && c.Config.OrgID.Value == "" {
		org, err := c.learnOrganization(context.Background(), client)
		if err != nil {
			return nil, err
		}
		if !config.OrgMatches(c.Config.RequestedOrg, org.ID, org.Slug) {
			return nil, signInError(&config.OrgTokenConflictError{
				RequestedOrg: c.Config.RequestedOrg,
				TokenOrgID:   org.ID,
				TokenOrgSlug: org.Slug,
			})
		}
	}

	return client, nil
}

// ClientWithToken returns a client that authenticates with the given token
// rather than the resolved one. Signing in needs it: the token being stored is
// not yet the one any resolution would find.
func (c *Context) ClientWithToken(token string) *api.Client {
	return api.New(api.Config{
		BaseURL: c.Config.APIURL.Value,
		Token:   token,
		Version: c.version,
		OSArch:  runtime.GOOS + "/" + runtime.GOARCH,
	})
}

// Organization returns the organization the credential acts for.
//
// A stored credential recorded it at sign-in, so the answer costs nothing. A
// token supplied through OUTPLANE_TOKEN or --token names no organization the
// CLI can read; its organization is asked of the API the first time a command
// needs it, and remembered for the rest of the invocation.
func (c *Context) Organization(ctx context.Context) (id, slug string, err error) {
	if c.Config.OrgSlug.Value != "" && c.Config.OrgID.Value != "" {
		return c.Config.OrgID.Value, c.Config.OrgSlug.Value, nil
	}
	client, err := c.APIClient()
	if err != nil {
		return "", "", err
	}
	org, err := c.learnOrganization(ctx, client)
	if err != nil {
		return "", "", err
	}
	return org.ID, org.Slug, nil
}

// learnOrganization asks the API whose token this is and records the answer in
// the resolved configuration, so that `status`-style output later in the same
// invocation shows it with its source.
func (c *Context) learnOrganization(ctx context.Context, client *api.Client) (core.Organization, error) {
	org, err := core.CurrentOrganization(ctx, client)
	if err != nil {
		return core.Organization{}, err
	}
	c.Config.OrgID = config.Value{Value: org.ID, Source: config.SourceToken}
	c.Config.OrgSlug = config.Value{Value: org.Slug, Source: config.SourceToken}
	return org, nil
}

// Version reports the CLI version, for the User-Agent and `outplane version`.
func (c *Context) Version() string { return c.version }

// SignInError is the credential-resolution failure for this invocation, phrased
// for a human and for an agent.
//
// Exposed so that commands which read the credential without making a request,
// `whoami` and `status`, produce the same message as one that does. Two
// different explanations of the same condition would be worse than either.
func (c *Context) SignInError() error {
	if c.Config.OrgError == nil {
		return nil
	}
	return signInError(c.Config.OrgError)
}

// signInError turns a credential-resolution failure into a message that says
// what to do next.
//
// Organization-scoped tokens make this worth care: "not signed in" is
// ambiguous when a user is signed in to two organizations and asked for a
// third. The message names the organizations that ARE available, so the fix is
// visible without running another command.
func signInError(err error) error {
	// An explicit token and an explicit --org that name different
	// organizations. This is a usage error, not an auth failure: both inputs
	// are valid, they just contradict each other, and only the caller can say
	// which they meant.
	var conflict *config.OrgTokenConflictError
	if errors.As(err, &conflict) {
		return clierr.New(clierr.KindUsage, "%v", conflict).
			WithCode("context.org_token_conflict").
			WithHint("A token belongs to exactly one organization, so --org cannot redirect it.").
			WithStep("use the token's own organization", "outplane", "app", "list").
			WithStep("or use the stored credential for that organization instead",
				"unset", "OUTPLANE_TOKEN")
	}

	// A link file that exists but will not parse. Not an authentication
	// problem at all: the credential may be perfectly good, but the file that
	// would have chosen an organization is unreadable, and guessing which one
	// it meant is how a command acts on the wrong one.
	var badLink *config.LinkUnreadableError
	if errors.As(err, &badLink) {
		return clierr.New(clierr.KindUsage, "%v", badLink).
			WithCode("link.unreadable").
			WithHint("A link file names the organization for this directory. While it "+
				"cannot be read, no command can know which organization you meant.").
			WithStep("remove it and start again", "outplane", "unlink").
			WithDetail("linkPath", badLink.Path)
	}

	var notSignedIn *config.OrgNotSignedInError
	if !errors.As(err, &notSignedIn) {
		return clierr.New(clierr.KindAuth, "%v", err).WithCode("auth.not_authenticated")
	}

	available := notSignedIn.AvailableSlugs()

	// Nothing stored at all: a first run.
	if len(available) == 0 {
		return clierr.New(clierr.KindAuth, "not signed in").
			WithCode("auth.not_authenticated").
			WithHint("Signing in stores a token for one organization. Organizations are "+
				"separate credentials.").
			WithStep("sign in", "outplane", "login").
			WithStep("or supply a token directly", "OUTPLANE_TOKEN=<TOKEN>", "outplane", "app", "list")
	}

	// Signed in, but not to the organization that was asked for. Naming the
	// organizations that are available is the whole value of this branch.
	//
	// The suggested fix is a bare `outplane login`, deliberately without an
	// organization flag. The organization is chosen in the console, which is
	// the only place the user's list of organizations exists; a flag would
	// require them to already know a slug they are trying to discover.
	return clierr.New(clierr.KindAuth, "not signed in to organization %q", notSignedIn.Requested).
		WithCode("auth.org_not_signed_in").
		// Passed as an argument rather than concatenated into the format
		// string: a slug is user-supplied, and a slug containing a percent verb
		// would otherwise corrupt the message.
		WithHint("Signed in to: %s. Signing in again lets you pick another organization.",
			strings.Join(available, ", ")).
		WithDetail("signedInOrgs", available).
		WithStep("sign in and choose this organization in the console", "outplane", "login").
		WithStep("see every organization you are signed into", "outplane", "org", "list")
}
