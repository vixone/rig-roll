package builder

// A team from the Swarm crew template starts on auto mode, and the New
// factory chat is told to say so.

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

func TestTheChatsSwarmStartsOnAutoMode(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	pitest.Use(t)
	h, err := hub.New(hub.Options{Home: t.TempDir(), Templates: map[string]fs.FS{"swarm": os.DirFS("../../templates/swarm")}, Order: []string{"swarm"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	b, err := New(Options{Hub: h, URL: "http://127.0.0.1:1", Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	c, err := b.Open("factory")
	if err != nil {
		t.Fatal(err)
	}
	said, err := b.ProposeFactory(c.ID, Proposal{Name: "Swarm", Folder: filepath.Join(t.TempDir(), "s"), Template: "swarm"})
	if err != nil || !strings.Contains(said, "auto mode") {
		t.Fatalf("said %q %v", said, err)
	}
	made, err := b.Confirm(c.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !h.Factory(made.ID).Config().Auto {
		t.Fatal("auto mode is off")
	}
}
