package worktree

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// conflicted makes a branch and an owner commit that change the same line.
func conflicted(t *testing.T) (project, work, before string) {
	t.Helper()
	project, work = newFactory(t)
	branchWith(t, work, "rig-roll/a", "README.md", "from the member\n")
	write(t, filepath.Join(project, "README.md"), "from the owner\n")
	run(t, project, "commit", "-q", "-am", "owner edit")
	return project, work, run(t, work, "rev-parse", "HEAD")
}

func TestMergeConflictNamesTheFiles(t *testing.T) {
	project, _, _ := conflicted(t)
	err := Merge(project, "rig-roll/a")
	var ce *ConflictError
	if !errors.As(err, &ce) {
		t.Fatalf("not a ConflictError: %v", err)
	}
	if ce.Branch != "rig-roll/a" || ce.Target != "main" || !slices.Equal(ce.Files, []string{"README.md"}) {
		t.Fatalf("conflict %+v", ce)
	}
}

func TestMergeRefusalIsNoConflict(t *testing.T) {
	project, work := newFactory(t)
	branchWith(t, work, "rig-roll/a", "new.txt", "member\n")
	write(t, filepath.Join(project, "new.txt"), "owner's own\n")
	var ce *ConflictError
	if err := Merge(project, "rig-roll/a"); err == nil || errors.As(err, &ce) {
		t.Fatalf("an untracked file in the way counted as a conflict: %v", err)
	}
}

func TestBeginMergeLeavesTheConflict(t *testing.T) {
	_, work, before := conflicted(t)
	files, err := BeginMerge(work, "main")
	if err != nil || !slices.Equal(files, []string{"README.md"}) {
		t.Fatalf("BeginMerge = %v, %v", files, err)
	}
	if _, err := git(work, "rev-parse", "--verify", "--quiet", "MERGE_HEAD"); err != nil {
		t.Fatal("the merge is not left open")
	}
	if err := CheckResolved(work, "main", before, files); err == nil || !strings.Contains(err.Error(), "still") {
		t.Fatalf("an open merge counted as resolved: %v", err)
	}
	// Markers left in the file, the merge committed anyway.
	if _, err := CommitAll(work, "merge"); err != nil {
		t.Fatal(err)
	}
	if err := CheckResolved(work, "main", before, files); err == nil || !strings.Contains(err.Error(), "README.md") {
		t.Fatalf("conflict markers counted as resolved: %v", err)
	}
	write(t, filepath.Join(work, "README.md"), "from the owner\nfrom the member\n")
	CommitAll(work, "fix")
	if err := CheckResolved(work, "main", before, files); err != nil {
		t.Fatalf("a resolved merge: %v", err)
	}
	if n := run(t, work, "rev-list", "--count", "--merges", "HEAD"); n != "1" {
		t.Fatalf("%s merge commits", n)
	}
}

func TestMarkersFindsOnlyLeftoverMarkers(t *testing.T) {
	_, work, _ := conflicted(t)
	BeginMerge(work, "main")
	if m := Markers(work, []string{"README.md", "gone.txt"}); !slices.Equal(m, []string{"README.md"}) {
		t.Fatalf("Markers = %v", m)
	}
	write(t, filepath.Join(work, "README.md"), "s := \"<<<<<<< not at the start\"\n")
	if m := Markers(work, []string{"README.md"}); len(m) != 0 {
		t.Fatalf("Markers = %v", m)
	}
}

func TestCommitAllFinishesAMergeThatKeepsOneSide(t *testing.T) {
	_, work, before := conflicted(t)
	files, _ := BeginMerge(work, "main")
	write(t, filepath.Join(work, "README.md"), "from the member\n") // the branch's side, as it was
	if ok, err := CommitAll(work, "merge"); err != nil || !ok {
		t.Fatalf("CommitAll = %v, %v", ok, err)
	}
	if err := CheckResolved(work, "main", before, files); err != nil {
		t.Fatal(err)
	}
}

func TestBeginMergeClean(t *testing.T) {
	project, work := newFactory(t)
	branchWith(t, work, "rig-roll/a", "a.txt", "a\n")
	before := run(t, work, "rev-parse", "HEAD")
	write(t, filepath.Join(project, "b.txt"), "b\n")
	run(t, project, "add", "-A")
	run(t, project, "commit", "-q", "-m", "owner")
	files, err := BeginMerge(work, "main")
	if err != nil || len(files) != 0 {
		t.Fatalf("BeginMerge = %v, %v", files, err)
	}
	if err := CheckResolved(work, "main", before, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAbortMerge(t *testing.T) {
	_, work, before := conflicted(t)
	BeginMerge(work, "main")
	if err := AbortMerge(work); err != nil {
		t.Fatal(err)
	}
	if run(t, work, "rev-parse", "HEAD") != before || status(t, work) != "" {
		t.Fatal("the worktree is not back as it was")
	}
}

func TestCheckResolvedCatchesRewrittenHistory(t *testing.T) {
	_, work, before := conflicted(t)
	// A member rebuilt the branch from main: main is in it, the old tip is not.
	run(t, work, "reset", "-q", "--hard", "main")
	write(t, filepath.Join(work, "README.md"), "redone\n")
	CommitAll(work, "redo")
	if err := CheckResolved(work, "main", before, nil); err == nil || !strings.Contains(err.Error(), "history") {
		t.Fatalf("rewritten history: %v", err)
	}
}

func TestCheckResolvedNeedsTheTarget(t *testing.T) {
	_, work, before := conflicted(t)
	if err := CheckResolved(work, "main", before, nil); err == nil || !strings.Contains(err.Error(), "main") {
		t.Fatalf("a branch without main: %v", err)
	}
}
