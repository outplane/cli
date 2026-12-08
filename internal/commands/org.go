package commands

import (
	"context"
	"strings"

	"github.com/outplane/cli/internal/clierr"
	"github.com/outplane/cli/internal/config"
	"github.com/outplane/cli/internal/output"
)

func init() {
	register("org list", orgList)
	register("org use", orgUse)
}

// orgList reports the organizations this machine holds a credential for.
//
// Not the organizations the user belongs to: that list lives with the identity
// provider and is shown in the console, and a token, which acts for exactly
// one organization, cannot read it. See the note at the top of registry/org.go.
// The distinction is carried through every string this command produces,
// because a list that quietly means something narrower than its name is the
// kind of thing a caller only discovers by being wrong.
func orgList(_ context.Context, req Request) (output.Table, error) {
	stored := config.SignedInOrgs()

	// Which organization this invocation would actually act as, which is not
	// always the one `org use` selected: a token in the environment outranks
	// it, and so does a linked directory.
	active := req.CLI.Config.OrgSlug.Value

	table := output.Table{
		Columns: []string{"slug", "active", "tokenName"},
		Total:   len(stored),
	}
	for _, c := range stored {
		table.Rows = append(table.Rows, map[string]any{
			"slug":      c.OrgSlug,
			"orgId":     c.OrgID,
			"active":    active != "" && c.OrgSlug == active,
			"tokenName": nilIfEmpty(c.Name),
			"addedAt":   nilIfEmpty(c.AddedAt),
		})
	}

	// An environment token can belong to an organization no credential is
	// stored for, in which case every row above says active:false and the
	// reader is entitled to wonder which organization they are on. Say it
	// rather than leaving the gap.
	if req.CLI.Config.Token.Source == config.SourceEnv || req.CLI.Config.Token.Source == config.SourceFlag {
		if active == "" || !storedIncludes(stored, active) {
			req.CLI.Out.Note("Acting with a token from %s, which is not in this list.",
				req.CLI.Config.Token.Source)
		}
	}

	if len(stored) == 0 {
		req.CLI.Out.Note("Not signed in to any organization. Run `outplane login` to add one.")
	}
	return table, nil
}

func storedIncludes(stored []config.Credential, slug string) bool {
	for _, c := range stored {
		if c.OrgSlug == slug {
			return true
		}
	}
	return false
}

// orgUse records which stored credential later commands should use.
//
// It writes a preference and says plainly whether that preference is in effect,
// because it very often is not: a token in the environment, an explicit --org
// and a linked directory all outrank it. A command that silently saved a
// setting three other things override would produce the worst kind of bug
// report, the one where the user is certain they switched organizations and
// the tool is certain they did not.
func orgUse(_ context.Context, req Request) (output.Table, error) {
	requested := req.Args[0]

	cred, ok := config.FindCredential(requested)
	if !ok {
		return output.Table{}, notSignedInTo(requested)
	}

	// Written by slug even when the caller passed an id, because the slug is
	// the key the store is organised by and the name everything else displays.
	changed := config.ActiveOrgSlug() != cred.OrgSlug
	if err := config.SetActiveOrg(cred.OrgSlug); err != nil {
		return output.Table{}, clierr.New(clierr.KindInternal, "could not save the active organization: %v", err)
	}

	overriddenBy := whatOutranksActiveOrg(req)
	effective := overriddenBy == ""

	if effective {
		req.CLI.Out.Note("Now acting as %s.", cred.OrgSlug)
	} else {
		// Saved, and saying so, but not in effect. Both halves matter: the
		// first stops the user running it again, the second stops them
		// believing the next command will target the organization they just
		// chose.
		req.CLI.Out.Note("Saved %s as the default organization, but %s takes precedence right now.",
			cred.OrgSlug, overriddenBy)
		req.CLI.Out.Note("Run `outplane status` to see what is in effect.")
	}

	return output.Table{
		Single:  true,
		Columns: []string{"slug", "orgId", "changed", "effective"},
		Total:   1,
		Rows: []map[string]any{{
			"slug":      cred.OrgSlug,
			"orgId":     cred.OrgID,
			"changed":   changed,
			"effective": effective,
		}},
	}, nil
}

// whatOutranksActiveOrg names the thing beating the saved preference, or an
// empty string when nothing does.
//
// The order matches config.resolveOrgAndToken, and has to keep matching it: a
// message that names the wrong culprit sends somebody looking in the wrong
// file. --org is not considered, because it applies to one invocation and this
// one is not it.
func whatOutranksActiveOrg(req Request) string {
	switch req.CLI.Config.Token.Source {
	case config.SourceEnv:
		return "OUTPLANE_TOKEN"
	case config.SourceFlag:
		return "--token"
	}
	if v := req.CLI.Config.OrgID.Source; v == config.SourceEnv {
		return "OUTPLANE_ORG_ID"
	}
	if req.CLI.Config.Link != nil {
		return "this directory's link"
	}
	return ""
}

// notSignedInTo builds the failure for an organization with no stored
// credential.
//
// It lists the organizations that ARE available, because the question behind
// the error is always "then which ones do I have", and answering it here saves
// a round trip through another command.
func notSignedInTo(requested string) error {
	stored := config.SignedInOrgs()

	err := clierr.New(clierr.KindAuth, "not signed in to organization %q", requested).
		WithCode("auth.org_not_signed_in").
		WithStep("sign in and choose it in the console", "outplane", "login")

	if len(stored) == 0 {
		return err.WithHint("No organizations are signed in on this machine yet.")
	}

	slugs := make([]string, 0, len(stored))
	for _, c := range stored {
		slugs = append(slugs, c.OrgSlug)
	}
	return err.
		WithHint("Signed in to: %s.", strings.Join(slugs, ", ")).
		WithDetail("signedInOrgs", slugs).
		WithStep("see them in full", "outplane", "org", "list")
}
