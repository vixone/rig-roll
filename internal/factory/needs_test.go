package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func needsTeam(t *testing.T) (*Factory, string) {
	t.Helper()
	return held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
}

// create files a task with the Lead's task_create and returns its id.
func create(t *testing.T, f *Factory, title string, needs ...string) string {
	t.Helper()
	out, err := f.CreateTaskIn("lead", title, "Do "+title+".", "", "", needs...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(strings.Fields(out)[1], ".")
}

// mergeTask ends a task as a merge does.
func mergeTask(f *Factory, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	f.shift(it, LaneMerging, "test", "to the merge")
	it.Summary = "Merged into main."
	f.finish(it, EndMerged)
	f.saveItem(it)
}

func needIt(f *Factory, id string, needs ...string) (string, error) {
	return f.EditTaskWith("lead", id, TaskEdit{Needs: &needs})
}

func toldLead(f *Factory) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.st.NotesTold, "\n")
}

func waitLane(t *testing.T, f *Factory, id, lane string) {
	t.Helper()
	waitFor(t, id+" in "+lane, func() bool { return laneOfTask(f, id) == lane })
}

// A task that needs two others starts only once both are merged, one after
// the other, with no watchdog round needed.
func TestATaskWaitsForEveryTaskItNeeds(t *testing.T) {
	f, _ := needsTeam(t)
	a, b := newTask(f, "First"), newTask(f, "Second")
	out, err := f.CreateTaskIn("lead", "Third", "Do it.", "", "", strings.ToLower(a), " "+b, a)
	if err != nil || out != "Created T-3. Blocked: it needs T-1, T-2 merged first." {
		t.Fatalf("%q %v", out, err)
	}
	it := item(t, f, "T-3")
	if it.Lane != LaneBlocked || it.Rank != 0 || it.Active != "" || strings.Join(it.Needs, " ") != "T-1 T-2" || it.LaneWhy != "Blocked: it needs T-1, T-2 merged first." {
		t.Fatalf("lane %s, rank %v, active %q, needs %v, why %q", it.Lane, it.Rank, it.Active, it.Needs, it.LaneWhy)
	}
	mergeTask(f, a)
	waitFor(t, "the words without T-1", func() bool { return item(t, f, "T-3").Summary == "Blocked: it needs T-2 merged first." })
	if got := laneOfTask(f, "T-3"); got != LaneBlocked {
		t.Fatalf("after one of two merges: %s", got)
	}
	last := newTask(f, "Fourth")
	mergeTask(f, b)
	waitLane(t, f, "T-3", LaneWaiting)
	if it := item(t, f, "T-3"); it.Active != "queued" || strings.Contains(it.Summary, "Blocked") || it.Rank <= item(t, f, last).Rank {
		t.Fatalf("active %q, summary %q, rank %v", it.Active, it.Summary, it.Rank)
	}
	if !movesHave(t, f, "Every task it needs is merged, so it starts.") || toldLead(f) != "" {
		t.Fatalf("moves %+v, told %q", moveLines(t, f), toldLead(f))
	}
}

func TestANeedThatIsMergedAlreadyHoldsNothing(t *testing.T) {
	f, _ := needsTeam(t)
	a := newTask(f, "First")
	mergeTask(f, a)
	if id := create(t, f, "Second", a); laneOfTask(f, id) != LaneWaiting {
		t.Fatalf("lane %s", laneOfTask(f, id))
	}
}

// Without git nothing is merged: a needed task is met once its run ended,
// and not when it was closed.
func TestNeedsInATeamWithoutGit(t *testing.T) {
	dir := plainProject(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t)
	f := heldOpen(t, dir)
	a, b := newTask(f, "First"), newTask(f, "Second")
	x, y := create(t, f, "Needs the first", a), create(t, f, "Needs the second", b)
	if s := item(t, f, x).Summary; s != "Blocked: it needs T-1 done first." {
		t.Fatalf("summary %q", s)
	}
	f.mu.Lock()
	f.shift(f.items[a], LaneMerging, "test", "")
	f.finish(f.items[a], "")
	f.saveItem(f.items[a])
	f.mu.Unlock()
	hand(t, f, b, LaneLead, HandMove{})
	hand(t, f, b, LaneDone, HandMove{})
	waitLane(t, f, x, LaneWaiting)
	waitFor(t, "the closed need", func() bool { return strings.HasPrefix(item(t, f, y).Summary, "T-2 was closed. ") })
	if got := laneOfTask(f, y); got != LaneBlocked {
		t.Fatalf("its need was closed, and it is in %s", got)
	}
}

// task_edit and the owner's Edit set, change and clear the needs.
func TestAnEditChangesWhatATaskNeeds(t *testing.T) {
	f, _ := needsTeam(t)
	a, b, c := newTask(f, "First"), newTask(f, "Second"), newTask(f, "Third")
	out, err := needIt(f, c, a)
	if err != nil || out != "Edited T-3: what it needs. It waits in Blocked until what it needs is merged." || laneOfTask(f, c) != LaneBlocked {
		t.Fatalf("%q %v, lane %s", out, err, laneOfTask(f, c))
	}
	// The words of a task in Blocked can be edited too, and its needs stay.
	if out, err = f.EditTaskByOwnerWith(c, TaskEdit{Text: "Other words.", Needs: &[]string{b}}); err != nil {
		t.Fatal(err)
	}
	it := item(t, f, c)
	if it.Run.Request != "Other words." || strings.Join(it.Needs, " ") != b || it.Summary != "Blocked: it needs T-2 merged first." || strings.Join(it.Edits[1].Needs, " ") != a {
		t.Fatalf("%q: request %q, needs %v, %q, edits %+v", out, it.Run.Request, it.Needs, it.Summary, it.Edits)
	}
	if _, err := f.EditTask("lead", c, "", "", "a line"); err != nil || laneOfTask(f, c) != LaneBlocked {
		t.Fatalf("%v, lane %s", err, laneOfTask(f, c))
	}
	out, err = needIt(f, c)
	if it = item(t, f, c); err != nil || it.Lane != LaneWaiting || len(it.Needs) != 0 || it.Active != "queued" || !strings.Contains(out, "end of the line") {
		t.Fatalf("cleared: %q %v, lane %s, needs %v", out, err, it.Lane, it.Needs)
	}
	// Started anyway by hand, a save with the same needs leaves it in line.
	needIt(f, c, a, b)
	hand(t, f, c, LaneWaiting, HandMove{})
	if out, err := f.EditTaskByOwnerWith(c, TaskEdit{Text: "New words.", Needs: &[]string{b, a}}); err != nil || laneOfTask(f, c) != LaneWaiting {
		t.Fatalf("%q %v, lane %s", out, err, laneOfTask(f, c))
	}
	// A started task keeps what it needs.
	hand(t, f, c, LaneBuilding, HandMove{})
	was := snapshot(f)
	if _, err := needIt(f, c, a); err == nil || !strings.Contains(err.Error(), "what it needs is locked") || snapshot(f) != was {
		t.Fatalf("a started task: %v", err)
	}
}

// Unknown ids, a task's own id and circles are refused, and nothing changes.
func TestWrongNeedsAreRefused(t *testing.T) {
	f, _ := needsTeam(t)
	a := newTask(f, "First")
	b := create(t, f, "Second", a)
	c := create(t, f, "Third", b)
	d := create(t, f, "Fourth", c)
	f.mu.Lock()
	f.items["S-1"] = &Item{ID: "S-1", Kind: "work", Parent: a}
	f.mu.Unlock()
	was := snapshot(f)
	for _, x := range []struct{ id, need, want string }{
		{a, "T-99", "There is no task T-99 to wait for."},
		{a, "S-1", "There is no task S-1 to wait for."},
		{a, a, "T-1 cannot wait for itself."},
		{a, b, "T-2 already needs T-1, so T-1 cannot wait for it."},
		{a, c, "T-3 already needs T-1 (through T-2), so T-1 cannot wait for it."},
		{a, d, "T-4 already needs T-1 (through T-3, T-2), so T-1 cannot wait for it."},
	} {
		if _, err := f.EditTaskWith("lead", x.id, TaskEdit{Text: "New words.", Needs: &[]string{x.need}}); err == nil || err.Error() != x.want {
			t.Errorf("%s needs %s: %v", x.id, x.need, err)
		}
	}
	if _, err := f.CreateTaskIn("lead", "New", "x", "", "", a, "T-5"); err == nil || err.Error() != "There is no task T-5 to wait for." {
		t.Errorf("create: %v", err)
	}
	if snapshot(f) != was {
		t.Error("a refusal changed something")
	}
	// By hand too.
	if _, err := f.MoveLane("lead", a, LaneBlocked, HandMove{Seen: LaneWaiting, Need: c}); err == nil || err.Error() != "T-3 already needs T-1 (through T-2), so T-1 cannot wait for it." || laneOfTask(f, a) != LaneWaiting {
		t.Errorf("by hand: %v, lane %s", err, laneOfTask(f, a))
	}
}

// A needed task that is stopped, closed or ends without a merge leaves the
// task in Blocked. The Lead is told once for each, with no turn of its own,
// also over the watchdog's rounds and a restart.
func TestALostNeedKeepsTheTaskBlockedAndTellsTheLeadOnce(t *testing.T) {
	f, dir := needsTeam(t)
	a, b, c := newTask(f, "First"), newTask(f, "Second"), newTask(f, "Third")
	id := create(t, f, "Waits", a, b, c)
	if _, err := f.StopTask("lead", a, "not now"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the Lead told of T-1", func() bool { return strings.Contains(toldLead(f), "T-1 was stopped") })
	hand(t, f, b, LaneLead, HandMove{})
	hand(t, f, b, LaneDone, HandMove{})
	waitFor(t, "the Lead told of T-2", func() bool { return strings.Contains(toldLead(f), "T-2 was closed") })
	f.mu.Lock()
	f.shift(f.items[c], LaneMerging, "test", "")
	f.finish(f.items[c], EndNothingBuilt)
	f.saveItem(f.items[c])
	f.mu.Unlock()
	waitFor(t, "the Lead told of T-3", func() bool { return strings.Contains(toldLead(f), "T-3 ended with nothing built") })
	told := toldLead(f)
	if n := strings.Count(told, "\n") + 1; n != 3 || !strings.HasPrefix(told, `T-4 "Waits" needs T-1, and T-1 was stopped, so T-4 stays in Blocked. Change what it needs (task_edit with needs), or stop T-4.`) {
		t.Fatalf("%d lines: %s", n, told)
	}
	it := item(t, f, id)
	if it.Lane != LaneBlocked || it.LaneWhy != "T-1 was stopped. T-2 was closed. T-3 ended with nothing built. Blocked: it needs T-1, T-2, T-3 merged first." {
		t.Fatalf("lane %s, why %q", it.Lane, it.LaneWhy)
	}
	f.mu.Lock()
	turns := len(f.st.LeadQueue)
	f.leadNotesLine() // the Lead's next turn takes the lines
	f.saveState()
	f.watchOnce()
	f.mu.Unlock()
	if turns != 0 || toldLead(f) != "" {
		t.Fatalf("%d turns, told again %q", turns, toldLead(f))
	}
	f.Close()
	f = heldOpen(t, dir)
	f.mu.Lock()
	f.watchOnce()
	f.mu.Unlock()
	if toldLead(f) != "" || laneOfTask(f, id) != LaneBlocked {
		t.Fatalf("after a restart: told %q, lane %s", toldLead(f), laneOfTask(f, id))
	}
	// Dropping the lost needs lets it start.
	if _, err := needIt(f, id); err != nil || laneOfTask(f, id) != LaneWaiting {
		t.Fatalf("%v, lane %s", err, laneOfTask(f, id))
	}
}

// The words follow a needed task that goes on again after a stop.
func TestAStoppedNeedThatGoesOnIsWaitedForAgain(t *testing.T) {
	f, _ := needsTeam(t)
	a := newTask(f, "First")
	id := create(t, f, "Waits", a)
	f.StopTask("lead", a, "")
	waitFor(t, "stopped", func() bool { return strings.HasPrefix(item(t, f, id).Summary, "T-1 was stopped.") })
	if err := f.SetItemState(a, "open"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the words", func() bool { return item(t, f, id).Summary == "Blocked: it needs T-1 merged first." })
	mergeTask(f, a)
	waitLane(t, f, id, LaneWaiting)
}

// A task blocked by hand before this build, read from its file, starts
// after the merge. The merge may have been while the team was closed.
func TestATaskBlockedBeforeStartsAfterTheMerge(t *testing.T) {
	f, dir := needsTeam(t)
	a, b := newTask(f, "First"), newTask(f, "Second")
	hand(t, f, b, LaneBlocked, HandMove{Need: a})
	if s := item(t, f, b).Summary; s != "Blocked: it needs T-1 merged first." {
		t.Fatalf("summary %q", s)
	}
	f.Close()
	f = heldOpen(t, dir)
	f.mu.Lock()
	f.items[a].Ended = EndMerged // no move to react to
	f.watchOnce()
	f.mu.Unlock()
	if got := laneOfTask(f, b); got != LaneWaiting {
		t.Fatalf("lane %s", got)
	}
}

// A task in the Backlog keeps its needs, and moved to Waiting it goes on to
// Blocked; out of there by hand it starts anyway.
func TestNeedsInTheBacklog(t *testing.T) {
	f, _ := needsTeam(t)
	a := newTask(f, "First")
	if _, err := f.CreateTaskIn("lead", "Later", "One day.", "", LaneBacklog, a); err != nil {
		t.Fatal(err)
	}
	if got := laneOfTask(f, "T-2"); got != LaneBacklog {
		t.Fatalf("lane %s", got)
	}
	if l := f.QueueListBacklog(); !strings.Contains(l, "needs T-1 (Waiting to start)") {
		t.Fatalf("list:\n%s", l)
	}
	out, err := f.MoveLane("lead", "T-2", LaneWaiting, HandMove{Seen: LaneBacklog})
	if err != nil || laneOfTask(f, "T-2") != LaneBlocked || !strings.HasSuffix(out, "Blocked: it needs T-1 merged first.") {
		t.Fatalf("%q %v, lane %s", out, err, laneOfTask(f, "T-2"))
	}
	hand(t, f, "T-2", LaneWaiting, HandMove{})
	f.mu.Lock()
	f.watchOnce()
	f.mu.Unlock()
	if it := item(t, f, "T-2"); it.Lane != LaneWaiting || it.Active != "queued" {
		t.Fatalf("started anyway, and it is in %s", it.Lane)
	}
}

// task_list, the board and the page's list name each needed task and where
// it is now.
func TestWhatATaskNeedsIsSaidWithItsLane(t *testing.T) {
	f, _ := needsTeam(t)
	a, b := newTask(f, "First"), newTask(f, "Second")
	id := create(t, f, "Waits", a, b)
	hand(t, f, a, LaneOwner, HandMove{})
	if l := f.QueueList(); !strings.Contains(l, `T-3 "Waits" (blocked: needs T-1 (Waiting on the owner), T-2 (Waiting to start))`) {
		t.Fatalf("task_list:\n%s", l)
	}
	want := []Need{{ID: a, Place: "Waiting on you"}, {ID: b, Place: "Waiting to start"}}
	same := func(where string, got []Need) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %+v", where, got)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: %+v, want %+v", where, got, want)
			}
		}
	}
	see := func() {
		t.Helper()
		for _, c := range f.Board().Tasks {
			if c.ID == id {
				same("board", c.Needs)
			}
		}
		for _, s := range f.Items() {
			if s.ID == id {
				same("list", s.Needs)
			}
		}
	}
	see()
	mergeTask(f, a)
	f.StopTask("lead", b, "")
	want = []Need{{ID: a, Place: "Done", Met: true}, {ID: b, Place: "Stopped", Lost: true}}
	see()
	// In line, started anyway.
	hand(t, f, id, LaneWaiting, HandMove{})
	if l := f.QueueList(); !strings.Contains(l, `T-3 "Waits" (waiting; needs T-1 (Done), T-2 (Stopped))`) {
		t.Fatalf("task_list:\n%s", l)
	}
	mergeTask(f, id)
	// A finished task keeps them on the list, for its view; not on the board.
	for _, c := range f.Board().Tasks {
		if c.ID == id && c.Needs != nil {
			t.Fatalf("board: %+v", c.Needs)
		}
	}
	for _, s := range f.Items() {
		if s.ID == id {
			same("list", s.Needs)
		}
	}
}

func TestTheLeadIsToldToUseNeeds(t *testing.T) {
	p := extRun(t, "", `const c = tools.task_create, e = tools.task_edit;
console.log([c.description, c.parameters.properties.needs.description, e.description, e.parameters.properties.needs.description].join("|"));`)
	for _, s := range []string{"name them in needs, never only in the text", `e.g. ["T-9"]`, "[] drops them", "you are told once"} {
		if !strings.Contains(p, s) {
			t.Errorf("the tools' descriptions have no %q", s)
		}
	}
}
