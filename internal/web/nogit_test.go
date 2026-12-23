package web

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// The card says more copies won't help in a folder without git, so the
// folder check tells the page whether the folder on the line has it.
func TestTheFolderCheckSaysWhenAFolderHasNoGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	e := start(t)
	plain, repo := t.TempDir(), t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	if !e.folders(plain, false).NoGit {
		t.Error("a folder without git is not said to have none")
	}
	for _, path := range []string{repo, filepath.Join(plain, "new"), ""} {
		if e.folders(path, false).NoGit {
			t.Errorf("%q is said to have no git", path)
		}
	}
}
