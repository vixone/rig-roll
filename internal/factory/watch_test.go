package factory

import (
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// watched is a held team with a planner, a builder and a reviewer.
func watched(t *testing.T) *Factory {
	t.Helper()
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	return f
}

// in makes a task and puts it in a lane by hand.
func in(t *testing.T, f *Factory, title, lane string) string {
	t.Helper()
	id := newTask(f, title)
	if lane == LaneMerging {
		hand(t, f, id, LaneBuilding, HandMove{})
	}
	if lane != LaneWaiting {
		hand(t, f, id, lane, HandMove{})
	}
	return id
}

// pass runs one watchdog pass, after do (may be nil) changed the task.
func pass(f *Factory, id string, do func(it *Item)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if do != nil {
		do(f.items[id])
	}
	f.watchOnce()
}

func openCards(it *Item) (out []*Decision) {
	for _, d := range it.Decisions {
		if runKinds[d.Kind] && d.Answer == "" && !d.Withdrawn {
			out = append(out, d)
		}
	}
	return out
}

func repairLines(t *testing.T, f *Factory, id string) (n int) {
	t.Helper()
	for _, l := range moveLines(t, f) {
		if l.Task == id && strings.HasPrefix(l.Why, "Repair") {
			n++
		}
	}
	return n
}

// oneCard checks that the task is with the owner on one card of rig-roll's
// own that says what Yes does, also after more passes, and that Yes on it
// takes the task on.
func oneCard(t *testing.T, f *Factory, id, yes string, words ...string) {
	t.Helper()
	pass(f, id, nil)
	pass(f, id, nil)
	it := item(t, f, id)
	cards := openCards(it)
	if it.Lane != LaneOwner || len(cards) != 1 || cards[0].Kind != "lane" {
		t.Fatalf("lane %s with %d cards", it.Lane, len(cards))
	}
	if ev := cards[0].Evidence; len(ev) == 0 || ev[0] != yes {
		t.Errorf("the card says %q, want first %q", ev, yes)
	}
	for _, w := range words {
		if !strings.Contains(cards[0].Question, w) {
			t.Errorf("the card lacks %q: %s", w, cards[0].Question)
		}
	}
	if err := f.Answer(cards[0].ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if it = item(t, f, id); it.Lane == LaneOwner || it.Lane == LaneDone || it.Run.Paused != "" {
		t.Fatalf("Yes left it in %s, paused %q", it.Lane, it.Run.Paused)
	}
}

// yesWords is what Yes does on the card of a task stuck in a lane.
var yesWords = map[string]string{
	LaneWaiting:  "Yes puts it back in line to start.",
	LaneBuilding: "Yes tries again at build.",
	LaneLead:     "Yes hands it to the Lead again.",
	LaneMerging:  "Yes tries the merge again.",
}

// Per kind of lane: the proof is taken away before every pass; two repairs
// bring it back, the third time the owner is asked, once.
func TestATaskOutOfLineIsRepairedTwiceThenAsked(t *testing.T) {
	paused := func(it *Item) { it.Run.Paused = "decision" } // and no card
	ended := func(it *Item) { it.Run.Step = "done" }
	for _, c := range []struct {
		name, lane, step string
		harm             func(*Item)
	}{
		{"line, paused", LaneWaiting, "start", paused},
		{"line, ended", LaneWaiting, "restart", ended},
		{"work, paused", LaneBuilding, "work", paused},
		{"work, ended", LaneBuilding, "work", ended},
		{"lead, paused", LaneLead, "size", paused},
		{"lead, ended", LaneLead, "route", ended},
		{"merge, paused", LaneMerging, "merge", paused},
		{"merge, ended", LaneMerging, "merge", ended},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := watched(t)
			id := in(t, f, "Stale", c.lane)
			if c.step == "restart" {
				hand(t, f, id, LaneBuilding, HandMove{})
				hand(t, f, id, LaneOwner, HandMove{})
				hand(t, f, id, LaneWaiting, HandMove{})
			}
			for n := 1; n <= 2; n++ {
				pass(f, id, c.harm)
				it := item(t, f, id)
				if it.Lane != c.lane || it.Repairs != n || it.Active != "queued" || it.Run.Step != c.step || repairLines(t, f, id) != n {
					t.Fatalf("after repair %d: lane %s, repairs %d, active %q, step %s, %d lines", n, it.Lane, it.Repairs, it.Active, it.Run.Step, repairLines(t, f, id))
				}
				pass(f, id, nil) // healthy: nothing more is done
				if it := item(t, f, id); it.Repairs != n {
					t.Fatalf("a healthy task was repaired")
				}
			}
			pass(f, id, c.harm)
			words := "stands still in " + LaneName(c.lane)
			oneCard(t, f, id, yesWords[c.lane], id, words)
		})
	}
}

func TestABlockedTaskWhoseNeedIsGoneEndsWithTheOwner(t *testing.T) {
	f := watched(t)
	a, b := newTask(f, "First"), newTask(f, "Second")
	hand(t, f, b, LaneBlocked, HandMove{Need: a})
	for i := 0; i < 4; i++ {
		pass(f, b, nil)
	}
	if n := repairLines(t, f, b); n != 0 {
		t.Fatalf("%d repairs while its need is open", n)
	}
	f.mu.Lock()
	gone := f.items[a]
	delete(f.items, a)
	f.mu.Unlock()
	t.Cleanup(func() { f.mu.Lock(); f.items[a] = gone; f.mu.Unlock() })
	for n := 1; n <= 2; n++ {
		pass(f, b, nil)
		if it := item(t, f, b); it.Lane != LaneBlocked || it.Repairs != n {
			t.Fatalf("lane %s, repairs %d, want %d", it.Lane, it.Repairs, n)
		}
	}
	pass(f, b, nil)
	oneCard(t, f, b, "Yes starts it without waiting for "+a+".", b+" waits for "+a+", which is gone")
	pass(f, b, nil)
	if got := laneOfTask(f, b); got != LaneWaiting {
		t.Fatalf("Yes put it in %s", got)
	}
}

func TestATaskWithTheOwnerAndNoCardGetsOneAtOnce(t *testing.T) {
	f := watched(t)
	id := in(t, f, "Unasked", LaneOwner)
	pass(f, id, func(it *Item) { it.Decisions, it.Run.Step = nil, "done" })
	oneCard(t, f, id, "Yes goes on at the start.", "Nothing was asked about "+id)
}

// A card whose task stands in another lane: the task goes to the card's
// lane, and the card can be answered there.
func TestACardInTheWrongLaneTakesItsTaskAlong(t *testing.T) {
	f := watched(t)
	id := in(t, f, "Mislaid", LaneBuilding)
	pass(f, id, func(it *Item) {
		it.Gen += 3
		it.Decisions = append(it.Decisions, &Decision{ID: "D-90", Kind: "limit", Question: "Again?", Gen: 1})
	})
	if it := item(t, f, id); it.Lane != LaneOwner || len(openCards(it)) != 1 {
		t.Fatalf("lane %s, %d cards", it.Lane, len(openCards(it)))
	}
	if err := f.Answer("D-90", "yes", ""); err != nil {
		t.Fatal(err)
	}
	if got := laneOfTask(f, id); got != LaneBuilding {
		t.Fatalf("Yes put it in %s", got)
	}
}

// A driven task nobody works on: one miss is a step between two owners, two
// in a row are repaired by letting its run go.
func TestADrivenTaskNobodyWorksOnIsRepaired(t *testing.T) {
	for _, lane := range []string{LaneBuilding, LaneLead, LaneMerging} {
		t.Run(lane, func(t *testing.T) {
			f := watched(t)
			id := in(t, f, "Ghost", lane)
			f.mu.Lock()
			f.active = append(f.active, id)
			gen := f.items[id].Gen
			f.mu.Unlock()
			t.Cleanup(func() { f.mu.Lock(); f.active = nil; f.mu.Unlock() })
			for i := 1; i <= 4; i++ {
				pass(f, id, nil)
				if it := item(t, f, id); it.Repairs != i/2 || it.Gen != gen+i/2 || it.Lane != lane {
					t.Fatalf("pass %d: repairs %d, gen %d (from %d), lane %s", i, it.Repairs, it.Gen, gen, it.Lane)
				}
			}
			pass(f, id, nil)
			pass(f, id, nil)
			oneCard(t, f, id, yesWords[lane], "stands still in "+LaneName(lane))
		})
	}
}

// A waiting rebuild parks the runs: a driven task is left alone meanwhile.
func TestADrainRepairsNoDrivenTask(t *testing.T) {
	f := watched(t)
	id, line := in(t, f, "Parking", LaneBuilding), in(t, f, "In line", LaneWaiting)
	f.SetDrain(true)
	f.mu.Lock()
	f.active = append(f.active, id)
	f.mu.Unlock()
	for i := 0; i < 5; i++ {
		pass(f, id, nil)
	}
	f.mu.Lock()
	f.active = nil
	f.mu.Unlock()
	if repairLines(t, f, id)+repairLines(t, f, line) != 0 || laneOfTask(f, id) != LaneBuilding {
		t.Fatal("repaired during a drain")
	}
}

// What a driven task may wait for, each over several passes.
func TestWorkUnderWayIsLeftAlone(t *testing.T) {
	turn := func(began time.Time) func(*Factory, *Item) {
		return func(f *Factory, it *Item) {
			f.st.LeadQueue = append(f.st.LeadQueue, &LeadTurn{ID: "L-90", Task: it.ID, Kind: "route", Running: true, Began: began.UTC().Format(time.RFC3339Nano)})
		}
	}
	for _, c := range []struct {
		name, lane string
		do         func(f *Factory, it *Item)
		undo       func(f *Factory)
	}{
		{"a long stage", LaneBuilding, func(f *Factory, it *Item) { f.busy["builder-1"] = it.ID }, nil},
		{"waits for a copy", LaneBuilding, func(f *Factory, it *Item) { f.lineAt[lineKey("builder", it.ID)] = time.Now() }, nil},
		{"waits for an answer", LaneBuilding, func(f *Factory, it *Item) {
			it.Run.Asking = true
			it.Decisions = append(it.Decisions, &Decision{ID: "D-90", Kind: "ask", Stage: it.Run.Stage, Question: "Which?"})
		}, nil},
		{"a check runs", LaneMerging, func(f *Factory, it *Item) { f.checkJobs.Add(1) }, func(f *Factory) { f.checkJobs.Add(-1) }},
		{"a merge runs", LaneMerging, func(f *Factory, it *Item) { it.Merging = true }, nil},
		{"a Lead turn of 19 minutes", LaneLead, turn(time.Now().Add(-19 * time.Minute)), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := watched(t)
			id := in(t, f, "Busy", c.lane)
			f.mu.Lock()
			f.active = append(f.active, id)
			c.do(f, f.items[id])
			f.mu.Unlock()
			for i := 0; i < 6; i++ {
				pass(f, id, nil)
			}
			if it := item(t, f, id); it.Lane != c.lane || repairLines(t, f, id) != 0 {
				t.Errorf("lane %s, %d repairs", it.Lane, repairLines(t, f, id))
			}
			f.mu.Lock()
			if c.name == "a long stage" && f.busy["builder-1"] != id {
				t.Error("the copy was released")
			}
			f.active, f.st.LeadQueue, f.busy = nil, nil, map[string]string{}
			f.lineAt = map[string]time.Time{}
			f.mu.Unlock()
			if c.undo != nil {
				c.undo(f)
			}
		})
	}
}

// A copy held for a task that is not in its own work lane is let go and
// takes the next task.
func TestACopyHeldForATaskThatMovedOnIsReleased(t *testing.T) {
	for _, c := range []struct {
		name string
		move func(t *testing.T, f *Factory, id string)
	}{
		{"with the Lead", func(t *testing.T, f *Factory, id string) { hand(t, f, id, LaneLead, HandMove{}) }},
		{"at the reviewer", func(t *testing.T, f *Factory, id string) { hand(t, f, id, LaneReviewing, HandMove{}) }},
		{"ended", func(t *testing.T, f *Factory, id string) {
			hand(t, f, id, LaneStopped, HandMove{})
			hand(t, f, id, LaneDone, HandMove{})
		}},
		{"stopped", func(t *testing.T, f *Factory, id string) { hand(t, f, id, LaneStopped, HandMove{}) }},
		{"gone", func(t *testing.T, f *Factory, id string) { f.mu.Lock(); delete(f.items, id); f.mu.Unlock() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := watched(t)
			id, next := in(t, f, "Moved", LaneBuilding), in(t, f, "Next", LaneBuilding)
			c.move(t, f, id)
			f.mu.Lock()
			defer f.mu.Unlock()
			f.busy["builder-1"] = id // left over
			it := f.items[next]
			if f.freeCopy(it, f.role("builder")) != nil {
				t.Fatal("the held copy is free already")
			}
			f.watchOnce()
			if m := f.freeCopy(it, f.role("builder")); m == nil || len(f.busy) != 0 || len(f.ending) != 0 {
				t.Fatalf("free %v, busy %v, ending %v", m, f.busy, f.ending)
			}
		})
	}
}

// The whole way: the Builder is held for a stopped task, and a second task
// that waits for it is built once the watchdog has looked.
func TestAStaleHoldNoLongerIdlesTheLine(t *testing.T) {
	old := watchEvery
	watchEvery = 50 * time.Millisecond
	t.Cleanup(func() { watchEvery = old })
	f, _ := held(t, buildOnly, "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it."})
	id := newTask(f, "Held")
	f.StopTask("lead", id, "")
	f.mu.Lock()
	f.busy["builder-1"] = id
	f.mu.Unlock()
	next := newTask(f, "Next")
	run(f)
	waitFor(t, "the next task built", func() bool { return len(item(t, f, next).Run.Log) == 1 })
}

// A task out of the engine's reach in Merging is this watchdog's alone; once
// back in line it does not get a second repair from mergewatch.go.
func TestMergingIsNotRepairedByBothWatchdogs(t *testing.T) {
	r := newMergeRig(t, true)
	r.moves = true
	id := r.merging("Unreachable")
	r.set(id, func(it *Item) { it.Run.Paused = "decision" })
	r.every(0, 5*time.Minute)
	if len(r.repairs) != 0 {
		t.Fatalf("its check was run: %v", r.repairs)
	}
	pass(r.f, id, nil)
	r.every(5*time.Minute, 14*time.Minute)
	if len(r.repairs) != 0 || len(r.stuck(id)) != 0 || repairLines(t, r.f, id) != 1 {
		t.Fatalf("checks %v, %d Lead turns, %d repairs", r.repairs, len(r.stuck(id)), repairLines(t, r.f, id))
	}
	r.at(16 * time.Minute)
	if s := r.stuck(id); len(s) != 1 || !strings.Contains(s[0].Prompt, "after rig-roll put it back in line") {
		t.Fatalf("the Lead's turns: %+v", s)
	}
}

// After a restart one pass runs before any loop starts.
func TestAStaleTaskIsRepairedAsTheTeamOpens(t *testing.T) {
	f, dir := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := in(t, f, "Stale", LaneBuilding)
	f.mu.Lock()
	f.items[id].Run.Step = "done"
	f.saveItem(f.items[id])
	f.mu.Unlock()
	f.Close()
	f = heldOpen(t, dir) // no loop runs in it
	if it := item(t, f, id); it.Run.Step != "work" || it.Active != "queued" || it.Repairs != 1 {
		t.Fatalf("step %s, active %q, repairs %d", it.Run.Step, it.Active, it.Repairs)
	}
}

// A task that says how it ended is not run again: it goes to Done, whatever
// open lane its file has.
func TestAnEndedTaskInAnOpenLaneGoesToDone(t *testing.T) {
	for _, lane := range []string{LaneMerging, LaneOwner} {
		f := watched(t)
		id := in(t, f, "Over", lane)
		pass(f, id, func(it *Item) { it.Decisions, it.Run.Step, it.Ended = nil, "done", EndNotMerged })
		if it := item(t, f, id); it.Lane != LaneDone || it.Ended != EndNotMerged || len(openCards(it)) != 0 {
			t.Fatalf("from %s: lane %s, ended %q, %d cards", lane, it.Lane, it.Ended, len(openCards(it)))
		}
	}
}

// A copy still in its turn when its task is stopped behind its back: a real
// running stage is left alone, then the turn is ended and the copy is free
// once it has.
func TestACopyInATurnOnAMovedTaskIsStopped(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	slowBuild(t, 60000)
	f := open(t, dir)
	id := newTask(f, "Long")
	waitFor(t, "the builder's turn", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		m := f.copyNamed("builder-1")
		m.mu.Lock()
		defer m.mu.Unlock()
		return f.busy["builder-1"] == id && m.status == "working"
	})
	for i := 0; i < 4; i++ {
		pass(f, id, nil)
	}
	if n := repairLines(t, f, id); n != 0 || f.BusyWith()["builder-1"] != id {
		t.Fatalf("%d repairs of a running stage, busy %v", n, f.BusyWith())
	}
	f.mu.Lock()
	f.park(f.items[id], LaneStopped, EndStopped)
	f.watchOnce()
	held, ending := f.busy["builder-1"], f.ending["builder-1"]
	f.mu.Unlock()
	if held != "" || ending != id {
		t.Fatalf("held for %q, ending %q", held, ending)
	}
	waitFor(t, "the copy free", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.ending) == 0 && !f.isActive(id)
	})
}
