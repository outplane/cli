package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"time"
)

// The credential document holds tokens, and only tokens.
//
// Keeping them out of config.json means a user can share their configuration,
// paste it into an issue, or sync it in a dotfiles repository without leaking a
// credential. Where the document itself is kept is store.go's decision: the OS
// keychain when there is one, a file with owner-only permissions when there is
// not.
//
// ── Why this file is keyed by organization ──────────────────────────────
//
// An Out Plane API token belongs to exactly one organization, permanently: it
// is created in the console for the organization selected there, and the API
// acts on that organization for every request the token authenticates. A token
// for organization A therefore cannot address organization B, ever.
//
// The consequence runs all the way up to the user interface. `--org beta` does
// not select a header; it selects a stored credential. A user who works across
// three organizations holds three tokens, and switching organizations means
// switching which one is active. Modelling that here, rather than pretending
// one credential covers everything, is what keeps the rest of the CLI honest.
//
// ── Why the organization is stored beside the token ─────────────────────
//
// The token says nothing readable about its organization. Signing in therefore
// asks the API once which organization the new token belongs to, and the answer
// is stored next to it, so that no later command has to ask again before it
// knows which credential to use.
//
// Nothing in this file knows where the document lives. It reads and writes one
// JSON object through store.go, which decides between the keychain and a file,
// and OUTPLANE_TOKEN bypasses both because a token given for one command should
// not be written down at all.

// credentialVersion is the document's current shape.
//
// Version 1 held tokens the API issued itself, filed by team. The API no longer
// accepts any of them, so a version 1 document is read as empty: what it holds
// cannot authenticate anything, and the next sign-in replaces it.
const credentialVersion = 2

type credentialFile struct {
	Version int `json:"version"`

	// ActiveOrg is the organization slug used when nothing more specific is
	// given.
	ActiveOrg string `json:"activeOrg,omitempty"`

	// Orgs is keyed by organization slug, which is what a person types and
	// what appears in application URLs. The id is stored alongside because a
	// script is more likely to hold the id, and both have to resolve to a
	// credential before the CLI knows which token to send.
	Orgs map[string]Credential `json:"orgs"`
}

// Credential is one organization's stored token plus what signing in learned
// about it.
type Credential struct {
	Token   string `json:"token"`
	OrgID   string `json:"orgId"`
	OrgSlug string `json:"orgSlug"`

	// Name is the label shown in the console's token list, so that a user
	// looking at three tokens can tell which machine each belongs to.
	Name string `json:"name,omitempty"`

	// AddedAt records when this CLI stored the credential.
	AddedAt string `json:"addedAt,omitempty"`
}

func credentialsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "credentials.json"), nil
}

// loadCredentials reads the document, returning an empty one when there is
// none.
//
// Nothing stored is not an error: plenty of commands need no credential, and
// `outplane schema` in particular must work on a machine that has never been
// logged in. Neither is a document that cannot be parsed, nor one of an
// earlier version; both are treated as absent, because the alternative is a
// CLI that cannot even be signed in to again.
func loadCredentials() credentialFile {
	empty := credentialFile{Version: credentialVersion, Orgs: map[string]Credential{}}

	target := credentialStore()
	migrateFileToKeychain(target)

	raw, err := target.load()
	if err != nil || len(raw) == 0 {
		return empty
	}

	var f credentialFile
	if err := json.Unmarshal(raw, &f); err != nil || f.Version != credentialVersion {
		return empty
	}
	if f.Orgs == nil {
		f.Orgs = map[string]Credential{}
	}
	return f
}

func saveCredentials(f credentialFile) error {
	f.Version = credentialVersion
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return credentialStore().save(raw)
}

// SignedInOrgs lists every organization the CLI holds a credential for, sorted
// by slug so that output is stable between runs.
func SignedInOrgs() []Credential {
	f := loadCredentials()
	out := make([]Credential, 0, len(f.Orgs))
	for _, c := range f.Orgs {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].OrgSlug < out[j].OrgSlug })
	return out
}

// ActiveOrgSlug returns the organization used when nothing more specific is
// given.
//
// When exactly one credential is stored it is the active one whether or not
// anything was ever set: somebody in a single organization should never have to
// run `org use`.
func ActiveOrgSlug() string {
	f := loadCredentials()
	if f.ActiveOrg != "" {
		if _, ok := f.Orgs[f.ActiveOrg]; ok {
			return f.ActiveOrg
		}
	}
	if len(f.Orgs) == 1 {
		for slug := range f.Orgs {
			return slug
		}
	}
	return ""
}

// FindCredential returns the credential for an organization, looked up by slug
// or id.
//
// Both are accepted because a person types the slug and a script is more
// likely to hold the id, and forcing either to convert would mean a network
// call before the CLI even knows which token to authenticate with.
func FindCredential(orgRef string) (Credential, bool) {
	f := loadCredentials()
	if c, ok := f.Orgs[orgRef]; ok {
		return c, true
	}
	for _, c := range f.Orgs {
		if c.OrgID == orgRef {
			return c, true
		}
	}
	return Credential{}, false
}

// FindCredentialByToken returns the stored credential holding this exact token.
//
// A token supplied through OUTPLANE_TOKEN or --token names no organization the
// CLI can read. When the same token was also stored by signing in on this
// machine, the organization recorded then is the answer, and no request is
// needed to learn it.
func FindCredentialByToken(token string) (Credential, bool) {
	if token == "" {
		return Credential{}, false
	}
	for _, c := range loadCredentials().Orgs {
		if c.Token == token {
			return c, true
		}
	}
	return Credential{}, false
}

// StoreCredential saves an organization's token and makes it active.
//
// Signing in to a second organization ADDS a credential rather than replacing
// the first. Somebody who signs in again and picks another organization in the
// console has not stopped working on the first one, and silently discarding
// that token would be a surprise they only discover on their next deploy.
func StoreCredential(c Credential) error {
	if c.OrgSlug == "" {
		return errors.New("a credential needs an organization slug")
	}
	if c.AddedAt == "" {
		c.AddedAt = time.Now().UTC().Format(time.RFC3339)
	}
	f := loadCredentials()
	f.Orgs[c.OrgSlug] = c
	f.ActiveOrg = c.OrgSlug
	return saveCredentials(f)
}

// SetActiveOrg changes which stored credential is used by default.
func SetActiveOrg(slug string) error {
	f := loadCredentials()
	if _, ok := f.Orgs[slug]; !ok {
		return fmt.Errorf("not signed in to organization %q", slug)
	}
	f.ActiveOrg = slug
	return saveCredentials(f)
}

// ForgetCredential removes one organization's token. An empty slug removes all
// of them, which is what `outplane logout --all` does.
func ForgetCredential(slug string) error {
	f := loadCredentials()
	if slug == "" {
		f.Orgs = map[string]Credential{}
		f.ActiveOrg = ""
	} else {
		delete(f.Orgs, slug)
		if f.ActiveOrg == slug {
			f.ActiveOrg = ""
			// Promote the only remaining credential, so that removing one of
			// two organizations does not leave the CLI with nothing selected.
			if len(f.Orgs) == 1 {
				for remaining := range f.Orgs {
					f.ActiveOrg = remaining
				}
			}
		}
	}

	// Signing out of everything removes the document rather than storing an
	// empty one. A keychain entry that exists and holds nothing still shows up
	// in Keychain Access, and a file that exists still looks like a credential
	// to anybody reading the directory.
	if len(f.Orgs) == 0 {
		return credentialStore().clear()
	}
	return saveCredentials(f)
}
