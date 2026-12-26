package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// T-375: a "changes needed" verdict drops a check that still waits for its
// turn; a running one is waited for.

// sentBack opens a team whose review goes back to build on "changes needed".
// The check counts its runs in a file. review is the first review's rule;
// the second build waits at the returned gate, the second review is ready.
func sentBack(t *testing.T, review pitest.Rule) (f *Factory, log, runs string, build pitest.Gate) {
	t.Helper()
	dir := project(t, verdictWays, "builder:implement", "reviewer:review")
	build = pitest.NewGate(t)
	review.Match, review.Reply = `Stage "review"`, "MISSINGTEST\nVERDICT: changes needed"
	log = pitest.Use(t,
		pitest.Rule{Match: "BUILDFIXED", Reply: "VERDICT: ready"},
		review,
		pitest.Rule{Match: "MISSINGTEST", Reply: "BUILDFIXED", Until: build.File},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"}},
	)
	f = open(t, dir)
	runs = filepath.Join(t.TempDir(), "runs")
	command := "echo run >> '" + runs + "'"
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	return f, log, runs, build
}

// noCheckLeft waits until nothing waits for the dropped check, and holds the
// page to saying none.
func noCheckLeft(t *testing.T, f *Factory, runs string) {
	t.Helper()
	waitFor(t, "the dropped check to leave", func() bool {
		return f.checkMu.queued() == 0 && f.checkJobs.Load() == 0 && atWorkOn(f, "T-1").Check == ""
	})
	for _, c := range f.Board().Tasks {
		if c.ID == "T-1" && c.Check != "" {
			t.Fatalf("the board's card %+v", c)
		}
	}
	if _, err := os.Stat(runs); err == nil {
		t.Fatal("the dropped check ran")
	}
}

// ranOnce ends the task and holds it to one check run, the second review's.
func ranOnce(t *testing.T, f *Factory, runs string) {
	t.Helper()
	d := cardShown(t, f, "T-1", "merge")
	if d.Check == nil || !d.Check.OK {
		t.Fatalf("the card's check %+v", d.Check)
	}
	if b, _ := os.ReadFile(runs); strings.Count(string(b), "run") != 1 {
		t.Fatalf("the check ran: %q", b)
	}
}

// The task goes back while another check keeps the folder; the dropped check
// never runs, and the unchanged commit gets a new one at its next review.
func TestChangesNeededDropsAWaitingCheck(t *testing.T) {
	f, log, runs, build := sentBack(t, pitest.Rule{})
	f.checkMu.Lock(true) // another task's check has the folder
	held := true
	defer func() {
		if held {
			f.checkMu.Unlock()
		}
	}()
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the build again", build.Reached)
	if n := promptsWith(t, log, `Stage "build"`, "MISSINGTEST"); n != 1 {
		t.Fatalf("%d build briefs with the review", n)
	}
	noCheckLeft(t, f, runs)
	f.checkMu.Unlock()
	held = false
	noCheckLeft(t, f, runs)
	build.Open()
	ranOnce(t, f, runs)
}

// A check that waits for a restart is dropped too.
func TestChangesNeededDropsACheckHeldForARestart(t *testing.T) {
	review := pitest.NewGate(t)
	f, log, runs, build := sentBack(t, pitest.Rule{Until: review.File})
	f.checkMu.Lock(true)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the review", review.Reached)
	f.SetHold(true)
	f.checkMu.Unlock()
	waitFor(t, "the check held by the restart", func() bool {
		f.checkMu.mu.Lock()
		defer f.checkMu.mu.Unlock()
		return f.checkMu.waiting == 0 && !f.checkMu.busy
	})
	review.Open()
	waitFor(t, "the review's end", func() bool { return len(item(t, f, "T-1").Run.Log) == 2 })
	noCheckLeft(t, f, runs)
	f.SetHold(false)
	waitFor(t, "the build again", build.Reached)
	if n := promptsWith(t, log, `Stage "build"`, "MISSINGTEST"); n != 1 {
		t.Fatalf("%d build briefs with the review", n)
	}
	build.Open()
	ranOnce(t, f, runs)
}

// A running check is waited for: its failure gives the review again, and the
// Builder gets both in one round.
func TestChangesNeededWaitsForARunningCheck(t *testing.T) {
	dir := project(t, verdictWays, "builder:implement", "reviewer:review")
	review, build := pitest.NewGate(t), pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "BOTHFOUND", Reply: "Fixed.", Until: build.File},
		pitest.Rule{Match: "FAILED with exit code", Reply: "BOTHFOUND\nVERDICT: changes needed"},
		pitest.Rule{Match: notDone, Reply: "VERDICT: changes needed", Until: review.File},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"}},
	)
	f := open(t, dir)
	gate, command := codeCheck(t)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the check's command", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.checkStop["T-1"] != nil
	})
	review.Open()
	waitFor(t, "the held verdict", func() bool { return item(t, f, "T-1").Summary == verdictHeld })
	if n := briefs(t, log, "build"); n != 1 {
		t.Fatalf("%d build briefs before the check ended", n)
	}
	openCheck(t, gate, "1")
	waitFor(t, "the build again", build.Reached)
	if n := promptsWith(t, log, `Stage "build"`, "BOTHFOUND"); n != 1 || briefs(t, log, "review") != 2 {
		t.Fatalf("%d build briefs with both, %d review briefs", n, briefs(t, log, "review"))
	}
}
