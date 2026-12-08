package registry

// status answers one question: what will the next command do, and why.
//
// It exists because the CLI resolves an organization from six possible places,
// and when the answer surprises somebody, "which one won" is the only useful
// thing to know. Every other command hides that chain; this one prints it.
//
// Local, like `whoami`. The two differ in what they are for rather than in what
// they touch: whoami answers "who am I" and exits 3 when there is no answer,
// which is what a script wants; status answers "what is configured and where
// did it come from" and always exits 0, which is what a person debugging wants.

func init() {
	Register(status())
}

func status() Command {
	return Command{
		Path:  []string{"status"},
		Short: "show which organization and credential the next command will use",
		Long: "Reports the resolved context and where each part of it came from.\n\n" +
			"An organization can be selected six ways, and this shows which one is in effect. " +
			"Run it whenever a command acts on an organization you did not expect.\n\n" +
			"Makes no network request, so it answers while the API is unreachable. " +
			"That also means it cannot tell you a token has been revoked or has expired; " +
			"`outplane whoami` asks the API and can.",

		Risk: RiskRead,
		// Deliberately false, and this is the whole point of the command. "I
		// cannot authenticate" is the state status exists to explain, so
		// refusing to run without a credential would withhold the diagnosis at
		// exactly the moment it is wanted.
		RequiresAuth: false,
		Session:      SessionAny,
		Idempotent:   true,

		OutputFields: []Field{
			{Name: "signedIn", Type: "bool", Description: "a credential was resolved"},
			{Name: "orgSlug", Type: "string | null"},
			{Name: "orgId", Type: "string | null"},
			{
				Name:        "orgSource",
				Type:        "string | null",
				Enum:        []string{"flag", "environment", "link file", "config file", "token"},
				Description: "where the organization came from; token means it is the supplied token's own",
			},
			{
				Name: "tokenSource",
				Type: "string | null",
				Enum: []string{"flag", "environment", "keychain", "credential file"},
				Description: "where the credential came from. keychain means the operating " +
					"system's own secret store; credential file means a plaintext copy on " +
					"disk, which is what a machine with no keychain falls back to",
			},
			{
				Name:        "problem",
				Type:        "string | null",
				Description: "what is wrong, in one sentence, when something is",
			},
			{Name: "linkedDirectory", Type: "string | null", Description: "path of the link file in effect"},
			{Name: "configDirectory", Type: "string"},
			{Name: "version", Type: "string"},
		},

		// Exits 0 even when nothing is configured. See the automation notes.
		ExitCodes: []int{0, 2},

		Examples: []Example{
			{
				Title:   "see what the next command will act on",
				Command: "outplane status",
				Argv:    []string{"outplane", "status"},
				Risk:    RiskRead,
			},
			{
				Title:   "find out why a command used the wrong organization",
				Command: "outplane status --json --fields orgSlug,orgSource",
				Argv:    []string{"outplane", "status", "--json", "--fields", "orgSlug,orgSource"},
				Risk:    RiskRead,
				OutputSample: map[string]any{
					"orgSlug":   "acme",
					"orgSource": "link file",
				},
			},
			{
				Title:   "decide in a script whether to sign in",
				Command: "outplane status --json --fields signedIn,orgSlug",
				Argv:    []string{"outplane", "status", "--json", "--fields", "signedIn,orgSlug"},
				Risk:    RiskRead,
				OutputSample: map[string]any{
					"signedIn": true,
					"orgSlug":  "acme",
				},
			},
		},

		AutomationNotes: []string{
			"This command exits 0 even when nothing is configured. It is a report, not an " +
				"assertion: the findings are in the fields. Use `outplane whoami`, which " +
				"exits 3, to assert that a credential exists.",
			"orgSource names the winner of the resolution chain. The order is: --token, " +
				"OUTPLANE_TOKEN, --org, OUTPLANE_ORG_ID, the directory link, then the organization " +
				"set by `outplane org use`.",
			"No network request is made, so a token revoked or expired in the console still " +
				"reads as fine here and only fails on the next real command. Run " +
				"`outplane whoami` to check the token with the API.",
			"With a supplied token this machine never stored, orgSlug and orgId are null: " +
				"a token does not name its organization, and this command does not ask.",
			"problem is a sentence for a human. Branch on the typed fields instead: signedIn, " +
				"orgSource.",
		},

		Related: []string{"whoami", "org list", "org use", "login", "link"},
		DocsURL: "https://docs.outplane.com/cli/status",
	}
}
