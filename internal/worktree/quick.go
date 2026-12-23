package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// Answers read from the files of a git folder, without starting git.
//
// Starting git costs several milliseconds, and the engine asks the same
// small questions many times a minute: is this a checkout, which branch is
// it on, is there such a branch. For a plain checkout the answers are in a
// few small files. Every function here says ok = false when it is not sure
// (a setting that moves the work tree, another way of storing refs, a
// folder owned by someone else), and the caller then asks git as before.
// So an answer from here is the one git gives. quick_test.go compares them.

// quick is switched off by the tests that compare these answers with git's.
var quick = true

// place is where a checkout keeps its git files.
type place struct {
	gitDir string // its own: HEAD, MERGE_HEAD
	common string // shared with the repository's other worktrees: refs, config
}

var fullID = regexp.MustCompile(`^[0-9a-f]{40}$`)

// placeOf finds the git files of the checkout whose top folder is dir. It
// is sure only when dir holds .git itself and git would take it as a work
// tree without a second look.
func placeOf(dir string) (p place, ok bool) {
	// Settings given for one command can change what git makes of a folder.
	if !quick || os.Getenv("GIT_CONFIG_PARAMETERS") != "" || os.Getenv("GIT_CONFIG_COUNT") != "" {
		return p, false
	}
	dot := filepath.Join(dir, ".git")
	info, err := os.Lstat(dot)
	switch {
	case err != nil:
		return p, false
	case info.IsDir():
		p.gitDir = dot
	case info.Mode().IsRegular():
		// A worktree: .git is a file that names its git folder.
		data, err := os.ReadFile(dot)
		to, named := strings.CutPrefix(strings.TrimRight(string(data), "\r\n"), "gitdir: ")
		if err != nil || !named {
			return p, false
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(dir, to)
		}
		p.gitDir = to
	default:
		return p, false
	}
	p.common = p.gitDir
	switch data, err := os.ReadFile(filepath.Join(p.gitDir, "commondir")); {
	case err == nil:
		p.common = trim(string(data))
		if !filepath.IsAbs(p.common) {
			p.common = filepath.Join(p.gitDir, p.common)
		}
	case !errors.Is(err, os.ErrNotExist):
		return p, false
	}
	// What git checks before it takes a folder as a repository: HEAD, the
	// objects and the refs. Git also refuses a folder of another user.
	head, err := os.ReadFile(filepath.Join(p.gitDir, "HEAD"))
	if h := strings.TrimRight(string(head), "\n"); err != nil || !fullID.MatchString(h) && !strings.HasPrefix(h, "ref: refs/") {
		return p, false
	}
	if !isDir(filepath.Join(p.common, "objects")) || !isDir(filepath.Join(p.common, "refs")) || !mine(dir, dot, p.gitDir) {
		return p, false
	}
	config, err := os.ReadFile(filepath.Join(p.common, "config"))
	if err != nil {
		return p, false
	}
	for _, line := range strings.Split(strings.ToLower(string(config)), "\n") {
		line = trim(line)
		switch {
		// core.bare, core.worktree and every extension (the ref format,
		// a config per worktree) change where things are; an include can
		// bring any of them in.
		case strings.Contains(line, "bare") && line != "bare = false",
			strings.Contains(line, "worktree"), strings.Contains(line, "extensions"), strings.Contains(line, "include"),
			strings.Contains(line, "repositoryformatversion") && line != "repositoryformatversion = 0":
			return p, false
		}
	}
	return p, true
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// mine reports whether the running user owns every path.
func mine(paths ...string) bool {
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			return false
		}
		if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() {
			return false
		}
	}
	return true
}
