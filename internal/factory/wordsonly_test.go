package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The Board's panel writes to the Lead about a task that nobody works on
// (T-414): the words are kept on the task and answered there, and the task
// stays where it is, whatever its lane.
func TestWordsOnlyNeverMoveATask(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	log := pitest.Use(t, pitest.Rule{Match: "About it", Reply: "Noted: nothing moves."})
	f := heldOpen(t, dir)

	backlog := newTask(f, "Later")
	hand(t, f, backlog, LaneBacklog, HandMove{})
	if _, err := f.CreateTaskIn("lead", "Held", "Do it after the other.", "", "", backlog); err != nil {
		t.Fatal(err)
	}
	blocked := "T-2"
	stopped := newTask(f, "Stopped")
	hand(t, f, stopped, LaneBuilding, HandMove{})
	hand(t, f, stopped, LaneStopped, HandMove{})
	done := newTask(f, "Closed")
	hand(t, f, done, LaneBacklog, HandMove{})
	if err := f.SetItemState(done, "done"); err != nil {
		t.Fatal(err)
	}
	ids := []string{backlog, blocked, stopped, done}
	was := map[string]*Item{}
	for _, id := range ids {
		was[id] = item(t, f, id)
	}
	if was[blocked].Lane != LaneBlocked {
		t.Fatalf("%s is in %s, not blocked", blocked, was[blocked].Lane)
	}
	run(f)

	for _, id := range ids {
		if err := f.SayOnly("lead", "About it, "+id, id, nil, nil); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		waitFor(t, "the Lead's answer on "+id, func() bool { return lastBlock(item(t, f, id)).Who == "lead" })
		it, before := item(t, f, id), was[id]
		if it.Lane != before.Lane || it.State != before.State || it.Ended != before.Ended || len(it.Run.Log) != len(before.Run.Log) || it.Run.Step != before.Run.Step || len(it.Run.Notes) != len(before.Run.Notes) {
			t.Errorf("%s moved: lane %s → %s, state %s → %s, step %s → %s", id, before.Lane, it.Lane, before.State, it.State, before.Run.Step, it.Run.Step)
		}
		if b := it.Blocks[len(it.Blocks)-2]; b.Who != "you" || b.Text != "About it, "+id {
			t.Errorf("%s: the words are not on the task: %+v", id, b)
		}
		if got := lastFrom(it, "lead"); got == "Noted: nothing moves." {
			t.Errorf("%s: the report reads %q", id, got)
		}
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "["+done+" Closed] About it, "+done) {
		t.Error("the Lead did not get the words with the task's number and title")
	}

	for _, c := range []struct{ member, about string }{{"builder", backlog}, {"lead", ""}, {"lead", "T-99"}} {
		if err := f.SayOnly(c.member, "About it", c.about, nil, nil); err == nil {
			t.Errorf("%+v was taken", c)
		}
	}
}

// The answer is no report of the work also when it comes after the report, on
// a task that waits for Merge; nor is a file the Lead shows with it.
func TestAnAnswerAfterTheReportIsNoReport(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	shown := pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: "About it", Reply: "Noted: nothing moves.", Until: shown.File},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	was := item(t, f, "T-1")
	report := lastFrom(was, "lead")
	if err := f.SayOnly("lead", "About it", "T-1", nil, nil); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	lead := f.member("lead")
	f.mu.Unlock()
	waitFor(t, "the Lead on the words", func() bool { return lead.answerAbout() == "T-1" })
	shot := filepath.Join(dir, "shot.txt")
	os.WriteFile(shot, []byte("shot\n"), 0o644)
	if _, err := f.SendFile(lead.Name, shot, "Here it is.", "T-1", 0); err != nil {
		t.Fatal(err)
	}
	shown.Next()
	waitFor(t, "the Lead's answer", func() bool { return lastBlock(item(t, f, "T-1")).Text == "Noted: nothing moves." })
	it := item(t, f, "T-1")
	if got := lastFrom(it, "lead"); got != report {
		t.Errorf("the report reads %q, was %q", got, report)
	}
	if it.Lane != was.Lane || it.Run.Step != was.Run.Step {
		t.Errorf("T-1 moved: %s → %s, step %s → %s", was.Lane, it.Lane, was.Run.Step, it.Run.Step)
	}
}
