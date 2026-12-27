package worktree

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	trees, err := trees(project)
	if err != nil {
		return nil
	}
	var all []string
	for _, t := range trees {
		if Inside(dir, filepath.FromSlash(t.path)) {
			all = append(all, t.path)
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
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		// Twice --force: a locked worktree is forgotten too.
		if _, err := git(project, "worktree", "remove", "--force", "--force", p); err != nil && first == nil {
			// A prune beside this may have dropped the record already.
			if all, lerr := trees(project); lerr != nil || slices.ContainsFunc(all, func(t tree) bool { return t.path == p }) {
				first = err
			}
		}
	}
	return first
}
