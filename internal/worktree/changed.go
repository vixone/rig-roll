package worktree

import "strings"

// Changed lists the files rev changed since it left base, a moved one under
// both its names. What it took in from base does not count.
func Changed(repo, base, rev string) ([]string, error) {
	out, err := git(repo, "diff", "--name-only", "-z", "--no-renames", base+"..."+rev)
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), nil
}
