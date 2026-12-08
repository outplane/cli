package registry

// Hangars.
//
// A Hangar is an organization's cloud machine for coding agents: a record
// shaped like an application's, a disk that keeps what is written to it, and
// one terminal session it keeps running. Platform facts that shape this group:
//
//   - Names come from the same set as applications'. The rule is the
//     application name rule, and a name either one holds is taken for both,
//     although `app list` shows no Hangars and `hangar list` shows no
//     applications.
//   - The size and the disk are the platform's choice, not the caller's, so
//     create takes no flag for either and reports what it got.
//   - An organization has a fixed maximum number of Hangars. Reaching it is exit 7, and
//     retrying never helps.
//   - The list carries every field the detail does, so a name costs one request
//     to resolve and get needs no second one.
//   - Pausing stops the machine and keeps the disk, the ports and the
//     variables, so a paused Hangar refuses connect and restart and resume is
//     the way back. An idle timeout pauses it the same way.
//
// connect is a session, so its declaration follows app shell's. What sets it
// apart is whose session it is. app shell starts a terminal of its own and ends
// it on the way out; a Hangar keeps one session running for as long as it runs,
// and connect joins it. Everything about that declaration follows from this:
//
//   - Leaving stops nothing. Whatever runs in the Hangar keeps running, and the
//     command says so on the way in and says how to come back on the way out.
//   - It asks for nothing but the Hangar. There is no instance to pick and no
//     command to run, because the session is the Hangar's and not the caller's.
//   - Like app shell, it cannot be piped, redirected or scripted, it has no
//     exit status to report, and its output fields only appear under --dry-run.

func init() {
	Register(
		hangarList(),
		hangarGet(),
		hangarCreate(),
		hangarConnect(),
		hangarPause(),
		hangarResume(),
		hangarUpdate(),
		hangarRestart(),
		hangarDelete(),
	)
}

// hangarArg is the same declaration in every command that takes one.
func hangarArg() Arg {
	return Arg{
		Name:     "hangar",
		Short:    "Hangar name or id",
		Required: true,
		Resolves: "hangar",
	}
}

// hangarFields are the fields list, get and create report, so that a caller
// reading one has read them all.
func hangarFields() []Field {
	return []Field{
		{Name: "id", Type: "string"},
		{
			Name: "name",
			Type: "string",
			Description: "immutable and lower case. Unique in the organization among Hangars and " +
				"applications together",
		},
		{Name: "displayName", Type: "string | null", Description: "the name as it was typed at creation"},
		{
			Name: "status",
			Type: "string",
			Description: "effective state, read as app list reads an application's: paused " +
				"outranks the rest. deploying while it starts, ready once it runs, failed when it " +
				"could not start, crashed when it stopped unexpectedly and is restarting, or unknown:N. " +
				"The field to branch on",
		},
		{Name: "paused", Type: "bool"},
		{
			Name:        "agents",
			Type:        "array",
			Description: "the coding agents installed, by id. Empty for a terminal-only Hangar",
		},
		{Name: "size", Type: "string", Description: "instance type code, e.g. op-46. Set by the platform"},
		{Name: "diskGb", Type: "int", Description: "the disk's size in GB. Set by the platform"},
		{
			Name: "idleTimeoutMinutes",
			Type: "int | null",
			Description: "how long it may sit idle before it pauses, in minutes: 15, 30, 60, 120, " +
				"360, 720 or 1440. null for never. Changed with hangar update",
		},
		{
			Name: "ports",
			Type: "array",
			Description: "the ports open for its dev servers, lowest first: {port, scheme, public, " +
				"url, internal}. url is null on a private port; internal is name:port, where the " +
				"organization's applications reach it",
		},
		{
			Name: "repository",
			Type: "string | null",
			Description: "owner/name on GitHub, cloned into ~/<name> on its first start. null for " +
				"none. Set at creation and never changed",
		},
		{Name: "branch", Type: "string | null", Description: "the branch cloned. null without a repository"},
		{
			Name:        "publicSource",
			Type:        "bool",
			Description: "the repository is read without a GitHub installation",
		},
		{Name: "createdAt", Type: "string | null", Description: "RFC 3339, UTC"},
	}
}

// hangarAgents is the agent catalog as --agent accepts it. It is the server's
// list, kept in step with core.HangarAgents.
var hangarAgents = []string{"codex", "claude-code", "pi", "omp", "devin", "opencode", "cursor"}

// hangarIdleTimeouts are the idle timeouts as --idle-timeout takes them. They
// are the server's list, kept in step with core.IdleTimeoutChoices.
var hangarIdleTimeouts = []string{"15m", "30m", "1h", "2h", "6h", "12h", "24h", "never"}

// hangarAutoPauseNote is how an idle timeout acts, wherever one is set.
const hangarAutoPauseNote = "With an idle timeout, the platform checks every 5 minutes and pauses a " +
	"Hangar whose terminal has had no output in any window and no key from anyone connected for " +
	"that long, so 30m pauses it 30 to 35 minutes after the last activity. A paused Hangar keeps " +
	"its disk, its ports and its variables, and `outplane hangar resume` starts it again."

func hangarList() Command {
	return Command{
		Path:  []string{"hangar", "list"},
		Short: "list the Hangars in an organization",
		Long: "Lists every Hangar in the current organization.\n\n" +
			"A Hangar is a cloud machine for coding agents that the organization shares: the agents " +
			"chosen when it was created, a disk that keeps what is written to it, and one " +
			"terminal session that keeps running between connections.",

		Risk:         RiskRead,
		RequiresAuth: true,
		Session:      SessionAny,
		Idempotent:   true,

		APICalls: []string{"GET /api/Hangar/GetHangarsByOrganizationId"},

		OutputFields: hangarFields(),

		ErrorCodes: []string{"auth.token_rejected"},
		ExitCodes:  []int{0, 2, 3, 8},

		Examples: []Example{
			{
				Title:   "list the Hangars in the current organization",
				Command: "outplane hangar list",
				Argv:    []string{"outplane", "hangar", "list"},
				Risk:    RiskRead,
			},
			{
				Title:   "list as JSON and pick out the names",
				Command: "outplane hangar list --json --fields name,status",
				Argv:    []string{"outplane", "hangar", "list", "--json", "--fields", "name,status"},
				Risk:    RiskRead,
				OutputSample: map[string]any{
					"items": []any{
						map[string]any{"name": "myhangar", "status": "ready"},
						map[string]any{"name": "reviewbox", "status": "deploying"},
					},
					"total":     2,
					"truncated": false,
				},
			},
			{
				Title:        "list the Hangars in a specific organization",
				Command:      "outplane hangar list --org acme",
				Argv:         []string{"outplane", "hangar", "list", "--org", "acme"},
				Placeholders: map[string]string{"acme": "<ORG_SLUG>"},
				Risk:         RiskRead,
			},
		},

		AutomationNotes: []string{
			"The API returns every Hangar in one response. There is no pagination, so `total` " +
				"is the complete count and `truncated` is always false.",
			"Hangars are not applications, and `app list` does not include them. The two share " +
				"one set of names all the same: a name either one holds is taken for both.",
			"status is read as an application's: paused outranks the rest. A new Hangar " +
				"reports deploying while it starts and ready once it runs.",
			"An unrecognised state decodes to \"unknown:N\", carrying the number the server sent. " +
				"Treat it as unknown rather than as a failure.",
			"Environment variables are never included, in any format.",
		},

		Related: []string{"hangar get", "hangar create", "hangar connect", "app list"},
		DocsURL: "https://docs.outplane.com/cli/hangar",
	}
}

func hangarGet() Command {
	return Command{
		Path:  []string{"hangar", "get"},
		Short: "show one Hangar in detail",
		Long: "Reports one Hangar: its state, the agents installed in it, its size and disk, " +
			"its idle timeout, and the repository cloned into it.\n\n" +
			"The Hangar can be given by name, by id, or by a display name only one Hangar has.",

		Risk:         RiskRead,
		RequiresAuth: true,
		Session:      SessionAny,
		Idempotent:   true,

		APICalls: []string{"GET /api/Hangar/GetHangarsByOrganizationId"},

		Args: []Arg{hangarArg()},

		OutputFields: hangarFields(),

		ErrorCodes: []string{
			"hangar.not_found",
			"hangar.ambiguous",
			"usage.missing_argument",
			"usage.empty_argument",
			"auth.token_rejected",
		},
		ExitCodes: []int{0, 2, 3, 5, 8},

		Examples: []Example{
			{
				Title:        "show one Hangar",
				Command:      "outplane hangar get myhangar",
				Argv:         []string{"outplane", "hangar", "get", "myhangar"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskRead,
			},
			{
				Title:        "read whether it is running, and what is installed",
				Command:      "outplane hangar get myhangar --json --fields status,agents",
				Argv:         []string{"outplane", "hangar", "get", "myhangar", "--json", "--fields", "status,agents"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskRead,
				OutputSample: map[string]any{
					"status": "ready",
					"agents": []any{"codex", "claude-code"},
				},
			},
			{
				Title:   "show one in another organization",
				Command: "outplane hangar get myhangar --org acme",
				Argv:    []string{"outplane", "hangar", "get", "myhangar", "--org", "acme"},
				Placeholders: map[string]string{
					"myhangar": "<HANGAR_NAME>",
					"acme":     "<ORG_SLUG>",
				},
				Risk: RiskRead,
			},
		},

		AutomationNotes: []string{
			"Returns one object, not a list. `hangar list` returns {items, total, truncated}; " +
				"this returns the fields directly.",
			"A name is resolved by listing the organization's Hangars, and the list carries every field, " +
				"so this costs one request.",
			"status ready means the Hangar is running and `hangar connect` can join its session. " +
				"While it is not, connect is refused with exit 6 and hangar.not_running.",
			"Environment variables are never included, in any format, and no flag adds them.",
		},

		Related: []string{"hangar list", "hangar connect", "hangar delete", "hangar port list", "status"},
		DocsURL: "https://docs.outplane.com/cli/hangar",
	}
}

// hangarCreate follows app create, with fewer ways to be wrong: the size and the
// disk are not the caller's to choose, and a repository, when there is one, is
// cloned rather than built.
func hangarCreate() Command {
	return Command{
		Path:  []string{"hangar", "create"},
		Short: "create a Hangar and start it",
		Long: "Creates a Hangar: a cloud machine for coding agents that the organization shares, with " +
			"a disk that keeps what is written to it and a terminal session that keeps running " +
			"between connections.\n\n" +
			"Creating also starts it. The command returns as soon as the Hangar exists, and " +
			"`outplane hangar connect` joins it once it is ready.\n\n" +
			"The name follows the rule for application names and comes from the same set: " +
			"letters and numbers, 5 to 45 characters, and not one an application in the organization " +
			"already has. The size and the disk are set by the platform and reported in the " +
			"result.\n\n" +
			"With --repo, a GitHub repository is cloned into ~/<name> once, on the Hangar's " +
			"first start, and cannot be changed afterwards. Out Plane does not push: sign in " +
			"to GitHub in the Hangar's terminal with `gh auth login`, or with a token for " +
			"that repository.",

		Risk:         RiskWrite,
		RequiresAuth: true,
		Session:      SessionAny,

		// Not idempotent: running it twice creates one Hangar and then fails,
		// because the name is taken.
		Idempotent:     false,
		SupportsDryRun: true,

		APICalls: []string{
			"GET /api/EnvVariableGroup/GetByOrganizationId (once per --env-group)",
			"POST /api/Hangar/CreateHangar",
		},

		Args: []Arg{
			{
				Name:     "name",
				Short:    "letters and numbers, 5 to 45 characters. Permanent",
				Required: true,
				Pattern:  "^[a-zA-Z0-9]{5,45}$",
			},
		},

		Flags: []Flag{
			{
				Name: "agent", Type: "strings", Repeatable: true,
				Enum: hangarAgents,
				Description: "coding agent to install, repeatable. Without it, claude-code and " +
					"codex are installed",
			},
			{
				Name: "terminal-only", Type: "bool", Default: "false",
				Description: "install no agents. Not valid with --agent",
			},
			{
				Name: "env", Type: "strings", Repeatable: true,
				Description: "KEY=VALUE, repeatable. Values are never printed back",
			},
			{
				Name: "env-group", Type: "strings", Repeatable: true,
				Description: "shared variable group to assign, by name or id, repeatable. " +
					"Where two set the same key, the one given later wins",
			},
			{
				Name: "idle-timeout", Type: "string", Default: "30m",
				Enum: hangarIdleTimeouts,
				Description: "how long the Hangar may sit idle before it pauses, as a duration or " +
					"never. Idle means no output in its terminal and no key from anyone connected",
			},
			{
				Name:        "repo",
				Type:        "string",
				Description: "GitHub repository to clone on the first start, as owner/name. Requires --branch",
			},
			{
				Name:        "branch",
				Type:        "string",
				Description: "branch to clone, usually main. Required with --repo",
			},
			{
				Name: "public-repo",
				Type: "bool", Default: "false",
				Description: "the repository is public, so no installation is needed to read it. " +
					"Only with --repo",
			},
		},

		OutputFields: append(hangarFields(),
			Field{
				Name:        "envCount",
				Type:        "int",
				Description: "how many variables were set. Values are never returned",
			},
			Field{
				Name:        "envGroups",
				Type:        "array",
				Description: "the names of the variable groups assigned, in the order given",
			},
			Field{Name: "changed", Type: "bool", Description: "false for a dry run"},
		),

		ErrorCodes: []string{
			"hangar.name_invalid",
			"hangar.name_reserved",
			"hangar.name_taken",
			"hangar.agent_invalid",
			"hangar.agent_duplicate",
			"hangar.agent_conflict",
			"hangar.idle_timeout_invalid",
			"hangar.env_group_duplicate",
			"hangar.repository_invalid",
			"hangar.branch_required",
			"hangar.repository_required",
			"hangar.repository_unavailable",
			"hangar.limit_reached",
			"envgroup.not_found",
			"envgroup.ambiguous",
			"env.reserved_key",
			"env.reserved_prefix",
			"usage.missing_argument",
			"usage.empty_argument",
			"usage.bad_assignment",
			"usage.duplicate_key",
			"auth.token_rejected",
		},
		ExitCodes: []int{0, 2, 3, 5, 6, 7, 8},

		Examples: []Example{
			{
				Title:        "with the agents the console preselects",
				Command:      "outplane hangar create myhangar",
				Argv:         []string{"outplane", "hangar", "create", "myhangar"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskWrite,
			},
			{
				Title:        "with one agent and no idle timeout",
				Command:      "outplane hangar create myhangar --agent codex --idle-timeout never",
				Argv:         []string{"outplane", "hangar", "create", "myhangar", "--agent", "codex", "--idle-timeout", "never"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskWrite,
			},
			{
				Title:   "with a repository cloned in on its first start",
				Command: "outplane hangar create myhangar --repo acme/web --branch main",
				Argv: []string{"outplane", "hangar", "create", "myhangar",
					"--repo", "acme/web", "--branch", "main"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>", "acme/web": "<OWNER>/<REPO>"},
				Risk:         RiskWrite,
			},
			{
				Title:   "with a variable and a shared group",
				Command: "outplane hangar create myhangar --env LOG_LEVEL=debug --env-group shared",
				Argv: []string{"outplane", "hangar", "create", "myhangar",
					"--env", "LOG_LEVEL=debug", "--env-group", "shared"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>", "shared": "<GROUP_NAME>"},
				Risk:         RiskWrite,
			},
			{
				Title:   "create one and read its id and state in a pipeline",
				Command: "outplane hangar create myhangar --json --fields id,status",
				Argv:    []string{"outplane", "hangar", "create", "myhangar", "--json", "--fields", "id,status"},
				Placeholders: map[string]string{
					"myhangar": "<HANGAR_NAME>",
				},
				Risk: RiskWrite,
				OutputSample: map[string]any{
					"id":     "3f2b1c4e-0000-0000-0000-000000000000",
					"status": "deploying",
				},
			},
			{
				Title:        "check the request without sending it",
				Command:      "outplane hangar create myhangar --terminal-only --dry-run --json",
				Argv:         []string{"outplane", "hangar", "create", "myhangar", "--terminal-only", "--dry-run", "--json"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskRead,
				OutputSample: map[string]any{
					"name":               "myhangar",
					"id":                 nil,
					"agents":             []any{},
					"idleTimeoutMinutes": 30,
					"changed":            false,
				},
			},
		},

		AutomationNotes: []string{
			"Creating starts the Hangar. The command returns as soon as it exists, with status " +
				"deploying; `outplane hangar get <name>` reports when it is ready, and " +
				"`outplane hangar connect` is refused with hangar.not_running until then.",
			"A Hangar that is created but cannot start still exits 0, with status failed. Its " +
				"name stays taken until it is deleted.",
			"The name is stored in lower case, and the name as typed becomes the display name. " +
				"name in the result is the one other commands take.",
			"Applications and Hangars share one set of names. A name an application already has " +
				"is refused with exit 6 and hangar.name_taken, although `hangar list` does not show it.",
			"An organization has a fixed maximum number of Hangars. Reaching it is exit 7 with " +
				"hangar.limit_reached; retrying never helps, and deleting one makes room.",
			"Without --agent, claude-code and codex are installed, as in the console. " +
				"--terminal-only installs none.",
			"Without --idle-timeout, the Hangar pauses after 30 minutes idle. " + hangarAutoPauseNote +
				" `outplane hangar update --idle-timeout` changes it later.",
			"The size and the disk are set by the platform, not by a flag. Under --dry-run they " +
				"are null, as are id and status.",
			"Variable values are never echoed back; envCount reports how many were set. A " +
				"variable set with --env wins over a group's, and between groups the one given " +
				"later wins. A group used only at build reaches nothing here, because a Hangar " +
				"never builds. `outplane env set --hangar` and `outplane env group assign --hangar` " +
				"change them afterwards, and a change applies the next time the Hangar starts.",
			"--env-group takes a name or an id. Each one is resolved with a request of its own " +
				"before anything is sent, under --dry-run as well.",
			"--repo is cloned into ~/<name> once, on the first start, at --branch, which it " +
				"requires. A clone that fails is not tried again: the Hangar's terminal says why " +
				"and gives the command to clone it by hand. The repository cannot be changed " +
				"afterwards. --branch or --public-repo without --repo is hangar.repository_required.",
			"A private repository is read through the GitHub installation of the user whose " +
				"token this is, as for `app create`; --public-repo skips that. " +
				"hangar.repository_unavailable means the platform cannot see it, and the error " +
				"points at `outplane repos` and the page that grants access.",
			"Out Plane only clones. To push, and to fetch a private repository later, sign in to " +
				"GitHub in the Hangar's terminal with `gh auth login`, or with a token for that " +
				"repository.",
			"Everything the server would refuse is checked first, so an error names the field. " +
				"The exceptions are the name being taken, the organization's limit, and whether the " +
				"repository and its branch can be read, which only the server knows.",
		},

		Related: []string{"hangar list", "hangar get", "hangar connect", "hangar delete", "env group list", "repos"},
		DocsURL: "https://docs.outplane.com/cli/hangar",
	}
}

// hangarRestart is a write, not a destructive change: the disk is the same one
// afterwards, so it takes no confirmation, and --dry-run is how to look first.
// What it does stop is everything running, which every declaration here says.
func hangarRestart() Command {
	return Command{
		Path:  []string{"hangar", "restart"},
		Short: "restart a Hangar on a new machine, keeping its disk",
		Long: "Starts a Hangar again on a new machine with the same disk, pulling the Hangar " +
			"image again.\n\n" +
			"Everything running in its terminal stops, agents included, and anyone connected is " +
			"disconnected. Files under /home/hangar stay. It starts with its saved variables, " +
			"variable groups and ports, so a change saved with `outplane env set --hangar` or " +
			"`outplane env group assign --hangar` since it last started takes effect.\n\n" +
			"It is back in under a minute: its status reads deploying, then ready, and " +
			"`outplane hangar connect` joins it again from then.",

		Risk:         RiskWrite,
		RequiresAuth: true,
		Session:      SessionAny,

		// Not idempotent: every restart stops whatever is running at the time.
		Idempotent:     false,
		SupportsDryRun: true,

		APICalls: []string{
			"GET /api/Hangar/GetHangarsByOrganizationId",
			"POST /api/Hangar/RestartHangar/{hangarId}",
		},

		Args: []Arg{hangarArg()},

		OutputFields: []Field{
			{Name: "restarted", Type: "bool", Description: "false for a dry run"},
			{Name: "hangar", Type: "string", Description: "the Hangar's immutable name"},
			{Name: "hangarId", Type: "string"},
		},

		ErrorCodes: []string{
			"hangar.not_running",
			"hangar.not_found",
			"hangar.ambiguous",
			"usage.missing_argument",
			"usage.empty_argument",
			"auth.token_rejected",
		},
		ExitCodes: []int{0, 2, 3, 5, 6, 8},

		Examples: []Example{
			{
				Title:        "see what a restart would stop, without sending it",
				Command:      "outplane hangar restart myhangar --dry-run --json",
				Argv:         []string{"outplane", "hangar", "restart", "myhangar", "--dry-run", "--json"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskRead,
				OutputSample: map[string]any{"restarted": false, "hangar": "myhangar"},
			},
			{
				Title:        "restart a Hangar",
				Command:      "outplane hangar restart myhangar",
				Argv:         []string{"outplane", "hangar", "restart", "myhangar"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskWrite,
			},
			{
				Title:        "restart one and read the result in a pipeline",
				Command:      "outplane hangar restart myhangar --json --fields restarted,hangar",
				Argv:         []string{"outplane", "hangar", "restart", "myhangar", "--json", "--fields", "restarted,hangar"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskWrite,
				OutputSample: map[string]any{"restarted": true, "hangar": "myhangar"},
			},
			{
				Title:   "restart one in another organization",
				Command: "outplane hangar restart myhangar --org acme",
				Argv:    []string{"outplane", "hangar", "restart", "myhangar", "--org", "acme"},
				Placeholders: map[string]string{
					"myhangar": "<HANGAR_NAME>",
					"acme":     "<ORG_SLUG>",
				},
				Risk: RiskWrite,
			},
		},

		AutomationNotes: []string{
			"Everything running in the Hangar's terminal stops, agents included, and anyone " +
				"connected is disconnected. Files under /home/hangar stay, on the same disk.",
			"It starts with the variables, variable groups and ports saved by then, so a change " +
				"saved with `outplane env set --hangar` or `outplane env group assign --hangar` since " +
				"it last started takes effect. Its idle timeout is as it was.",
			"The command returns once the restart is accepted, not once the Hangar is back. It is " +
				"back in under a minute: poll `outplane hangar get <name> --json --fields status` " +
				"until it has read deploying and then ready; a ready in the first few seconds can " +
				"still be the state from before the restart. `hangar connect` is refused with " +
				"hangar.not_running until then.",
			"Exit 6 with hangar.not_running means nothing is running to restart, for example a " +
				"Hangar that never started or one that is paused. Nothing changed, and retrying " +
				"does not help. A paused one is started again with `outplane hangar resume`, " +
				"which the error names.",
			"Not idempotent: each restart stops whatever is running at the time. Under --dry-run " +
				"nothing is sent and restarted is false.",
			"It takes no confirmation, because the disk is the same one afterwards. `hangar " +
				"delete` is the command that removes it.",
		},

		Related: []string{"hangar get", "hangar connect", "hangar list", "hangar resume", "hangar delete"},
		DocsURL: "https://docs.outplane.com/cli/hangar",
	}
}

func hangarPause() Command {
	return hangarPauseCommand("pause", "pause a Hangar, keeping its disk",
		"Stops a Hangar's machine without deleting anything.\n\n"+
			"Everything running in its terminal stops, agents included, and anyone connected is "+
			"disconnected. Files under /home/hangar stay, and so do its ports and its variables.\n\n"+
			"While it is paused, `outplane hangar connect` and `outplane hangar restart` are "+
			"refused. `outplane hangar resume` starts it again.")
}

func hangarResume() Command {
	return hangarPauseCommand("resume", "start a paused Hangar again",
		"Starts a paused Hangar on a new machine with the same disk, in under a minute.\n\n"+
			"Files under /home/hangar are as they were left. It starts with its saved variables, "+
			"variable groups and ports, including any change saved while it was paused. Nothing "+
			"that was running in its terminal before the pause comes back on its own.\n\n"+
			"`outplane hangar connect` joins it once its status reads ready; a ready in the first few "+
			"seconds can still be the state from before the pause.")
}

// hangarPauseCommand is app pause's shared declaration, for a Hangar. The two
// commands differ in one word, and so does what they say about the machine:
// pausing ends what runs in the terminal, resuming starts a new one.
func hangarPauseCommand(verb, short, long string) Command {
	idempotent := "Idempotent. Pausing a Hangar that is already paused sends nothing, reports " +
		"changed false and exits 0."
	if verb == "resume" {
		idempotent = "Idempotent. Resuming a Hangar that is not paused sends nothing, reports " +
			"changed false and exits 0, whatever its status."
	}
	notes := []string{
		idempotent,
		"Files under /home/hangar, its ports, its variables and its idle timeout are kept " +
			"either way.",
	}
	if verb == "pause" {
		notes = append(notes,
			"Everything running in its terminal stops, agents included, and anyone connected is "+
				"disconnected. Work that exists only in a running process is gone; files on the "+
				"disk are not.",
			"While it is paused, its status reads paused, `hangar connect` and `hangar restart` "+
				"exit 6 with hangar.not_running, and `hangar metrics` reports null CPU and memory, not 0.",
			hangarAutoPauseNote)
	} else {
		notes = append(notes,
			"The command returns once the resume is accepted, not once the Hangar runs. It is back "+
				"in under a minute: poll `outplane hangar get <name> --json --fields status` until "+
				"it has read deploying and then ready; a ready in the first few seconds can still be "+
				"the state from before the pause. `hangar connect` is refused with hangar.not_running "+
				"until then.",
			"It starts on a new machine, so nothing that was running before the pause comes back "+
				"on its own.",
			"It starts with the variables, variable groups and ports saved by then, so a change "+
				"saved with `outplane env set --hangar` or `outplane env group assign --hangar` while "+
				"it was paused takes effect.")
	}
	notes = append(notes,
		"Exit 6 with hangar.never_started means the Hangar has no machine to stop or start. "+
			"retryable is true while it is still starting for the first time; otherwise deleting "+
			"it and creating it again is the way back.")

	return Command{
		Path:  []string{"hangar", verb},
		Short: short,
		Long:  long,

		Risk:         RiskWrite,
		RequiresAuth: true,
		Session:      SessionAny,
		Idempotent:   true,

		SupportsDryRun: true,

		APICalls: []string{
			"GET /api/Hangar/GetHangarsByOrganizationId",
			"PUT /api/Hangar/UpdateHangarPauseState/{hangarId}",
		},

		Args: []Arg{hangarArg()},

		OutputFields: []Field{
			{Name: "hangar", Type: "string", Description: "the Hangar's immutable name"},
			{Name: "hangarId", Type: "string"},
			{Name: "paused", Type: "bool", Description: "the state the Hangar is now in"},
			{
				Name:        "changed",
				Type:        "bool",
				Description: "false when it was already in that state, and for a dry run",
			},
		},

		ErrorCodes: []string{
			"hangar.never_started",
			"hangar.not_found",
			"hangar.ambiguous",
			"usage.missing_argument",
			"usage.empty_argument",
			"auth.token_rejected",
		},
		ExitCodes: []int{0, 2, 3, 5, 6, 8},

		Examples: []Example{
			{
				Title:        "see what it would do, without sending it",
				Command:      "outplane hangar " + verb + " myhangar --dry-run --json",
				Argv:         []string{"outplane", "hangar", verb, "myhangar", "--dry-run", "--json"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskRead,
				OutputSample: map[string]any{"hangar": "myhangar", "paused": verb == "pause", "changed": false},
			},
			{
				Title:        verb + " a Hangar",
				Command:      "outplane hangar " + verb + " myhangar",
				Argv:         []string{"outplane", "hangar", verb, "myhangar"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskWrite,
			},
			{
				Title:        verb + " one and read the result in a pipeline",
				Command:      "outplane hangar " + verb + " myhangar --json --fields paused,changed",
				Argv:         []string{"outplane", "hangar", verb, "myhangar", "--json", "--fields", "paused,changed"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskWrite,
				OutputSample: map[string]any{"paused": verb == "pause", "changed": true},
			},
			{
				Title:   verb + " one in another organization",
				Command: "outplane hangar " + verb + " myhangar --org acme",
				Argv:    []string{"outplane", "hangar", verb, "myhangar", "--org", "acme"},
				Placeholders: map[string]string{
					"myhangar": "<HANGAR_NAME>",
					"acme":     "<ORG_SLUG>",
				},
				Risk: RiskWrite,
			},
		},

		AutomationNotes: notes,

		Related: []string{"hangar " + sibling(verb), "hangar update", "hangar get", "hangar connect"},
		DocsURL: "https://docs.outplane.com/cli/hangar",
	}
}

// hangarUpdate changes the one setting a Hangar has that is neither its ports
// nor fixed at creation. It writes that setting alone, so it restarts nothing.
func hangarUpdate() Command {
	return Command{
		Path:  []string{"hangar", "update"},
		Short: "change how long a Hangar may sit idle before it pauses",
		Long: "Changes a Hangar's idle timeout: 15m, 30m, 1h, 2h, 6h, 12h, 24h, or never.\n\n" +
			"Idle means no output in any window of its terminal and no key from anyone connected. " +
			"The platform checks every 5 minutes, so a timeout of 30m pauses it 30 to 35 minutes " +
			"after the last activity. A paused Hangar keeps its disk, its ports and its variables, " +
			"and `outplane hangar resume` starts it again.\n\n" +
			"Only the setting changes. Nothing restarts, and the next check reads the new value.",

		Risk:         RiskWrite,
		RequiresAuth: true,
		Session:      SessionAny,
		Idempotent:   true,

		SupportsDryRun: true,

		APICalls: []string{
			"GET /api/Hangar/GetHangarsByOrganizationId",
			"PUT /api/Hangar/UpdateHangarIdleTimeout/{hangarId}",
		},

		Args: []Arg{hangarArg()},

		Flags: []Flag{
			{
				Name: "idle-timeout", Type: "string",
				Enum: hangarIdleTimeouts,
				Description: "how long it may sit idle before it pauses, as a duration or never. " +
					"Required",
			},
		},

		OutputFields: []Field{
			{Name: "hangar", Type: "string", Description: "the Hangar's immutable name"},
			{Name: "hangarId", Type: "string"},
			{
				Name:        "idleTimeoutMinutes",
				Type:        "int | null",
				Description: "the idle timeout it now has, in minutes. null for never",
			},
			{
				Name:        "changed",
				Type:        "bool",
				Description: "false when it already had that timeout, and for a dry run",
			},
		},

		ErrorCodes: []string{
			"usage.no_change",
			"hangar.idle_timeout_invalid",
			"hangar.not_found",
			"hangar.ambiguous",
			"usage.missing_argument",
			"usage.empty_argument",
			"auth.token_rejected",
		},
		ExitCodes: []int{0, 2, 3, 5, 8},

		Examples: []Example{
			{
				Title:        "check the change without sending it",
				Command:      "outplane hangar update myhangar --idle-timeout 2h --dry-run --json",
				Argv:         []string{"outplane", "hangar", "update", "myhangar", "--idle-timeout", "2h", "--dry-run", "--json"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskRead,
				OutputSample: map[string]any{"hangar": "myhangar", "idleTimeoutMinutes": 120, "changed": false},
			},
			{
				Title:        "let it sit idle for up to a day",
				Command:      "outplane hangar update myhangar --idle-timeout 24h",
				Argv:         []string{"outplane", "hangar", "update", "myhangar", "--idle-timeout", "24h"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskWrite,
			},
			{
				Title:        "never pause it on its own, and read the result",
				Command:      "outplane hangar update myhangar --idle-timeout never --json --fields idleTimeoutMinutes,changed",
				Argv:         []string{"outplane", "hangar", "update", "myhangar", "--idle-timeout", "never", "--json", "--fields", "idleTimeoutMinutes,changed"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskWrite,
				OutputSample: map[string]any{"idleTimeoutMinutes": nil, "changed": true},
			},
		},

		AutomationNotes: []string{
			"--idle-timeout is required. Without it the command exits 2 with usage.no_change.",
			"It takes a duration or never. The lengths are 15m, 30m, 1h, 2h, 6h, 12h and 24h, " +
				"written in minutes or hours, so 60m and 1h are the same. Any other length exits 2 " +
				"with hangar.idle_timeout_invalid before anything is sent.",
			hangarAutoPauseNote,
			"Only the setting is written. This command neither restarts nor pauses the Hangar, and " +
				"its terminal and agents keep running. One already idle for longer than the new " +
				"timeout is paused at the next check.",
			"A paused Hangar keeps its timeout, and changing it does not resume it.",
			"Idempotent. Setting the timeout it already has sends nothing, reports changed false " +
				"and exits 0.",
		},

		Related: []string{"hangar get", "hangar pause", "hangar resume", "hangar create"},
		DocsURL: "https://docs.outplane.com/cli/hangar",
	}
}

// hangarDelete is app delete's declaration, for a Hangar. Nothing on the server
// stops this deletion, so there is no blocked case to describe.
func hangarDelete() Command {
	return Command{
		Path:  []string{"hangar", "delete"},
		Short: "permanently delete a Hangar and its disk",
		Long: "Deletes a Hangar, its disk and everything on the disk: files, clones and whatever " +
			"its agents wrote and did not push elsewhere.\n\n" +
			"There is no undelete and no retention window. Anyone connected to its session is " +
			"disconnected.",

		Risk:         RiskDestructive,
		RequiresAuth: true,
		Session:      SessionAny,
		Idempotent:   false,

		SupportsDryRun: true,

		APICalls: []string{
			"GET /api/Hangar/GetHangarsByOrganizationId",
			"DELETE /api/Hangar/DeleteHangar/{hangarId}",
		},

		Args: []Arg{hangarArg()},

		Flags: []Flag{
			{
				Name:        "yes",
				Short:       "y",
				Type:        "bool",
				Default:     "false",
				Description: "acknowledge the deletion. Not sufficient on its own",
			},
			{
				Name: "confirm-name",
				Type: "string",
				Description: "the Hangar's name, typed again. Required, because a single " +
					"--force is too easy for an agent to emit by accident",
			},
		},

		OutputFields: []Field{
			{Name: "deleted", Type: "bool", Description: "false for a dry run"},
			{Name: "hangar", Type: "string", Description: "the Hangar's immutable name"},
			{Name: "hangarId", Type: "string"},
		},

		ErrorCodes: []string{
			"confirmation.required",
			"hangar.confirm_name_mismatch",
			"hangar.not_found",
			"hangar.ambiguous",
			"usage.missing_argument",
			"usage.empty_argument",
		},
		ExitCodes: []int{0, 2, 3, 4, 5, 8},

		Examples: []Example{
			{
				Title:        "confirm which Hangar the name resolves to, before confirming anything",
				Command:      "outplane hangar delete myhangar --dry-run --json",
				Argv:         []string{"outplane", "hangar", "delete", "myhangar", "--dry-run", "--json"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskRead,
				OutputSample: map[string]any{"deleted": false, "hangar": "myhangar"},
			},
			{
				Title:        "request deletion. Returns exit 4 with a command to replay",
				Command:      "outplane hangar delete myhangar",
				Argv:         []string{"outplane", "hangar", "delete", "myhangar"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskDestructive,
			},
			{
				Title:        "the confirmed form, which a human approves",
				Command:      "outplane hangar delete myhangar --yes --confirm-name myhangar",
				Argv:         []string{"outplane", "hangar", "delete", "myhangar", "--yes", "--confirm-name", "myhangar"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskDestructive,
			},
		},

		AutomationNotes: []string{
			"This command never prompts. Without confirmation it exits 4 and returns the exact " +
				"command to replay in the error's confirm_command field.",
			"Exit 4 is not a failure. It means the confirmation belongs to somebody else.",
			"Under a detected agent harness it exits 4 even when --yes and --confirm-name are " +
				"supplied. A flag is not a safety boundary, because an agent that read this " +
				"note can emit any flag in it; the harness's own approval step is the gate.",
			"The disk is deleted with the Hangar. Work that exists only there, uncommitted or " +
				"unpushed, is gone with it.",
			"Nothing stops a deletion: a running Hangar, one with people connected to its " +
				"session and one that failed to start are all deleted the same way.",
			"--confirm-name is matched against the immutable name, not the display name.",
			"Deleting frees the name, for a new Hangar or a new application.",
		},

		Related: []string{"hangar list", "hangar get", "hangar create"},
		DocsURL: "https://docs.outplane.com/cli/hangar",
	}
}

func hangarConnect() Command {
	return Command{
		Path:  []string{"hangar", "connect"},
		Short: "join a Hangar's terminal session",
		Long: "Joins the terminal session a Hangar keeps running, from your own terminal.\n\n" +
			"This is the Hangar's own session, not a new shell. Each agent runs in a window " +
			"of its own, the same windows the console shows as tabs, and the list along the " +
			"bottom switches between them: Ctrl-b w, or click + new to open another with a " +
			"shell. Everyone joined with connect sees the same screen and types into it. Leaving detaches this terminal and nothing else, so whatever runs in " +
			"the Hangar keeps running, and connecting again picks up where it is.\n\n" +
			"Detach with Ctrl-b d, or Ctrl-b Ctrl-b d if your own terminal already uses Ctrl-b. It needs a " +
			"terminal at both ends and cannot be piped, redirected or run from a script.",

		Risk:         RiskWrite,
		RequiresAuth: true,
		Session:      SessionAny,

		// Joining twice is two terminals on one session, each able to type
		// into it, which is not the same as joining once.
		Idempotent: false,

		LongRunning:    true,
		SupportsDryRun: true,

		APICalls: []string{
			"GET /api/Hangar/GetHangarsByOrganizationId",
			"GET /api/AppShell/Connect/{hangarId} (WebSocket)",
		},

		Args: []Arg{hangarArg()},

		OutputFields: []Field{
			{Name: "hangar", Type: "string"},
			{Name: "hangarId", Type: "string"},
			{
				Name: "status",
				Type: "string",
				Description: "the Hangar's state as last recorded, as app list reports an " +
					"application's: paused outranks the rest",
			},
			{
				Name:        "connected",
				Type:        "bool",
				Description: "always false: only --dry-run produces these fields",
			},
		},

		ErrorCodes: []string{
			"shell.not_interactive",
			"shell.disconnected",
			"hangar.not_found",
			"hangar.ambiguous",
			"hangar.not_running",
			"usage.missing_argument",
			"usage.empty_argument",
		},
		ExitCodes: []int{0, 1, 2, 3, 5, 6, 8, 130},

		Examples: []Example{
			{
				Title:        "join a Hangar's session",
				Command:      "outplane hangar connect myhangar",
				Argv:         []string{"outplane", "hangar", "connect", "myhangar"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskWrite,
			},
			{
				Title:   "join one in another organization",
				Command: "outplane hangar connect myhangar --org acme",
				Argv:    []string{"outplane", "hangar", "connect", "myhangar", "--org", "acme"},
				Placeholders: map[string]string{
					"myhangar": "<HANGAR_NAME>",
					"acme":     "<ORG_SLUG>",
				},
				Risk: RiskWrite,
			},
			{
				Title:        "check which Hangar a name reaches and its state, without joining",
				Command:      "outplane hangar connect myhangar --dry-run --json",
				Argv:         []string{"outplane", "hangar", "connect", "myhangar", "--dry-run", "--json"},
				Placeholders: map[string]string{"myhangar": "<HANGAR_NAME>"},
				Risk:         RiskRead,
				OutputSample: map[string]any{
					"hangar":    "myhangar",
					"status":    "ready",
					"connected": false,
				},
			},
		},

		AutomationNotes: []string{
			"This command requires a terminal on both standard input and standard output. " +
				"Behind a pipe, a redirect or an agent harness it exits 2 with " +
				"shell.not_interactive and joins nothing. --dry-run is the only form " +
				"that runs anywhere.",
			"The session belongs to the Hangar. Detaching, closing the terminal and losing " +
				"the connection all leave everything in it running, and connecting again " +
				"rejoins it as it is.",
			"A Hangar that is not running is refused with exit 6 and hangar.not_running " +
				"before anything opens; the error is retryable only while it is starting. " +
				"status under --dry-run is the state as last recorded and promises neither.",
			"Everyone joined with connect shares one screen and one current window. A " +
				"console tab shows a window of its own and does not follow a switch made here. " +
				"A window takes the size of whichever terminal used it last.",
			"There is no exit status. Detaching and a session the Hangar ended both exit 0; " +
				"a connection that dropped exits 8 with shell.disconnected.",
			"Output is the far end's own bytes, including escape sequences and colour. It " +
				"is not records, and --json and --fields do not apply to a live session.",
		},

		Related: []string{"hangar list", "hangar get", "app shell", "org use", "status"},
		DocsURL: "https://docs.outplane.com/cli/hangar",
	}
}
