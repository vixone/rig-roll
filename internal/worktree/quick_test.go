package worktree

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What quick.go reads from the git folder must be what git says.

// answers asks, about the checkout at dir, everything that can be answered
// without git; with names, also about the refs of those names.
func answers(project, dir string, names []string) map[string]string {
	a := map[string]string{
		"IsRepo":        fmt.Sprint(IsRepo(dir)),
		"CheckoutError": fmt.Sprint(CheckoutError(dir) == nil),
		"isWorktreeOf":  fmt.Sprint(isWorktreeOf(project, dir)),
		"onBranch":      onBranch(dir),
		"merging":       fmt.Sprint(merging(dir)),
	}
	cur, err := Current(dir)
	a["Current"] = fmt.Sprint(cur, err == nil)
	all, err := trees(dir)
	a["trees"] = fmt.Sprint(all, err == nil)
	if len(names) > 0 {
		look, err := Look(dir, filepath.Join(dir, ".rig-roll"))
		a["Look"] = fmt.Sprint(look.Branch, " ", look.Head, " ", len(look.Files), err == nil)
	}
	for _, n := range names {
		id, err := Head(dir, n)
		a["Head "+n] = fmt.Sprint(id, err == nil)
		a["branchExists "+n] = fmt.Sprint(branchExists(dir, n))
		a["checkBranch "+n] = fmt.Sprint(checkBranch(dir, n) == nil)
		a["checkedOutAt "+n] = checkedOutAt(dir, n)
	}
	return a
}

// sameAsGit asks with and without quick.go and compares.
func sameAsGit(t *testing.T, what, project, dir string, names ...string) {
	t.Helper()
	read := answers(project, dir, names)
	quick = false
	said := answers(project, dir, names)
	quick = true
	for k, v := range said {
		if read[k] != v {
			t.Errorf("%s, %s of %s: read %q without git, and git says %q", what, k, filepath.Base(dir), read[k], v)
		}
	}
}

func TestAnswersWithoutGitAreGits(t *testing.T) {
	project, work := newFactory(t)
	task := filepath.Join(project, ".rig-roll", "tasks", "T-1")
	if err := AddTask(project, task, "rig-roll/T-1-x", "main"); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(project, "sub")
	unborn, folder := filepath.Join(t.TempDir(), "unborn"), filepath.Join(t.TempDir(), "folder")
	for _, d := range []string{sub, unborn, folder} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run(t, unborn, "init", "-q", "-b", "main")
	id := run(t, project, "rev-parse", "HEAD")
	run(t, project, "tag", "v1")
	run(t, project, "tag", "-a", "-m", "with a note", "v2")
	// Names of branches and tags, names of neither, and names git reads
	// as a way to a commit.
	names := []string{"main", "rig-roll/T-1-x", "nope", "HEAD", "refs/heads/main", "heads/main", "v1", "v2", "tags/v1",
		"main~0", "main@{0}", "", "-x", "main..v1", "main.lock", "rig-roll", "rig-roll/", "./main", "../main",
		id, id[:7], "x-0-g" + id[:7], "rig-roll/T-1-g" + id[:7], "MERGE_HEAD", "config", "objects", "bisect/x",
		"a.", "a..b", "a/.b", ".a", "a.lock/b", "a//b", "/a", "a/", "a/-b", "@", "a@{1}", "@{-1}", "a b", "a~", "a^", "a:b", "a?", "a*",
		"a[", "a\\b", "a\tb", "ü", "fix#1", "a/b.c-d_e", "refs/heads/x", "rig-roll/T-12-fix-the-thing", "rig-roll/saved-1798062136-2"}

	// The plain cases are read without git, or the comparison shows nothing.
	for _, d := range []string{project, work, task, unborn} {
		if _, ok := placeOf(d); !ok {
			t.Errorf("%s was not read without git", d)
		}
	}
	if _, ok := placeOf(sub); ok {
		t.Error("a folder inside a checkout was read as a checkout")
	}
	for _, d := range []string{work, task, sub, unborn, folder, filepath.Join(folder, "missing")} {
		sameAsGit(t, "a new project", project, d)
	}
	sameAsGit(t, "a new project", project, project, names...)
	sameAsGit(t, "a new project", project, unborn, "main", "HEAD")

	// Settings that move things: git is asked.
	for _, set := range [][]string{{"core.bare", "true"}, {"core.worktree", folder}, {"extensions.worktreeConfig", "true"}} {
		run(t, project, "config", set[0], set[1])
		if _, ok := placeOf(project); ok {
			t.Errorf("with %s set the project was still read without git", set[0])
		}
		sameAsGit(t, "with "+set[0], project, project)
		sameAsGit(t, "with "+set[0], project, task)
		run(t, project, "config", "--unset", set[0])
	}
	if _, ok := placeOf(project); !ok {
		t.Error("the project is not read without git after the settings are gone")
	}

	// The same names as packed refs, and other refs with the names of branches.
	run(t, project, "pack-refs", "--all")
	run(t, project, "update-ref", "refs/remotes/main/HEAD", id)
	sameAsGit(t, "with a remote named as the branch", project, project)
	run(t, project, "update-ref", "-d", "refs/remotes/main/HEAD")
	also := []string{"refs/tags/main", "refs/tags/rig-roll/T-1-x", "refs/tags/HEAD", "refs/tags/refs/heads/nope", "refs/heads/x-0-g" + id[:7]}
	for _, ref := range also {
		run(t, project, "update-ref", ref, id)
	}
	sameAsGit(t, "with tags named as branches", project, project, names...)
	sameAsGit(t, "with tags named as branches", project, task, "main", "rig-roll/T-1-x")
	for _, ref := range also {
		run(t, project, "update-ref", "-d", ref)
	}

	// The checkout somewhere else: on no branch, on a branch with a sign
	// in its name, in a merge half done.
	run(t, project, "checkout", "-q", "--detach")
	sameAsGit(t, "on no branch", project, project, "HEAD")
	run(t, project, "checkout", "-q", "-b", "fix#1")
	sameAsGit(t, "on a branch with a sign in its name", project, project, "HEAD")
	run(t, project, "checkout", "-q", "main")
	write(t, filepath.Join(task, "README.md"), "theirs\n")
	run(t, task, "commit", "-q", "-am", "theirs")
	write(t, filepath.Join(project, "README.md"), "ours\n")
	run(t, project, "commit", "-q", "-am", "ours")
	gitRaw(project, "merge", "rig-roll/T-1-x")
	if !merging(project) {
		t.Fatal("the merge did not stop half done")
	}
	sameAsGit(t, "in a merge", project, project, "MERGE_HEAD", "main")
	run(t, project, "merge", "--abort")

	// A worktree whose record is gone is no checkout.
	if err := os.RemoveAll(filepath.Join(project, ".git", "worktrees", "T-1")); err != nil {
		t.Fatal(err)
	}
	sameAsGit(t, "a worktree git has forgotten", project, task)
}

// pruneAgrees checks stale against a dry run of git worktree prune: it may
// say yes when git finds nothing to do, and never no when git does.
func pruneAgrees(t *testing.T, what, project string, want bool) {
	t.Helper()
	p, ok := placeOf(project)
	if !ok {
		t.Fatalf("%s: the project is not read without git", what)
	}
	out, said, err := gitRaw(project, "worktree", "prune", "-n", "-v")
	if err != nil {
		t.Fatal(err, said)
	}
	would := trim(out+said) != ""
	if got := p.stale(); got != want || would && !got {
		t.Errorf("%s: stale is %v, want %v; git worktree prune -n says %q", what, got, want, trim(out+said))
	}
}

func TestWorktreeRecordsAreReadAsGitDoes(t *testing.T) {
	project, work := newFactory(t)
	one, two := filepath.Join(project, ".rig-roll", "tasks", "T-1"), filepath.Join(project, ".rig-roll", "tasks", "T-2")
	if err := AddTask(project, one, "rig-roll/T-1-x", "main"); err != nil {
		t.Fatal(err)
	}
	if err := AddTask(project, two, "rig-roll/T-2-y", "main"); err != nil {
		t.Fatal(err)
	}
	records := filepath.Join(project, ".git", "worktrees")
	same := func(what string) {
		t.Helper()
		for _, d := range []string{project, work, one} {
			sameAsGit(t, what, project, d, "main", "rig-roll/T-1-x", "rig-roll/T-2-y", "alias")
		}
	}
	p, _ := placeOf(one)
	if all, ok := p.trees(); !ok || len(all) != 4 || all[0].branch != "main" {
		t.Errorf("the worktrees were not read without git: %v", all)
	}
	same("three worktrees")
	pruneAgrees(t, "three worktrees", project, false)
	run(t, project, "pack-refs", "--all")
	same("with packed refs")

	// A folder that is gone: still listed, and for prune to forget.
	if err := os.RemoveAll(two); err != nil {
		t.Fatal(err)
	}
	same("a worktree's folder gone")
	pruneAgrees(t, "a worktree's folder gone", project, true)
	write(t, filepath.Join(records, "T-2", "locked"), "kept\n")
	same("gone and locked")
	pruneAgrees(t, "gone and locked", project, false)
	if err := os.Remove(filepath.Join(records, "T-2", "locked")); err != nil {
		t.Fatal(err)
	}
	if err := prune(project); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(records, "T-2")); err == nil {
		t.Error("prune left the record of the worktree that is gone")
	}
	pruneAgrees(t, "after the prune", project, false)

	// A branch that only points at another one.
	run(t, project, "symbolic-ref", "refs/heads/alias", "refs/heads/rig-roll/T-1-x")
	run(t, one, "symbolic-ref", "HEAD", "refs/heads/alias")
	same("on a branch that points at another")
	run(t, one, "symbolic-ref", "HEAD", "refs/heads/rig-roll/T-1-x")
	run(t, project, "symbolic-ref", "-d", "refs/heads/alias")

	// A HEAD that names what git takes for no branch.
	head := filepath.Join(records, "T-1", "HEAD")
	for _, name := range []string{"a..b", "../heads/main", "main."} {
		write(t, head, "ref: refs/heads/"+name+"\n")
		same("HEAD on " + name)
	}
	write(t, head, "ref: refs/heads/rig-roll/T-1-x\n")

	// A record that names its folder from where the record is.
	gitdir := filepath.Join(records, "T-1", "gitdir")
	whole, err := os.ReadFile(gitdir)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(filepath.Dir(gitdir), trim(string(whole)))
	if err != nil {
		t.Fatal(err)
	}
	write(t, gitdir, rel+"\n")
	same("a record with a relative path")
	write(t, gitdir, string(whole))

	// Things in the records folder that are no records.
	write(t, filepath.Join(records, "stray"), "x\n")
	same("a stray file among the records")
	pruneAgrees(t, "a stray file among the records", project, true)
	if err := os.Remove(filepath.Join(records, "stray")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gitdir); err != nil {
		t.Fatal(err)
	}
	same("a record without its gitdir file")
	pruneAgrees(t, "a record without its gitdir file", project, true)
}

func TestExcludeFindsTheSharedFolderEitherWay(t *testing.T) {
	project, work := newFactory(t)
	file := filepath.Join(project, ".git", "info", "exclude")
	for _, q := range []bool{true, false} {
		quick = q
		err := Exclude(work, fmt.Sprintf("/made-%v/", q))
		quick = true
		if err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(file); !slices.Contains(strings.Split(string(data), "\n"), fmt.Sprintf("/made-%v/", q)) {
			t.Errorf("with quick %v the pattern is not in %s:\n%s", q, file, data)
		}
	}
}
