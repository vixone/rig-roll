package hub

import (
	"os"
	"path/filepath"
	"testing"

	"rigroll/internal/gittest"
	"rigroll/internal/pirun/pitest"
)

func TestANewGitKeyReplacesTheOldOneInAPrivateFolder(t *testing.T) {
	h, remotes, _ := cloneHub(t)
	url := gittest.HTTPS(t, remotes, "s3cret-token") + "/o/app.git"
	pitest.Use(t)
	made, err := h.Create(CreateRequest{Name: "App", Template: "starter", GitSource: GitSource{Git: url, Token: "s3cret-token"}})
	if err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(h.Home(), "keys")
	dir := filepath.Join(keys, made.ID)
	if err := os.Chmod(keys, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := h.SetGitKey(made.ID, GitSource{Token: "s3cret-new"}); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(dir, "token")
	if data, err := os.ReadFile(kept); err != nil || string(data) != "s3cret-new" {
		t.Errorf("kept %q: %v", data, err)
	}
	for path, want := range map[string]os.FileMode{kept: 0o600, dir: 0o700, keys: 0o700} {
		st, err := os.Stat(path)
		if err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want %o", path, st, err, want)
		}
	}
}
