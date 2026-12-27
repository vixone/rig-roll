package worktree

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
)

// Lines counts the lines of each text file git tracks in repo, among those
// paths name (all of them for none). With since, a date as git reads it, only
// of the files that commits from then on changed.
func Lines(repo, since string, paths []string) (map[string]int, error) {
	out, err := git(repo, append([]string{"grep", "-I", "-c", "-z", "-e", "", "--"}, paths...)...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil // no file matches
	}
	if err != nil {
		return nil, err
	}
	lines := map[string]int{}
	for row := range strings.SplitSeq(out, "\n") {
		if name, n, ok := strings.Cut(row, "\x00"); ok {
			lines[name], _ = strconv.Atoi(n)
		}
	}
	if since = strings.TrimSpace(since); since == "" {
		return lines, nil
	}
	out, err = git(repo, "log", "--since="+since, "--name-only", "--no-renames", "--pretty=format:", "-z")
	if err != nil {
		return nil, err
	}
	changed := map[string]int{}
	for _, name := range strings.FieldsFunc(out, func(r rune) bool { return r == 0 || r == '\n' }) {
		if n, ok := lines[name]; ok {
			changed[name] = n
		}
	}
	return changed, nil
}
