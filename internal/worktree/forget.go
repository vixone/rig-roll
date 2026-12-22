package worktree

import (
	"os"
	"path/filepath"
	"strings"
)

// Inside reports whether path is dir or lies in it, following symbolic
// links. Parts of path that are not there any more are taken as named.
func Inside(dir, path string) bool {
	want, err := os.Stat(dir)
	if err != nil {
		return false
	}
	p := filepath.Clean(path)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	for {
		if at, err := os.Stat(p); err == nil && os.SameFile(want, at) {
			return true
		}
		up := filepath.Dir(p)
		if up == p {
			return false
		}
		p = up
	}
}

// Under lists the worktrees of project's repository that git has recorded
// inside dir.
func Under(project, dir string) []string {
	out, err := git(project, "worktree", "list", "--porcelain")
	if err != nil {
		return nil
	}
	var all []string
	for _, line := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok && Inside(dir, filepath.FromSlash(p)) {
			all = append(all, p)
		}
	}
	return all
}

// Forget drops git's records of the given worktrees whose folders are gone.
// It leaves every other record alone, as `git worktree prune` would not: a
// worktree of the owner's on a disk that is not mounted now looks gone too.
func Forget(project string, paths []string) error {
	var first error
	for _, p := range paths {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			continue
		}
		// Twice --force: a locked worktree is forgotten too.
		if _, err := git(project, "worktree", "remove", "--force", "--force", p); err != nil && first == nil {
			first = err
		}
	}
	return first
}
