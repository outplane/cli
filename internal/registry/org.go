package registry

// Organization commands.
//
// One fact shapes this entire group, and it is a limitation rather than a
// design choice:
//
// The CLI cannot ask which organizations a user belongs to. That list lives
// with the identity provider, and the console shows it. A token acts for
// exactly one organization and can describe only that one.
//
// So `org list` lists the organizations this machine holds a credential for,
// which is a strictly smaller set, and every piece of its documentation has to
// say so. The console is the only place the real list exists.
//
// Both commands here are local. Neither makes a request, and both work with the
// network down.

func init() {
	Register(
		orgList(),
		orgUse(),
	)
}

func orgList() Command {
	return Command{
		Path:    []string{"org", "list"},
		Aliases: []string{"orgs"},
		Short:   "list the organizations this machine is signed in to",
		Long: "Lists the organizations a credential is stored for on this machine.\n\n" +
			"This is not the list of organizations you belong to. A token can only describe " +
			"its own organization, so the CLI knows about an organization once you have " +
			"signed in to it and not before. Your full list of organizations is in the console.\n\n" +
			"Makes no network request.",

		Risk: RiskRead,
		// Deliberately false. "Which organizations am I signed in to" is a
		// question worth answering when the answer is "none", and that is
		// exactly the moment an auth error would be least helpful.
		RequiresAuth: false,
		Session:      SessionAny,
		Idempotent:   true,

		OutputFields: []Field{
			{Name: "slug", Type: "string", Description: "the value to pass to --org"},
			{Name: "orgId", Type: "string"},
			{
				Name: "active",
				Type: "bool",
				Description: "true for the organization this invocation would use, which is not " +
					"always the one `org use` selected",
			},
			{Name: "tokenName", Type: "string | null", Description: "the label shown in the console"},
			{Name: "addedAt", Type: "string | null", Description: "RFC 3339, when this machine stored the token"},
		},

		ExitCodes: []int{0, 2},

		Examples: []Example{
			{
				Title:   "list the organizations signed in on this machine",
				Command: "outplane org list",
				Argv:    []string{"outplane", "org", "list"},
				Risk:    RiskRead,
			},
			{
				Title:   "see which machine label each stored token carries",
				Command: "outplane org list --json --fields slug,tokenName,addedAt",
				Argv:    []string{"outplane", "org", "list", "--json", "--fields", "slug,tokenName,addedAt"},
				Risk:    RiskRead,
			},
			{
				Title:   "find the active organization's slug, for a script",
				Command: "outplane org list --json --fields slug,active",
				Argv:    []string{"outplane", "org", "list", "--json", "--fields", "slug,active"},
				Risk:    RiskRead,
				OutputSample: map[string]any{
					"items": []any{
						map[string]any{"slug": "acme", "active": true},
						map[string]any{"slug": "beta", "active": false},
					},
					"total":     2,
					"truncated": false,
				},
			}},

		AutomationNotes: []string{
			"This lists organizations with a stored credential, not organizations you belong " +
				"to. An organization missing from this list has not been signed in to on this " +
				"machine; it does not mean the organization does not exist.",
			"An empty list is a normal result, not an error. It means nobody has signed in " +
				"on this machine.",
			"With OUTPLANE_TOKEN set, the active organization is the token's own, and it may " +
				"not appear in this list at all. The token wins over everything stored.",
			"Nothing here is checked with the server. A token revoked in the console still " +
				"appears until `outplane logout` removes it.",
		},

		Related: []string{"org use", "login", "whoami", "status"},
		DocsURL: "https://docs.outplane.com/cli/org",
	}
}

func orgUse() Command {
	return Command{
		Path:  []string{"org", "use"},
		Short: "choose the organization commands act on by default",
		Long: "Selects which stored credential later commands use.\n\n" +
			"This is a preference, not the last word. A token in the environment and " +
			"an explicit --org both outrank it, as does a linked directory. Run " +
			"`outplane status` to see what is actually in effect and why.\n\n" +
			"Makes no network request.",

		Risk: RiskWrite,
		// The point is to choose among stored credentials, so the interesting
		// failure is "that organization is not one of them", not "you are not
		// signed in". Reporting the latter first would hide the list that
		// fixes it.
		RequiresAuth: false,
		Session:      SessionAny,
		Idempotent:   true,

		// The organization is the argument. A --org flag beside it would offer
		// two ways to name the same thing in one invocation, and
		// `org use --org acme` is a sentence somebody will write and be
		// surprised by.
		SuppressGlobals: []string{"org"},

		Args: []Arg{
			{
				Name:     "org",
				Short:    "organization slug or id, as shown by `outplane org list`",
				Required: true,
				Resolves: "org",
			},
		},

		OutputFields: []Field{
			{Name: "slug", Type: "string"},
			{Name: "orgId", Type: "string"},
			{Name: "changed", Type: "bool", Description: "false when this organization was already active"},
			{
				Name: "effective",
				Type: "bool",
				Description: "false when something outranks this choice, such as OUTPLANE_TOKEN " +
					"or a linked directory",
			},
		},

		ErrorCodes: []string{"auth.org_not_signed_in"},
		ExitCodes:  []int{0, 2, 3},

		Examples: []Example{
			{
				Title:        "switch to another organization",
				Command:      "outplane org use acme",
				Argv:         []string{"outplane", "org", "use", "acme"},
				Placeholders: map[string]string{"acme": "<ORG_SLUG>"},
				Risk:         RiskWrite,
			},
			{
				Title:        "switch and confirm it in a script",
				Command:      "outplane org use acme --json --fields slug,changed",
				Argv:         []string{"outplane", "org", "use", "acme", "--json", "--fields", "slug,changed"},
				Placeholders: map[string]string{"acme": "<ORG_SLUG>"},
				Risk:         RiskWrite,
			},
			{
				Title:   "see which organizations can be switched to",
				Command: "outplane org use --json",
				Argv:    []string{"outplane", "org", "use", "--json"},
				Risk:    RiskWrite,
			}},

		AutomationNotes: []string{
			"This writes a preference to this machine's config. In CI, do not use it: set " +
				"OUTPLANE_TOKEN, which belongs to its own organization, or pass --org per command.",
			"To act on another organization once without switching, pass --org to that " +
				"command instead of running this one.",
			"Selecting an organization the CLI holds no credential for fails. Signing in is " +
				"what adds one, and the organization is chosen in the console while doing so.",
			"An effective value of false means the choice was saved but something outranks it " +
				"right now. The command still succeeds, because the preference is real and " +
				"will apply once the thing outranking it is gone.",
		},

		Related: []string{"org list", "login", "status", "link"},
		DocsURL: "https://docs.outplane.com/cli/org",
	}
}
