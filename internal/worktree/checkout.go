package worktree

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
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

// Changes says in plain words how the checkout differs from c by now: its
// branch, its commits and its files. Nothing when it does not.
func (c Checkout) Changes(project string, now Checkout) []string {
	var out []string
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
	case c.head != now.head:
		count := func(from, to string) string {
			n, err := countCommits(project, from, to)
			if err != nil {
				return ""
			}
			return strconv.Itoa(n)
		}
		out = append(out, fmt.Sprintf("%s went from %s to %s (%s new commits, %s gone)", on(c), short(c.head), short(now.head), count(c.head, now.head), count(now.head, c.head)))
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
		d, _ := git(project, "diff", "--name-only", "-z", "--no-renames", c.head, now.head)
		files = append(files, nulList(d)...)
	}
	sort.Strings(files)
	n := 0
	for i, f := range files {
		if i == 0 || f != files[i-1] {
			files[n] = f
			n++
		}
	}
	files = files[:n]
	if len(files) > 8 {
		files = append(files[:8], fmt.Sprintf("and %d more", len(files)-8))
	}
	if len(files) > 0 {
		out = append(out, "changed files: "+strings.Join(files, ", "))
	}
	return out
}
