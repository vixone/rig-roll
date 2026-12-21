package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// conv is a task for the hand-made states below.
func task71(id, step string) *Item {
	return &Item{ID: id, Kind: "conversation", Member: "lead", Title: "Task " + id, State: "open", Summary: "Queued.",
		Work: taskWork(id), Run: &Run{Step: step, Stage: "build", Visits: map[string]int{}}}
}

// handMade opens a factory with two Builder places and puts the given
// tasks in it; nothing is driven unless the test calls nextRunnable.
func handMade(t *testing.T, items ...*Item) *Factory {
	t.Helper()
	dir := project(t, buildReview, "builder:implement:1:2", "reviewer:review")
	pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	for _, it := range items {
		f.items[it.ID] = it
	}
	f.mu.Unlock()
	t.Cleanup(func() {
		f.mu.Lock()
		f.st.Active, f.st.Queue, f.lines = nil, nil, map[string][]string{}
		for _, it := range items {
			delete(f.items, it.ID)
		}
		f.mu.Unlock()
	})
	return f
}

// A task that has started goes on before every task that has not, even
// with every place taken by newer tasks; a new task begins only while
// fewer tasks are open than the limit (Builder's highest).
func TestAStartedTaskGoesBeforeNewOnes(t *testing.T) {
	newA, newB := task71("T-3", "work"), task71("T-4", "work")
	back := task71("T-1", "work") // came back from a card
	fresh := task71("T-5", "start")
	owner := task71("T-2", "merge") // waits for the owner's merge Yes
	owner.Run.Paused = "decision"
	owner.Decisions = []*Decision{{ID: "D-1", Kind: "merge", Question: "Merge?"}}
	f := handMade(t, newA, newB, back, fresh, owner)
	f.mu.Lock()
	f.st.Active = []string{"T-3", "T-4"}
	f.st.Queue = []string{"T-5", "T-2", "T-1"}
	f.mu.Unlock()
	if id := f.nextRunnable(); id != "T-1" {
		t.Fatalf("started %q, want T-1: a started task goes first", id)
	}
	if id := f.nextRunnable(); id != "" {
		t.Fatalf("started %q while 3 tasks are open and 2 is the limit", id)
	}
	if s := f.Places(); s[len(s)-1].ID != "T-5" || s[len(s)-1].Short != "Next in line" {
		t.Fatalf("places %+v", s)
	}
	// One task finishes: still 2 open (T-1 and T-4), so T-5 waits.
	f.mu.Lock()
	newA.State, newA.Run.Step = "done", "done"
	f.dropActive("T-3")
	f.mu.Unlock()
	if id := f.nextRunnable(); id != "" {
		t.Fatalf("started %q with 2 tasks open", id)
	}
	// A second one finishes: T-5 begins. T-2 waits only for the owner, so
	// it does not hold a place.
	f.mu.Lock()
	newB.State, newB.Run.Step = "done", "done"
	f.dropActive("T-4")
	f.mu.Unlock()
	if id := f.nextRunnable(); id != "T-5" {
		t.Fatalf("started %q, want T-5", id)
	}
}

// task_list, the page's list and Team size say the same about every task,
// from one source, and a started task is never "in line".
func TestTaskListPageAndTeamSizeAgree(t *testing.T) {
	running := task71("T-1", "work")
	forRev := task71("T-2", "work")
	forRev.Run.Stage = "review"
	forRev.Summary = "Waiting for Reviewer (busy with T-1)."
	merge := task71("T-3", "merge")
	merge.Run.Paused = "decision"
	merge.Decisions = []*Decision{{ID: "D-1", Kind: "merge", Question: "Merge?"}}
	goesOn := task71("T-4", "report")
	newer := task71("T-5", "start")
	newest := task71("T-6", "start")
	stopped := task71("T-7", "work")
	stopped.Run.Paused, stopped.Summary = "stopped", "Stopped by you."
	f := handMade(t, running, forRev, merge, goesOn, newer, newest, stopped)
	f.mu.Lock()
	f.st.Active = []string{"T-1", "T-2"}
	f.st.Queue = []string{"T-5", "T-3", "T-6", "T-4"}
	f.lines["reviewer"] = []string{"T-2"}
	f.busy["builder-1"] = "T-1"
	f.mu.Unlock()

	want := map[string]string{"T-1": PhaseRunning, "T-2": PhaseWaitsRole, "T-3": PhaseWaitsOwner, "T-4": PhaseGoesOn, "T-5": PhaseNotStarted, "T-6": PhaseNotStarted, "T-7": PhaseStopped}
	places := f.Places()
	if len(places) != len(want) {
		t.Fatalf("places %+v", places)
	}
	list := f.QueueList()
	view := f.Scale()
	if len(view.Tasks) != len(places) {
		t.Fatalf("Team size tasks %+v", view.Tasks)
	}
	for i, p := range places {
		if p.Phase != want[p.ID] {
			t.Fatalf("%s is %s, want %s", p.ID, p.Phase, want[p.ID])
		}
		if view.Tasks[i] != p {
			t.Fatalf("Team size says %+v, places %+v", view.Tasks[i], p)
		}
		f.mu.Lock()
		s := f.summaryOf(f.items[p.ID])
		f.mu.Unlock()
		if s.Phase != p.Phase || s.Place != p.Short || s.PlaceText != p.Text || s.Queue != p.Line {
			t.Fatalf("the page says %+v, places %+v", s, p)
		}
		if p.Phase != PhaseNotStarted && (p.Line != 0 || strings.Contains(p.Short, "line")) {
			t.Fatalf("%s has started but reads %q", p.ID, p.Short)
		}
		switch p.Phase {
		case PhaseRunning:
			if !strings.Contains(list, "Running: T-1 \"Task T-1\" (build)") {
				t.Fatalf("task_list:\n%s", list)
			}
		case PhaseNotStarted:
			if !strings.Contains(list, p.ID+` "Task `+p.ID+`" (waiting)`) {
				t.Fatalf("task_list misses %s:\n%s", p.ID, list)
			}
		case PhaseStopped:
		default:
			if !strings.Contains(list, "- "+p.ID+` "Task `+p.ID+`": `+p.Text) {
				t.Fatalf("task_list misses %s (%s):\n%s", p.ID, p.Text, list)
			}
		}
	}
	if !strings.Contains(list, "In line, not started yet:\n1. T-5 \"Task T-5\" (waiting)\n2. T-6") {
		t.Fatalf("task_list:\n%s", list)
	}
	// Only tasks that have not started can be moved.
	if _, err := f.MoveTask("lead", "T-4", "first", ""); err == nil || !strings.Contains(err.Error(), "has started") {
		t.Fatalf("moving a started task: %v", err)
	}
}
