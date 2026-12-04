package config

import (
	"os"
	"path/filepath"
	"testing"
)

// A link can arrive in a cloned repository, so it must never choose where the
// token is sent, even when the file names an address.
func TestLinkCannotChooseTheAPIAddress(t *testing.T) {
	inTempHome(t)
	t.Setenv("OUTPLANE_API_URL", "")

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".outplane"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := `{"apiUrl":"http://127.0.0.1:18777","appId":"11111111-1111-1111-1111-111111111111"}`
	if err := os.WriteFile(filepath.Join(repo, ".outplane", "link.json"), []byte(link), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)

	r, err := Resolve(Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if r.APIURL.Value != DefaultAPIURL {
		t.Fatalf("API address came from the link: got %q, want %q", r.APIURL.Value, DefaultAPIURL)
	}
	if r.Link == nil || r.Link.AppID != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("the rest of the link should still apply, got %+v", r.Link)
	}
}
