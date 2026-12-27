package factory

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// lineUp puts hand-made tasks where a test wants them: active are driven
// now, line are in line in that order. A task with no lane gets the one its
// fields mean. The caller holds f.mu, or nothing else uses f.
func lineUp(f *Factory, active []string, line ...string) {
	f.active = active
	if f.def == nil {
		f.def, f.git = testDef, true
	}
	for _, id := range line {
		if f.items[id].Lane == "" {
			f.items[id].Rank = f.nextRank()
		}
	}
	for _, id := range slices.Sorted(maps.Keys(f.items)) {
		if it := f.items[id]; isTask(it) && it.Lane == "" {
			f.shift(it, laneSays(f, it), "rig-roll", "Put there by the test.")
		}
	}
	f.seatLanes()
	for _, id := range line {
		f.items[id].Rank = f.nextRank()
	}
}

// askFor has the tasks' stages wait for a copy of a role, in that order.
// The caller holds f.mu.
func askFor(f *Factory, role string, ids ...string) {
	for i, id := range ids {
		f.lineAt[lineKey(role, id)] = time.Now().Add(time.Duration(i) * time.Second)
	}
}

// laneSays is the lane a task's other fields mean: its derived ones when it
// is parked, else its card or its step.
func laneSays(f *Factory, it *Item) string {
	switch it.Run.Paused {
	case "backlog", "blocked", "handed", "stopped":
		return it.Run.Paused
	case "closed":
		if it.Lane == LaneStopped {
			return LaneStopped
		}
		return LaneDone
	}
	if it.State == "done" {
		return LaneDone
	}
	return f.laneMeant(it)
}

// Only lanes.go sets the run's step, what is derived from the lane, and the
// rank a lane change gives; everything else goes through its moves.
func TestOnlyLanesGoSetsWhatHangsOnTheLane(t *testing.T) {
	set := regexp.MustCompile(`\.(Step|Paused|State)\s*(,[^=]*)?=[^=]`)
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		if name == "lanes.go" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(name)
		for i, line := range strings.Split(string(b), "\n") {
			code, _, _ := strings.Cut(line, "//")
			if name == "scaling.go" && strings.Contains(code, "s.State = ") {
				continue // the top bar's scaling sign
			}
			if set.MatchString(code) {
				t.Errorf("%s:%d sets a run's step or a derived field: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// The lane is on disk before its line is in the moves log, and the derived
// fields go with it.
func TestTheLaneIsWrittenBeforeItsMove(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "First")
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	before := len(moveLines(t, f))
	f.advance(it, "work", "build")
	it.Summary = "Builder is building."
	if n := len(moveLines(t, f)); n != before {
		t.Fatal("the move is logged before the task is saved")
	}
	f.saveItem(it)
	b, _ := os.ReadFile(f.itemPath(id))
	var saved Item
	json.Unmarshal(b, &saved)
	lines := moveLines(t, f)
	last := lines[len(lines)-1]
	if saved.Lane != LaneBuilding || saved.State != "open" || len(lines) != before+1 || last.To != LaneBuilding || last.Why != "Builder is building." || last.Gen != saved.Gen {
		t.Fatalf("saved %+v, line %+v", saved, last)
	}
}

// Every task that waits on the Lead after a stage, or on the owner, frees
// its place; the Lead's first turns on a new task and a stage the Lead
// works itself do not.
func TestWaitingOnTheLeadOrTheOwnerFreesThePlace(t *testing.T) {
	f := handMadeAs(t, []string{"builder:implement:1:1", "reviewer:review"},
		taskAt("T-1", "build", "work"), task71("T-2", "start"))
	f.mu.Lock()
	lineUp(f, []string{"T-1"}, "T-2")
	f.st.Pins = nil
	it := f.items["T-1"]
	owed := func(what string, want bool) {
		t.Helper()
		f.saveItem(it)
		n, held := 0, false
		if want {
			n = 1
		}
		if _, _, held = f.newTaskHold(0); f.openTasks() != n || held != want {
			t.Errorf("%s: %d open tasks, new tasks held %v; want %d, %v", what, f.openTasks(), held, n, want)
		}
	}
	owed("building", true)
	f.advance(it, "size", "")
	owed("the Lead's size turn", true)
	f.goLane(it, LaneLead)
	f.advance(it, "route", "")
	owed("the first route", true)
	f.advance(it, "work", "build")
	f.advance(it, "gates", "build")
	f.goLane(it, LaneLead)
	owed("a gate the Lead looks at", false)
	f.advance(it, "route", "build")
	owed("the Lead's choice after a stage", false)
	f.advance(it, "report", "build")
	owed("the report", false)
	f.advance(it, "work", "build")
	owed("sent back to the Builder", true)
	f.raise(it, &Decision{Kind: "limit", Question: "Again?"})
	owed("a card on the owner", false)
	d := runCard(it)
	d.To = "lead"
	f.seatCard(it)
	owed("the same card held by the Lead", false)
	it.Work = "" // the shared folder: tasks take turns there
	owed("in the shared folder", true)
	f.mu.Unlock()
}

// On a running team: the Lead takes long over a gate, and the next task
// starts meanwhile, though the limit is one.
func TestTheNextTaskStartsWhileTheLeadThinks(t *testing.T) {
	dir := project(t, gated, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "The blueprint has a gate here", Reply: "QUESTION: Start building?\nASK: yes", DelayMs: 60000})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the Lead on T-1's gate", func() bool {
		it := item(t, f, "T-1")
		return it.Lane == LaneLead && it.Run.Step == "gates" && it.Active == "running"
	})
	f.Say("lead", "Make beta", "")
	waitFor(t, "T-2 to start", func() bool { return item(t, f, "T-2").Run.Step != "start" })
	if it := item(t, f, "T-1"); it.Lane != LaneLead || it.Active != "running" {
		t.Fatalf("T-1 is in %s, %q", it.Lane, it.Active)
	}
}

// Continue takes a stopped task on, whichever lane it was stopped in and
// whoever or whatever stopped it.
func TestContinueWorksFromEveryLane(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	need := newTask(f, "Needed first")
	stops := map[string]func(id string){
		"by hand": func(id string) {
			if err := f.stopTask(id, "you", ""); err != nil {
				t.Fatal(err)
			}
		},
		"by a fault": func(id string) {
			f.mu.Lock()
			f.park(f.items[id], LaneStopped, "")
			f.saveItem(f.items[id])
			f.mu.Unlock()
		},
	}
	want := map[string]string{LaneWaiting: LaneWaiting, LaneBlocked: LaneBlocked, LanePlanning: LanePlanning, LaneBuilding: LaneBuilding,
		LaneReviewing: LaneReviewing, LaneLead: LaneLead, LaneMerging: LaneMerging, LaneOwner: LaneBuilding}
	for how, stop := range stops {
		for from, to := range want {
			id := newTask(f, "Stopped "+how+" in "+from)
			for _, l := range pathTo[from] {
				hand(t, f, id, l, HandMove{Need: need})
			}
			if from == LaneOwner && how == "by a fault" {
				continue // its card is open: only an answer stops it
			}
			stop(id)
			if it := item(t, f, id); it.Lane != LaneStopped || it.LanePrev != from || it.Rank != 0 {
				t.Fatalf("%s in %s: lane %s, before it %s, rank %v", how, from, it.Lane, it.LanePrev, it.Rank)
			}
			if err := f.Continue(id); err != nil {
				t.Fatalf("%s in %s: %v", how, from, err)
			}
			it := item(t, f, id)
			if it.Lane != to || it.State == "done" || it.Ended != "" || (it.Active == "queued") != (to != LaneBlocked) {
				t.Errorf("%s in %s: lane %s, want %s; state %s, ended %q, active %q", how, from, it.Lane, to, it.State, it.Ended, it.Active)
			}
			if to == LaneBlocked && it.Summary != "Blocked: it needs "+need+" merged first." {
				t.Errorf("blocked again: %q", it.Summary)
			}
		}
	}
	// Once what it needs is merged, a task stopped while blocked goes on.
	id := newTask(f, "Needs it")
	hand(t, f, id, LaneBlocked, HandMove{Need: need})
	stops["by hand"](id)
	f.mu.Lock()
	f.items[need].Ended = EndMerged
	f.mu.Unlock()
	if err := f.Continue(id); err != nil {
		t.Fatal(err)
	}
	if got := laneOfTask(f, id); got != LaneWaiting {
		t.Fatalf("its need is merged, and it is in %s", got)
	}
}

// Continue on a task the watchdog, or a hand, moved to the owner is the Yes
// of its card.
func TestContinueOnATaskTheWatchdogMoved(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Moved")
	hand(t, f, id, LaneLead, HandMove{})
	f.mu.Lock()
	f.toOwner(f.items[id], CardWords{Question: "The Lead did not answer. Go on?"}, nil, "", "No answer twice.")
	f.mu.Unlock()
	if got := laneOfTask(f, id); got != LaneOwner {
		t.Fatalf("lane %s", got)
	}
	if err := f.Continue(id); err != nil {
		t.Fatal(err)
	}
	it := item(t, f, id)
	if d := lastKind(it, "lane"); it.Lane != LaneLead || it.Active != "queued" || d.Answer != "yes" || d.By != "you" {
		t.Fatalf("lane %s, active %q, card %+v", it.Lane, it.Active, d)
	}
	if err := f.Continue(id); err == nil || !strings.Contains(err.Error(), "has not stopped") {
		t.Fatalf("Continue on a task in line: %v", err)
	}
}

// A question on a finished task waits on the owner, and the task stays done.
func TestAQuestionOnADoneTaskKeepsItDone(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Over")
	hand(t, f, id, LaneLead, HandMove{})
	hand(t, f, id, LaneDone, HandMove{})
	if _, err := f.AskOwner("builder", askWords("Keep the old name?"), nil, id); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	n := len(f.waiting())
	f.mu.Unlock()
	if it := item(t, f, id); n != 1 || it.State != "done" || it.Lane != LaneDone {
		t.Fatalf("%d waiting, state %s, lane %s", n, it.State, it.Lane)
	}
	if err := f.Answer(pending(item(t, f, id)).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if it := item(t, f, id); it.State != "done" || it.Stuck {
		t.Fatalf("after the answer: state %s, stuck %v", it.State, it.Stuck)
	}
}
