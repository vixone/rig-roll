package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

const clashBrief = "Before the review, rig-roll found that main changed files this task changes too"

// Work merged meanwhile that changes the task's files is merged into the
// task's branch before the review; its conflict goes back to the Builder,
// then the review goes on as planned, and the owner's only merge card says
// nothing of a clash (T-71, (f)).
func TestAClashBeforeTheReviewGoesBackToTheBuilder(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	build := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: clashBrief, Reply: "README.md: kept both lines.", Write: &pitest.Write{Path: "README.md", Text: both}},
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: change the readme."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", Until: build.File, Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
		pitest.Rule{Match: "Write a short report", Reply: "Changed the readme."},
	)
	f := open(t, dir)
	f.PatchConfig(ConfigPatch{Route: ptr(false)})
	f.Say("lead", "Change the readme", "")
	waitFor(t, "the build", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	// Another task is merged meanwhile and changes the same line.
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("from the owner\n"), 0o644)
	git(t, dir, "commit", "-q", "-am", "owner")
	head := git(t, dir, "rev-parse", "HEAD")
	build.Open()
	d := cardShown(t, f, "T-1", "merge")
	unchanged(t, dir, head)
	c := item(t, f, "T-1")
	if n := count(t, log, clashBrief); n != 1 {
		t.Fatalf("%d clash briefs", n)
	}
	if line := lastClash(c); !strings.Contains(line, "Sending it back to Builder to resolve before the review") || !strings.Contains(line, "README.md") {
		t.Fatalf("clash line %q", line)
	}
	if count(t, log, reviewBrief) != 0 || count(t, log, "Before this review, main changed the same files") != 1 {
		t.Fatal("the review was not the planned one, with the clash named")
	}
	if countKind(c, "merge") != 1 || c.Run.Fixes != 1 {
		t.Fatalf("cards %d, fixes %d", countKind(c, "merge"), c.Run.Fixes)
	}
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
	if b, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(b) != both {
		t.Fatalf("README.md after the merge: %q", b)
	}
}

// Work merged meanwhile that changes other files does nothing early.
func TestNoClashWhenOtherFilesChanged(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	build := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: change the readme."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", Until: build.File, Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
		pitest.Rule{Match: "Write a short report", Reply: "Changed the readme."},
	)
	f := open(t, dir)
	f.PatchConfig(ConfigPatch{Route: ptr(false)})
	f.Say("lead", "Change the readme", "")
	waitFor(t, "the build", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	os.WriteFile(filepath.Join(dir, "other.txt"), []byte("other\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "other")
	build.Open()
	cardShown(t, f, "T-1", "merge")
	c := item(t, f, "T-1")
	if lastClash(c) != "" || c.Run.Fixes != 0 || count(t, log, "Fix the merge conflict") != 0 {
		t.Fatalf("a clash was raised: %q", lastClash(c))
	}
}

// taskBranch gives a hand-made task its branch off the project's and a
// worktree for it, and returns the worktree.
func taskBranch(t *testing.T, f *Factory, it *Item) string {
	t.Helper()
	it.Branch = "rig-roll/" + it.ID
	it.Run.Base = strings.TrimSpace(git(t, f.Project, "rev-parse", "--abbrev-ref", "HEAD"))
	git(t, f.Project, "branch", it.Branch)
	w := filepath.Join(t.TempDir(), it.ID)
	git(t, f.Project, "worktree", "add", "-q", w, it.Branch)
	return w
}

// One clash note per pair of tasks (T-131): the pair in the other order
// says nothing, a new shared file gives one more note naming only it, and
// a restart repeats none, as the pairs told are saved.
func TestOneClashNotePerPairOfTasks(t *testing.T) {
	a, b := task71("T-1", "work"), task71("T-2", "work")
	f := handMade(t, a, b)
	work := map[string]string{}
	edit := func(it *Item, file string) {
		os.WriteFile(filepath.Join(work[it.ID], file), []byte(it.ID+"\n"), 0o644)
		git(t, work[it.ID], "add", "-A")
		git(t, work[it.ID], "commit", "-q", "-m", it.ID)
	}
	for _, it := range []*Item{a, b} {
		work[it.ID] = taskBranch(t, f, it)
		edit(it, "README.md")
	}
	// The notes on the two tasks, the pair's first one first.
	notes := func() []string {
		var out []string
		for _, it := range []*Item{b, a} {
			for _, bl := range it.Blocks {
				if strings.Contains(bl.Text, " both change ") {
					out = append(out, bl.Text)
				}
			}
		}
		return out
	}
	warn := func(f *Factory, it *Item) {
		f.mu.Lock()
		f.clashWarning(it)
		f.mu.Unlock()
	}
	// Each brief lists the files the other open tasks change.
	f.mu.Lock()
	brief := f.sideBySide(a)
	f.mu.Unlock()
	if !strings.Contains(brief, "## Side by side") || !strings.Contains(brief, "- T-2 changes README.md") {
		t.Fatalf("brief:\n%s", brief)
	}

	warn(f, b)
	warn(f, a) // the same pair in the other order
	warn(f, b)
	if n := notes(); len(n) != 1 || !strings.HasPrefix(n[0], "T-2 and T-1 both change README.md.") {
		t.Fatalf("notes after one shared file: %q", n)
	}

	edit(a, "go.mod")
	edit(b, "go.mod")
	warn(f, a)
	warn(f, b)
	n := notes()
	if len(n) != 2 || !strings.HasPrefix(n[1], "T-1 and T-2 both change go.mod.") {
		t.Fatalf("notes after a new shared file: %q", n)
	}

	// A restart: the pairs told come back from state.json.
	f.Close()
	g := open(t, f.Project)
	g.mu.Lock()
	g.items[a.ID], g.items[b.ID] = a, b
	if got := g.st.Clashes["T-1 T-2"]; strings.Join(got, ",") != "README.md,go.mod" {
		g.mu.Unlock()
		t.Fatalf("saved pairs: %v", g.st.Clashes)
	}
	g.mu.Unlock()
	t.Cleanup(func() {
		g.mu.Lock()
		delete(g.items, a.ID)
		delete(g.items, b.ID)
		g.mu.Unlock()
	})
	warn(g, a)
	warn(g, b)
	if now := notes(); len(now) != len(n) {
		t.Fatalf("notes repeated after a restart: %q", now)
	}

	// A task that is no longer open lets its pairs go.
	g.mu.Lock()
	b.State = "done"
	g.forgetClashes()
	left := len(g.st.Clashes)
	g.mu.Unlock()
	if left != 0 {
		t.Fatalf("pairs kept for a closed task: %v", g.st.Clashes)
	}
}
