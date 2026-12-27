package worktree

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Root is the top folder of the repository dir is in, as git names it with
// symbolic links followed, or "".
func Root(dir string) string {
	if _, ok := placeOf(dir); ok {
		if abs, err := filepath.Abs(dir); err == nil {
			if root, err := filepath.EvalSymlinks(abs); err == nil {
				return root
			}
		}
	}
	out, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return filepath.FromSlash(trim(out))
}

// Checkout is what the owner's checkout is on and what is not committed
// there.
type Checkout struct {
	branch, head string            // branch is "" on a detached HEAD
	files        map[string]string // a changed file to its status and content
}

// Look reads the checkout of project and changes nothing: not even git's
// index is refreshed. The files under the folder skip are left out.
func Look(project, skip string) (Checkout, error) {
	root := Root(project)
	c := Checkout{files: map[string]string{}}
	out, err := git(project, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames")
	if err != nil {
		return c, err
	}
	rel := ""
	if r, err := filepath.EvalSymlinks(skip); err == nil {
		if in, err := filepath.Rel(root, r); err == nil {
			rel = filepath.ToSlash(in) + "/"
		}
	}
	for e := range strings.SplitSeq(out, "\x00") {
		if len(e) < 4 || rel != "" && strings.HasPrefix(e[3:], rel) {
			continue
		}
		c.files[e[3:]] = e[:2] + content(filepath.Join(root, filepath.FromSlash(e[3:])))
	}
	c.branch = OnBranch(project)
	c.head, _ = Head(project, "HEAD")
	return c, nil
}

func content(p string) string {
	info, err := os.Lstat(p)
	switch {
	case err != nil:
		return "gone"
	case info.Mode()&os.ModeSymlink != 0:
		to, _ := os.Readlink(p)
		return to
	case !info.Mode().IsRegular():
		return "folder"
	}
	f, err := os.Open(p)
	if err != nil {
		return "unreadable"
	}
	defer f.Close()
	h := sha256.New()
	io.Copy(h, f)
	return string(h.Sum(nil))
}

// Between is the commits that to has and from has not.
func Between(project, from, to string) ([]string, error) {
	out, err := git(project, "rev-list", to, "^"+from, "--")
	return strings.Fields(out), err
}

// othersBetween is what is left of the commits between c and now without the
// brought ones: those added and those gone. ok is false when none was added by
// bringing it, or git cannot tell.
func (c Checkout) othersBetween(project string, now Checkout, brought []string) (added, gone []string, ok bool) {
	if len(brought) == 0 || c.head == "" || now.head == "" {
		return nil, nil, false
	}
	all, err := Between(project, c.head, now.head)
	if err != nil {
		return nil, nil, false
	}
	n := len(all)
	added = slices.DeleteFunc(all, func(h string) bool { return slices.Contains(brought, h) })
	gone, err = Between(project, now.head, c.head)
	return added, gone, err == nil && len(added) < n
}

// Changes says in plain words how the checkout differs from c by now: its
// branch, its commits and its files. Nothing when it does not. The commits in
// brought, and what they changed, are left out.
func (c Checkout) Changes(project string, now Checkout, brought []string) []string {
	var out []string
	added, gone, others := c.othersBetween(project, now, brought)
	short := func(s string) string { return s[:min(7, len(s))] }
	on := func(x Checkout) string {
		if x.branch == "" {
			return "no branch (" + short(x.head) + ")"
		}
		return x.branch
	}
	switch {
	case c.branch != now.branch:
		out = append(out, fmt.Sprintf("it was on %s and is on %s now", on(c), on(now)))
	case c.head != now.head && (!others || len(added)+len(gone) > 0):
		count := func(from, to string) string {
			n, err := countCommits(project, from, to)
			if err != nil {
				return ""
			}
			return strconv.Itoa(n)
		}
		news, lost := count(c.head, now.head), count(now.head, c.head)
		if others {
			news, lost = strconv.Itoa(len(added)), strconv.Itoa(len(gone))
		}
		out = append(out, fmt.Sprintf("%s went from %s to %s (%s new commits, %s gone)", on(c), short(c.head), short(now.head), news, lost))
	}
	var files []string
	for f, v := range now.files {
		if c.files[f] != v {
			files = append(files, f)
		}
	}
	for f := range c.files {
		if _, still := now.files[f]; !still {
			files = append(files, f)
		}
	}
	// A file a new commit changed is clean both before and after.
	if c.head != now.head && c.head != "" && now.head != "" {
		args := []string{"diff", "--name-only", "-z", "--no-renames", c.head, now.head}
		if others {
			// Commit by commit, so a file that both changed is still named.
			args = append(append([]string{"log", "--no-walk", "-c", "--root", "--no-show-signature", "--format=", "--name-only", "-z", "--no-renames"}, added...), gone...)
		}
		if !others || len(added)+len(gone) > 0 {
			d, _ := git(project, args...)
			files = append(files, nulList(d)...)
		}
	}
	slices.Sort(files)
	files = slices.Compact(files)
	if len(files) > 8 {
		files = append(files[:8], fmt.Sprintf("and %d more", len(files)-8))
	}
	if len(files) > 0 {
		out = append(out, "changed files: "+strings.Join(files, ", "))
	}
	return out
}
