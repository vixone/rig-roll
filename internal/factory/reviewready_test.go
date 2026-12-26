package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// T-376: a "ready" verdict drops a check that still waits for its turn; the
// commit is checked before its merge, together with the others that wait.

const (
	mergeFailedBrief = "check before the merge card failed"
	notRunYet        = "rig-roll's check: not run yet on this commit"
)

// countedCheck counts its runs in a file and then asks ok.
func countedCheck(t *testing.T, ok string) (command, count string) {
	t.Helper()
	count = filepath.Join(t.TempDir(), "runs")
	return "echo run >> '" + count + "'; " + ok, count
}

// readyTeam opens a build and review team whose Reviewer says ready.
func readyTeam(t *testing.T, more, ok string, first ...pitest.Rule) (f *Factory, dir, log, count string) {
	t.Helper()
	dir = project(t, buildReview+more, "builder:implement", "reviewer:review")
	log = pitest.Use(t, append(first,
		pitest.Rule{Match: `Stage "review"`, Reply: allMet},
		pitest.Rule{Match: mergeFailedBrief, Reply: "Fixed.", Write: &pitest.Write{Path: "fixed.txt", Text: "f\n"}},
		pitest.Rule{Match: "Is this small?", Reply: threeCriteria},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"}},
	)...)
	f = open(t, dir)
	command, count := countedCheck(t, ok)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	return f, dir, log, count
}

// droppedForMerge waits until T-1 stands in Merging with its merge check in
// line, and holds it to: no check ran, none is left for the review.
func droppedForMerge(t *testing.T, f *Factory, count string) {
	t.Helper()
	waitFor(t, "T-1 in Merging, its check in line", func() bool {
		return item(t, f, "T-1").Lane == LaneMerging && f.checkMu.queued() == 1
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.items["T-1"].Run; !r.Unchecked || r.BriefPending || f.reviewChecks["T-1"] != nil {
		t.Fatalf("unchecked %v, brief pending %v, review check %v", r.Unchecked, r.BriefPending, f.reviewChecks["T-1"])
	}
	if n := runs(count); n != 0 {
		t.Fatalf("the check ran %d times", n)
	}
}

// checkedOnce is the merge card of a task whose only check ran before it.
func checkedOnce(t *testing.T, f *Factory, count string) {
	t.Helper()
	d := cardShown(t, f, "T-1", "merge")
	if d.Check == nil || !d.Check.OK || runs(count) != 1 {
		t.Fatalf("the card's check %+v after %d runs", d.Check, runs(count))
	}
	if item(t, f, "T-1").Run.Unchecked {
		t.Fatal("still unchecked")
	}
}

func TestReadyDropsAWaitingCheck(t *testing.T) {
	f, _, _, count := readyTeam(t, "", "true")
	f.checkMu.Lock(true) // another task's check has the folder
	f.Say("lead", "Make alpha", "")
	droppedForMerge(t, f, count)
	f.checkMu.Unlock()
	checkedOnce(t, f, count)
}

func TestReadyDropsACheckHeldForARestart(t *testing.T) {
	review := pitest.NewGate(t)
	f, _, _, count := readyTeam(t, "", "true", pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready", Until: review.File})
	f.checkMu.Lock(true)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the review", review.Reached)
	f.SetHold(true)
	f.checkMu.Unlock()
	review.Open()
	waitFor(t, "the review's end", func() bool { return len(item(t, f, "T-1").Run.Log) == 2 })
	f.mu.Lock()
	c := f.reviewChecks["T-1"]
	f.mu.Unlock()
	if c != nil || runs(count) != 0 {
		t.Fatalf("a check is left: %v, %d runs", c, runs(count))
	}
	f.SetHold(false)
	checkedOnce(t, f, count)
}

// The report's step and the Lead's judging start no check, also after a
// restart, and the failure before the merge then goes back to the Builder
// with no card.
func TestAnUncheckedTaskSkipsTheReportsCheckAndGoesBackWhenItFails(t *testing.T) {
	report := pitest.NewGate(t)
	f, dir, log, count := readyTeam(t, askTheLead, "test -f fixed.txt",
		pitest.Rule{Match: "Write a short report", Reply: "The report.\n1: met – x\n2: met – x\n3: met – x\nVERDICT: accept", Until: report.File})
	f.checkMu.Lock(true)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the Lead judging", report.Reached)
	if n := promptsOfLead(t, log, notRunYet); n != 1 || runs(count) != 0 {
		t.Fatalf("%d report prompts say the check has not run, %d runs", n, runs(count))
	}
	f.checkMu.Unlock()
	f.Close()

	report.Open()
	f = open(t, dir)
	d := cardShown(t, f, "T-1", "merge")
	if d.Check == nil || !d.Check.OK {
		t.Fatalf("the card's check %+v", d.Check)
	}
	it := item(t, f, "T-1")
	if n := countKind(it, "merge"); n != 1 {
		t.Fatalf("%d merge cards", n)
	}
	if !blockBy(it, "rig-roll", "The check failed before the merge. Sending it back to") {
		t.Fatalf("blocks %+v", it.Blocks)
	}
	if n := promptsWith(t, log, `Stage "build"`, mergeFailedBrief, "exited with 1", "check.txt"); n != 1 {
		t.Fatalf("%d build briefs with the failed check", n)
	}
}

// promptsOfLead counts the Lead's prompts that hold words.
func promptsOfLead(t *testing.T, log, words string) int {
	t.Helper()
	n := 0
	list, _ := promptsOn(t, log, "test-lead")
	for _, p := range list {
		if strings.Contains(p.text, words) {
			n++
		}
	}
	return n
}

// readyBehind holds T-1 at its merge card while T-2 and T-3 are reviewed
// "ready" without a check and wait behind it, then answers the card.
func readyBehind(t *testing.T, beta string) (f *Factory, count string) {
	t.Helper()
	f, dir, _, count := readyTeam(t, "", "! grep -qs red red.txt",
		pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready"},
		pitest.Rule{Match: mergeFailedBrief, Reply: "Fixed.", Write: &pitest.Write{Path: "red.txt", Text: "green\n"}},
		pitest.Rule{Match: "Make beta", Reply: "Built it.", Write: &pitest.Write{Path: "red.txt", Text: beta + "\n"}},
		pitest.Rule{Match: "Make gamma", Reply: "Built it.", Write: &pitest.Write{Path: "gamma.txt", Text: "g\n"}},
	)
	git(t, dir, "checkout", "-q", "-b", "work")
	f.Say("lead", "Make blocker", "")
	first := cardShown(t, f, "T-1", "merge")
	f.checkMu.Lock(true)
	for i, word := range []string{"beta", "gamma"} {
		f.Say("lead", "Make "+word, "")
		id := tid(i + 2)
		waitFor(t, id+" waiting behind T-1", func() bool {
			it := item(t, f, id)
			return it.Run != nil && it.Run.Unchecked && it.Summary == "Waiting for the merge of T-1 first."
		})
	}
	if err := os.Remove(count); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := f.Answer(first.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the shared check in line", func() bool { return f.checkMu.queued() == 1 })
	f.checkMu.Unlock()
	return f, count
}

func TestTwoUncheckedTasksShareOneCheck(t *testing.T) {
	f, count := readyBehind(t, "fine")
	cardShown(t, f, "T-2", "merge")
	waitFor(t, "T-3's shared result", func() bool { return item(t, f, "T-3").Check != nil })
	if d := lastKind(item(t, f, "T-2"), "merge"); d.Check == nil || !d.Check.OK || len(d.Check.Together) != 2 || runs(count) != 1 {
		t.Fatalf("the card's check %+v after %d runs", d.Check, runs(count))
	}
}

// A shared check fails: the failing task goes back to its Builder without a
// card, and the one behind it goes on.
func TestAnUncheckedTaskGoesBackAfterARedSharedCheck(t *testing.T) {
	f, _ := readyBehind(t, "red")
	d := cardShown(t, f, "T-3", "merge")
	if d.Check == nil || !d.Check.OK {
		t.Fatalf("T-3's check %+v", d.Check)
	}
	waitFor(t, "T-2 sent back", func() bool {
		return blockBy(item(t, f, "T-2"), "rig-roll", "The check failed before the merge. Sending it back to")
	})
	if n := countKind(item(t, f, "T-2"), "merge"); n != 0 {
		t.Fatalf("T-2 has %d merge cards before its fix", n)
	}
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if c := cardShown(t, f, "T-2", "merge").Check; c == nil || !c.OK {
		t.Fatalf("T-2's check %+v", c)
	}
}

// The pieces of a goal and a handed task wait for their review's check, as
// before.
func TestAGoalPieceAndAHandedTaskKeepTheirReviewCheck(t *testing.T) {
	f := &Factory{}
	task := &Item{ID: "T-2", Run: &Run{}}
	piece := &Item{ID: "T-3", Run: &Run{}, Goal: &Goal{}, Branch: "rig-roll/T-3"}
	handed := &Item{ID: "T-4", Run: &Run{}, Origin: &Origin{Handed: true}}
	for _, c := range []struct {
		it          *Item
		reply, want string
	}{
		{task, "VERDICT: ready", "ready"},
		{task, "VERDICT: changes needed", "changes needed"},
		{task, "Looks right.", ""},
		{piece, "VERDICT: ready", ""},
		{piece, "VERDICT: changes needed", "changes needed"},
		{handed, "VERDICT: ready", ""},
	} {
		if got := f.dropsOn(c.it, "review", c.reply); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.it.ID, c.reply, got, c.want)
		}
	}
}
