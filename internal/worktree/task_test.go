package worktree

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddTaskMakesBranchFromBase(t *testing.T) {
	project := newRepo(t)
	Exclude(project, "/.rig-roll/")
	ownerHead := run(t, project, "rev-parse", "HEAD")
	dir := filepath.Join(project, ".rig-roll", "tasks", "T-1")
	if err := AddTask(project, dir, "rig-roll/T-1-x", "main"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, dir, "symbolic-ref", "--short", "HEAD"); got != "rig-roll/T-1-x" {
		t.Errorf("task worktree is on %q", got)
	}
	if got := run(t, dir, "rev-parse", "HEAD"); got != ownerHead {
		t.Errorf("task branch starts at %s, want %s", got, ownerHead)
	}
	if got := run(t, project, "symbolic-ref", "--short", "HEAD"); got != "main" {
		t.Errorf("owner's checkout moved to %q", got)
	}
	if s := status(t, project); s != "" {
		t.Errorf("owner's checkout changed: %q", s)
	}
	// Adding it again is a no-op.
	if err := AddTask(project, dir, "rig-roll/T-1-x", "main"); err != nil {
		t.Errorf("second AddTask: %v", err)
	}
}

func TestAddTaskFromDetachedCommit(t *testing.T) {
	project := newRepo(t)
	head := run(t, project, "rev-parse", "HEAD")
	run(t, project, "checkout", "-q", "--detach")
	dir := filepath.Join(project, ".rig-roll", "tasks", "T-2")
	if err := AddTask(project, dir, "rig-roll/T-2-x", head); err != nil {
		t.Fatal(err)
	}
	if got := run(t, dir, "rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD = %s, want %s", got, head)
	}
}

func TestRemoveTaskKeepsBranchAndWork(t *testing.T) {
	project := newRepo(t)
	dir := filepath.Join(project, ".rig-roll", "tasks", "T-1")
	if err := AddTask(project, dir, "rig-roll/T-1-x", "main"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "left.txt"), "left behind\n")
	if err := RemoveTask(project, dir, "T-1: leftovers"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("folder still there: %v", err)
	}
	if !BranchExists(project, "rig-roll/T-1-x") {
		t.Fatal("branch was deleted")
	}
	if got := run(t, project, "show", "rig-roll/T-1-x:left.txt"); got != "left behind" {
		t.Errorf("leftover not committed: %q", got)
	}
	// Removing twice is fine.
	if err := RemoveTask(project, dir, ""); err != nil {
		t.Errorf("second RemoveTask: %v", err)
	}
}

func TestAddTaskOnExistingBranch(t *testing.T) {
	project := newRepo(t)
	dir := filepath.Join(project, ".rig-roll", "tasks", "T-1")
	if err := AddTask(project, dir, "rig-roll/T-1-x", "main"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "a.txt"), "a\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "a")
	tip := run(t, dir, "rev-parse", "HEAD")
	if err := RemoveTask(project, dir, ""); err != nil {
		t.Fatal(err)
	}
	// Back again (a reopened task): on the branch as it was, not on main.
	if err := AddTask(project, dir, "rig-roll/T-1-x", "main"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, dir, "rev-parse", "HEAD"); got != tip {
		t.Errorf("reopened worktree at %s, want the branch tip %s", got, tip)
	}
}

func TestAddTaskAfterFolderDeletedByHand(t *testing.T) {
	project := newRepo(t)
	dir := filepath.Join(project, ".rig-roll", "tasks", "T-1")
	if err := AddTask(project, dir, "rig-roll/T-1-x", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := AddTask(project, dir, "rig-roll/T-1-x", "main"); err != nil {
		t.Fatalf("AddTask after the folder was deleted: %v", err)
	}
	if !IsTask(project, dir) {
		t.Error("IsTask = false after re-adding")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := RemoveTask(project, dir, ""); err != nil {
		t.Errorf("RemoveTask of a deleted folder: %v", err)
	}
	if out := run(t, project, "worktree", "list"); strings.Contains(out, "T-1") {
		t.Errorf("stale worktree still listed:\n%s", out)
	}
}

func TestAddTaskRefusesBadBranchAndForeignFolder(t *testing.T) {
	project := newRepo(t)
	if err := AddTask(project, filepath.Join(project, ".rig-roll", "tasks", "T-1"), "-bad", "main"); err == nil {
		t.Error("bad branch name accepted")
	}
	dir := filepath.Join(project, ".rig-roll", "tasks", "T-3")
	write(t, filepath.Join(dir, "mine.txt"), "x")
	if err := AddTask(project, dir, "rig-roll/T-3-x", "main"); err == nil {
		t.Error("AddTask over a foreign folder succeeded")
	}
}

func TestAddTaskSaysWhenTheBaseIsNotThere(t *testing.T) {
	project := newRepo(t)
	dir := filepath.Join(project, ".rig-roll", "tasks", "T-1")
	// A dash first would be read by git as an option, "-" as the branch before.
	run(t, project, "checkout", "-q", "-b", "other")
	run(t, project, "checkout", "-q", "main")
	for _, base := range []string{"nope", strings.Repeat("0", 40), "-", "--detach", "--force"} {
		err := AddTask(project, dir, "rig-roll/T-1-x", base)
		if err == nil || !strings.Contains(err.Error(), "could not find") || !strings.Contains(err.Error(), fmt.Sprintf("%q", base)) {
			t.Errorf("from the base %q: got %v, want that it could not be found", base, err)
		}
		if _, err := os.Stat(dir); err == nil {
			t.Errorf("from the base %q a folder was left at %s", base, dir)
		}
		if BranchExists(project, "rig-roll/T-1-x") {
			t.Errorf("from the base %q the branch was made", base)
		}
		if out := run(t, project, "worktree", "list", "--porcelain"); strings.Count(out, "worktree ") != 1 {
			t.Errorf("from the base %q a worktree was left:\n%s", base, out)
		}
	}
}

func TestAddTaskRefusesABranchCheckedOutElsewhere(t *testing.T) {
	project := newRepo(t)
	other := filepath.Join(project, ".rig-roll", "work")
	run(t, project, "worktree", "add", "-q", "-b", "rig-roll/T-4-x", other, "main")
	dir := filepath.Join(project, ".rig-roll", "tasks", "T-4")
	err := AddTask(project, dir, "rig-roll/T-4-x", "main")
	if err == nil || !strings.Contains(err.Error(), "already checked out in") || !strings.Contains(err.Error(), "work") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Error("a second worktree was made")
	}
}

func TestRemoveTaskOfALockedFolderFailsPlainly(t *testing.T) {
	project := newRepo(t)
	dir := filepath.Join(project, ".rig-roll", "tasks", "T-5")
	if err := AddTask(project, dir, "rig-roll/T-5-x", "main"); err != nil {
		t.Fatal(err)
	}
	run(t, project, "worktree", "lock", dir)
	err := RemoveTask(project, dir, "")
	if err == nil || !strings.Contains(err.Error(), "could not remove the worktree at") {
		t.Fatalf("err = %v", err)
	}
	if !BranchExists(project, "rig-roll/T-5-x") {
		t.Fatal("branch was deleted")
	}
}
