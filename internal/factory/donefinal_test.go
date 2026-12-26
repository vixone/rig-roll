package factory

import (
	"os"
	"testing"
)

// T-100: Done is final. Every door that could start a task in Done again
// answers with one sentence, and changes nothing.

// doneTasks gives a task closed by hand and a merged one, both in Done.
func doneTasks(t *testing.T, f *Factory) (closed, merged string) {
	t.Helper()
	closed = newTask(f, "Close me")
	hand(t, f, closed, LaneLead, HandMove{})
	hand(t, f, closed, LaneDone, HandMove{})
	merged = newTask(f, "Merged")
	hand(t, f, merged, LaneBuilding, HandMove{})
	f.mu.Lock()
	x := f.items[merged]
	f.releaseTask(merged)
	f.finish(x, EndMerged)
	f.dropWork(x)
	f.saveItem(x)
	f.mu.Unlock()
	for _, id := range []string{closed, merged} {
		if got := laneOfTask(f, id); got != LaneDone {
			t.Fatalf("%s in %s, not Done", id, got)
		}
	}
	return closed, merged
}

// keepsDone reads what a refusal must leave alone: the task's file and
// the moves log.
func keepsDone(t *testing.T, f *Factory, id string) func(what string) {
	t.Helper()
	read := func() (string, string) {
		a, err := os.ReadFile(f.itemPath(id))
		if err != nil {
			t.Fatal(err)
		}
		return string(a), movesText(t, f)
	}
	file, log := read()
	snap := snapshot(f)
	return func(what string) {
		t.Helper()
		a, b := read()
		if a != file {
			t.Errorf("%s: %s's file changed", what, id)
		}
		if b != log {
			t.Errorf("%s: the moves log changed", what)
		}
		if snapshot(f) != snap {
			t.Errorf("%s: the factory's state changed", what)
		}
	}
}

func wantDone(t *testing.T, what, id string, err error) {
	t.Helper()
	want := id + " is done. File a new task for more work."
	if err == nil || err.Error() != want {
		t.Errorf("%s: got %v, want %q", what, err, want)
	}
}

func TestATaskInDoneCannotBeMovedByHand(t *testing.T) {
	if len(laneMoves[LaneDone]) != 0 {
		t.Fatalf("the table lets Done go to %v", laneMoves[LaneDone])
	}
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	need := newTask(f, "Needed")
	closed, merged := doneTasks(t, f)
	for _, id := range []string{closed, merged} {
		for _, to := range Lanes {
			if to == LaneDone {
				continue
			}
			same := keepsDone(t, f, id)
			o := HandMove{Seen: LaneDone, Sure: true, Need: need}
			_, err := f.MoveLaneByOwner(id, to, o)
			wantDone(t, "owner "+id+" → "+to, id, err)
			same("owner " + id + " → " + to)
			_, err = f.MoveLane(f.Lead(), id, to, o)
			wantDone(t, "Lead "+id+" → "+to, id, err)
			same("Lead " + id + " → " + to)
		}
	}
	for _, c := range f.Board().Tasks {
		if c.LaneID == LaneDone && (c.MayGo == nil || len(c.MayGo) != 0) {
			t.Errorf("Done card %s may go to %v", c.ID, c.MayGo)
		}
	}
}

func TestAStoppedTaskStillGoesBackToWaiting(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Stop me")
	hand(t, f, id, LaneBuilding, HandMove{})
	hand(t, f, id, LaneStopped, HandMove{})
	for _, c := range f.Board().Tasks {
		if c.ID == id && !inList(c.MayGo, LaneWaiting) {
			t.Errorf("Stopped card may go to %v", c.MayGo)
		}
	}
	hand(t, f, id, LaneWaiting, HandMove{})
	if got := laneOfTask(f, id); got != LaneWaiting {
		t.Fatalf("lane %s", got)
	}
}

// The other doors: Reopen (the page), team_task reopen (the Lead), a
// message in the task, Continue.
func TestEveryOtherDoorOfADoneTaskIsShut(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	closed, merged := doneTasks(t, f)
	for _, id := range []string{closed, merged} {
		doors := []struct {
			name string
			try  func() error
		}{
			{"Reopen", func() error { return f.SetItemState(id, "open") }},
			{"team_task reopen", func() error { return f.SetItemStateBy(id, "open", "the Lead", "more to do") }},
			{"message to the Lead", func() error { _, err := f.SayWith(f.Lead(), "One more thing", id, nil, false); return err }},
			{"message to a builder", func() error { _, err := f.SayWith("builder", "One more thing", id, nil, false); return err }},
			{"Continue", func() error { return f.Continue(id) }},
		}
		for _, d := range doors {
			same := keepsDone(t, f, id)
			wantDone(t, d.name+" on "+id, id, d.try())
			same(d.name + " on " + id)
		}
	}
}

// A stopped task keeps its doors: Reopen and a message.
func TestAStoppedTaskKeepsItsDoors(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	stop := func(n string) string {
		id := newTask(f, n)
		hand(t, f, id, LaneBuilding, HandMove{})
		hand(t, f, id, LaneStopped, HandMove{})
		return id
	}
	a, b := stop("Reopen"), stop("Message")
	if err := f.SetItemState(a, "open"); err != nil {
		t.Errorf("Reopen: %v", err)
	}
	if _, err := f.SayWith(f.Lead(), "Go on", b, nil, false); err != nil {
		t.Errorf("message: %v", err)
	}
	for _, id := range []string{a, b} {
		if got := laneOfTask(f, id); got == LaneStopped || got == LaneDone {
			t.Errorf("%s still in %s", id, got)
		}
	}
}

// A task of an old team whose run was finished but which was set open is
// done, as its lane says: there is nothing left to run or close.
func TestAFinishedRunSetOpenIsDone(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	it := conv("T-1", "open", "Reopened by you.", &Run{Step: "done"})
	it.Lane = LaneDone
	g := stage(t, dir, f, it)
	if it := item(t, g, "T-1"); it.Lane != LaneDone || it.State != "done" || it.Stuck {
		t.Fatalf("lane %s, state %s", it.Lane, it.State)
	}
	wantDone(t, "Run it", "T-1", g.Continue("T-1"))
	if err := g.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	if it := item(t, g, "T-1"); it.State != "done" || it.Lane != LaneDone {
		t.Fatalf("after Close: %s in %s", it.State, it.Lane)
	}
}
