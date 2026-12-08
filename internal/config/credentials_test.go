package config

import "testing"

// A document from before organization keys held tokens the API no longer
// accepts. Reading it as empty is what lets the next sign-in replace it, rather
// than leaving the CLI unable to sign in at all.
func TestCredentialsFromAnEarlierVersionReadAsEmpty(t *testing.T) {
	inTempHome(t)
	keychainSetup(t)

	old := `{"version":1,"activeTeam":"acme","teams":{"acme":{"token":"old","teamId":"x","teamSlug":"acme"}}}`
	if err := credentialStore().save([]byte(old)); err != nil {
		t.Fatal(err)
	}

	if got := SignedInOrgs(); len(got) != 0 {
		t.Errorf("an earlier document produced credentials: %+v", got)
	}
	if got := ActiveOrgSlug(); got != "" {
		t.Errorf("an earlier document produced an active organization: %q", got)
	}
}

// A token is opaque, so the organization recorded beside it at sign-in is the
// only way to find it again, by slug, by id, or by the token itself.
func TestStoredCredentialIsFoundEveryWay(t *testing.T) {
	inTempHome(t)
	keychainSetup(t)

	stored := Credential{Token: "key-one", OrgID: "org_1", OrgSlug: "acme"}
	if err := StoreCredential(stored); err != nil {
		t.Fatal(err)
	}

	for _, ref := range []string{"acme", "org_1"} {
		if c, ok := FindCredential(ref); !ok || c.Token != "key-one" {
			t.Errorf("FindCredential(%q) = %+v, %v", ref, c, ok)
		}
	}
	if c, ok := FindCredentialByToken("key-one"); !ok || c.OrgSlug != "acme" {
		t.Errorf("FindCredentialByToken = %+v, %v", c, ok)
	}
	if _, ok := FindCredentialByToken("another"); ok {
		t.Error("an unknown token matched a stored credential")
	}
	if got := ActiveOrgSlug(); got != "acme" {
		t.Errorf("active organization = %q, want acme", got)
	}
}
