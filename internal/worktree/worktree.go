// Package worktree keeps the members of a factory out of the owner's checkout.
//
// For a git project rig-roll keeps one git worktree per factory (at
// <project>/.rig-roll/work). Each conversation runs on its own branch in that
// worktree, and when it ends with commits the owner can merge the branch into
// the branch their own checkout is on. rig-roll never pushes.
//
// Everything goes through the git command line, without a shell, so it works
// the same on macOS, Linux and Windows.
package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	path, err := exec.LookPath("git")
	if err != nil {
		return "", "", errors.New("git is not installed or not on the PATH")
	}
	cmd := exec.Command(path, args...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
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

// IsRepo reports whether dir is inside a git work tree.
func IsRepo(dir string) bool {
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
	common, err := git(project, "rev-parse", "--git-common-dir")
	if err != nil {
		return fmt.Errorf("could not find the git folder of %s: %w", project, err)
	}
	dir := filepath.FromSlash(trim(common))
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(project, dir)
	}
	file := filepath.Join(dir, "info", "exclude")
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

// samePath reports whether a and b name the same folder, following symbolic
// links (on macOS the temporary folder is reached through one).
func samePath(a, b string) bool {
	ea, err1 := filepath.EvalSymlinks(filepath.FromSlash(a))
	eb, err2 := filepath.EvalSymlinks(filepath.FromSlash(b))
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	ia, err1 := os.Stat(ea)
	ib, err2 := os.Stat(eb)
	if err1 == nil && err2 == nil {
		return os.SameFile(ia, ib)
	}
	return filepath.Clean(ea) == filepath.Clean(eb)
}

// isWorktreeOf reports whether work is the top of a work tree that belongs to
// the same repository as project.
func isWorktreeOf(project, work string) bool {
	if _, err := os.Stat(filepath.Join(work, ".git")); err != nil {
		return false
	}
	top, err := git(work, "rev-parse", "--show-toplevel")
	if err != nil || !samePath(trim(top), work) {
		return false
	}
	a, err1 := git(work, "rev-parse", "--path-format=absolute", "--git-common-dir")
	b, err2 := git(project, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return err1 == nil && err2 == nil && samePath(trim(a), trim(b))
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
	if _, err := git(project, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
		return fmt.Errorf("the repository at %s has no commits yet, so rig-roll cannot make a worktree for it; make a first commit and try again", project)
	}
	if entries, err := os.ReadDir(work); err == nil && len(entries) > 0 {
		return fmt.Errorf("the folder %s already exists and is not a worktree of this repository; move it away so rig-roll can make its worktree there", work)
	}
	// Forget worktrees whose folders are gone, so that adding one at the
	// same place again is allowed.
	if _, err := git(project, "worktree", "prune"); err != nil {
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
	out, _, err := gitRaw(project, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err == nil && trim(out) != "" {
		return trim(out), nil
	}
	id, err := git(project, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", fmt.Errorf("could not tell which branch %s is on: %w", project, err)
	}
	return trim(id), nil
}

// checkBranch makes sure name is a valid branch name.
func checkBranch(dir, name string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("%q is not a valid branch name", name)
	}
	if _, err := git(dir, "check-ref-format", "--branch", name); err != nil {
		return fmt.Errorf("%q is not a valid branch name", name)
	}
	return nil
}

func branchExists(dir, branch string) bool {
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
		if out, _, err := gitRaw(work, "symbolic-ref", "--quiet", "HEAD"); err != nil || trim(out) == "" {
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
	if _, err := git(work, "rev-parse", "--verify", "--quiet", from+"^{commit}"); err != nil {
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
	var args []string
	if out, err := git(dir, "config", "user.name"); err != nil || trim(out) == "" {
		args = append(args, "-c", "user.name="+authorName)
	}
	if out, err := git(dir, "config", "user.email"); err != nil || trim(out) == "" {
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
	if err == nil {
		return false, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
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
	out, err := git(repo, "rev-list", "--count", base+".."+branch, "--")
	if err != nil {
		return 0, nil, fmt.Errorf("could not count the commits on %s that are not on %s: %w", branch, base, err)
	}
	n, err := strconv.Atoi(trim(out))
	if err != nil {
		return 0, nil, fmt.Errorf("git gave an unexpected commit count %q", trim(out))
	}
	if n == 0 {
		return 0, nil, nil
	}
	out, err = git(repo, "diff", "--name-only", "-z", base+"..."+branch, "--")
	if err != nil {
		return 0, nil, fmt.Errorf("could not list the files changed on %s: %w", branch, err)
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return n, files, nil
}

// Merge merges branch into the branch checked out at project, always with a
// merge commit. When git refuses or the merge conflicts, the merge is aborted
// so the checkout is exactly as it was, and the error says why.
func Merge(project, branch string) error {
	if err := checkBranch(project, branch); err != nil {
		return err
	}
	if !branchExists(project, branch) {
		return fmt.Errorf("there is no branch %s to merge", branch)
	}
	target, _, err := gitRaw(project, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || trim(target) == "" {
		return errors.New("your checkout is not on a branch (detached HEAD), so there is nothing to merge into; check out a branch and try again")
	}
	target = trim(target)
	if _, err := git(project, "rev-parse", "--verify", "--quiet", "MERGE_HEAD"); err == nil {
		return errors.New("your checkout is already in the middle of a merge; finish or abort it first")
	}
	before, err := git(project, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return fmt.Errorf("could not read the current commit of your checkout: %w", err)
	}
	before = trim(before)

	args := append(identity(project), "merge", "--no-ff", "--no-edit", branch)
	stdout, stderr, mergeErr := gitRaw(project, args...)
	if mergeErr == nil {
		return nil
	}
	said := trim(stderr)
	if s := trim(stdout); s != "" {
		said = trim(s + "\n" + said)
	}

	_, _, inMerge := gitRaw(project, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	if inMerge == nil {
		conflicts, _ := git(project, "diff", "--name-only", "-z", "--diff-filter=U")
		_, abortErr := git(project, "merge", "--abort")
		var files []string
		for _, f := range strings.Split(conflicts, "\x00") {
			if f != "" {
				files = append(files, f)
			}
		}
		why := fmt.Sprintf("Could not merge %s into %s because both branches change the same lines", branch, target)
		if len(files) > 0 {
			why += " in " + strings.Join(files, ", ")
		}
		if abortErr != nil {
			return fmt.Errorf("%s, and undoing the merge failed too, so your checkout may be left mid-merge (%v). Git said: %s", why, abortErr, said)
		}
		return fmt.Errorf("%s. Nothing was changed. Git said: %s", why, said)
	}

	// Git refused before it started. Make sure HEAD did not move.
	after, _ := git(project, "rev-parse", "--verify", "HEAD")
	if trim(after) != before {
		return fmt.Errorf("the merge of %s into %s failed after git had moved your branch (from %s to %s). Git said: %s", branch, target, before, trim(after), said)
	}
	why := fmt.Sprintf("Git refused to merge %s into %s", branch, target)
	switch {
	case strings.Contains(said, "untracked working tree files would be"):
		why += " because untracked files in your checkout are in the way"
	case strings.Contains(said, "local changes"), strings.Contains(said, "not uptodate"):
		why += " because uncommitted changes in your checkout are in the way; commit or stash them first"
	}
	return fmt.Errorf("%s. Nothing was changed. Git said: %s", why, said)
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
	out, err := git(repo, "rev-parse", "--verify", branch+"^{commit}")
	return trim(out), err
}

// Diff returns the change of branch since it left base, as a patch.
func Diff(repo, base, branch string) (string, error) {
	out, _, err := gitRaw(repo, "diff", "--no-color", "--no-ext-diff", base+"..."+branch)
	return out, err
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
	_, err := git(repo, "merge-base", "--is-ancestor", commit, branch)
	return err == nil
}
