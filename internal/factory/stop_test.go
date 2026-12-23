package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func queued(f *Factory, id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inLine(f.items[id])
}

func running(f *Factory) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.active, " ")
}

func starts(it *Item, id string) int {
	n := 0
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" && strings.HasPrefix(b.Text, "Started "+id) {
			n++
		}
	}
	return n
}

// Stopping a queued task takes it out of the line for good.
func TestStopQueuedTask(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "understand" of the blueprint, recorded as F-1.`, Reply: "never", DelayMs: 60000, Once: true})
	f := open(t, dir)
	f.Say("lead", "First", "")
	waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
	f.Say("lead", "Second", "")
	if it := item(t, f, "T-2"); it.Active != "queued" {
		t.Fatalf("T-2 active %q", it.Active)
	}
	if it := item(t, f, "T-1"); it.Active != "running" {
		t.Fatalf("T-1 active %q", it.Active)
	}
	if err := f.SetItemState("T-2", "done"); err != nil {
		t.Fatal(err)
	}
	c := item(t, f, "T-2")
	if queued(f, "T-2") || c.State != "done" || c.Run.Paused != "stopped" || c.Summary != "Stopped by you." || c.Active != "" {
		t.Fatalf("T-2 after stop: queued %v %+v", queued(f, "T-2"), c)
	}
	if !hasBlock(c, "Stopped by you.") {
		t.Fatal("no rig-roll line says who stopped it")
	}
	if c.Ended != EndStopped {
		t.Fatalf("a stopped task ended %q", c.Ended)
	}
	f.Stop("analyst")
}

// Stopping the running task ends the member's turn and starts the next one;
// Reopen puts it back in line at the stage it stopped at.
func TestStopRunningTaskAndReopen(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "has now reopened it", Reply: "Went on."}, pitest.Rule{Match: `Stage "understand" of the blueprint, recorded as F-1.`, Reply: "never", DelayMs: 60000, Once: true})
	f := open(t, dir)
	f.Say("lead", "First", "")
	waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
	f.Say("lead", "Second", "")
	if err := f.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "T-2 runs", func() bool { return running(f) == "T-2" || item(t, f, "T-2").State == "done" })
	waitFor(t, "T-2 done", func() bool { return item(t, f, "T-2").State == "done" })
	c := item(t, f, "T-1")
	if c.State != "done" || c.Run.Paused != "stopped" || c.Summary != "Stopped by you." || c.Run.Stage != "understand" || c.Run.Step != "work" {
		t.Fatalf("T-1 after stop: %+v %+v", c, c.Run)
	}
	if fi := item(t, f, "F-1"); fi.Summary != "Stopped." {
		t.Fatalf("F-1 %q", fi.Summary)
	}
	if git(t, dir, "rev-parse", "--verify", c.Branch) == "" {
		t.Fatal("the branch is gone")
	}
	if err := f.SetItemState("T-1", "open"); err != nil {
		t.Fatal(err)
	}
	if c := item(t, f, "T-1"); c.State == "done" || c.Run.Paused != "" {
		t.Fatalf("T-1 after reopen: %+v", c)
	}
	waitFor(t, "T-1 done", func() bool { return item(t, f, "T-1").State == "done" })
	c = item(t, f, "T-1")
	if c.Run.Step != "done" || starts(c, "T-1") != 1 {
		t.Fatalf("T-1 did not resume: step %q, %d starts", c.Run.Step, starts(c, "T-1"))
	}
}

// A message about a stopped task resumes it; it does not start over.
func TestMessageResumesStoppedTask(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "understand" of the blueprint, recorded as F-1.`, Reply: "never", DelayMs: 60000, Once: true})
	f := open(t, dir)
	f.Say("lead", "Long job", "")
	waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
	f.SetItemState("T-1", "done")
	waitFor(t, "engine let go", func() bool { return running(f) == "" })
	pitest.Use(t) // the stop took its folder, so a new Pi goes on
	if _, err := f.Say("lead", "Go on after all", "T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "done", func() bool { c := item(t, f, "T-1"); return c.State == "done" && c.Run.Step == "done" })
	if c := item(t, f, "T-1"); starts(c, "T-1") != 1 {
		t.Fatalf("the task started over: %d starts", starts(c, "T-1"))
	}
}

// The Lead stops a task with task_stop; no other member may.
func TestLeadStopsTask(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "understand" of the blueprint, recorded as F-1.`, Reply: "never", DelayMs: 60000, Once: true})
	f := open(t, dir)
	f.Say("lead", "Long job", "")
	waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
	if _, err := f.StopTask("builder", "T-1", "no"); err == nil || err.Error() != "Only the Lead can stop tasks." {
		t.Fatalf("builder's stop: %v", err)
	}
	if _, err := f.StopTask("lead", "T-9", ""); err == nil {
		t.Fatal("stopped a task that does not exist")
	}
	if _, err := f.StopTask("lead", "F-1", ""); err == nil {
		t.Fatal("stopped a work item")
	}
	out, err := f.StopTask("lead", "T-1", "the owner changed their mind")
	if err != nil || out != "Stopped T-1. Its branch is kept." {
		t.Fatalf("%q %v", out, err)
	}
	waitFor(t, "analyst stopped", func() bool { return !f.Member("analyst").Busy() && running(f) == "" })
	if c := item(t, f, "T-1"); c.Summary != "Stopped by the Lead: the owner changed their mind." || c.State != "done" {
		t.Fatalf("T-1 %+v", c)
	}
	if _, err := f.StopTask("lead", "T-1", ""); err == nil || err.Error() != "T-1 is already finished." {
		t.Fatalf("second stop: %v", err)
	}
}

// A card on a stopped task is closed unanswered and no longer waits on the
// owner; Reopen asks again.
func TestStopClosesPendingCard(t *testing.T) {
	dir := project(t, gated, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "The blueprint has a gate here", Reply: "QUESTION: Go?\nASK: yes"})
	f := open(t, dir)
	f.Say("lead", "Do the thing", "")
	waitFor(t, "gate card", func() bool { return pending(item(t, f, "T-1")) != nil })
	first := pending(item(t, f, "T-1"))
	if err := f.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	c := item(t, f, "T-1")
	if pending(c) != nil || c.pending() != nil || len(f.Summary().Waiting) != 0 || queued(f, "T-1") {
		t.Fatalf("still waiting: %+v", f.Summary().Waiting)
	}
	if d := c.Decisions[0]; !d.Withdrawn || d.Answer != "" {
		t.Fatalf("card %+v", d)
	}
	if err := f.Answer(first.ID, "yes", ""); err == nil {
		t.Fatal("answered a closed card")
	}
	f.SetItemState("T-1", "open")
	waitFor(t, "a new gate card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.ID != first.ID })
	f.Answer(pending(item(t, f, "T-1")).ID, "no", "")
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
}

// Stopping while the Builder fixes a merge conflict undoes the open merge in
// the worktree.
func TestStopDuringConflictAbortsMerge(t *testing.T) {
	f, dir, _, head, _ := conflictRun(t, reviewed, []string{"analyst:spec", "builder:implement", "reviewer:review"}, func(work string) []pitest.Rule {
		return []pitest.Rule{{Match: fixBrief, Reply: "never", DelayMs: 60000, Once: true}}
	})
	work := filepath.Join(dir, ".rig-roll", "work")
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "builder fixing", func() bool { return f.Member("builder").Busy() && item(t, f, "T-1").Run.Conflict != nil })
	f.SetItemState("T-1", "done")
	waitFor(t, "engine let go", func() bool { return running(f) == "" })
	if _, err := os.Stat(filepath.Join(gitDir(t, work), "MERGE_HEAD")); err == nil {
		t.Fatal("the merge is still open in the worktree")
	}
	if s := git(t, work, "status", "--porcelain"); s != "" {
		t.Fatalf("worktree not clean: %s", s)
	}
	unchanged(t, dir, head)
	if c := item(t, f, "T-1"); c.Summary != "Stopped by you." {
		t.Fatalf("summary %q", c.Summary)
	}
}

func gitDir(t *testing.T, work string) string {
	d := git(t, work, "rev-parse", "--git-dir")
	if !filepath.IsAbs(d) {
		d = filepath.Join(work, d)
	}
	return d
}
