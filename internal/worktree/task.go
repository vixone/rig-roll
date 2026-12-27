package worktree

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A task's worktree: every task works in a folder of its own
// (<project>/.rig-roll/tasks/<id>) on a branch of its own. The worktree is
// made from the branch the owner's checkout is on and removed when the task
// ends; its branch stays until the tidy-up (factory/tidy.go) finds it merged.

// IsTask reports whether dir is a worktree of the repository at project.
func IsTask(project, dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	return isWorktreeOf(project, abs)
}

// AddTask makes the worktree of a task at dir on branch. A new branch starts
// at base (a branch or a commit); a branch that already exists is checked
// out as it is, so a reopened task gets its work back. A worktree already
// there is left alone. The owner's checkout is never switched.
func AddTask(project, dir, branch, base string) (err error) {
	// The whole choice again (records.go): `add -b` may make the branch and
	// then fail, and the next try must check that branch out.
	again(func() string {
		if err = addTask(project, dir, branch, base); err != nil {
			return err.Error()
		}
		return ""
	})
	return err
}

func addTask(project, dir, branch, base string) error {
	if err := checkBranch(project, branch); err != nil {
		return err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("could not resolve the folder %s: %w", dir, err)
	}
	dir = abs
	if isWorktreeOf(project, dir) {
		return nil
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("the folder %s already exists and is not a worktree of this repository; move it away so rig-roll can make the task's worktree there", dir)
	}
	// Forget worktrees whose folders were deleted by hand, so the same
	// place and branch can be used again.
	if err := prune(project); err != nil {
		return fmt.Errorf("could not clean up old worktrees: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", filepath.Dir(dir), err)
	}
	if BranchExists(project, branch) {
		if at := checkedOutAt(project, branch); at != "" {
			return fmt.Errorf("the branch %s is already checked out in %s, and git allows a branch in only one folder at a time. Switch that folder to another branch, then try again", branch, at)
		}
		if _, err := git(project, "worktree", "add", dir, branch); err != nil {
			return fmt.Errorf("could not make the task's worktree at %s on branch %s: %w", dir, branch, err)
		}
		return nil
	}
	// A base that starts with a dash would be read as an option.
	err = errors.New("not a commit")
	if !strings.HasPrefix(base, "-") {
		_, err = git(project, "worktree", "add", "--no-track", "-b", branch, "--", dir, base)
	}
	if err != nil {
		// Whether the base is there is asked only now: nearly always it is.
		if _, missing := Head(project, base); missing != nil {
			return fmt.Errorf("could not find %q to start branch %s from", base, branch)
		}
		return fmt.Errorf("could not make the task's worktree at %s with a new branch %s: %w", dir, branch, err)
	}
	return nil
}

// checkedOutAt is the folder where branch is checked out, or "" when it is
// checked out nowhere.
func checkedOutAt(project, branch string) string {
	all, _ := trees(project)
	for _, t := range all {
		if t.branch == branch {
			return t.path
		}
	}
	return ""
}

// RemoveTask removes the task's worktree at dir. Anything left uncommitted
// is committed to its branch first with message, so nothing is lost, and
// the branch is kept. A folder that is already gone is only forgotten.
func RemoveTask(project, dir, message string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("could not resolve the folder %s: %w", dir, err)
	}
	dir = abs
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return prune(project)
	}
	if !isWorktreeOf(project, dir) {
		return fmt.Errorf("the folder %s is not a worktree of this repository, so rig-roll left it alone", dir)
	}
	if Merging(dir) {
		return fmt.Errorf("a merge is still under way in %s, so rig-roll kept the worktree", dir)
	}
	if message == "" {
		message = "rig-roll: save changes left in the task's worktree"
	}
	if err := keepLoose(dir); err != nil {
		return fmt.Errorf("could not save what was left in the worktree, so rig-roll kept it: %w", err)
	}
	if _, err := CommitAll(dir, message); err != nil {
		return fmt.Errorf("could not save what was left in the worktree, so rig-roll kept it: %w", err)
	}
	if _, err := git(project, "worktree", "remove", "--force", dir); err != nil {
		return fmt.Errorf("could not remove the worktree at %s: %w", dir, err)
	}
	return nil
}
