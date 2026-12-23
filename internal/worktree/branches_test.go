package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Another team is one whose own folders are worktrees of this repository. A
// project that only lies inside some team's folder, as a test hub's does, is
// not one, and neither is a worktree of the owner's.
func TestOtherTeams(t *testing.T) {
	outer := t.TempDir()
	project := filepath.Join(outer, ".rig-roll", "tasks", "T-1", ".testhub", "project")
	os.MkdirAll(filepath.Dir(project), 0o755)
	if err := os.Rename(newRepo(t), project); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(project, ".rig-roll")
	see := func(want bool, when string) {
		t.Helper()
		if got, err := OtherTeams(project, dir); err != nil || got != want {
			t.Fatalf("%s: %v %v", when, got, err)
		}
	}
	add := func(p string) { run(t, project, "worktree", "add", "-q", "--detach", p) }
	add(filepath.Join(dir, "work"))
	add(filepath.Join(dir, "tasks", "T-4"))
	add(filepath.Join(outer, "mine"))
	see(false, "its own folders and the owner's")
	add(filepath.Join(outer, "sub", ".rig-roll", "work"))
	see(true, "another team's folder")
}

func TestDeleteUnmergedOnlyAtItsTip(t *testing.T) {
	project := newRepo(t)
	tip := run(t, project, "rev-parse", "HEAD")
	run(t, project, "branch", "rig-roll/T-1-x")
	if err := DeleteUnmerged(project, "rig-roll/T-1-x", strings.Repeat("0", 40)); err == nil || !strings.Contains(err.Error(), "has moved since") {
		t.Fatalf("at another tip: %v", err)
	}
	if err := DeleteUnmerged(project, "rig-roll/T-1-x", tip); err != nil {
		t.Fatal(err)
	}
	if err := DeleteUnmerged(project, "rig-roll/T-1-x", tip); err == nil || !strings.Contains(err.Error(), "is gone already") {
		t.Fatalf("twice: %v", err)
	}
}
