package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/hub"
)

// `rig-roll new --git` with a key says that read access is enough for cloning only.
func TestTheKeyNoticeOfNewGit(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	if err := os.WriteFile(key, []byte("k\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := printed(t, func() error {
		return gitFlags{git: "git@git.invalid:you/x.git", keyFile: key}.fill(&hub.CreateRequest{})
	})
	if want := "Read access is enough to clone; sending merged work back needs write access."; !strings.Contains(got, want) {
		t.Errorf("want %q in:\n%s", want, got)
	}
}
