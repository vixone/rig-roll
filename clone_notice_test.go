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
	out, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	was := os.Stdout
	os.Stdout = out
	err = gitFlags{git: "git@git.invalid:you/x.git", keyFile: key}.fill(&hub.CreateRequest{})
	os.Stdout = was
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out.Name())
	if want := "Read access is enough to clone; sending merged work back needs write access."; !strings.Contains(string(b), want) {
		t.Errorf("want %q in:\n%s", want, b)
	}
}
