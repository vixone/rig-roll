package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func inQueue(f *Factory, id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return inList(f.st.Queue, id) || f.isActive(id)
}

// notBegun fails when anything of a Backlog task has begun.
func notBegun(t *testing.T, f *Factory, id string) {
	t.Helper()
	it := item(t, f, id)
	if it.Lane != LaneBacklog || it.Run.Step != "start" || it.Branch != "" || it.Work != "" || it.Cost != 0 || len(it.Run.Log) != 0 || it.Active != "" || it.Stuck || inQueue(f, id) {
		t.Fatalf("%s has begun: lane %s, step %s, branch %q, active %q, stuck %v", id, it.Lane, it.Run.Step, it.Branch, it.Active, it.Stuck)
	}
}

// A Backlog task never starts by itself: not while free copies run another
// task to its end beside it, and not after a restart. Moved to Waiting, it
// runs like any other.
func TestABacklogTaskNeverStartsByItself(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:2:3")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it."}, pitest.Rule{Match: "short report", Reply: "Done."})
	f := open(t, dir)
	out, err := f.CreateTaskIn("lead", "Later", "Do this one day.", "", "backlog")
	if err != nil || !strings.Contains(out, "In the Backlog") {
		t.Fatalf("%q %v", out, err)
	}
	other, _ := f.Say("lead", "Build this now", "")
	waitFor(t, "the other task", func() bool { return item(t, f, other).State != "open" || item(t, f, other).Run.Step == "done" })
	notBegun(t, f, "T-1")
	f.Close()

	f = open(t, dir)
	f.mu.Lock()
	f.watchOnce()
	f.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	notBegun(t, f, "T-1")
	if it := item(t, f, "T-1"); it.Summary != backlogText {
		t.Fatalf("summary %q", it.Summary)
	}

	if _, err := f.MoveLane("lead", "T-1", "waiting", HandMove{Seen: "backlog"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "T-1 to be built", func() bool { return len(item(t, f, "T-1").Run.Log) > 0 })
}

// It is left out of the open counts, the places, the watchdog, the scaling
// and the Flow page's lanes.
func TestABacklogTaskIsNotCounted(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	open := newTask(f, "In line")
	f.CreateTaskIn("lead", "Later", "One day.", "", LaneBacklog)
	if s := f.Summary(); s.Open != 1 || s.Done != 0 {
		t.Fatalf("open %d, done %d", s.Open, s.Done)
	}
	if ps := f.Places(); len(ps) != 1 || ps[0].ID != open {
		t.Fatalf("places %+v", ps)
	}
	moves := len(moveLines(t, f))
	f.mu.Lock()
	for i := 0; i < 4; i++ {
		f.watchOnce()
	}
	it := f.items["T-2"]
	n, stuck, repairs, lane := f.openTasks(), f.stuckOf(it), it.Repairs, it.Lane
	f.enqueue("T-2")
	queue := strings.Join(f.st.Queue, " ")
	f.mu.Unlock()
	if n != 0 || stuck || repairs != 0 || lane != LaneBacklog || queue != open || len(moveLines(t, f)) != moves {
		t.Fatalf("open %d, stuck %v, repairs %d, lane %s, queue %s", n, stuck, repairs, lane, queue)
	}
	p := f.Flow("all")
	for _, l := range p.Lanes {
		if l.LaneID == LaneBacklog {
			t.Fatal("the Flow page has a row for the Backlog")
		}
	}
	if len(p.Longest) != 1 || p.Longest[0].ID != open {
		t.Fatalf("longest %+v", p.Longest)
	}
	for _, s := range f.Items() {
		if s.ID == "T-2" && (s.Phase != PhaseBacklog || s.Place != "Backlog" || s.Queue != 0) {
			t.Fatalf("summary %+v", s)
		}
	}
}

// The moves of the lane: Waiting to Backlog and back, Stopped to Backlog
// with its branch kept, and Backlog to Done with nothing merged.
func TestTheMovesOfTheBacklog(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Later after all")
	hand(t, f, id, LaneBacklog, HandMove{})
	notBegun(t, f, id)
	hand(t, f, id, LaneWaiting, HandMove{})
	if it := item(t, f, id); it.Lane != LaneWaiting || it.Run.Paused != "" || !waitingToStart(it.Summary) || !inQueue(f, id) {
		t.Fatalf("back in line: lane %s, paused %q, %q", it.Lane, it.Run.Paused, it.Summary)
	}

	// Parked from Stopped: the branch is kept, its folder is not, and it
	// starts again on that branch.
	hand(t, f, id, LaneBuilding, HandMove{})
	branch, work := item(t, f, id).Branch, item(t, f, id).Work
	hand(t, f, id, LaneStopped, HandMove{})
	hand(t, f, id, LaneBacklog, HandMove{})
	it := item(t, f, id)
	if branch == "" || it.Branch != branch || it.State != "open" || it.Ended != "" || !strings.Contains(it.Summary, branch) || inQueue(f, id) {
		t.Fatalf("parked: %+v", it)
	}
	if _, err := os.Stat(filepath.Join(f.dir, work)); work == "" || err == nil {
		t.Fatal("its folder is still there")
	}
	hand(t, f, id, LaneWaiting, HandMove{})
	if it := item(t, f, id); it.Run.Step != "restart" || it.Branch != branch || !inQueue(f, id) {
		t.Fatalf("goes on: step %s, branch %q", it.Run.Step, it.Branch)
	}

	// To Done by a move, by the owner's Close and by the Lead's task_stop:
	// closed, nothing merged, and final.
	for i, end := range []func(id string) error{
		func(id string) error {
			_, err := f.MoveLaneByOwner(id, LaneDone, HandMove{Seen: LaneBacklog})
			return err
		},
		func(id string) error { return f.SetItemState(id, "done") },
		func(id string) error { _, err := f.StopTask("lead", id, "nobody needs it"); return err },
		func(id string) error { return f.SetItemStateBy(id, "done", "the Lead", "nobody needs it") },
	} {
		id := newTask(f, "Not needed")
		hand(t, f, id, LaneBacklog, HandMove{})
		if err := end(id); err != nil {
			t.Fatal(i, err)
		}
		if it := item(t, f, id); it.Lane != LaneDone || it.Ended != EndClosed || it.MergeCommit != "" || it.State != "done" {
			t.Fatalf("%d: lane %s, ended %q, state %s", i, it.Lane, it.Ended, it.State)
		}
	}
}

// Any other move is refused in plain words, and so is anything else that
// would start the task.
func TestWhatTheBacklogRefuses(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Later")
	hand(t, f, id, LaneBacklog, HandMove{})
	before := snapshot(f)
	refused := func(what, want string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	_, err := f.MoveLane("lead", id, "building", HandMove{Seen: "backlog"})
	refused("to Building", "T-1 cannot go from Backlog to Building. From Backlog it can go to: waiting, done.", err)
	_, err = f.MoveTask("lead", id, "first", "")
	refused("in line", "is in the Backlog. Move it to Waiting", err)
	refused("Continue", "is in the Backlog. Move it to Waiting", f.Continue(id))
	refused("Reopen", "is in the Backlog. Move it to Waiting", f.SetItemState(id, "open"))
	if snapshot(f) != before {
		t.Fatal("a refusal changed something")
	}
	if _, err := f.CreateTaskIn("lead", "", "x", "", "building"); err == nil {
		t.Fatal("a new task went to building")
	}

	// The owner's words about it reach the Lead and start nothing.
	if _, err := f.Say("lead", "Think about this one", id); err != nil {
		t.Fatal(err)
	}
	notBegun(t, f, id)

	// A task that has started and is back in Waiting cannot go there, and
	// its card does not offer it.
	b := newTask(f, "Begun")
	hand(t, f, b, LaneBuilding, HandMove{})
	hand(t, f, b, LaneStopped, HandMove{})
	hand(t, f, b, LaneWaiting, HandMove{})
	_, err = f.MoveLaneByOwner(b, LaneBacklog, HandMove{Seen: LaneWaiting})
	refused("a started task", "has started, so it cannot go to the Backlog. Stop it first", err)
	if c := boardCard(t, f.Board(), b); inList(c.MayGo, LaneBacklog) {
		t.Fatalf("the card offers %v", c.MayGo)
	}

	// Nor one whose member's turn is still ending.
	hand(t, f, b, LaneStopped, HandMove{})
	f.mu.Lock()
	f.ending["builder"] = b
	f.mu.Unlock()
	_, err = f.MoveLaneByOwner(b, LaneBacklog, HandMove{Seen: LaneStopped})
	refused("a stopping task", "is still stopping", err)
	f.mu.Lock()
	delete(f.ending, "builder")
	f.mu.Unlock()
}

// task_edit works on every Backlog task, one parked part way too.
func TestABacklogTaskCanBeEdited(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Later")
	hand(t, f, id, LaneBacklog, HandMove{})
	out, err := f.EditTask("lead", id, "Tasks: later", "Do that instead.", "")
	if err != nil || !strings.Contains(out, "It stays in the Backlog") {
		t.Fatalf("%q %v", out, err)
	}
	if it := item(t, f, id); it.Title != "Tasks: later" || it.Run.Request != "Do that instead." || len(it.Edits) != 1 || len(it.Run.Notes) != 0 {
		t.Fatalf("%+v", it)
	}
	notBegun(t, f, id)
	b := newTask(f, "Parked")
	hand(t, f, b, LaneBuilding, HandMove{})
	hand(t, f, b, LaneStopped, HandMove{})
	hand(t, f, b, LaneBacklog, HandMove{})
	if _, err := f.EditTaskByOwner(b, "", "Smaller."); err != nil {
		t.Fatal(err)
	}
	if it := item(t, f, b); it.Run.Request != "Smaller." || !strings.Contains(strings.Join(it.Run.Notes, "\n"), "changed while it was in the Backlog") {
		t.Fatalf("notes %q", it.Run.Notes)
	}
}

// task_list says the Backlog in one line and names its tasks only when
// asked; an empty one is not mentioned.
func TestTheTaskListsLineForTheBacklog(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	if l := f.QueueList(); strings.Contains(l, "Backlog") {
		t.Fatalf("an empty Backlog is listed:\n%s", l)
	}
	if l := f.QueueListBacklog(); !strings.Contains(l, "The Backlog is empty.") {
		t.Fatalf("asked:\n%s", l)
	}
	f.CreateTaskIn("lead", "First idea", "One day.", "", LaneBacklog)
	if l := f.QueueList(); !strings.Contains(l, "\nBacklog: 1 task, the oldest less than a day\n") {
		t.Fatalf("list:\n%s", l)
	}
	f.CreateTaskIn("lead", "Second idea", "One day.", "", LaneBacklog)
	f.mu.Lock()
	f.items["T-1"].LaneAt = time.Now().Add(-80 * time.Hour).UTC().Format(time.RFC3339)
	f.mu.Unlock()
	l := f.QueueList()
	if !strings.Contains(l, "\nBacklog: 2 tasks, the oldest 3 days\n") || strings.Contains(l, "First idea") || strings.Contains(l, "stuck:") {
		t.Fatalf("list:\n%s", l)
	}
	l = f.QueueListBacklog()
	if !strings.Contains(l, "- T-1 \"First idea\" (3 days)\n- T-2 \"Second idea\" (less than a day)") {
		t.Fatalf("asked:\n%s", l)
	}
}

// The time in the Backlog is not part of how long the task took.
func TestTheTimeInTheBacklogIsNotWorkTime(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Later")
	hand(t, f, id, LaneBacklog, HandMove{})
	f.mu.Lock()
	it := f.items[id]
	it.Created = time.Now().Add(-50 * time.Hour).UTC().Format(time.RFC3339)
	it.LaneAt = time.Now().Add(-49 * time.Hour).UTC().Format(time.RFC3339)
	f.mu.Unlock()
	hand(t, f, id, LaneWaiting, HandMove{})
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.resultOf(it).Seconds; s < 3590 || s > 3620 {
		t.Fatalf("took %v s, want an hour", s)
	}
}
