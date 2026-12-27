package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// What the Builder's brief says when the check before the merge card fails
// only with the newer base.
const mergedBrief = "failed with work merged meanwhile"

// cardUp waits for the task's open merge card.
func cardUp(t *testing.T, f *Factory, id string) *Decision {
	t.Helper()
	waitFor(t, "merge card on "+id, func() bool { d := pending(item(t, f, id)); return d != nil && d.Kind == "merge" })
	return pending(item(t, f, id))
}

// loggedCheck passes when cond does, and notes each run's commit.
func loggedCheck(t *testing.T, cond string) (command string, ran func() []string) {
	log := filepath.Join(t.TempDir(), "ran")
	return "git rev-parse HEAD >> '" + log + "'; " + cond, func() []string {
		b, _ := os.ReadFile(log)
		return strings.Fields(string(b))
	}
}

func ownerAdds(t *testing.T, dir, file, text string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", file)
	git(t, dir, "commit", "-q", "-m", "owner: "+file)
	return git(t, dir, "rev-parse", "HEAD")
}

func mergedBlocks(it *Item, words string) int {
	n := 0
	for _, b := range it.Blocks {
		if strings.Contains(b.Text, words) {
			n++
		}
	}
	return n
}

// mergedBuild runs one task whose build waits at the gate, with the check set.
func mergedBuild(t *testing.T, command string, write pitest.Write) (f *Factory, dir string, gate pitest.Gate) {
	t.Helper()
	dir = project(t, buildOnly, "builder:implement")
	gate = pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: gate.File, Write: &write})
	f = open(t, dir)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Build it", "")
	waitFor(t, "the build", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	return f, dir, gate
}

// The check before the merge card holds the newest base, also when the base
// changed only files the task does not touch.
func TestTheMergeCheckHoldsTheNewestBase(t *testing.T) {
	command, ran := loggedCheck(t, "test -f other.txt")
	f, dir, gate := mergedBuild(t, command, pitest.Write{Path: "new.txt", Text: "new\n"})
	head := ownerAdds(t, dir, "other.txt", "other\n")
	gate.Open()
	d := cardUp(t, f, "T-1")
	if d.Check == nil || !d.Check.OK || !worktree.Contains(dir, d.Check.Commit, head) {
		t.Fatalf("check %+v does not hold %s", d.Check, head)
	}
	if n := len(ran()); n != 1 {
		t.Fatalf("%d checks", n)
	}
}

// A task that fails without the base too gets a card with the failed check:
// the failure did not come with the merged work.
func TestATaskThatFailsByItselfGetsACard(t *testing.T) {
	command, ran := loggedCheck(t, "test ! -f red.txt")
	f, dir, gate := mergedBuild(t, command, pitest.Write{Path: "red.txt", Text: "red\n"})
	ownerAdds(t, dir, "other.txt", "other\n")
	gate.Open()
	d := cardUp(t, f, "T-1")
	it := item(t, f, "T-1")
	if d.Check == nil || d.Check.OK || mergedBlocks(it, mergedBrief) != 0 || it.Run.Lacked != nil {
		t.Fatalf("check %+v, blocks %d, lacked %+v", d.Check, mergedBlocks(it, mergedBrief), it.Run.Lacked)
	}
	// The merged branch twice (a failure is run again), then without main
	// twice.
	if got := ran(); len(got) != 4 || got[0] == got[2] {
		t.Fatalf("checks on %v", got)
	}
}

// A base that is broken by itself sends the task back once. A Builder that
// cannot mend it gets the card with the failed check: no circles.
func TestABrokenBaseDoesNotSendTheTaskRoundInCircles(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	gate := pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: mergedBrief, Reply: "main is broken, I cannot mend it."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: gate.File, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	command := "test ! -f red.txt"
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Build it", "")
	waitFor(t, "the build", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	ownerAdds(t, dir, "red.txt", "red\n")
	gate.Open()
	d := cardUp(t, f, "T-1")
	if n := mergedBlocks(item(t, f, "T-1"), mergedBrief); d.Check == nil || d.Check.OK || n != 1 {
		t.Fatalf("check %+v, sent back %d times", d.Check, n)
	}
}

// A base that cannot be merged in and cannot be sent back is said on the card.
func TestAnUncheckedBaseIsSaidOnTheCard(t *testing.T) {
	f, dir, gate := mergedBuild(t, "true", pitest.Write{Path: "README.md", Text: "from the team\n"})
	f.mu.Lock()
	f.items["T-1"].Run.Fixes = conflictRounds
	f.mu.Unlock()
	ownerAdds(t, dir, "README.md", "from the owner\n")
	gate.Open()
	d := cardUp(t, f, "T-1")
	for _, e := range d.Evidence {
		if strings.HasPrefix(e, "Warning: the check did not run with the newest ") {
			return
		}
	}
	t.Fatalf("no warning: %v", d.Evidence)
}

// Two tasks change different files and break the check only together: the one
// merged second goes back to its Builder and gets no passed card. With no
// earlier check of its own, rig-roll runs one on the branch without the base.
func TestABreakWithMergedWorkGoesBackToTheBuilder(t *testing.T) {
	fix := pitest.NewGate(t)
	f, dir := waitingMerges(t, []string{"beta"}, map[string][2]string{"beta": {"beta.txt", "b\n"}},
		pitest.Rule{Match: mergedBrief, Reply: "Fixed.", Until: fix.File, Write: &pitest.Write{Path: "fixed.txt", Text: "f\n"}})
	command, ran := loggedCheck(t, "test ! -f blocker.txt || test ! -f beta.txt || test -f fixed.txt")
	startChecks(t, f, command, false)
	waitFor(t, "T-2 back at its Builder", func() bool {
		return mergedBlocks(item(t, f, "T-2"), mergedBrief) == 1 && f.BusyWith()["builder-1"] == "T-2"
	})
	it := item(t, f, "T-2")
	if countKind(it, "merge") != 0 || it.Run.Fixes != 0 {
		t.Fatalf("cards %d, fixes %d", countKind(it, "merge"), it.Run.Fixes)
	}
	// The merged branch twice (a failure is run again), then without main.
	got := ran()
	if len(got) != 3 || got[0] != got[1] || got[2] != git(t, dir, "rev-parse", got[0]+"^1") {
		t.Fatalf("checks on %v", got)
	}
	out, err := os.ReadFile(filepath.Join(f.convDir("T-2"), "check.txt"))
	if err != nil || !strings.Contains(string(out), "FAILED") {
		t.Fatalf("check.txt is not the failed run's: %v %s", err, out)
	}
	fix.Open()
	if d := cardUp(t, f, "T-2"); d.Check == nil || !d.Check.OK {
		t.Fatalf("check after the fix %+v", d.Check)
	}
}

// The check a task passed before (for its review) says it passes without the
// base, so no run is spent on that.
func TestAnEarlierPassStandsForTheTaskWithoutTheBase(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	git(t, dir, "checkout", "-q", "-b", "work")
	fix := pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: mergedBrief, Reply: "Fixed.", Until: fix.File, Write: &pitest.Write{Path: "fixed.txt", Text: "f\n"}},
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: add a file."},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
		pitest.Rule{Match: "Write a short report", Reply: "Added it."},
		pitest.Rule{Match: "Make blocker", Reply: "Built it.", Write: &pitest.Write{Path: "blocker.txt", Text: "b\n"}},
		pitest.Rule{Match: "Make beta", Reply: "Built it.", Write: &pitest.Write{Path: "beta.txt", Text: "b\n"}},
	)
	f := open(t, dir)
	off := false
	f.PatchConfig(ConfigPatch{Route: &off})
	f.Say("lead", "Make blocker", "")
	first := cardUp(t, f, "T-1")
	command, ran := loggedCheck(t, "test ! -f blocker.txt || test ! -f beta.txt || test -f fixed.txt")
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make beta", "")
	waitFor(t, "T-2 waiting behind T-1", func() bool {
		it := item(t, f, "T-2")
		return it.Run != nil && it.Run.Step == "merge" && it.Summary == "Waiting for the merge of T-1 first."
	})
	if err := f.Answer(first.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "T-2 back at its Builder", func() bool { return mergedBlocks(item(t, f, "T-2"), mergedBrief) == 1 })
	fix.Open()
	if d := cardUp(t, f, "T-2"); d.Check == nil || !d.Check.OK {
		t.Fatalf("check after the fix %+v", d.Check)
	}
	// The review's pass, the merged branch twice, the review after the fix.
	got := ran()
	if len(got) != 4 || got[1] != got[2] || got[0] != git(t, dir, "rev-parse", got[1]+"^1") {
		t.Fatalf("checks on %v", got)
	}
}

// Two tasks waiting together: the shared check fails, each goes on alone, and
// the second is found to fail only with the first, once.
func TestABreakFoundByTheSharedCheckGoesBackOnce(t *testing.T) {
	fix := pitest.NewGate(t)
	f, _ := waitingMerges(t, []string{"alpha", "beta"}, map[string][2]string{"alpha": {"alpha.txt", "a\n"}, "beta": {"beta.txt", "b\n"}},
		pitest.Rule{Match: mergedBrief, Reply: "Fixed.", Until: fix.File, Write: &pitest.Write{Path: "fixed.txt", Text: "f\n"}})
	startChecks(t, f, "test ! -f alpha.txt || test ! -f beta.txt || test -f fixed.txt", true)
	waitFor(t, "T-3 back at its Builder", func() bool {
		return mergedBlocks(item(t, f, "T-3"), mergedBrief) == 1 && f.BusyWith()["builder-1"] == "T-3"
	})
	if n := countKind(item(t, f, "T-3"), "merge"); n != 0 {
		t.Fatalf("T-3 has %d merge cards", n)
	}
	fix.Open()
	waitFor(t, "T-2 and T-3 merged", merged(t, f, "T-2", "T-3"))
	if n := mergedBlocks(item(t, f, "T-3"), mergedBrief); n != 1 {
		t.Fatalf("T-3 sent back %d times", n)
	}
}

// A clash already solved does not keep the newer base out of the check.
func TestTheNewestBaseIsCheckedAfterASolvedClash(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	review, again := pitest.NewGate(t), pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: fixBrief, Reply: "README.md: kept both lines.", Write: &pitest.Write{Path: "README.md", Text: both}},
		pitest.Rule{Match: reviewBrief, Reply: "Fine.\nVERDICT: ready", Until: again.File},
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: change the readme."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready", Until: review.File},
		pitest.Rule{Match: "Write a short report", Reply: "Changed the readme."},
	)
	f := open(t, dir)
	off, check := false, "grep -q team README.md"
	f.PatchConfig(ConfigPatch{Route: &off, Check: &check})
	f.Say("lead", "Change the readme", "")
	waitFor(t, "the review", func() bool { return count(t, log, `Stage \"review\"`) == 1 })
	ownerAdds(t, dir, "README.md", "from the owner\n")
	review.Open()
	waitFor(t, "the review of the resolution", func() bool { return count(t, log, reviewBrief) == 1 })
	head := ownerAdds(t, dir, "other.txt", "other\n")
	again.Open()
	d := cardUp(t, f, "T-1")
	if d.Check == nil || !d.Check.OK || !worktree.Contains(dir, d.Check.Commit, head) {
		t.Fatalf("check %+v does not hold %s", d.Check, head)
	}
}

// With the base unmoved since the check for the review, the merge card takes
// that result: no second run.
func TestAnUnmovedBaseRunsNoSecondCheck(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t,
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: add a file."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
		pitest.Rule{Match: "Write a short report", Reply: "Added it."},
	)
	f := open(t, dir)
	off := false
	command, ran := loggedCheck(t, "true")
	if err := f.PatchConfig(ConfigPatch{Route: &off, Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Add a file", "")
	d := cardUp(t, f, "T-1")
	if d.Check == nil || !d.Check.OK || len(ran()) != 1 {
		t.Fatalf("check %+v, ran on %v", d.Check, ran())
	}
}

// A base that clashes again after a solved clash, and then stays unsolved,
// ends at a card with a warning after the tries of a clash: no loop.
func TestAnUnsolvedClashAfterASolvedOneEndsAtACard(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	review, again := pitest.NewGate(t), pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: fixBrief, Once: true, Reply: "README.md: kept both lines.", Write: &pitest.Write{Path: "README.md", Text: both}},
		pitest.Rule{Match: fixBrief, Reply: "I cannot resolve it."},
		pitest.Rule{Match: reviewBrief, Reply: "Fine.\nVERDICT: ready", Until: again.File},
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: change the readme."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready", Until: review.File},
		pitest.Rule{Match: "Write a short report", Reply: "Changed the readme."},
	)
	f := open(t, dir)
	off, check := false, "true"
	f.PatchConfig(ConfigPatch{Route: &off, Check: &check})
	f.Say("lead", "Change the readme", "")
	waitFor(t, "the review", func() bool { return count(t, log, `Stage \"review\"`) == 1 })
	ownerAdds(t, dir, "README.md", "from the owner\n")
	review.Open()
	waitFor(t, "the review of the resolution", func() bool { return count(t, log, reviewBrief) == 1 })
	ownerAdds(t, dir, "README.md", "from the owner, again\n")
	again.Open()
	d := cardUp(t, f, "T-1")
	warned := false
	for _, e := range d.Evidence {
		warned = warned || strings.HasPrefix(e, "Warning: the merge conflict with ")
	}
	// The one that solved it, then the newer clash and its two tries.
	if n := count(t, log, fixBrief); !warned || n != 2+conflictRounds {
		t.Fatalf("%d fix briefs, card %v", n, d.Evidence)
	}
}
