package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// cwdOf is the folder the fake Pi of a session last started in.
func cwdOf(t *testing.T, dir, session string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".rig-roll", "sessions", "fake_"+session+".args.json"))
	if err != nil {
		t.Fatalf("no start of %s: %v", session, err)
	}
	var a struct{ Cwd string }
	json.Unmarshal(b, &a)
	r, _ := filepath.EvalSymlinks(a.Cwd)
	return r
}

func real(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return r
}

func gone(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("%s is still there (%v)", p, err)
	}
}

// cardShown waits for the task's card of one kind and returns it.
func cardShown(t *testing.T, f *Factory, id, kind string) *Decision {
	t.Helper()
	waitFor(t, kind+" card on "+id, func() bool { d := pending(item(t, f, id)); return d != nil && d.Kind == kind })
	return pending(item(t, f, id))
}

func buildsNewFile(t *testing.T) {
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
}

func TestATaskGetsItsOwnWorktreeAndLosesItOnMerge(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "second")
	head := git(t, dir, "rev-parse", "HEAD")
	buildsNewFile(t)
	f := open(t, dir)
	check := "test -f new.txt"
	f.PatchConfig(ConfigPatch{Check: &check})
	f.Say("lead", "Add a file", "")
	d := cardShown(t, f, "T-1", "merge")
	c := item(t, f, "T-1")
	task := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	if c.Work != filepath.Join("tasks", "T-1") {
		t.Fatalf("work %q", c.Work)
	}
	if got := git(t, task, "symbolic-ref", "--short", "HEAD"); got != c.Branch {
		t.Fatalf("the task's folder is on %q, want %q", got, c.Branch)
	}
	if got := git(t, dir, "rev-parse", c.Branch+"~1"); got != head {
		t.Fatalf("the branch starts at %s, want the owner's tip %s", got, head)
	}
	if git(t, dir, "rev-parse", "HEAD") != head || git(t, dir, "status", "--porcelain") != "" || git(t, dir, "symbolic-ref", "--short", "HEAD") != "main" {
		t.Fatal("the owner's checkout changed")
	}
	if _, err := os.Stat(filepath.Join(dir, ".rig-roll", "work", "new.txt")); err == nil {
		t.Fatal("the work landed in the shared worktree")
	}
	for _, s := range []string{"test-analyst-T-1", "test-builder-T-1"} {
		if got := cwdOf(t, dir, s); got != real(t, task) {
			t.Fatalf("%s ran in %s, want %s", s, got, task)
		}
	}
	if d.Check == nil || !d.Check.OK {
		t.Fatalf("check %+v", d.Check)
	}
	if b, err := os.ReadFile(filepath.Join(f.convDir("T-1"), "diff.patch")); err != nil || !strings.Contains(string(b), "new.txt") {
		t.Fatalf("diff.patch: %v %q", err, b)
	}
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	gone(t, task)
	waitFor(t, "the merged branch to go", func() bool { return !worktree.BranchExists(dir, c.Branch) })
	if diff, err := f.ItemDiff("T-1"); err != nil || len(diff) != 1 || diff[0].Path != "new.txt" {
		t.Fatalf("the changes of a merged task: %+v %v", diff, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); err != nil {
		t.Fatal("not merged")
	}
	if !strings.HasPrefix(item(t, f, "T-1").Summary, "Merged") {
		t.Fatalf("summary %q", item(t, f, "T-1").Summary)
	}
}

func TestNoAndCloseRemoveTheWorktreeAndKeepTheBranch(t *testing.T) {
	for _, how := range []string{"no", "close"} {
		t.Run(how, func(t *testing.T) {
			dir := project(t, linear, "analyst:spec", "builder:implement")
			buildsNewFile(t)
			f := open(t, dir)
			f.Say("lead", "Add a file", "")
			d := cardShown(t, f, "T-1", "merge")
			task := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
			tip := git(t, dir, "rev-parse", item(t, f, "T-1").Branch)
			if how == "no" {
				f.Answer(d.ID, "no", "")
			} else if err := f.SetItemState("T-1", "done"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the folder to go", func() bool { _, err := os.Stat(task); return os.IsNotExist(err) })
			if got := git(t, dir, "rev-parse", item(t, f, "T-1").Branch); got != tip {
				t.Fatalf("branch at %s, want %s", got, tip)
			}
			if git(t, dir, "status", "--porcelain") != "" {
				t.Fatal("the owner's checkout changed")
			}
		})
	}
}

// A task from before T-18 has no folder of its own: it goes on in the
// shared worktree.
func TestAnOldTaskGoesOnInTheSharedWorktree(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: "Add more", Reply: "Added more.", Write: &pitest.Write{Path: "more.txt", Text: "more\n"}},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	cardShown(t, f, "T-1", "merge")
	branch := item(t, f, "T-1").Branch
	f.Close()
	// Make it look like a task of before: no work field, no folder of its own.
	task := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	git(t, dir, "worktree", "remove", "--force", task)
	p := filepath.Join(dir, ".rig-roll", "items", "T-1.json")
	b, _ := os.ReadFile(p)
	var raw map[string]any
	json.Unmarshal(b, &raw)
	delete(raw, "work")
	b, _ = json.Marshal(raw)
	os.WriteFile(p, b, 0o644)
	for _, s := range []string{"analyst", "builder"} {
		os.Remove(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-"+s+"-T-1.json"))
	}
	st := filepath.Join(dir, ".rig-roll", "state.json")
	b, _ = os.ReadFile(st)
	os.WriteFile(st, []byte(strings.ReplaceAll(string(b), `"work": "tasks/T-1"`, `"work": ""`)), 0o644)

	f = open(t, dir)
	if it := item(t, f, "T-1"); it.Work != "" {
		t.Fatalf("work %q", it.Work)
	}
	f.Answer(pending(item(t, f, "T-1")).ID, "other", "Add more.")
	waitFor(t, "a new merge card", func() bool {
		d := pending(item(t, f, "T-1"))
		return d != nil && d.Kind == "merge" && git(t, dir, "ls-tree", "--name-only", branch) != "" && strings.Contains(git(t, dir, "ls-tree", "--name-only", branch), "more.txt")
	})
	work := filepath.Join(dir, ".rig-roll", "work")
	if got := git(t, work, "symbolic-ref", "--short", "HEAD"); got != branch {
		t.Fatalf("the shared worktree is on %q", got)
	}
	if _, err := os.Stat(task); err == nil {
		t.Fatal("an old task got a folder of its own")
	}
}

// Other on the merge card runs the team again on the same branch: the
// folder stays, and one deleted by hand is made again from the branch.
func TestOtherKeepsOrRemakesTheWorktree(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: "Add two", Reply: "Added two.", Write: &pitest.Write{Path: "two.txt", Text: "2\n"}},
		pitest.Rule{Match: "Add three", Reply: "Added three.", Write: &pitest.Write{Path: "three.txt", Text: "3\n"}},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	d := cardShown(t, f, "T-1", "merge")
	task := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	branch := item(t, f, "T-1").Branch
	has := func(name string) bool { return strings.Contains(git(t, dir, "ls-tree", "--name-only", branch), name) }

	f.Answer(d.ID, "other", "Add two.")
	waitFor(t, "a second card", func() bool { n := pending(item(t, f, "T-1")); return n != nil && n.ID != d.ID && n.Kind == "merge" })
	if !has("two.txt") {
		t.Fatal("the second round's work is not on the branch")
	}
	if _, err := os.Stat(filepath.Join(task, "two.txt")); err != nil {
		t.Fatal("the folder was not kept")
	}

	d = pending(item(t, f, "T-1"))
	os.RemoveAll(task)
	f.Answer(d.ID, "other", "Add three.")
	waitFor(t, "a third card", func() bool { n := pending(item(t, f, "T-1")); return n != nil && n.ID != d.ID && n.Kind == "merge" })
	if !has("three.txt") || !has("two.txt") {
		t.Fatal("the third round did not go on from the branch")
	}
	if got := git(t, task, "symbolic-ref", "--short", "HEAD"); got != branch {
		t.Fatalf("remade folder on %q", got)
	}
	if got := cwdOf(t, dir, "test-builder-T-1"); got != real(t, task) {
		t.Fatalf("the builder ran in %s", got)
	}
}

func TestADetachedCheckoutStartsFromItsCommit(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "second")
	git(t, dir, "checkout", "-q", "--detach")
	head := git(t, dir, "rev-parse", "HEAD")
	buildsNewFile(t)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "the build", func() bool { _, ok := f.Item("S-1"); return ok && item(t, f, "S-1").State == "done" })
	c := item(t, f, "T-1")
	task := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	if c.Run.Base != head {
		t.Fatalf("base %q, want %s", c.Run.Base, head)
	}
	if got := git(t, task, "symbolic-ref", "--short", "HEAD"); got != c.Branch {
		t.Fatalf("task folder on %q", got)
	}
	git(t, dir, "merge-base", "--is-ancestor", head, c.Branch)
	if git(t, dir, "rev-parse", "HEAD") != head || git(t, dir, "status", "--porcelain") != "" {
		t.Fatal("the owner's checkout changed")
	}
}

// A folder that cannot be removed is told about in plain words; the merge
// still happens.
func TestAFailedRemovalIsToldAndDoesNotBlock(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	buildsNewFile(t)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	d := cardShown(t, f, "T-1", "merge")
	task := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	git(t, dir, "worktree", "lock", task)
	f.Answer(d.ID, "yes", "")
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	c := item(t, f, "T-1")
	if !strings.HasPrefix(c.Summary, "Merged") {
		t.Fatalf("summary %q", c.Summary)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); err != nil {
		t.Fatal("not merged")
	}
	told := false
	for _, b := range c.Blocks {
		if b.Who == "rig-roll" && strings.Contains(b.Text, "could not remove this task's folder") && strings.Contains(b.Text, "went ahead") && strings.Contains(b.Text, "git worktree remove --force") {
			told = true
		}
	}
	if !told {
		t.Fatal("the owner was not told")
	}
	if _, err := os.Stat(task); err != nil {
		t.Fatal("the locked folder went")
	}

	// At the next start the leftover folder is tidied away.
	f.Close()
	git(t, dir, "worktree", "unlock", task)
	open(t, dir)
	waitFor(t, "the folder and the merged branch to go", func() bool { return !exists(task) && !worktree.BranchExists(dir, c.Branch) })
}

// A member restarted in another task's folder goes back to that task's
// session there, and remembers it.
func TestAMemberResumesItsSessionInTheTasksFolder(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	d1 := cardShown(t, f, "T-1", "merge")
	f.Say("lead", "Make beta", "")
	// Merge cards come one at a time: T-2 waits for T-1's.
	waitFor(t, "T-2 waits for the merge of T-1", func() bool { return item(t, f, "T-2").Summary == "Waiting for the merge of T-1 first." })
	if got := cwdOf(t, dir, "test-builder-T-2"); got != real(t, filepath.Join(dir, ".rig-roll", "tasks", "T-2")) {
		t.Fatalf("T-2's builder ran in %s", got)
	}
	// T-1 is stopped, and its folder goes. (A task in Done is final, so
	// the owner's words start only a stopped one again, T-100.)
	_ = d1
	if err := f.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	t1 := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	waitFor(t, "T-1's folder to go", func() bool { _, err := os.Stat(t1); return os.IsNotExist(err) })

	// The owner asks the builder about T-1: it goes on again in T-1's
	// folder, made again from the branch, in T-1's session.
	b := f.Member("builder")
	waitFor(t, "the builder idle", func() bool { return !b.Busy() })
	if _, err := f.Say("builder", "What did you just do?", "T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the answer", func() bool {
		for _, bl := range item(t, f, "T-1").Blocks {
			if bl.Who == "builder" && strings.Contains(bl.Text, "I last worked on:") {
				return true
			}
		}
		return false
	})
	var answer string
	for _, bl := range item(t, f, "T-1").Blocks {
		if bl.Who == "builder" && strings.Contains(bl.Text, "I last worked on:") {
			answer = bl.Text
		}
	}
	if !strings.Contains(answer, "T-1") || strings.Contains(answer, "T-2") {
		t.Fatalf("the builder lost T-1's session: %q", answer)
	}
	if got := cwdOf(t, dir, "test-builder-T-1"); got != real(t, t1) {
		t.Fatalf("the builder ran in %s, want %s", got, t1)
	}
}

// The conflict fix runs in the task's own folder.
func TestTheConflictFixRunsInTheTasksFolder(t *testing.T) {
	f, dir, _, _, _ := conflictRun(t, linear, []string{"analyst:spec", "builder:implement"}, func(work string) []pitest.Rule {
		return []pitest.Rule{fixes(work)}
	})
	d := secondCard(t, f)
	task := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	if b, _ := os.ReadFile(filepath.Join(task, "README.md")); string(b) != both {
		t.Fatalf("README.md in the task's folder: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".rig-roll", "work", "README.md")); string(b) == both {
		t.Fatal("the fix was made in the shared worktree")
	}
	f.Answer(d.ID, "yes", "")
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	gone(t, task)
}
