// Package worktree keeps the members of a factory out of the owner's checkout.
//
// For a git project rig-roll keeps one git worktree per factory (at
// <project>/.rig-roll/work). Each conversation runs on its own branch in that
// worktree, and when it ends with commits the owner can merge the branch into
// the branch their own checkout is on. rig-roll pushes only that branch, and
// only when the owner has turned sending on (remote.go).
//
// Everything goes through the git command line, without a shell, so it works
// the same on macOS and Linux.
package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Author used for commits rig-roll makes when the repository has no user.
const (
	authorName  = "rig-roll"
	authorEmail = "rig-roll@localhost"
)

// gitError is a failed git command: what rig-roll was trying to do, and what
// git said.
type gitError struct {
	what   string
	output string
	err    error
}

func (e *gitError) Error() string {
	out := strings.TrimSpace(e.output)
	if out == "" {
		return fmt.Sprintf("%s: %v.", e.what, e.err)
	}
	return fmt.Sprintf("%s. Git said: %s", e.what, out)
}

func (e *gitError) Unwrap() error { return e.err }

// git runs git in dir and returns its standard output. On failure the error
// holds git's standard error (or output) so the owner can read it.
func git(dir string, args ...string) (string, error) {
	stdout, stderr, err := gitRaw(dir, args...)
	if err != nil {
		out := stderr
		if strings.TrimSpace(out) == "" {
			out = stdout
		}
		return stdout, &gitError{what: "git " + args[0] + " failed", output: out, err: err}
	}
	return stdout, nil
}

func gitRaw(dir string, args ...string) (string, string, error) {
	return gitRawEnv(dir, nil, args...)
}

// gitOnce runs git once; gitRawEnv (records.go) is what to call.
func gitOnce(dir string, env []string, args ...string) (string, string, error) {
	path, err := exec.LookPath("git")
	if err != nil {
		return "", "", errors.New("git is not installed or not on the PATH")
	}
	cmd := exec.Command(path, args...)
	cmd.Dir = dir
	cmd.Env = append(gitEnv(), env...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err = cmd.Run()
	return out.String(), errb.String(), err
}

// gitEnv is the environment without variables that would point git at some
// other repository (they are set when rig-roll is started from a git hook),
// and with prompts turned off.
func gitEnv() []string {
	drop := map[string]bool{
		"GIT_DIR": true, "GIT_WORK_TREE": true, "GIT_INDEX_FILE": true,
		"GIT_OBJECT_DIRECTORY": true, "GIT_COMMON_DIR": true, "GIT_PREFIX": true,
		"GIT_NAMESPACE": true,
	}
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if drop[strings.ToUpper(k)] {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "GIT_TERMINAL_PROMPT=0")
}

func trim(s string) string { return strings.TrimSpace(s) }

// Env is the environment rig-roll runs git with: none of the variables
// that point git at another repository. Code outside this package that
// runs git itself uses it, so a GIT_DIR left in the environment (a git
// hook, a worktree's shell) cannot make git write to another repository's
// config: `git init` with GIT_DIR set to a worktree's git folder sets
// core.bare = true in the shared .git/config.
func Env() []string { return gitEnv() }

// Init makes dir a git repository of its own, with git's environment
// cleaned (Env).
func Init(dir string) error {
	_, err := git(dir, "init", "-q")
	return err
}

// BareSaid is what rig-roll says when the owner's checkout has
// core.bare = true: git refuses every merge there.
const BareSaid = "The project folder's git setting core.bare is true, so git cannot merge. Set it back with: git config core.bare false"

// CheckoutError says in plain words why git cannot merge in project, or
// nil when project is a working tree (git rev-parse --is-inside-work-tree
// says true). Merge asks it first, so nothing is tried in a checkout
// that cannot take a merge.
func CheckoutError(project string) error {
	if _, ok := placeOf(project); ok {
		return nil
	}
	out, errOut, err := gitRaw(project, "rev-parse", "--is-inside-work-tree")
	if err == nil && trim(out) == "true" {
		return nil
	}
	if b, _, _ := gitRaw(project, "config", "--bool", "--get", "core.bare"); trim(b) == "true" {
		return errors.New(BareSaid)
	}
	said := trim(errOut)
	if said == "" {
		said = "is-inside-work-tree is " + trim(out)
	}
	return fmt.Errorf("The project folder %s is not a git working tree, so git cannot merge. Git said: %s", project, said)
}

// IsRepo reports whether dir is inside a git work tree.
func IsRepo(dir string) bool {
	if _, ok := placeOf(dir); ok {
		return true
	}
	out, err := git(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && trim(out) == "true"
}

// Exclude adds pattern (for example "/.rig-roll/") to the repository's
// info/exclude file, once. It works from a worktree too: the file is the one
// shared by all worktrees of the repository.
func Exclude(project, pattern string) error {
	pattern = trim(pattern)
	if pattern == "" {
		return errors.New("the pattern to exclude is empty")
	}
	p, ok := placeOf(project)
	if !ok {
		common, err := git(project, "rev-parse", "--git-common-dir")
		if err != nil {
			return fmt.Errorf("could not find the git folder of %s: %w", project, err)
		}
		p.common = filepath.FromSlash(trim(common))
		if !filepath.IsAbs(p.common) {
			p.common = filepath.Join(project, p.common)
		}
	}
	file := filepath.Join(p.common, "info", "exclude")
	data, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("could not read %s: %w", file, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if trim(line) == pattern {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", filepath.Dir(file), err)
	}
	add := pattern + "\n"
	if len(data) > 0 && !bytes.HasSuffix(data, []byte("\n")) {
		add = "\n" + add
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("could not open %s: %w", file, err)
	}
	if _, err := f.WriteString(add); err != nil {
		f.Close()
		return fmt.Errorf("could not write %s: %w", file, err)
	}
	return f.Close()
}

// SamePath reports whether a and b name the same folder, following symbolic
// links (on macOS the temporary folder is reached through one). Each side is
// made absolute and resolved on its own; one that does not exist is compared
// as written.
func SamePath(a, b string) bool {
	resolve := func(p string) string {
		p = filepath.FromSlash(p)
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	a, b = resolve(a), resolve(b)
	ia, err1 := os.Stat(a)
	ib, err2 := os.Stat(b)
	if err1 == nil && err2 == nil {
		return os.SameFile(ia, ib)
	}
	return a == b
}

// isWorktreeOf reports whether work is the top of a work tree that belongs to
// the same repository as project.
func isWorktreeOf(project, work string) bool {
	if _, err := os.Stat(filepath.Join(work, ".git")); err != nil {
		return false
	}
	if w, ok := placeOf(work); ok {
		if p, ok := placeOf(project); ok {
			return SamePath(w.common, p.common)
		}
	}
	top, err := git(work, "rev-parse", "--show-toplevel")
	if err != nil || !SamePath(trim(top), work) {
		return false
	}
	a, err1 := git(work, "rev-parse", "--path-format=absolute", "--git-common-dir")
	b, err2 := git(project, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return err1 == nil && err2 == nil && SamePath(trim(a), trim(b))
}

// Ensure makes sure a worktree of the repository at project exists at work,
// detached at the owner's HEAD when it is new. A registration left behind by
// a worktree folder deleted by hand is cleared with git worktree prune.
func Ensure(project, work string) error {
	if !IsRepo(project) {
		return fmt.Errorf("%s is not a git repository", project)
	}
	abs, err := filepath.Abs(work)
	if err != nil {
		return fmt.Errorf("could not resolve the folder %s: %w", work, err)
	}
	work = abs
	if isWorktreeOf(project, work) {
		return nil
	}
	if _, err := Head(project, "HEAD"); err != nil {
		return fmt.Errorf("the repository at %s has no commits yet, so rig-roll cannot make a worktree for it; make a first commit and try again", project)
	}
	if entries, err := os.ReadDir(work); err == nil && len(entries) > 0 {
		return fmt.Errorf("the folder %s already exists and is not a worktree of this repository; move it away so rig-roll can make its worktree there", work)
	}
	// Forget worktrees whose folders are gone, so that adding one at the
	// same place again is allowed.
	if err := prune(project); err != nil {
		return fmt.Errorf("could not clean up old worktrees: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(work), 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", filepath.Dir(work), err)
	}
	if _, err := git(project, "worktree", "add", "--detach", work, "HEAD"); err != nil {
		return fmt.Errorf("could not create the worktree at %s: %w", work, err)
	}
	return nil
}

// Current returns the branch the checkout at project is on, or the commit id
// when it is detached.
func Current(project string) (string, error) {
	if branch := onBranch(project); branch != "" {
		return branch, nil
	}
	id, err := Head(project, "HEAD")
	if err != nil {
		return "", fmt.Errorf("could not tell which branch %s is on: %w", project, err)
	}
	return id, nil
}

// onBranch is the branch the checkout at dir is on, or "" on a detached HEAD.
func onBranch(dir string) string {
	if p, ok := placeOf(dir); ok {
		if branch, _, ok := p.head(); ok {
			return branch
		}
	}
	out, _, err := gitRaw(dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return trim(out)
}

// checkBranch makes sure name is a valid branch name.
func checkBranch(dir, name string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("%q is not a valid branch name", name)
	}
	if quick && plainBranch(name) {
		return nil
	}
	if _, err := git(dir, "check-ref-format", "--branch", name); err != nil {
		return fmt.Errorf("%q is not a valid branch name", name)
	}
	return nil
}

// BranchExists says whether a branch is in the repository.
func BranchExists(dir, branch string) bool { return branchExists(dir, branch) }

func branchExists(dir, branch string) bool {
	if p, ok := placeOf(dir); ok {
		if _, _, found, ok := p.find(headsPrefix + branch); ok {
			return found
		}
	}
	_, err := git(dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

func isDirty(dir string) (bool, error) {
	out, err := git(dir, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return false, fmt.Errorf("could not read the status of %s: %w", dir, err)
	}
	return trim(out) != "", nil
}

// Start puts the worktree at work on branch: it creates the branch from
// `from` when it does not exist, and otherwise checks it out. Uncommitted
// changes left in the worktree are committed first, so they are never lost.
func Start(work, branch, from string) error {
	if err := checkBranch(work, branch); err != nil {
		return err
	}
	dirty, err := isDirty(work)
	if err != nil {
		return err
	}
	if dirty {
		if _, err := Current(work); err != nil {
			return err
		}
		// On a detached HEAD a commit would be left on no branch once we
		// switch away, so put the leftovers on a branch of their own.
		if onBranch(work) == "" {
			saved := "rig-roll/saved-" + strconv.FormatInt(time.Now().Unix(), 10)
			if _, err := git(work, "checkout", "-b", saved); err != nil {
				return fmt.Errorf("could not save the changes left in the worktree on branch %s: %w", saved, err)
			}
		}
		if _, err := CommitAll(work, "rig-roll: save changes left in the worktree before switching to "+branch); err != nil {
			return fmt.Errorf("could not save the changes left in the worktree: %w", err)
		}
	}
	if branchExists(work, branch) {
		if cur, err := Current(work); err == nil && cur == branch {
			return nil
		}
		if _, err := git(work, "checkout", branch); err != nil {
			return fmt.Errorf("could not switch the worktree to branch %s: %w", branch, err)
		}
		return nil
	}
	if _, err := Head(work, from); err != nil {
		return fmt.Errorf("could not find %q to start branch %s from", from, branch)
	}
	if _, err := git(work, "checkout", "--no-track", "-b", branch, from); err != nil {
		return fmt.Errorf("could not create branch %s from %s: %w", branch, from, err)
	}
	return nil
}

// identity returns -c options naming rig-roll as the author when the
// repository has no user name or email configured.
func identity(dir string) []string {
	// Each setting comes as its name, a line break, its value and a zero
	// byte; of a name set in several files the last one counts.
	out, _ := git(dir, "config", "-z", "--get-regexp", "^user\\.(name|email)$")
	set := map[string]string{}
	for _, entry := range strings.Split(out, "\x00") {
		name, value, _ := strings.Cut(entry, "\n")
		set[name] = trim(value)
	}
	var args []string
	if set["user.name"] == "" {
		args = append(args, "-c", "user.name="+authorName)
	}
	if set["user.email"] == "" {
		args = append(args, "-c", "user.email="+authorEmail)
	}
	return args
}

// CommitAll commits every change in work, new files included. It returns
// false when there was nothing to commit.
func CommitAll(work, message string) (bool, error) {
	if trim(message) == "" {
		message = "rig-roll: save changes"
	}
	if _, err := git(work, "add", "-A"); err != nil {
		return false, fmt.Errorf("could not stage the changes in %s: %w", work, err)
	}
	_, _, err := gitRaw(work, "diff", "--cached", "--quiet")
	// A merge in progress is finished even when its result equals one
	// side, so it never stays half done.
	if err == nil && !merging(work) {
		return false, nil
	}
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return false, fmt.Errorf("could not tell whether %s has changes: %v", work, err)
	}
	args := append(identity(work), "commit", "--quiet", "-m", message)
	if _, err := git(work, args...); err != nil {
		return false, fmt.Errorf("could not commit the changes in %s: %w", work, err)
	}
	return true, nil
}

// Ahead returns how many commits branch has that base does not, and the
// files those commits change.
func Ahead(repo, branch, base string) (int, []string, error) {
	type ahead struct {
		n     int
		files []string
	}
	got, err := ofCommits("ahead", repo, base, branch, func(from, to string) (ahead, error) {
		if sameCommit(from, to) {
			return ahead{}, nil // a branch at its base
		}
		out, err := git(repo, "rev-list", "--count", from+".."+to, "--")
		if err != nil {
			return ahead{}, fmt.Errorf("could not count the commits on %s that are not on %s: %w", branch, base, err)
		}
		n, err := strconv.Atoi(trim(out))
		if err != nil {
			return ahead{}, fmt.Errorf("git gave an unexpected commit count %q", trim(out))
		}
		if n == 0 {
			return ahead{}, nil
		}
		out, err = git(repo, "diff", "--name-only", "-z", from+"..."+to, "--")
		if err != nil {
			return ahead{}, fmt.Errorf("could not list the files changed on %s: %w", branch, err)
		}
		var files []string
		for _, f := range strings.Split(out, "\x00") {
			if f != "" {
				files = append(files, f)
			}
		}
		return ahead{n, files}, nil
	})
	// The caller may add to the list, and the kept one must stay as it is.
	return got.n, slices.Clone(got.files), err
}

// Uncommitted lists the files changed in work and not yet committed,
// untracked files included.
func Uncommitted(work string) ([]string, error) {
	out, err := git(work, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	var files []string
	parts := strings.Split(out, "\x00")
	for i := 0; i < len(parts); i++ {
		e := parts[i]
		if len(e) < 4 {
			continue
		}
		files = append(files, e[3:])
		if e[0] == 'R' || e[0] == 'C' {
			i++ // a rename's or copy's old name follows
		}
	}
	return files, nil
}

// Merge merges branch into the branch checked out at project, always with a
// merge commit. When git refuses or the merge conflicts, the merge is aborted
// so the checkout is exactly as it was, and the error says why.
func Merge(project, branch string) error {
	if err := CheckoutError(project); err != nil {
		return err
	}
	if err := checkBranch(project, branch); err != nil {
		return err
	}
	if !branchExists(project, branch) {
		return fmt.Errorf("there is no branch %s to merge", branch)
	}
	return merge(project, branch, branch, "--no-edit")
}

// merge merges rev, called name, into the branch checked out at project.
func merge(project, rev, name string, message ...string) error {
	target := onBranch(project)
	if target == "" {
		return errors.New("your checkout is not on a branch (detached HEAD), so there is nothing to merge into; check out a branch and try again")
	}
	if merging(project) {
		return errors.New("your checkout is already in the middle of a merge; finish or abort it first")
	}
	before, err := Head(project, "HEAD")
	if err != nil {
		return fmt.Errorf("could not read the current commit of your checkout: %w", err)
	}
	tracked, err := git(project, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return fmt.Errorf("could not read the state of your checkout: %w", err)
	}

	args := append(append(identity(project), "merge", "--no-ff"), append(message, rev)...)
	// In English, so the reason for a refusal is known below.
	stdout, stderr, mergeErr := gitRawEnv(project, []string{"LC_ALL=C"}, args...)
	if mergeErr == nil {
		return nil
	}
	said := trim(stderr)
	if s := trim(stdout); s != "" {
		said = trim(s + "\n" + said)
	}

	if merging(project) {
		files := unmerged(project)
		_, abortErr := git(project, "merge", "--abort")
		ce := &ConflictError{Branch: name, Target: target, Files: files, Said: said}
		if abortErr == nil {
			return ce
		}
		if len(files) > 0 || !quitEmptyMerge(project, before, tracked) {
			return fmt.Errorf("%s, and undoing the merge failed too, so your checkout may be left mid-merge (%v). Git said: %s", ce.why(), abortErr, said)
		}
	}

	// Git refused before it started. Make sure HEAD did not move.
	after, _ := Head(project, "HEAD")
	if after != before {
		return fmt.Errorf("the merge of %s into %s failed after git had moved your branch (from %s to %s). Git said: %s", name, target, before, after, said)
	}
	why := fmt.Sprintf("Git refused to merge %s into %s", name, target)
	switch {
	case strings.Contains(said, "untracked working tree files would be"):
		why += " because untracked files in your checkout are in the way"
	case strings.Contains(said, "local changes"), strings.Contains(said, "not uptodate"):
		why += " because uncommitted changes in your checkout are in the way; commit or stash them first"
	}
	return fmt.Errorf("%s. Nothing was changed. Git said: %s", why, said)
}

// quitEmptyMerge forgets a merge that git recorded but never applied: HEAD
// and the tracked files are as before. Git 2.39 to 2.43 leaves one behind
// when another process holds index.lock, and merge --abort cannot run then.
func quitEmptyMerge(project, head, tracked string) bool {
	now, err := git(project, "status", "--porcelain", "--untracked-files=no")
	if err != nil || now != tracked {
		return false
	}
	if h, err := git(project, "rev-parse", "--verify", "HEAD"); err != nil || trim(h) != head {
		return false
	}
	_, err = git(project, "merge", "--quit")
	return err == nil
}

// ConflictError is a merge refused because both sides changed the same
// lines. The owner's checkout was left exactly as it was.
type ConflictError struct {
	Branch, Target string
	Files          []string
	Said           string // what git said
}

func (e *ConflictError) why() string {
	why := fmt.Sprintf("Could not merge %s into %s because both branches change the same lines", e.Branch, e.Target)
	if len(e.Files) > 0 {
		why += " in " + strings.Join(e.Files, ", ")
	}
	return why
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s. Nothing was changed. Git said: %s", e.why(), e.Said)
}

// merging reports whether a merge is in progress in dir.
func merging(dir string) bool {
	if p, ok := placeOf(dir); ok {
		if _, _, found, ok := p.find("MERGE_HEAD"); ok {
			return found
		}
	}
	_, _, err := gitRaw(dir, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	return err == nil
}

// unmerged lists the files git still marks as conflicted in dir.
func unmerged(dir string) []string {
	out, _ := git(dir, "diff", "--name-only", "-z", "--diff-filter=U")
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files
}

// BeginMerge merges base into the branch checked out in the worktree work,
// with a merge commit. When it conflicts, the merge is left open for a
// member to resolve and the conflicted files are returned; a clean merge
// returns none. History is never rewritten.
func BeginMerge(work, base string) ([]string, error) {
	if merging(work) {
		return nil, errors.New("the worktree is already in the middle of a merge")
	}
	args := append(identity(work), "merge", "--no-ff", "--no-edit", base)
	stdout, stderr, err := gitRaw(work, args...)
	if err == nil {
		return nil, nil
	}
	said := trim(trim(stdout) + "\n" + trim(stderr))
	if merging(work) {
		if files := unmerged(work); len(files) > 0 {
			return files, nil
		}
		git(work, "merge", "--abort")
	}
	return nil, fmt.Errorf("could not merge %s into the task's branch. Git said: %s", base, said)
}

// AbortMerge undoes a merge in progress in work, leaving the branch as it
// was before. It does nothing when no merge is open.
func AbortMerge(work string) error {
	if !merging(work) {
		return nil
	}
	_, err := git(work, "merge", "--abort")
	return err
}

// AbortUntouched undoes a merge left open on a branch that already holds
// head, with nothing in it resolved: rig-roll was cut off between starting
// it and saving that it did, so committing it would commit the markers.
func AbortUntouched(work, head string) {
	if head != "" && merging(work) && Contains(work, "HEAD", head) && len(Markers(work, unmerged(work))) > 0 {
		AbortMerge(work)
	}
}

// LastMerge is the newest merge commit of the branch in work, shortened.
func LastMerge(work string) (string, error) {
	out, err := git(work, "log", "--merges", "-1", "--format=%h")
	return trim(out), err
}

// Markers lists the files, of those named, that still hold conflict
// markers (a line starting with <<<<<<< or >>>>>>>).
func Markers(work string, files []string) []string {
	var out []string
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(work, filepath.FromSlash(f)))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "<<<<<<<") || strings.HasPrefix(line, ">>>>>>>") {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// CheckResolved says whether a merge of base into the branch in work was
// finished properly: committed, no conflict markers left in files, base
// merged in, and the branch's old tip before still in its history.
func CheckResolved(work, base, before string, files []string) error {
	if merging(work) {
		return errors.New("the merge is still open: it was not committed")
	}
	if u := unmerged(work); len(u) > 0 {
		return fmt.Errorf("git still marks these files as conflicted: %s", strings.Join(u, ", "))
	}
	if m := Markers(work, files); len(m) > 0 {
		return fmt.Errorf("conflict markers (<<<<<<< or >>>>>>>) are left in %s", strings.Join(m, ", "))
	}
	if _, err := git(work, "merge-base", "--is-ancestor", base, "HEAD"); err != nil {
		return fmt.Errorf("%s is not merged into the branch", base)
	}
	if before != "" {
		if _, err := git(work, "merge-base", "--is-ancestor", before, "HEAD"); err != nil {
			return fmt.Errorf("the branch no longer holds its earlier work (%s): its history was rewritten", before[:min(10, len(before))])
		}
	}
	return nil
}

// Slug turns a title into a short branch-safe slug: lower case letters,
// digits and dashes, at most 40 characters, no dash at either end.
func Slug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	s := b.String()
	if len(s) > 40 {
		s = s[:40]
	}
	s = strings.Trim(s, "-")
	if s == "" {
		return "untitled"
	}
	return s
}

// Head returns the commit a branch points at.
func Head(repo, branch string) (string, error) {
	if p, ok := placeOf(repo); ok {
		// HEAD and a branch always name a commit. For a tag or a commit
		// id git has to look at the object.
		if full, id, found, ok := p.find(branch); ok && found && (full == "HEAD" || strings.HasPrefix(full, headsPrefix)) {
			return id, nil
		}
	}
	out, err := git(repo, "rev-parse", "--verify", branch+"^{commit}")
	return trim(out), err
}

// Diff returns the change of branch since it left base, as a patch.
func Diff(repo, base, branch string) (string, error) {
	return git(repo, "diff", "--no-color", "--no-ext-diff", base+"..."+branch)
}

// FileChange is one file of a diff with its line counts.
type FileChange struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Binary  bool   `json:"binary,omitempty"`
}

// Numstat lists the files a branch changed since it left base.
func Numstat(repo, base, branch string) ([]FileChange, error) {
	fs, err := ofCommits("numstat", repo, base, branch, func(base, branch string) ([]FileChange, error) {
		return numstat(repo, base, branch)
	})
	// As in Ahead: the kept list stays as it is.
	return slices.Clone(fs), err
}

func numstat(repo, base, branch string) ([]FileChange, error) {
	out, err := git(repo, "diff", "--numstat", "--no-renames", base+"..."+branch)
	if err != nil {
		return nil, err
	}
	var fs []FileChange
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		c := FileChange{Path: parts[2]}
		if parts[0] == "-" {
			c.Binary = true
		} else {
			fmt.Sscan(parts[0], &c.Added)
			fmt.Sscan(parts[1], &c.Removed)
		}
		fs = append(fs, c)
	}
	return fs, nil
}

// CheckOut makes dir a worktree of project, detached at commit, with the
// files of that commit and nothing left from an earlier check except what
// the project ignores (so build caches such as node_modules survive).
func CheckOut(project, dir, commit string) error {
	if err := Ensure(project, dir); err != nil {
		return err
	}
	if _, err := git(dir, "checkout", "--detach", "--force", commit); err != nil {
		return err
	}
	_, err := git(dir, "clean", "-fd")
	return err
}

// Contains says whether commit is in the history of branch.
func Contains(repo, branch, commit string) bool {
	in, _ := ofCommits("contains", repo, commit, branch, func(commit, branch string) (bool, error) {
		if sameCommit(commit, branch) {
			return true, nil // the branch is at the commit
		}
		_, err := git(repo, "merge-base", "--is-ancestor", commit, branch)
		// Git ends with 1 for a plain no; anything else is a failure,
		// which may pass.
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return false, nil
		}
		return err == nil, err
	})
	return in
}

// Tree returns the tree a commit or branch points at: two merges that give
// the same files give the same tree, whatever their commits are called.
func Tree(repo, rev string) (string, error) {
	out, err := git(repo, "rev-parse", "--verify", rev+"^{tree}")
	return trim(out), err
}

// CandidateStep is one branch of a candidate: the commit its branch was at
// when it was merged in, and the tree of the candidate just before it, which
// is what the base must hold when this branch is merged for real.
type CandidateStep struct {
	Branch     string `json:"branch"`
	Head       string `json:"head"`
	TreeBefore string `json:"treeBefore"`
}

// Candidate is the base with several branches merged into it, one after
// another, as they would be merged for real.
type Candidate struct {
	Commit  string          // the candidate's commit, to check
	Base    string          // the base commit it started from
	Steps   []CandidateStep // the branches merged in, in order
	Clashed []string        // the branches left out: they conflicted
}

// BuildCandidate makes dir (a worktree of project, as CheckOut makes it)
// the base's head with each branch merged in turn, always with a merge
// commit, as Merge does into the owner's checkout. A branch that conflicts
// with what is in the candidate so far is left out and named in Clashed.
// History of the branches is never changed: dir is detached.
func BuildCandidate(project, dir, base string, branches []string) (*Candidate, error) {
	head, err := Head(project, base)
	if err != nil {
		return nil, fmt.Errorf("could not read the head of %s: %w", base, err)
	}
	if err := CheckOut(project, dir, head); err != nil {
		return nil, err
	}
	c := &Candidate{Base: head, Commit: head}
	for _, b := range branches {
		at, err := Head(project, b)
		if err != nil {
			c.Clashed = append(c.Clashed, b)
			continue
		}
		before, err := Tree(dir, "HEAD")
		if err != nil {
			return nil, err
		}
		// The message a merge of the branch itself would have: a passed
		// candidate may become a goal's branch.
		args := append(identity(dir), "merge", "--no-ff", "-m", "Merge branch '"+b+"'", at)
		if _, _, err := gitRaw(dir, args...); err != nil {
			git(dir, "merge", "--abort")
			git(dir, "reset", "--hard", "--quiet", "HEAD")
			c.Clashed = append(c.Clashed, b)
			continue
		}
		c.Steps = append(c.Steps, CandidateStep{Branch: b, Head: at, TreeBefore: before})
	}
	if c.Commit, err = Head(dir, "HEAD"); err != nil {
		return nil, err
	}
	return c, nil
}

// FileAt is the regular file path holds in rev, a commit or branch: its
// object id and size. A link or a folder is not one.
func FileAt(project, rev, path string) (id string, size int64, ok bool) {
	out, err := git(project, "--literal-pathspecs", "ls-tree", "-z", "-l", rev, "--", path)
	if err != nil {
		return "", 0, false
	}
	meta, _, _ := strings.Cut(out, "\t")
	f := strings.Fields(meta)
	if len(f) != 4 || !strings.HasPrefix(f[0], "100") || f[1] != "blob" {
		return "", 0, false
	}
	size, err = strconv.ParseInt(f[3], 10, 64)
	return f[2], size, err == nil
}

// MergeBase is the newest commit that a and b both hold.
func MergeBase(repo, a, b string) (string, error) {
	out, err := git(repo, "merge-base", a, b)
	return trim(out), err
}

// FilesWith are the files of rev, among those spec names, with a line that
// matches the extended regular expression pattern.
func FilesWith(repo, rev, pattern, spec string) ([]string, error) {
	out, err := git(repo, "grep", "-l", "-z", "-E", "-e", pattern, rev, "--", spec)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil // no line matches
	}
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if _, path, ok := strings.Cut(f, ":"); ok {
			files = append(files, path)
		}
	}
	return files, nil
}

// Blob reads the object id.
func Blob(project, id string) ([]byte, error) {
	out, err := git(project, "cat-file", "blob", id)
	return []byte(out), err
}
