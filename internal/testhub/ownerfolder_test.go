package testhub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheTestHubRefusesTheOwnersFolder(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module rigroll\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	home := LayoutOf(work).Home
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "owner")
	owners := []string{home}
	if err := os.Symlink(home, link); err == nil {
		owners = append(owners, link)
	}
	for _, owner := range owners {
		h, err := Start(work, owner)
		if h != nil {
			h.Stop()
		}
		if err == nil || !strings.Contains(err.Error(), "owner's own") {
			t.Errorf("Start with the owner's folder %s: %v", owner, err)
		}
	}
}
