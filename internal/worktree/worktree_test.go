package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/gittest"
	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

// isolate keeps the developer's own git configuration (signing, hooks,
// default branch) out of the tests. git may not make up a name from the
// computer's account either: a Mac has one, GitHub's runner has none, and a
// test that forgets the name would pass on one and fail on the other.
func isolate(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[user]\n\tuseConfigOnly = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(dir, args...)
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(out)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRepo makes a repository on main with one commit and a local user.
func newRepo(t *testing.T) string {
	t.Helper()
	isolate(t)
	dir := t.TempDir()
	gittest.Repo(t, dir)
	// What git config would add, without starting git three times.
	cfg, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.WriteString("[user]\n\tname = Owner\n\temail = owner@example.com\n[core]\n\tautocrlf = false\n"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// newFactory makes a repository with the worktree at .rig-roll/work.
func newFactory(t *testing.T) (project, work string) {
	t.Helper()
	project = newRepo(t)
	if err := Exclude(project, "/.rig-roll/"); err != nil {
		t.Fatal(err)
	}
	work = filepath.Join(project, ".rig-roll", "work")
	if err := Ensure(project, work); err != nil {
		t.Fatal(err)
	}
	return project, work
}

func status(t *testing.T, dir string) string {
	t.Helper()
	return run(t, dir, "status", "--porcelain", "--untracked-files=all")
}

func TestIsRepo(t *testing.T) {
	project := newRepo(t)
	if !IsRepo(project) {
		t.Error("IsRepo(repo) = false")
	}
	sub := filepath.Join(project, "sub")
	os.Mkdir(sub, 0o755)
	if !IsRepo(sub) {
		t.Error("IsRepo(subfolder of repo) = false")
	}
	if IsRepo(t.TempDir()) {
		t.Error("IsRepo(plain folder) = true")
	}
}

func TestExcludeOnce(t *testing.T) {
	project := newRepo(t)
	for range 3 {
		if err := Exclude(project, "/.rig-roll/"); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(project, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "/.rig-roll/\n"); n != 1 {
		t.Errorf("pattern appears %d times in exclude:\n%s", n, data)
	}
	write(t, filepath.Join(project, ".rig-roll", "x"), "x")
	if s := status(t, project); s != "" {
		t.Errorf("status after exclude = %q, want clean", s)
	}
}

func TestExcludeFromWorktree(t *testing.T) {
	project, work := newFactory(t)
	if err := Exclude(work, "/.rig-roll/"); err != nil {
		t.Fatal(err)
	}
	if err := Exclude(work, "*.tmp"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(project, ".git", "info", "exclude"))
	if strings.Count(string(data), "/.rig-roll/") != 1 || !strings.Contains(string(data), "*.tmp\n") {
		t.Errorf("exclude from worktree went wrong:\n%s", data)
	}
}

func TestEnsure(t *testing.T) {
	project, work := newFactory(t)
	if _, err := os.Stat(filepath.Join(work, "README.md")); err != nil {
		t.Fatalf("worktree has no files: %v", err)
	}
	if got, want := run(t, work, "rev-parse", "HEAD"), run(t, project, "rev-parse", "HEAD"); got != want {
		t.Errorf("worktree HEAD = %s, want %s", got, want)
	}
	if _, err := gitRawOK(work, "symbolic-ref", "-q", "HEAD"); err == nil {
		t.Error("new worktree is on a branch, want detached")
	}
	if s := status(t, project); s != "" {
		t.Errorf("owner's status = %q, want clean", s)
	}

	// Idempotent.
	if err := Ensure(project, work); err != nil {
		t.Fatalf("second Ensure: %v", err)
	}

	// Repairs after the folder is deleted by hand.
	if err := os.RemoveAll(work); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(project, work); err != nil {
		t.Fatalf("Ensure after deleting the folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "README.md")); err != nil {
		t.Fatalf("worktree not recreated: %v", err)
	}
	list := run(t, project, "worktree", "list", "--porcelain")
	if n := strings.Count(list, "worktree "); n != 2 {
		t.Errorf("worktree list has %d entries, want 2:\n%s", n, list)
	}
}

func TestEnsureRefusesForeignFolder(t *testing.T) {
	project := newRepo(t)
	work := filepath.Join(project, ".rig-roll", "work")
	write(t, filepath.Join(work, "mine.txt"), "x")
	if err := Ensure(project, work); err == nil {
		t.Fatal("Ensure over a non-empty folder succeeded")
	}
}

func gitRawOK(dir string, args ...string) (string, error) {
	out, _, err := gitRaw(dir, args...)
	return out, err
}

func TestCurrent(t *testing.T) {
	project := newRepo(t)
	if got, err := Current(project); err != nil || got != "main" {
		t.Errorf("Current = %q, %v; want main", got, err)
	}
	head := run(t, project, "rev-parse", "HEAD")
	run(t, project, "checkout", "-q", "--detach")
	if got, err := Current(project); err != nil || got != head {
		t.Errorf("Current detached = %q, %v; want %s", got, err, head)
	}
}

func TestStartCreatesFromOwnersBranch(t *testing.T) {
	project, work := newFactory(t)
	// The owner moves on after the worktree was made.
	write(t, filepath.Join(project, "later.txt"), "later\n")
	run(t, project, "add", "-A")
	run(t, project, "commit", "-q", "-m", "later")

	from, err := Current(project)
	if err != nil {
		t.Fatal(err)
	}
	branch := "rig-roll/item-1-" + Slug("Fix the login page")
	if err := Start(work, branch, from); err != nil {
		t.Fatal(err)
	}
	if got, _ := Current(work); got != branch {
		t.Errorf("worktree on %q, want %q", got, branch)
	}
	if got, want := run(t, work, "rev-parse", "HEAD"), run(t, project, "rev-parse", "main"); got != want {
		t.Errorf("branch starts at %s, want main %s", got, want)
	}
	if _, err := os.Stat(filepath.Join(work, "later.txt")); err != nil {
		t.Error("worktree misses the owner's latest commit")
	}
	if got, _ := Current(project); got != "main" {
		t.Errorf("owner's checkout moved to %q", got)
	}
}

func TestStartRechecksOutExisting(t *testing.T) {
	project, work := newFactory(t)
	if err := Start(work, "rig-roll/a", "main"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(work, "a.txt"), "a\n")
	if ok, err := CommitAll(work, "a"); err != nil || !ok {
		t.Fatalf("CommitAll = %v, %v", ok, err)
	}
	tip := run(t, work, "rev-parse", "HEAD")
	if err := Start(work, "rig-roll/b", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "a.txt")); err == nil {
		t.Error("branch b has a.txt from branch a")
	}
	if err := Start(work, "rig-roll/a", "main"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, work, "rev-parse", "HEAD"); got != tip {
		t.Errorf("back on a at %s, want %s", got, tip)
	}
	// Starting the branch it is already on is fine.
	if err := Start(work, "rig-roll/a", "main"); err != nil {
		t.Fatal(err)
	}
	_ = project
}

func TestStartKeepsLeftovers(t *testing.T) {
	_, work := newFactory(t)
	if err := Start(work, "rig-roll/a", "main"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(work, "half.txt"), "half done\n")
	write(t, filepath.Join(work, "README.md"), "changed\n")
	if err := Start(work, "rig-roll/b", "main"); err != nil {
		t.Fatal(err)
	}
	if s := status(t, work); s != "" {
		t.Errorf("worktree status after Start = %q, want clean", s)
	}
	files := run(t, work, "show", "--name-only", "--format=%s", "rig-roll/a")
	if !strings.Contains(files, "half.txt") || !strings.Contains(files, "README.md") {
		t.Errorf("leftovers not committed on rig-roll/a:\n%s", files)
	}
	if !strings.Contains(files, "save changes") {
		t.Errorf("commit message does not say the changes were saved:\n%s", files)
	}
}

func TestStartKeepsLeftoversWhenDetached(t *testing.T) {
	_, work := newFactory(t)
	write(t, filepath.Join(work, "stray.txt"), "stray\n")
	if err := Start(work, "rig-roll/a", "main"); err != nil {
		t.Fatal(err)
	}
	saved := run(t, work, "for-each-ref", "--format=%(refname:short)", "refs/heads/rig-roll/saved-*")
	if saved == "" {
		t.Fatal("no saved branch for leftovers on a detached worktree")
	}
	if files := run(t, work, "show", "--name-only", "--format=", saved); !strings.Contains(files, "stray.txt") {
		t.Errorf("saved branch misses stray.txt: %q", files)
	}
}

func TestStartRejectsBadBranch(t *testing.T) {
	_, work := newFactory(t)
	for _, b := range []string{"", "-x", "a..b", "a b", "a~1"} {
		if err := Start(work, b, "main"); err == nil {
			t.Errorf("Start(%q) succeeded", b)
		}
	}
}

func TestCommitAllNothing(t *testing.T) {
	_, work := newFactory(t)
	if ok, err := CommitAll(work, "nothing"); err != nil || ok {
		t.Errorf("CommitAll on clean tree = %v, %v; want false, nil", ok, err)
	}
}

func TestCommitAllWithoutUser(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	write(t, filepath.Join(dir, "a.txt"), "a\n")
	if ok, err := CommitAll(dir, "first"); err != nil || !ok {
		t.Fatalf("CommitAll = %v, %v", ok, err)
	}
	if got := run(t, dir, "log", "-1", "--format=%an <%ae>"); got != "rig-roll <rig-roll@localhost>" {
		t.Errorf("author = %q", got)
	}
}

func TestAhead(t *testing.T) {
	project, work := newFactory(t)
	if err := Start(work, "rig-roll/a", "main"); err != nil {
		t.Fatal(err)
	}
	if n, files, err := Ahead(project, "rig-roll/a", "main"); err != nil || n != 0 || len(files) != 0 {
		t.Errorf("Ahead on fresh branch = %d, %v, %v", n, files, err)
	}
	write(t, filepath.Join(work, "a.txt"), "a\n")
	CommitAll(work, "one")
	write(t, filepath.Join(work, "dir", "b c.txt"), "b\n")
	write(t, filepath.Join(work, "README.md"), "changed\n")
	CommitAll(work, "two")
	// The owner moving on does not count.
	write(t, filepath.Join(project, "owner.txt"), "o\n")
	run(t, project, "add", "-A")
	run(t, project, "commit", "-q", "-m", "owner")

	n, files, err := Ahead(project, "rig-roll/a", "main")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("Ahead count = %d, want 2", n)
	}
	slices.Sort(files)
	want := []string{"README.md", "a.txt", "dir/b c.txt"}
	if !slices.Equal(files, want) {
		t.Errorf("Ahead files = %q, want %q", files, want)
	}
}

// branchWith starts branch in work and commits content to file there.
func branchWith(t *testing.T, work, branch, file, content string) {
	t.Helper()
	if err := Start(work, branch, "main"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(work, file), content)
	if ok, err := CommitAll(work, "work on "+branch); err != nil || !ok {
		t.Fatalf("CommitAll = %v, %v", ok, err)
	}
}

func TestMerge(t *testing.T) {
	project, work := newFactory(t)
	branchWith(t, work, "rig-roll/a", "a.txt", "a\n")
	tip := run(t, project, "rev-parse", "rig-roll/a")
	before := run(t, project, "rev-parse", "HEAD")

	if err := Merge(project, "rig-roll/a"); err != nil {
		t.Fatal(err)
	}
	if got, _ := Current(project); got != "main" {
		t.Errorf("owner on %q after merge", got)
	}
	parents := strings.Fields(run(t, project, "log", "-1", "--format=%P"))
	if len(parents) != 2 || parents[0] != before || parents[1] != tip {
		t.Errorf("merge commit parents = %v, want [%s %s]", parents, before, tip)
	}
	if _, err := os.Stat(filepath.Join(project, "a.txt")); err != nil {
		t.Error("a.txt not in owner's checkout after merge")
	}
	if got := run(t, project, "rev-parse", "rig-roll/a"); got != tip {
		t.Error("worktree branch moved")
	}
	if got, _ := Current(work); got != "rig-roll/a" {
		t.Errorf("worktree on %q after merge", got)
	}
	if s := status(t, project); s != "" {
		t.Errorf("owner's status after merge = %q", s)
	}
}

// assertUnchanged checks the owner's checkout is exactly as before a refused
// merge.
func assertUnchanged(t *testing.T, project, head, wantStatus string) {
	t.Helper()
	if got := run(t, project, "rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD moved from %s to %s", head, got)
	}
	if _, err := gitRawOK(project, "rev-parse", "-q", "--verify", "MERGE_HEAD"); err == nil {
		t.Error("MERGE_HEAD left behind")
	}
	if got := status(t, project); got != wantStatus {
		t.Errorf("status = %q, want %q", got, wantStatus)
	}
}

func TestMergeConflict(t *testing.T) {
	project, work := newFactory(t)
	branchWith(t, work, "rig-roll/a", "README.md", "from the member\n")
	write(t, filepath.Join(project, "README.md"), "from the owner\n")
	run(t, project, "commit", "-q", "-am", "owner edit")
	head := run(t, project, "rev-parse", "HEAD")

	err := Merge(project, "rig-roll/a")
	if err == nil {
		t.Fatal("conflicting merge succeeded")
	}
	t.Log(err)
	if !strings.Contains(err.Error(), "README.md") || !strings.Contains(err.Error(), "Nothing was changed") {
		t.Errorf("error does not explain the conflict: %v", err)
	}
	assertUnchanged(t, project, head, "")
	if data, _ := os.ReadFile(filepath.Join(project, "README.md")); string(data) != "from the owner\n" {
		t.Errorf("README.md = %q", data)
	}
}

func TestMergeUntrackedInTheWay(t *testing.T) {
	project, work := newFactory(t)
	branchWith(t, work, "rig-roll/a", "new.txt", "member\n")
	write(t, filepath.Join(project, "new.txt"), "owner's own\n")
	head := run(t, project, "rev-parse", "HEAD")
	want := status(t, project)

	err := Merge(project, "rig-roll/a")
	if err == nil {
		t.Fatal("merge over an untracked file succeeded")
	}
	t.Log(err)
	if !strings.Contains(err.Error(), "untracked") {
		t.Errorf("error does not mention untracked files: %v", err)
	}
	assertUnchanged(t, project, head, want)
	if data, _ := os.ReadFile(filepath.Join(project, "new.txt")); string(data) != "owner's own\n" {
		t.Errorf("owner's new.txt = %q", data)
	}
}

func TestMergeDirtyInTheWay(t *testing.T) {
	project, work := newFactory(t)
	branchWith(t, work, "rig-roll/a", "README.md", "member\n")
	write(t, filepath.Join(project, "README.md"), "owner, not committed\n")
	head := run(t, project, "rev-parse", "HEAD")
	want := status(t, project)

	err := Merge(project, "rig-roll/a")
	if err == nil {
		t.Fatal("merge over a dirty file succeeded")
	}
	t.Log(err)
	if !strings.Contains(err.Error(), "uncommitted") {
		t.Errorf("error does not mention uncommitted changes: %v", err)
	}
	assertUnchanged(t, project, head, want)
	if data, _ := os.ReadFile(filepath.Join(project, "README.md")); string(data) != "owner, not committed\n" {
		t.Errorf("owner's README.md = %q", data)
	}
}

func TestMergeRejects(t *testing.T) {
	project, _ := newFactory(t)
	if err := Merge(project, "rig-roll/none"); err == nil {
		t.Error("merging a missing branch succeeded")
	}
	if err := Merge(project, "bad..name"); err == nil {
		t.Error("merging a bad branch name succeeded")
	}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"Fix the login page":            "fix-the-login-page",
		"  Add OAuth2 (Google) -- now!": "add-oauth2-google-now",
		"Café au lait":                  "caf-au-lait",
		"":                              "untitled",
		"!!!":                           "untitled",
		"a very long title that keeps going well past the forty character limit": "a-very-long-title-that-keeps-going-well",
		"abcdefghijklmnopqrstuvwxyz0123456789abc-defg":                           "abcdefghijklmnopqrstuvwxyz0123456789abc",
	}
	for in, want := range cases {
		got := Slug(in)
		if got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
		if len(got) > 40 || strings.HasPrefix(got, "-") || strings.HasSuffix(got, "-") {
			t.Errorf("Slug(%q) = %q breaks the rules", in, got)
		}
	}
}

// A candidate merges each branch in turn; a branch that conflicts with
// the ones before it is left out, and the base and branches stay as they
// were. The tree before each step is what the real merge must start from.
func TestACandidateMergesTheBranchesInTurn(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := git(dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return trim(out)
	}
	run("init", "-q", "-b", "main")
	run("config", "user.name", "t")
	run("config", "user.email", "t@t")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644)
	run("add", ".")
	run("commit", "-q", "-m", "first")
	branch := func(name, file, text string) {
		run("checkout", "-q", "-b", name, "main")
		os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644)
		run("add", ".")
		run("commit", "-q", "-m", name)
		run("checkout", "-q", "main")
	}
	branch("one", "one.txt", "1\n")
	branch("two", "same.txt", "two\n")
	branch("three", "same.txt", "three\n")
	branch("four", "four.txt", "4\n")
	baseTree := run("rev-parse", "main^{tree}")
	check := filepath.Join(t.TempDir(), "check")
	c, err := BuildCandidate(dir, check, "main", []string{"one", "two", "three", "four"})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Clashed) != 1 || c.Clashed[0] != "three" || len(c.Steps) != 3 {
		t.Fatalf("clashed %v, steps %+v", c.Clashed, c.Steps)
	}
	if c.Steps[0].TreeBefore != baseTree {
		t.Fatalf("the first step starts from %s, want the base's tree %s", c.Steps[0].TreeBefore, baseTree)
	}
	for _, f := range []string{"one.txt", "same.txt", "four.txt"} {
		if _, err := os.Stat(filepath.Join(check, f)); err != nil {
			t.Fatalf("the candidate lacks %s", f)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(check, "same.txt")); string(got) != "two\n" {
		t.Fatalf("same.txt = %q", got)
	}
	// Merged for real in the same order, each step starts from the tree
	// the candidate recorded.
	for _, s := range c.Steps {
		if tr, _ := Tree(dir, "HEAD"); tr != s.TreeBefore {
			t.Fatalf("before %s the base's tree is %s, want %s", s.Branch, tr, s.TreeBefore)
		}
		if err := Merge(dir, s.Branch); err != nil {
			t.Fatal(err)
		}
	}
	if tr, _ := Tree(dir, "HEAD"); tr != run("rev-parse", c.Commit+"^{tree}") {
		t.Fatal("the real merges give another tree than the candidate")
	}
}

// A checkout that is not a working tree is named before any merge: with
// core.bare = true the words say how to set it back, and HEAD stays.
func TestCheckoutErrorCatchesABareCheckout(t *testing.T) {
	dir := newRepo(t)
	if err := CheckoutError(dir); err != nil {
		t.Fatalf("a working tree: %v", err)
	}
	run(t, dir, "branch", "side")
	head := run(t, dir, "rev-parse", "HEAD")
	run(t, dir, "config", "core.bare", "true")
	err := Merge(dir, "side")
	if err == nil || err.Error() != BareSaid {
		t.Fatalf("Merge: %v", err)
	}
	run(t, dir, "config", "core.bare", "false")
	if run(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal("HEAD moved")
	}
	if err := CheckoutError(filepath.Join(dir, ".git")); err == nil || !strings.Contains(err.Error(), "is not a git working tree") {
		t.Fatalf("inside .git: %v", err)
	}
}
