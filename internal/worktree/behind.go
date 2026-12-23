package worktree

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Behind says how many commits base has that branch does not, and when the
// oldest of them came to base: along base's own line of commits, so a branch
// merged into base today counts as today, whenever its work was done.
func Behind(repo, branch, base string) (int, time.Time, error) {
	out, err := git(repo, "rev-list", "--count", branch+".."+base, "--")
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("could not count the commits on %s that are not on %s: %w", base, branch, err)
	}
	n, err := strconv.Atoi(trim(out))
	if err != nil || n == 0 {
		return 0, time.Time{}, err
	}
	out, err = git(repo, "log", "--first-parent", "--format=%ct", branch+".."+base, "--")
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("could not read when %s moved on: %w", base, err)
	}
	times := strings.Fields(out)
	if len(times) == 0 {
		return n, time.Time{}, nil
	}
	sec, err := strconv.ParseInt(times[len(times)-1], 10, 64)
	return n, time.Unix(sec, 0), err
}

// FastForward moves the branch checked out in work to base. It refuses when
// the branch has commits of its own.
func FastForward(work, base string) error {
	_, err := git(work, "merge", "--ff-only", base)
	return err
}
