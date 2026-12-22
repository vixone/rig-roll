package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// task71 is a task for the hand-made states below.
func task71(id, step string) *Item {
	return &Item{ID: id, Kind: "conversation", Member: "lead", Title: "Task " + id, State: "open", Summary: "Queued.",
		Work: taskWork(id), Run: &Run{Step: step, Stage: "build", Visits: map[string]int{}}}
}

// handMade opens a factory with two Builder places and puts the given
// tasks in it; nothing is driven unless the test calls nextRunnable.
func handMade(t *testing.T, items ...*Item) *Factory {
	t.Helper()
	return handMadeAs(t, []string{"builder:implement:1:2", "reviewer:review"}, items...)
}

// handMadeAs is handMade with the team's roles given.
func handMadeAs(t *testing.T, roles []string, items ...*Item) *Factory {
	t.Helper()
	dir := project(t, buildReview, roles...)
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
// fewer tasks have not got past the Builder than its highest.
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

// A hold that flickers off and on between two stages writes one line, not
// a "Held" and "no longer held" pair each time; a real end writes one.
func TestAHoldThatFlickersWritesOneLine(t *testing.T) {
	f := handMade(t)
	// The loop would call logHolds too, with no holds and the real clock,
	// between the test's own calls: keep it out.
	f.mu.Lock()
	f.scaleQuiet = true
	f.holdShown, f.holdGone = nil, map[string]time.Time{}
	for i := len(f.st.ScaleLog) - 1; i >= 0; i-- {
		if f.st.ScaleLog[i].Role == "builder" {
			f.st.ScaleLog = append(f.st.ScaleLog[:i], f.st.ScaleLog[i+1:]...)
		}
	}
	f.mu.Unlock()
	h := ScaleHold{Role: "builder", Kind: "highest", Log: "Held Builder-3: 2 is Builder's highest."}
	at := t0
	lines := func() []string {
		f.mu.Lock()
		defer f.mu.Unlock()
		var out []string
		for _, e := range f.st.ScaleLog {
			if e.Role == "builder" {
				out = append(out, e.Text)
			}
		}
		return out
	}
	pass := func(held bool, d time.Duration) {
		at = at.Add(d)
		hs := map[string]ScaleHold{}
		if held {
			hs["builder"] = h
		}
		f.mu.Lock()
		f.logHolds(hs, at)
		f.mu.Unlock()
	}
	for i := 0; i < 3; i++ {
		pass(true, 0)
		pass(false, 100*time.Millisecond)
	}
	pass(true, 0)
	if got := lines(); len(got) != 1 || got[0] != h.Log {
		t.Fatalf("lines %q", got)
	}
	pass(false, time.Millisecond)
	pass(false, holdSettle+time.Millisecond)
	pass(false, time.Second)
	if got := lines(); len(got) != 2 || got[1] != "Builder is no longer held." {
		t.Fatalf("lines %q", got)
	}
}

// While new tasks wait for a place, the hold names the seat the open tasks
// wait for, not only Builder.
func TestTheHoldNamesTheNarrowSeat(t *testing.T) {
	a, b := task71("T-1", "work"), task71("T-2", "work")
	c := task71("T-3", "start")
	f := handMade(t, a, b, c)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Active = []string{"T-1", "T-2"}
	f.st.Queue = []string{"T-3"}
	f.lines["reviewer"] = []string{"T-1", "T-2"}
	r := f.role("builder")
	r.Highest = 1 // one copy runs: the builder is at its highest
	defer func() { r.Highest = 2 }()
	f.st.Pins = nil
	for _, m := range f.role("reviewer").copies {
		f.busy[m.Copy] = "T-9"
	}
	h, ok := f.highestHold(r)
	if !ok {
		t.Fatal("no hold")
	}
	want := "1 new task waits in line: 2 tasks have not got past the Builder yet, and 1 is Builder's highest. 2 tasks wait for the Reviewer: 1 is Reviewer's highest."
	if h.Wait != want {
		t.Fatalf("hold %q\nwant %q", h.Wait, want)
	}
}

// Two Reviewers review two tasks side by side: each copy in its own task's
// worktree and in the Reviewer's own session for that task (T-71, (c)).
func TestTwoReviewersWorkSideBySideApart(t *testing.T) {
	scalePass = Scale
	dir := project(t, buildReview, "builder:implement:2", "reviewer:review:1:2")
	slowBuild(t, 200, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.", DelayMs: 1500})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waitFor(t, "two reviewers at work", func() bool { return busyCount(f, "reviewer") == 2 })
	busy := f.BusyWith()
	if busy["reviewer-1"] == busy["reviewer-2"] {
		t.Fatalf("both reviewers on %v", busy)
	}
	for _, task := range []string{"T-1", "T-2"} {
		folder := real(t, filepath.Join(dir, ".rig-roll", "tasks", task))
		waitFor(t, "the review of "+task+" started", func() bool {
			_, err := os.Stat(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-reviewer-"+task+".args.json"))
			return err == nil
		})
		if got := cwdOf(t, dir, "test-reviewer-"+task); got != folder {
			t.Fatalf("the review of %s ran in %s, want %s", task, got, folder)
		}
	}
	f.mu.Lock()
	s1, s2 := f.ConversationSession("reviewer", "T-1"), f.ConversationSession("reviewer", "T-2")
	f.mu.Unlock()
	if s1 == s2 {
		t.Fatalf("one session for both reviews: %s", s1)
	}
	mergeAll(t, f, "T-1", "T-2")
}

// taskAt is a started task at a stage and step, held by the team.
func taskAt(id, stage, step string) *Item {
	it := task71(id, step)
	it.Run.Stage = stage
	return it
}

// limitTeam is the team of the owner's Dec 22 case: Builder's highest 4,
// Reviewer's highest 2 (T-111).
var limitTeam = []string{"builder:implement:1:4", "reviewer:review:1:2"}

// The owner's Dec 22 case: one task in build, two in review and one in
// merge. Only the one in build counts against Builder's highest, so an
// idle Builder takes the next task.
func TestAnIdleBuilderTakesTheNextTask(t *testing.T) {
	f := handMadeAs(t, limitTeam,
		taskAt("T-1", "build", "work"), taskAt("T-2", "review", "work"), taskAt("T-3", "review", "work"),
		taskAt("T-4", "review", "merge"), task71("T-5", "start"))
	f.mu.Lock()
	f.st.Active = []string{"T-1"}
	f.st.Queue = []string{"T-2", "T-3", "T-4", "T-5"}
	f.st.Pins = nil
	if n := f.openTasks(); n != 4 {
		f.mu.Unlock()
		t.Fatalf("%d tasks open, want 4", n)
	}
	if n := f.limitCount(); n != 1 {
		f.mu.Unlock()
		t.Fatalf("%d tasks count against Builder, want 1", n)
	}
	if s := f.queuedText(); s != "" {
		f.mu.Unlock()
		t.Fatalf("a new task would wait: %q", s)
	}
	// Nothing in line for the Reviewer is taken by nextRunnable here: the
	// started ones go first, so let them be driven.
	f.st.Active = []string{"T-1", "T-2", "T-3", "T-4"}
	f.st.Queue = []string{"T-5"}
	f.mu.Unlock()
	if id := f.nextRunnable(); id != "T-5" {
		t.Fatalf("started %q, want T-5", id)
	}
}

// Four tasks at the Builder or before it fill Builder's highest: no new
// task starts. A task that waits only for the owner does not count.
func TestFourTasksAtOrBeforeTheBuilderHoldTheLine(t *testing.T) {
	owner := taskAt("T-6", "build", "work")
	owner.Run.Paused = "decision"
	owner.Decisions = []*Decision{{ID: "D-1", Kind: "ask", Question: "Which colour?"}}
	f := handMadeAs(t, limitTeam,
		taskAt("T-1", "build", "work"), taskAt("T-2", "build", "gates"), taskAt("T-3", "", "route"),
		taskAt("T-4", "build", "work"), task71("T-5", "start"), owner, taskAt("T-7", "review", "work"))
	f.mu.Lock()
	f.st.Active = []string{"T-1", "T-2", "T-3", "T-4", "T-7"}
	f.st.Queue = []string{"T-6"} // a new task's words are made before it joins the line
	f.st.Pins = nil
	n := f.limitCount()
	s := f.queuedText()
	f.st.Queue = []string{"T-5", "T-6"}
	f.mu.Unlock()
	if n != 4 {
		t.Fatalf("%d tasks count against Builder, want 4", n)
	}
	if !strings.Contains(s, "4 tasks are ahead of it") {
		t.Fatalf("queued text %q", s)
	}
	if id := f.nextRunnable(); id != "" {
		t.Fatalf("started %q with 4 tasks at the Builder", id)
	}
	// A task sent back from review to build counts again; one in review
	// that is done with build does not, so one leaving frees a place.
	f.mu.Lock()
	f.items["T-4"].Run.Stage = "review"
	f.mu.Unlock()
	if id := f.nextRunnable(); id != "T-5" {
		t.Fatalf("started %q, want T-5 once T-4 went on to review", id)
	}
}

// More than twice Reviewer's highest at the Reviewer holds new tasks back,
// though Builders are idle; four (twice its highest) does not.
func TestAFullReviewerHoldsTheLine(t *testing.T) {
	f := handMadeAs(t, limitTeam,
		taskAt("T-1", "build", "work"), taskAt("T-2", "review", "work"), taskAt("T-3", "review", "work"),
		taskAt("T-4", "review", "work"), taskAt("T-5", "review", "gates"), taskAt("T-6", "review", "work"),
		task71("T-7", "start"))
	f.mu.Lock()
	f.st.Active = []string{"T-1", "T-2", "T-3", "T-4", "T-5", "T-6"}
	f.st.Queue = []string{"T-7"}
	f.st.Pins = nil
	s := f.queuedText()
	f.mu.Unlock()
	if want := "Queued: 5 tasks are at the Reviewer, and 2 is Reviewer's highest. It starts when fewer wait there."; s != want {
		t.Fatalf("queued text %q\nwant %q", s, want)
	}
	if id := f.nextRunnable(); id != "" {
		t.Fatalf("started %q with 5 tasks at the Reviewer", id)
	}
	f.mu.Lock()
	f.items["T-6"].Run.Step = "report" // past the review
	f.mu.Unlock()
	if id := f.nextRunnable(); id != "T-7" {
		t.Fatalf("started %q, want T-7 with 4 at the Reviewer", id)
	}
}
