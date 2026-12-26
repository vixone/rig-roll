package worktree

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// What a branch took in from its base is not its change, a move is both its
// files, and a name git would quote comes as it is.
func TestChangedListsOnlyTheBranchsOwnFiles(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "old.txt")
	main := run(t, dir, "rev-parse", "--abbrev-ref", "HEAD")
	run(t, dir, "checkout", "-q", "-b", "piece")
	run(t, dir, "checkout", "-q", "main")
	commit(t, dir, "theirs.txt")
	run(t, dir, "checkout", "-q", "piece")
	run(t, dir, "merge", "-q", "--no-ff", "--no-edit", main)
	if err := os.Rename(filepath.Join(dir, "old.txt"), filepath.Join(dir, "é new.txt")); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "moved")
	got, err := Changed(dir, main, "piece")
	slices.Sort(got)
	if want := []string{"old.txt", "é new.txt"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("changed %q, %v", got, err)
	}
}
