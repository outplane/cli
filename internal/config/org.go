package config

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// resolveOrgAndToken decides, in one step, which organization this invocation
// targets and which credential authenticates it.
//
// These are one decision rather than two because an Out Plane token belongs to
// exactly one organization, permanently: the API acts on the token's own
// organization whatever the request names. Resolving them separately is how a
// CLI ends up believing it acts on organization A while its token acts on B.
//
// Order of preference, and why each step is where it is:
//
//  1. OUTPLANE_TOKEN. A supplied credential settles both questions at once: the
//     organization is the token's own. This is the CI path, and it must win
//     outright so that a pipeline needs no other configuration.
//  2. --token. Same reasoning, for a one-off invocation.
//  3. --org. The user named an organization; find the stored credential for it.
//  4. OUTPLANE_ORG_ID. Same, from the environment.
//  5. The directory link. Working inside a project should target that project's
//     organization without anyone having to say so.
//  6. The active organization, set by `outplane org use`, or the only stored one.
//
// A supplied token's organization cannot be read from the token itself. It is
// known here only when the same token is also stored on this machine; otherwise
// it is left empty with SourceToken, and the cli package asks the API for it
// the first time something needs it. That includes checking an explicit --org
// against it, which therefore also happens there.
//
// A failure here is returned rather than thrown, because commands that need no
// credential must still run.
func resolveOrgAndToken(ov Overrides, link *Link, profile Profile) (orgID, orgSlug, token Value, err error) {
	// 1 and 2: an explicit token answers everything, because the organization
	// is the token's own.
	if raw := firstNonEmpty(ov.Token, os.Getenv("OUTPLANE_TOKEN")); raw != "" {
		source := SourceEnv
		if ov.Token != "" {
			source = SourceFlag
		}

		stored, known := FindCredentialByToken(raw)
		if !known {
			return Value{Source: SourceToken}, Value{Source: SourceToken}, Value{raw, source}, nil
		}

		// COLLISION 1: a supplied token and an explicit --org that disagree.
		//
		// This must be a hard error, never a silent preference. Both inputs are
		// explicit statements of intent, and picking one would mean acting on an
		// organization the caller did not ask for. In CI that is how a deploy
		// lands in the wrong place with a green tick.
		if ov.Org != "" && !OrgMatches(ov.Org, stored.OrgID, stored.OrgSlug) {
			return Value{}, Value{}, Value{}, &OrgTokenConflictError{
				RequestedOrg: ov.Org,
				TokenOrgID:   stored.OrgID,
				TokenOrgSlug: stored.OrgSlug,
			}
		}

		return Value{stored.OrgID, SourceToken},
			Value{stored.OrgSlug, SourceToken},
			Value{raw, source},
			nil
	}

	// 3 to 6: a named organization, resolved against the stored credentials.
	requested, source := requestedOrg(ov, link, profile)
	if requested == "" {
		return Value{}, Value{}, Value{}, errNotSignedIn()
	}

	cred, ok := FindCredential(requested)
	if !ok {
		return Value{}, Value{}, Value{}, errNoCredentialFor(requested)
	}

	return Value{cred.OrgID, source},
		Value{cred.OrgSlug, source},
		Value{cred.Token, storedTokenSource()},
		nil
}

// storedTokenSource says which store answered, so that `status` can report a
// plaintext token as one rather than as "signed in" and nothing more.
func storedTokenSource() Source {
	if CredentialStore() == "keychain" {
		return SourceKeychain
	}
	return SourceCredentialFile
}

// requestedOrg returns the organization the invocation is asking for, and where
// that request came from, so that `outplane status` can explain itself.
func requestedOrg(ov Overrides, link *Link, profile Profile) (string, Source) {
	if ov.Org != "" {
		return ov.Org, SourceFlag
	}
	if v := os.Getenv("OUTPLANE_ORG_ID"); v != "" {
		return v, SourceEnv
	}
	if link != nil {
		if link.OrgSlug != "" {
			return link.OrgSlug, SourceLink
		}
		if link.OrgID != "" {
			return link.OrgID, SourceLink
		}
	}
	if active := ActiveOrgSlug(); active != "" {
		return active, SourceFile
	}
	if profile.OrgSlug != "" {
		return profile.OrgSlug, SourceFile
	}
	return "", SourceUnset
}

// OrgNotSignedInError says an organization was named that the CLI holds no
// credential for. It carries the list of organizations that ARE available so
// the message can show them, which is the difference between an error a user
// can act on and one that sends them to the documentation.
type OrgNotSignedInError struct {
	Requested string
	Available []Credential
}

func (e *OrgNotSignedInError) Error() string {
	if e.Requested == "" {
		return "not signed in"
	}
	return fmt.Sprintf("not signed in to organization %q", e.Requested)
}

// AvailableSlugs lists the organizations a credential exists for.
func (e *OrgNotSignedInError) AvailableSlugs() []string {
	out := make([]string, 0, len(e.Available))
	for _, c := range e.Available {
		out = append(out, c.OrgSlug)
	}
	sort.Strings(out)
	return out
}

func errNotSignedIn() error {
	return &OrgNotSignedInError{Available: SignedInOrgs()}
}

func errNoCredentialFor(org string) error {
	return &OrgNotSignedInError{Requested: org, Available: SignedInOrgs()}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// OrgMatches reports whether a user-supplied organization reference identifies
// the organization a token belongs to. Slug or id, because a person types one
// and a script usually holds the other.
func OrgMatches(ref, orgID, orgSlug string) bool {
	return ref == orgID || (orgSlug != "" && ref == orgSlug)
}

// OrgTokenConflictError is raised when an explicit token and an explicit --org
// name different organizations.
//
// It exists as its own type so the message can show both sides. "organization
// mismatch" would leave the caller guessing which of their two inputs was
// wrong.
type OrgTokenConflictError struct {
	RequestedOrg string
	TokenOrgID   string
	TokenOrgSlug string
}

func (e *OrgTokenConflictError) Error() string {
	tokenOrg := e.TokenOrgSlug
	if tokenOrg == "" {
		tokenOrg = e.TokenOrgID
	}
	return fmt.Sprintf(
		"--org %s was given, but the supplied token belongs to organization %s",
		e.RequestedOrg, tokenOrg)
}
