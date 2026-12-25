package worktree

import (
	"fmt"
	"strings"
)

// What handing a task to another team's clone needs (design 8.3).

// SameRepo says whether other holds the root commit of project's history:
// the two folders are then clones of one repository.
func SameRepo(project, other string) bool {
	out, err := git(project, "rev-list", "--max-parents=0", "HEAD", "--")
	if err != nil {
		return false
	}
	for _, root := range strings.Fields(out) {
		if _, err := git(other, "cat-file", "-e", root+"^{commit}"); err == nil {
			return true
		}
	}
	return false
}

// FetchFrom copies the branch theirs of the repository in from into project as
// the branch ours. ours is rig-roll's own, so an earlier half is replaced.
func FetchFrom(project, from, theirs, ours string) error {
	if _, err := git(project, "fetch", "--quiet", "--no-tags", "--", from, "+"+headsPrefix+theirs+":"+headsPrefix+ours); err != nil {
		return fmt.Errorf("could not fetch the branch %s from %s: %w", theirs, from, err)
	}
	return nil
}
