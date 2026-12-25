package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/gittest"
	"rigroll/internal/pirun/pitest"
)

func TestSendingForATeamFromAGitAddressAndANewKey(t *testing.T) {
	h, remotes, _ := cloneHub(t)
	url := gittest.HTTPS(t, remotes, "s3cret-token") + "/o/app.git"
	pitest.Use(t)
	from := func(name, to string) (*Created, error) {
		return h.Create(CreateRequest{Name: name, Template: "starter", GitSource: GitSource{Git: url, Token: "s3cret-token", SendTo: to}})
	}
	if _, err := from("Bad", "a b"); err == nil || !strings.Contains(err.Error(), "not a branch name") {
		t.Fatalf("a bad branch: %v", err)
	}
	made, err := from("App", "work")
	if err != nil {
		t.Fatal(err)
	}
	f := h.Factory(made.ID)
	if v := f.SendTo(); v.Branch != "work" || v.Local != "main" || v.Address != url || v.Why != "" {
		t.Fatalf("view: %+v, notes %v", v, made.Notes)
	}
	kept := filepath.Join(h.Home(), "keys", made.ID, "token")
	if err := os.Remove(kept); err != nil {
		t.Fatal(err)
	}
	if v := f.SendTo(); !strings.Contains(v.Why, "access token is missing") {
		t.Errorf("without the key: %+v", v)
	}
	if err := h.SetGitKey(made.ID, GitSource{}); err == nil {
		t.Error("no key was taken as one")
	}
	if err := h.SetGitKey(made.ID, GitSource{DeployKey: deployKey("none")}); err == nil {
		t.Error("a deploy key was taken for https")
	}
	if err := h.SetGitKey(made.ID, GitSource{Token: "s3cret-new"}); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(kept)
	if data, _ := os.ReadFile(kept); err != nil || string(data) != "s3cret-new" || st.Mode().Perm() != 0o600 {
		t.Errorf("kept: %q %v %v", data, st, err)
	}
	out := filepath.Join(t.TempDir(), "out")
	if err := Export(made.Project, out); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{made.Project, out} {
		if found := leftIn(t, dir, "s3cret"); len(found) > 0 {
			t.Errorf("the key is in %v", found)
		}
	}
}

func TestSendingIsOffForANewTeamFromAGitAddress(t *testing.T) {
	h, remotes, _ := cloneHub(t)
	url := gittest.HTTPS(t, remotes, "") + "/o/app.git"
	pitest.Use(t)
	made, err := h.Create(CreateRequest{Name: "App", Template: "starter", GitSource: GitSource{Git: url}})
	if err != nil {
		t.Fatal(err)
	}
	if v := h.Factory(made.ID).SendTo(); v.Branch != "" || v.Cannot != "" {
		t.Errorf("view: %+v", v)
	}
}
