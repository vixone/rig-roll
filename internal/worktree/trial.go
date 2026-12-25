package worktree

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
)

type trial struct {
	files []string
	known bool
}

// WorkCommit makes a commit, on no branch, of work's files as they stand,
// committed or not, for a trial merge. It changes no file, index or ref.
func WorkCommit(work string) (string, error) {
	s, err := Snapshot(work)
	if err != nil {
		return "", err
	}
	out, err := git(work, append(identity(work), "commit-tree", s.Tree, "-p", s.Head, "-m", "trial")...)
	return trim(out), err
}

// TrialMerge says which files would clash if y's own changes, those since it
// left base, were merged into x. x may lack what y has taken in from base,
// and that is no clash between the two. All three are commit ids. It touches
// no folder. known is false when git cannot say (before 2.38). The answer, a
// no too, is kept for the three commits.
func TrialMerge(project, x, y, base string) (files []string, known bool) {
	if x == "" || y == "" || base == "" {
		return nil, false
	}
	got, _ := ofCommits("trial "+base, project, x, y, func(x, y string) (trial, error) {
		return trialMerge(project, x, y, base), nil
	})
	return slices.Clone(got.files), got.known
}

func trialMerge(project, x, y, base string) trial {
	from, err := git(project, "merge-base", base, y)
	if err != nil {
		return trial{}
	}
	// x as one commit on the place y left base, so that the merge's common
	// ground is that place. merge-tree --merge-base would need git 2.40.
	side, err := git(project, append(identity(project), "commit-tree", x+"^{tree}", "-p", trim(from), "-m", "trial")...)
	if err != nil {
		return trial{}
	}
	out, _, err := gitRaw(project, "merge-tree", "--write-tree", "--name-only", "-z", "--no-messages", trim(side), y)
	if err == nil {
		return trial{known: true}
	}
	// 1 is a merge with conflicts: the tree's id, then the files.
	var exit *exec.ExitError
	parts := strings.Split(strings.TrimRight(out, "\x00"), "\x00")
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || len(parts) < 2 {
		return trial{}
	}
	return trial{files: parts[1:], known: true}
}
