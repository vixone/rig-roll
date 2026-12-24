package worktree

import (
	"errors"
	"fmt"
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

// The places where git looks for a ref by a short name, in its order.
var refPlaces = []string{"%s", "refs/%s", "refs/tags/%s", "refs/heads/%s", "refs/remotes/%s", "refs/remotes/%s/HEAD"}

var (
	// A name git can read only as a ref: no "^", "~", ":" or "@{" that would
	// make it a way to a commit, and no part that changes the path of its file.
	plainName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_-][A-Za-z0-9_.-]*)*$`)
	// The end of a name that git may read as the start of a commit id when
	// no ref has the name: all of it, or after "-g" as git describe prints it.
	idEnd = regexp.MustCompile(`(^|-g)[0-9a-fA-F]{4,}$`)
	// Refs that each worktree has for itself, outside the shared folder.
	ownRefs = regexp.MustCompile(`^refs/(bisect|worktree|rewritten)(/|$)`)
)

func plain(name string) bool {
	return plainName.MatchString(name) && !strings.Contains(name+"/", ".lock/") && !fullID.MatchString(name)
}

// plainBranch reports whether name is surely one git takes for a branch.
// Other names may be good too: git is asked about those.
func plainBranch(name string) bool {
	return plain(name) && !strings.Contains(name, "..") && !strings.HasSuffix(name, ".") && name != "HEAD"
}

// ref reads the commit a ref points at, by the ref's full name:
// "refs/heads/x", or "HEAD" and the like, which each worktree has for
// itself. found is false when there is no such ref.
func (p place) ref(name string) (id string, found, ok bool) {
	for hop := 0; hop < 5; hop++ {
		if !plain(name) || ownRefs.MatchString(name) {
			return "", false, false
		}
		root := p.gitDir
		if strings.HasPrefix(name, "refs/") {
			root = p.common
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		info, err := os.Stat(path)
		switch {
		case err == nil && info.Mode().IsRegular():
			data, err := os.ReadFile(path)
			s := strings.TrimRight(string(data), "\n")
			if err == nil && fullID.MatchString(s) {
				return s, true, true
			}
			to, symbolic := strings.CutPrefix(s, "ref: ")
			if err != nil || !symbolic {
				return "", false, false
			}
			name = to
			continue
		case err == nil && info.IsDir(), errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
			// No file of its own: it may be among the packed refs.
		default:
			return "", false, false
		}
		if root != p.common {
			return "", false, true
		}
		packed, err := os.ReadFile(filepath.Join(p.common, "packed-refs"))
		if err != nil {
			return "", false, errors.Is(err, os.ErrNotExist)
		}
		for _, line := range strings.Split(string(packed), "\n") {
			if id, n, _ := strings.Cut(line, " "); n == name && fullID.MatchString(id) {
				return id, true, true
			}
		}
		return "", false, true
	}
	return "", false, false
}

// refsUnder reports whether the repository has a ref whose full name starts
// with prefix, which names a folder of refs and ends in "/".
func (p place) refsUnder(prefix string) (any, ok bool) {
	if !plain(strings.TrimSuffix(prefix, "/")) {
		return false, false
	}
	err := filepath.WalkDir(filepath.Join(p.common, filepath.FromSlash(prefix)), func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			any = true
			return filepath.SkipAll
		}
		return err
	})
	if any || err != nil && !errors.Is(err, os.ErrNotExist) {
		return any, any
	}
	packed, err := os.ReadFile(filepath.Join(p.common, "packed-refs"))
	if err != nil {
		return false, errors.Is(err, os.ErrNotExist)
	}
	return strings.Contains(string(packed), " "+prefix), true
}

// find reads the ref git means by name, a full name or a short one: the
// first of git's places that has it.
func (p place) find(name string) (full, id string, found, ok bool) {
	if !plain(name) {
		return "", "", false, false
	}
	for _, at := range refPlaces {
		full = fmt.Sprintf(at, name)
		if id, found, ok = p.ref(full); found || !ok {
			return full, id, found, ok
		}
	}
	return "", "", false, !idEnd.MatchString(name)
}

// head reads what the checkout is on: the branch by its short name ("" on
// a detached HEAD) and the commit ("" before the first commit).
func (p place) head() (branch, id string, ok bool) {
	branch, id, ok = p.on()
	if !ok || branch == "" {
		return "", id, ok
	}
	// Git prints a short name that a tag or the like has too as heads/<name>.
	for _, at := range refPlaces {
		if full := fmt.Sprintf(at, branch); full != headsPrefix+branch {
			if _, found, ok := p.ref(full); found || !ok {
				return "", "", false
			}
		}
	}
	id, _, ok = p.ref(headsPrefix + branch)
	return branch, id, ok
}

// tree is one work tree of a repository: the owner's checkout or a worktree.
type tree struct {
	path   string // its top folder as git prints it, with forward slashes
	branch string // the branch it is on by its short name, or ""
}

// on reads the branch this work tree is on by its full name's end, as git
// worktree list names it; on a detached HEAD it is "" and id is the commit.
func (p place) on() (branch, id string, ok bool) {
	data, err := os.ReadFile(filepath.Join(p.gitDir, "HEAD"))
	s := strings.TrimRight(string(data), "\n")
	if err != nil {
		return "", "", false
	}
	if fullID.MatchString(s) {
		return "", s, true
	}
	branch, named := strings.CutPrefix(s, "ref: "+headsPrefix)
	if !named || !plainBranch(branch) {
		return "", "", false
	}
	// A branch that only points at another one: git names that other one.
	// A branch with no file of its own is packed or not born yet.
	data, err = os.ReadFile(filepath.Join(p.common, filepath.FromSlash(headsPrefix+branch)))
	if err == nil && !fullID.MatchString(strings.TrimRight(string(data), "\n")) ||
		err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
		return "", "", false
	}
	return branch, "", true
}

// trees lists the work trees git has on record for the repository, the
// main one first, as git worktree list does. A worktree whose folder is
// gone is still listed.
func (p place) trees() (all []tree, ok bool) {
	main, err := filepath.Abs(p.common)
	if err == nil {
		main, err = filepath.EvalSymlinks(main)
	}
	top, plain := strings.CutSuffix(filepath.ToSlash(main), "/.git")
	branch, _, known := place{gitDir: p.common, common: p.common}.on()
	if err != nil || !plain || !known {
		return nil, false
	}
	all = []tree{{path: top, branch: branch}}
	records := filepath.Join(p.common, "worktrees")
	entries, err := os.ReadDir(records)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, false
	}
	for _, e := range entries {
		gitDir := filepath.Join(records, e.Name())
		data, err := os.ReadFile(filepath.Join(gitDir, "gitdir"))
		at, plain := strings.CutSuffix(strings.TrimRight(string(data), " \t\r\n"), "/.git")
		// A path written from the record's own folder, or a record
		// without one: git has rules of its own for those.
		if err != nil || !plain || !filepath.IsAbs(at) || strings.ContainsAny(at, "\r\n") {
			return nil, false
		}
		branch, _, known := place{gitDir: gitDir, common: p.common}.on()
		if !known {
			return nil, false
		}
		all = append(all, tree{path: at, branch: branch})
	}
	return all, true
}

// stale reports whether git worktree prune may have something to do: a
// record of a worktree that is not whole, that points at a folder which is
// gone, or that points where another one does.
func (p place) stale() bool {
	records := filepath.Join(p.common, "worktrees")
	entries, err := os.ReadDir(records)
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	seen := map[string]bool{strings.ToLower(filepath.Clean(p.common)): true}
	for _, e := range entries {
		// Git keeps a locked worktree whatever its state.
		if _, err := os.Lstat(filepath.Join(records, e.Name(), "locked")); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return true
		}
		data, err := os.ReadFile(filepath.Join(records, e.Name(), "gitdir"))
		at := strings.TrimRight(string(data), "\r\n")
		if err != nil || !filepath.IsAbs(at) {
			return true
		}
		if _, err := os.Lstat(at); err != nil || seen[strings.ToLower(filepath.Clean(at))] {
			return true
		}
		seen[strings.ToLower(filepath.Clean(at))] = true
	}
	return false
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
