package worktree

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A worktree stopped in a merge with a conflict comes back in another
// repository as it was: the conflict, what is staged and what is not, and
// saving wrote nothing.
func TestASnapshotCarriesAMergeWithAConflict(t *testing.T) {
	isolate(t)
	from := newRepo(t)
	write(t, filepath.Join(from, "a.txt"), "base\n")
	run(t, from, "add", "a.txt")
	run(t, from, "commit", "-q", "-m", "a")
	run(t, from, "checkout", "-q", "-b", "theirs")
	write(t, filepath.Join(from, "a.txt"), "theirs\n")
	run(t, from, "commit", "-q", "-am", "theirs")
	run(t, from, "checkout", "-q", "-b", "ours", "main")
	write(t, filepath.Join(from, "a.txt"), "ours\n")
	run(t, from, "commit", "-q", "-am", "ours")
	run(t, from, "checkout", "-q", "main")
	task := filepath.Join(t.TempDir(), "task")
	run(t, from, "worktree", "add", "-q", task, "ours")
	if _, err := git(task, "merge", "theirs"); err == nil {
		t.Fatal("no conflict")
	}
	write(t, filepath.Join(task, "staged.txt"), "staged\n")
	run(t, task, "add", "staged.txt")
	write(t, filepath.Join(task, "loose.txt"), "loose\n")
	look := func(dir string) string {
		return run(t, dir, "status", "--porcelain", "--branch") + run(t, dir, "ls-files", "-s") + run(t, dir, "rev-parse", "HEAD", "MERGE_HEAD")
	}
	before, refs := look(task), run(t, from, "for-each-ref")

	s, err := Snapshot(task)
	if err != nil {
		t.Fatal(err)
	}
	var pack bytes.Buffer
	ids := s.Objects()
	all, err := Refs(from)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range all {
		ids = append(ids, id)
	}
	if err := Pack(from, ids, &pack); err != nil {
		t.Fatal(err)
	}
	if look(task) != before || run(t, from, "for-each-ref") != refs {
		t.Error("saving changed the repository")
	}

	to := t.TempDir()
	run(t, to, "init", "-q", "-b", "other")
	if err := Unpack(to, &pack); err != nil {
		t.Fatal(err)
	}
	for name, id := range all {
		if err := SetRef(to, name, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckOutFresh(to, "main", all["refs/heads/main"]); err != nil {
		t.Fatal(err)
	}
	again := filepath.Join(t.TempDir(), "again")
	if err := AddSnap(to, again, s); err != nil {
		t.Fatal(err)
	}
	if got := look(again); got != before {
		t.Errorf("the worktree was\n%snow\n%s", before, got)
	}
	got, _ := os.ReadFile(filepath.Join(again, "a.txt"))
	want, _ := os.ReadFile(filepath.Join(task, "a.txt"))
	if !bytes.Equal(got, want) {
		t.Errorf("the conflicted file holds %q", got)
	}
}

// A git folder of its own inside a worktree, with or without a commit, does
// not stop the snapshot: it is left out and named.
func TestASnapshotLeavesOutAFolderThatIsItsOwnRepository(t *testing.T) {
	isolate(t)
	dir := newRepo(t)
	write(t, filepath.Join(dir, "loose.txt"), "loose\n")
	run(t, dir, "init", "-q", "bare")
	write(t, filepath.Join(dir, "bare", "f"), "f\n")
	run(t, dir, "init", "-q", "made [1]")
	run(t, filepath.Join(dir, "made [1]"), "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x")

	s, err := Snapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Skipped, []string{"bare", "made [1]"}) {
		t.Errorf("left out %q", s.Skipped)
	}
	if got := run(t, dir, "ls-tree", "-r", "--name-only", s.Tree); !strings.Contains(got, "loose.txt") || strings.Contains(got, "bare") || strings.Contains(got, "made") {
		t.Errorf("the tree holds %q", got)
	}
}
