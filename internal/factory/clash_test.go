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
	log := pitest.Use(t,
		pitest.Rule{Match: clashBrief, Reply: "README.md: kept both lines.", Write: &pitest.Write{Path: "README.md", Text: both}},
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: change the readme."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", DelayMs: 800, Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
		pitest.Rule{Match: "Write a short report", Reply: "Changed the readme."},
	)
	f := open(t, dir)
	off := false
	f.PatchConfig(ConfigPatch{Route: &off})
	f.Say("lead", "Change the readme", "")
	waitFor(t, "the build", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	// Another task is merged meanwhile and changes the same line.
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("from the owner\n"), 0o644)
	git(t, dir, "commit", "-q", "-am", "owner")
	head := git(t, dir, "rev-parse", "HEAD")
	d := mergeCard(t, f, "T-1")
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
	if mergeCards(c) != 1 || c.Run.Fixes != 1 {
		t.Fatalf("cards %d, fixes %d", mergeCards(c), c.Run.Fixes)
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
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: change the readme."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", DelayMs: 800, Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
		pitest.Rule{Match: "Write a short report", Reply: "Changed the readme."},
	)
	f := open(t, dir)
	off := false
	f.PatchConfig(ConfigPatch{Route: &off})
	f.Say("lead", "Change the readme", "")
	waitFor(t, "the build", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	os.WriteFile(filepath.Join(dir, "other.txt"), []byte("other\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "other")
	mergeCard(t, f, "T-1")
	c := item(t, f, "T-1")
	if lastClash(c) != "" || c.Run.Fixes != 0 || count(t, log, "Fix the merge conflict") != 0 {
		t.Fatalf("a clash was raised: %q", lastClash(c))
	}
}

// Two open tasks that change the same file: the Lead and the task are told
// once, and each brief lists the files the other open tasks change.
func TestTwoOpenTasksOnTheSameFileAreNamed(t *testing.T) {
	a, b := task71("T-1", "work"), task71("T-2", "work")
	f := handMade(t, a, b)
	base := strings.TrimSpace(git(t, f.Project, "rev-parse", "--abbrev-ref", "HEAD"))
	for _, it := range []*Item{a, b} {
		it.Branch = "rig-roll/" + it.ID
		it.Run.Base = base
		git(t, f.Project, "branch", it.Branch)
		w := filepath.Join(t.TempDir(), it.ID)
		git(t, f.Project, "worktree", "add", "-q", w, it.Branch)
		os.WriteFile(filepath.Join(w, "README.md"), []byte(it.ID+"\n"), 0o644)
		git(t, w, "commit", "-q", "-am", it.ID)
	}
	f.mu.Lock()
	brief := f.sideBySide(a)
	f.clashWarning(b)
	f.clashWarning(b)
	f.mu.Unlock()
	if !strings.Contains(brief, "## Side by side") || !strings.Contains(brief, "- T-2 changes README.md") {
		t.Fatalf("brief:\n%s", brief)
	}
	want := "T-2 and T-1 both change README.md."
	n := 0
	for _, bl := range item(t, f, "T-2").Blocks {
		if strings.HasPrefix(bl.Text, want) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d warnings on T-2", n)
	}
	waitFor(t, "the Lead told", func() bool {
		for _, e := range f.Since(0) {
			if e.Kind == "note" && strings.HasPrefix(e.Text, want) {
				return true
			}
		}
		return false
	})
}
