package factory

import (
	"os"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func init() {
	// Tests do not wait seconds between tries.
	retryWait = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}
}

// workItems lists a task's work items for one member.
func workItems(f *Factory, parent, member string) []*Item {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Item
	for _, it := range f.items {
		if it.Parent == parent && it.Member == member && it.Kind == "work" {
			out = append(out, it)
		}
	}
	return out
}

func prompts(t *testing.T, log, text string) int {
	t.Helper()
	b, _ := os.ReadFile(log)
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, `"type":"prompt"`) && strings.Contains(line, text) {
			n++
		}
	}
	return n
}

func TestEmptyReplyIsTriedAgain(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "", Once: true},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it."},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "the run to finish", func() bool {
		c := item(t, f, "T-1")
		d := pending(c)
		return c.State == "done" || (d != nil && d.Kind == "merge")
	})
	c := item(t, f, "T-1")
	if n := prompts(t, log, `Stage \"build\"`); n != 2 {
		t.Fatalf("the build brief was sent %d times, want 2", n)
	}
	if !hasBlock(c, "Trying again (2 of 3)") {
		t.Fatal("the task does not say the stage is tried again")
	}
	ws := workItems(f, "T-1", "builder")
	if len(ws) != 1 || ws[0].State != "done" || ws[0].Summary != "Built it." {
		t.Fatalf("work items: %+v", ws)
	}
	if c.Run.Visits["build"] != 1 {
		t.Fatalf("a try counted as a visit: %d", c.Run.Visits["build"])
	}
	for _, s := range c.Run.Log {
		if s.Stage == "build" && s.Member != "builder" {
			t.Fatalf("log: %+v", c.Run.Log)
		}
	}
}

func TestFailedThreeTimesPausesAndContinues(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	fail := pitest.Rule{Match: `Stage "review"`, Fail: "Your subscription has ended.", Once: true}
	log := pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "SIZE: normal"},
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: add a file."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		fail, fail, fail,
		pitest.Rule{Match: `Stage "review"`, Reply: "Looks good."},
	)
	f := open(t, dir)
	// A tidy-up would take the stopped task's folder before Continue, and the
	// Reviewer's new Pi would fail three times again: its "once" rules are new.
	f.tidyQuiet = true
	f.Say("lead", "Add a file", "")
	waitFor(t, "the run to pause", func() bool { return item(t, f, "T-1").Run.Paused == "stopped" })
	c := item(t, f, "T-1")
	want := "Reviewer could not answer three times:"
	if !strings.Contains(c.Summary, want) || !strings.Contains(c.Summary, "subscription has ended") || !strings.Contains(c.Summary, "press Continue") {
		t.Fatalf("summary: %q", c.Summary)
	}
	if !hasBlock(c, want) {
		t.Fatal("the task has no message for the owner")
	}
	if c.Run.Stage != "review" || c.Run.Step != "work" || c.State == "done" {
		t.Fatalf("the run moved on: stage %q step %q state %q", c.Run.Stage, c.Run.Step, c.State)
	}
	if d := pending(c); d != nil && d.Kind == "merge" {
		t.Fatal("a merge card came after a failed review")
	}
	if n := prompts(t, log, `Stage \"review\"`); n != 3 {
		t.Fatalf("the review brief was sent %d times, want 3", n)
	}
	if n := prompts(t, log, "Write a short report"); n != 0 {
		t.Fatal("the Lead was asked for a report after a failed review")
	}
	if err := f.Continue("T-2"); err == nil {
		t.Fatal("Continue on a task that is not paused did not fail")
	}
	if err := f.Continue("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if n := prompts(t, log, `Stage \"review\"`); n != 4 {
		t.Fatalf("the review brief was sent %d times, want 4", n)
	}
	if err := f.Continue("T-1"); err == nil {
		t.Fatal("Continue on a running task did not fail")
	}
}

func TestEndedPiIsTriedAgain(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Exit: true, Once: true},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it."},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "the run to finish", func() bool {
		c := item(t, f, "T-1")
		d := pending(c)
		return c.State == "done" || (d != nil && d.Kind == "merge")
	})
	ws := workItems(f, "T-1", "builder")
	if len(ws) != 1 || ws[0].Summary != "Built it." {
		t.Fatalf("work items: %+v", ws)
	}
}

func TestStageStopIsNotTriedAgain(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: `Stage "understand"`, Reply: "never", DelayMs: 60000, Once: true})
	f := open(t, dir)
	f.Say("lead", "Long job", "")
	waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
	if err := f.Stop("analyst"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stopped", func() bool { return item(t, f, "T-1").Run.Paused == "stopped" })
	time.Sleep(100 * time.Millisecond)
	if n := prompts(t, log, `Stage \"understand\"`); n != 1 {
		t.Fatalf("a stopped stage was sent %d times", n)
	}
	pitest.Use(t) // the stop took its folder, so a new Pi goes on
	if err := f.Continue("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
}

func TestMessageReplyIsNotTheHandover(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	plan := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: the real plan.", Until: plan.File},
		pitest.Rule{Match: "Which file?", Reply: "Answered the builder: README.md."},
	)
	f := open(t, dir)
	f.Say("lead", "Plan a change", "")
	waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
	if _, err := f.MessageMember("builder", "analyst", "Which file?", "T-1"); err != nil {
		t.Fatal(err)
	}
	// The plan's turn is held until the message is in it.
	waitFor(t, "the message at the analyst", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), "Which file?")
	})
	plan.Open()
	waitFor(t, "the run to finish", func() bool { return item(t, f, "T-1").State == "done" })
	ws := workItems(f, "T-1", "analyst")
	if len(ws) != 1 || ws[0].Summary != "PLAN: the real plan." {
		t.Fatalf("the hand-over is not the stage's reply: %+v", ws)
	}
	want := "PLAN: the real plan.\n\n" + lateLine + "\n\nAnswered the builder: README.md."
	for _, b := range item(t, f, "T-1").Blocks {
		if b.Who == "analyst" && b.Text == want {
			return
		}
	}
	t.Fatalf("the hand-over does not start with the plan and end with the reply: %+v", item(t, f, "T-1").Blocks)
}
