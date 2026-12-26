package factory

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// held opens a factory whose loops stay idle: the test moves its tasks.
func held(t *testing.T, blueprint string, workers ...string) (*Factory, string) {
	t.Helper()
	dir := project(t, blueprint, workers...)
	pitest.Use(t)
	return heldOpen(t, dir), dir
}

func heldOpen(t *testing.T, dir string) *Factory {
	t.Helper()
	holdEngine = true
	t.Cleanup(func() { holdEngine = false })
	return open(t, dir)
}

// openUnswept opens a running factory whose start sweeps nothing, for a test
// that saves what belongs to a task that is not there yet.
func openUnswept(t *testing.T, dir string) *Factory {
	t.Helper()
	f := heldOpen(t, dir)
	f.startWork()
	return f
}

// run starts the loops of a held factory.
func run(f *Factory) {
	f.engine.Add(3)
	go f.loop()
	go f.leadLoop()
	go f.watchLoop()
	f.wakeEngine()
}

func newTask(f *Factory, title string) string {
	return f.newConversationFrom("Please: "+title, title, "you", nil, nil)
}

func laneOfTask(f *Factory, id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.items[id].Lane
}

// hand moves a task by hand from where it is now.
func hand(t *testing.T, f *Factory, id, to string, o HandMove) {
	t.Helper()
	o.Seen = laneOfTask(f, id)
	o.Sure = true
	if _, err := f.MoveLaneByOwner(id, to, o); err != nil {
		t.Fatalf("%s %s → %s: %v", id, o.Seen, to, err)
	}
}

func moveLines(t *testing.T, f *Factory) []MoveLine {
	t.Helper()
	var out []MoveLine
	for _, line := range strings.Split(movesText(t, f), "\n") {
		var l MoveLine
		if json.Unmarshal([]byte(line), &l) == nil {
			out = append(out, l)
		}
	}
	return out
}

// movesText is every month of the moves log, one after the other.
func movesText(t *testing.T, f *Factory) string {
	t.Helper()
	files, err := monthFiles(filepath.Join(f.Dir(), "logs"), "moves-", ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(b)
	}
	return out.String()
}

func movesHave(t *testing.T, f *Factory, part string) bool {
	for _, l := range moveLines(t, f) {
		if strings.Contains(l.Why, part) {
			return true
		}
	}
	return false
}

// snapshot is every item and the state as JSON, to see that a refused
// move changed nothing.
func snapshot(f *Factory) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, _ := json.Marshal(struct {
		Items map[string]*Item
		Queue []string
		Lead  []*LeadTurn
		Busy  map[string]string
	}{f.items, idsOf(f.line()), f.st.LeadQueue, f.busy})
	return string(b)
}

// pathTo is a way by hand from Waiting to every lane.
var pathTo = map[string][]string{
	LaneBacklog: {LaneBacklog}, LaneWaiting: nil, LaneBlocked: {LaneBlocked}, LanePlanning: {LanePlanning}, LaneBuilding: {LaneBuilding},
	LaneReviewing: {LaneReviewing}, LaneLead: {LaneLead}, LaneOwner: {LaneBuilding, LaneOwner}, LaneStopped: {LaneBuilding, LaneStopped},
	LaneMerging: {LaneBuilding, LaneMerging}, LaneDone: {LaneLead, LaneDone},
}

// The table itself: every pair it lists is a move, every other pair is
// refused and changes nothing.
func TestEveryMoveInTheTableWorksAndNoOther(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	// A task with no run: saving it moves nothing by itself.
	it := &Item{ID: "T-99", Kind: "conversation", Title: "Table"}
	for _, from := range Lanes {
		for _, to := range Lanes {
			f.mu.Lock()
			if it.Lane != from {
				f.shift(it, from, "test", "seated for the table")
			}
			before, _ := json.Marshal(it)
			gen := it.Gen
			err := f.move(it, to, "test", "the table")
			after, _ := json.Marshal(it)
			f.mu.Unlock()
			want := inList(f.movesFrom(from), to)
			switch {
			case want && err != nil:
				t.Errorf("%s → %s refused: %v", from, to, err)
			case want && (it.Lane != to || it.Gen != gen+1):
				t.Errorf("%s → %s: lane %s gen %d", from, to, it.Lane, it.Gen)
			case !want && err == nil:
				t.Errorf("%s → %s was allowed", from, to)
			case !want && string(before) != string(after):
				t.Errorf("%s → %s refused, yet the task changed", from, to)
			}
		}
	}
}

// By hand: from every lane, each move of the table works and leaves the
// run's own fields in the same lane (rule j); every other one is refused
// with nothing changed.
//
// At the guard's 3 s line: some 60 tasks get a branch and a folder on the
// way, which is 120 starts of git.
func TestEveryHandMoveInTheTableWorks(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	need := newTask(f, "Needed first")
	reach := func(n string, lane string) string {
		id := newTask(f, n)
		if lane == LaneHanded { // only a hand-over puts a task there
			if err := f.Hand(id, Away{Key: id, Team: "x", Name: "X"}); err != nil {
				t.Fatal(err)
			}
		}
		for _, l := range pathTo[lane] {
			hand(t, f, id, l, HandMove{Need: need})
		}
		if got := laneOfTask(f, id); got != lane {
			t.Fatalf("could not reach %s: in %s", lane, got)
		}
		return id
	}
	for _, from := range Lanes {
		still := reach("Refused from "+from, from)
		for _, to := range Lanes {
			if !inList(f.movesFrom(from), to) || to == LaneHanded || from == LaneHanded && !outOfHanded(to) {
				before := snapshot(f)
				_, err := f.MoveLaneByOwner(still, to, HandMove{Seen: from, Sure: true, Need: need})
				if err == nil {
					t.Fatalf("%s → %s by hand was allowed", from, to)
				}
				if snapshot(f) != before {
					t.Fatalf("%s → %s refused (%v), yet something changed", from, to, err)
				}
				continue
			}
			id := reach(from+" to "+to, from)
			hand(t, f, id, to, HandMove{Need: need})
			f.mu.Lock()
			it := f.items[id]
			now := laneSays(f, it)
			f.mu.Unlock()
			if it.Lane != to || now != to {
				t.Fatalf("%s → %s: lane %s, the run says %s (step %s, paused %q)", from, to, it.Lane, now, it.Run.Step, it.Run.Paused)
			}
		}
	}
}

// No code outside lanes.go sets Lane.
func TestOnlyLanesGoSetsTheLane(t *testing.T) {
	set := regexp.MustCompile(`\.Lane\s*=[^=]|[{,\s]Lane:\s`)
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		if name == "lanes.go" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(name)
		for i, line := range strings.Split(string(b), "\n") {
			if set.MatchString(line) {
				t.Errorf("%s:%d sets Lane: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// A recorded copy of a team's items and state.json (made by
// testdata/lanes/make.py, with every text and most finished work items left
// out) loads with every task in exactly one lane, the one its run means, and
// none lost (§7).
func TestTodaysTeamLoadsIntoLanes(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement:2:4", "reviewer:review")
	pitest.Use(t)
	src := filepath.Join("testdata", "lanes")
	os.MkdirAll(filepath.Join(dir, ".rig-roll", "items"), 0o755)
	names, _ := filepath.Glob(filepath.Join(src, "items", "*.json"))
	tasks, open := 0, map[string]bool{}
	for _, p := range names {
		b, _ := os.ReadFile(p)
		os.WriteFile(filepath.Join(dir, ".rig-roll", "items", filepath.Base(p)), b, 0o644)
		var it Item
		json.Unmarshal(b, &it)
		if it.Kind == "conversation" && it.Run != nil {
			tasks++
			if it.State != "done" {
				open[it.ID] = true
			}
		}
	}
	b, _ := os.ReadFile(filepath.Join(src, "state.json"))
	os.WriteFile(filepath.Join(dir, ".rig-roll", "state.json"), b, 0o644)
	if tasks < 50 || len(open) == 0 {
		t.Fatalf("the test data has %d tasks, %d open", tasks, len(open))
	}
	f := heldOpen(t, dir)
	f.mu.Lock()
	defer f.mu.Unlock()
	seen := 0
	for _, it := range f.items {
		if it.Kind != "conversation" || it.Run == nil {
			continue
		}
		seen++
		if !f.hasLane(it.Lane) {
			t.Errorf("%s has no lane: %q", it.ID, it.Lane)
		}
		if now := laneSays(f, it); now != it.Lane {
			t.Errorf("%s is in %s, its run says %s", it.ID, it.Lane, now)
		}
		if open[it.ID] && (it.Lane == LaneDone || it.Lane == LaneStopped) {
			t.Errorf("open task %s was put in %s", it.ID, it.Lane)
		}
		if ok, what := f.proofOf(it); !ok {
			t.Errorf("%s in %s has no proof: %s", it.ID, it.Lane, what)
		}
	}
	if seen != tasks {
		t.Fatalf("%d tasks loaded, %d in the files", seen, tasks)
	}
	old := 0
	for _, l := range moveLines(t, f) {
		if l.From == "old" {
			old++
		}
	}
	if old != tasks {
		t.Fatalf("%d tasks seated from old, want %d", old, tasks)
	}
}

// t62 saves a task the way T-62 was left on Dec 21: at the report step, in
// the Lead's lane, with no Lead turn and out of line.
func t62(t *testing.T, dir string) {
	t.Helper()
	it := Item{ID: "T-1", Kind: "conversation", Member: "lead", Title: "Replay", State: "open", Created: now(),
		Run: &Run{Step: "report", Stage: "build", Request: "Replay", Visits: map[string]int{}}}
	b, _ := json.Marshal(it)
	var m map[string]any
	json.Unmarshal(b, &m)
	m["lane"], m["gen"] = "lead", 4 // saved by a build with lanes
	b, _ = json.Marshal(m)
	os.MkdirAll(filepath.Join(dir, ".rig-roll", "items"), 0o755)
	os.WriteFile(filepath.Join(dir, ".rig-roll", "items", "T-1.json"), b, 0o644)
	os.WriteFile(filepath.Join(dir, ".rig-roll", "state.json"), []byte(`{"counters":{"T":1}}`), 0o644)
}

// The T-62 replay, first half: on Dec 21 the task was open and out of line,
// and nothing ran it. The lane is the line now: it is taken on by itself.
func TestT62ReplayTheLaneIsTheLine(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	t62(t, dir)
	f := heldOpen(t, dir)
	f.mu.Lock()
	it := f.items["T-1"]
	ok, what := f.proofOf(it)
	in, lane := f.inLine(it), it.Lane
	f.mu.Unlock()
	if !ok || !in || lane != LaneLead {
		t.Fatalf("in line %v, lane %s, proof %v %s", in, lane, ok, what)
	}
	if id := f.nextRunnable(); id != "T-1" {
		t.Fatalf("the engine takes %q", id)
	}
	f.mu.Lock()
	f.active = nil
	f.mu.Unlock()
}

// The T-62 replay, second half: on a real engine the report turn is asked
// again; a Lead that never answers ends with the owner and a card, never
// staying put.
func TestT62ReplayALeadThatNeverAnswersEndsWithTheOwner(t *testing.T) {
	oldEvery, oldPatience := watchEvery, leadPatience
	watchEvery, leadPatience = 40e6, 200e6
	t.Cleanup(func() { watchEvery, leadPatience = oldEvery, oldPatience })
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "Write a short report", Reply: "Too late.", DelayMs: 60000})
	t62(t, dir)
	f := open(t, dir)
	waitFor(t, "the report turn", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, l := range f.st.LeadQueue {
			if l.Task == "T-1" && l.Kind == "report" {
				return true
			}
		}
		return false
	})
	waitFor(t, "the owner's card", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items["T-1"]
		c := runCard(it)
		return it.Lane == LaneOwner && c != nil && c.Kind == "lane"
	})
	it := item(t, f, "T-1")
	if !strings.Contains(runCard(it).Question, "did not answer") {
		t.Fatalf("card %q", runCard(it).Question)
	}
	if err := f.Answer(runCard(it).ID, "no", ""); err != nil {
		t.Fatal(err)
	}
	if got := laneOfTask(f, "T-1"); got != LaneStopped {
		t.Fatalf("No left it in %s", got)
	}
}

// Rule a: a copy mid-stage. The mover is told what stops and nothing
// changes; with sure the stage ends, the copy is free at once, and the
// copy's late hand-over is dropped (rule b).
func TestAHandMoveTellsWhatStopsThenEndsTheStage(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	build := heldBuild(t, pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready"})
	f := open(t, dir)
	f.Say("lead", "Make it", "")
	// Its turn has written: a move before that leaves nothing to review.
	waitFor(t, "the builder at work", func() bool {
		_, err := os.Stat(filepath.Join(dir, ".rig-roll", "tasks", "T-1", "new.txt"))
		return err == nil
	})
	_, err := f.MoveLaneByOwner("T-1", LaneReviewing, HandMove{Seen: LaneBuilding})
	var stops *ErrMoveStops
	if !errors.As(err, &stops) || !strings.Contains(err.Error(), "stops Builder") {
		t.Fatalf("not told: %v", err)
	}
	if laneOfTask(f, "T-1") != LaneBuilding || f.BusyWith()["builder-1"] != "T-1" {
		t.Fatal("the refused move changed something")
	}
	out, err := f.MoveLaneByOwner("T-1", LaneReviewing, HandMove{Seen: LaneBuilding, Sure: true})
	if err != nil || !strings.Contains(out, "was stopped") {
		t.Fatalf("%q %v", out, err)
	}
	if f.BusyWith()["builder-1"] == "T-1" {
		t.Fatal("the copy still holds the task")
	}
	build.Open()
	waitFor(t, "the merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if !movesHave(t, f, "Dropped a late stage hand-over") {
		t.Fatal("the cut stage's answer was not dropped")
	}
	it := item(t, f, "T-1")
	for _, l := range it.Run.Log {
		if l.Stage == "build" {
			t.Fatal("the cut build counted as a hand-over")
		}
	}
	if s := item(t, f, "S-1").Summary; !strings.HasPrefix(s, "Stopped") {
		t.Fatalf("work item %q", s)
	}
}

// Rule b: an answer to a card from before a move is dropped and logged.
func TestALateCardAnswerIsDropped(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Late card")
	hand(t, f, id, LaneOwner, HandMove{})
	f.mu.Lock()
	it := f.items[id]
	d := runCard(it)
	f.shift(it, LaneBuilding, "test", "moved without closing the card")
	f.mu.Unlock()
	err := f.Answer(d.ID, "yes", "")
	if err == nil || !strings.Contains(err.Error(), "moved since") {
		t.Fatalf("answer taken: %v", err)
	}
	if d.Answer != "" || !movesHave(t, f, "Dropped a late answer to "+d.ID) {
		t.Fatal("not dropped and logged")
	}
}

// Rule b: the Lead's answer to a turn of a task that moved meanwhile is
// dropped; the run goes on from the new lane.
func TestALateLeadAnswerIsDropped(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	report := pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built.", Write: &pitest.Write{Path: "b.txt", Text: "b\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: changes needed"},
		pitest.Rule{Match: "Write a short report", Reply: "Done.", Until: report.File},
	)
	f := open(t, dir)
	f.Say("lead", "Make it", "")
	waitFor(t, "the Lead on the report", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, l := range f.st.LeadQueue {
			if l.Task == "T-1" && l.Kind == "report" && l.Running {
				return true
			}
		}
		return false
	})
	if _, err := f.MoveLaneByOwner("T-1", LaneMerging, HandMove{Seen: LaneLead}); err != nil {
		t.Fatal(err)
	}
	report.Open()
	waitFor(t, "the late answer dropped", func() bool { return movesHave(t, f, "Dropped a late Lead answer") })
	waitFor(t, "the merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
}

// Rule c: leaving owner by hand closes the card with "Moved by hand";
// leaving lead drops the run's queued turn.
func TestLeavingOwnerOrLeadClosesItsCardOrTurn(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Cards")
	hand(t, f, id, LaneOwner, HandMove{})
	f.mu.Lock()
	d := runCard(f.items[id])
	f.mu.Unlock()
	hand(t, f, id, LaneBuilding, HandMove{})
	if d.Answer != "other" || d.Text != "Moved by hand" || !d.Withdrawn || !d.Used {
		t.Fatalf("card %+v", d)
	}
	hand(t, f, id, LaneLead, HandMove{})
	f.mu.Lock()
	f.st.LeadQueue = append(f.st.LeadQueue, &LeadTurn{ID: "L-90", Task: id, Kind: "route", Prompt: "x"},
		&LeadTurn{ID: "L-91", Task: id, Kind: "member", Prompt: "a member's message"})
	f.mu.Unlock()
	hand(t, f, id, LaneReviewing, HandMove{})
	f.mu.Lock()
	defer f.mu.Unlock()
	var kept []string
	for _, l := range f.st.LeadQueue {
		kept = append(kept, l.ID)
	}
	if strings.Join(kept, " ") != "L-91" {
		t.Fatalf("Lead queue %v", kept)
	}
}

// Rule d: the mover names the lane they saw.
func TestAHandMoveNamesTheLaneItSaw(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Seen")
	if _, err := f.MoveLaneByOwner(id, LaneLead, HandMove{}); err == nil || !strings.Contains(err.Error(), "seen") {
		t.Fatalf("no seen: %v", err)
	}
	hand(t, f, id, LaneBuilding, HandMove{})
	before := snapshot(f)
	_, err := f.MoveLaneByOwner(id, LaneLead, HandMove{Seen: LaneWaiting})
	if err == nil || err.Error() != id+" is now in Build." {
		t.Fatalf("%v", err)
	}
	if snapshot(f) != before {
		t.Fatal("the refused move changed something")
	}
}

// Rule e: no move while the merge runs; a running check is stopped.
func TestMergingRefusesWhileTheMergeRunsAndStopsTheCheck(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Merge")
	hand(t, f, id, LaneBuilding, HandMove{})
	hand(t, f, id, LaneMerging, HandMove{})
	f.mu.Lock()
	it := f.items[id]
	it.Merging = true
	f.mu.Unlock()
	if _, err := f.MoveLaneByOwner(id, LaneBuilding, HandMove{Seen: LaneMerging}); err == nil || !strings.Contains(err.Error(), "being merged now") {
		t.Fatalf("%v", err)
	}
	stopped := false
	f.mu.Lock()
	it.Merging, it.Checking = false, true
	f.checkStop[id] = func() { stopped = true }
	f.mu.Unlock()
	hand(t, f, id, LaneBuilding, HandMove{})
	if !stopped || !it.CheckStopped {
		t.Fatalf("check stopped %v, marked %v", stopped, it.CheckStopped)
	}
}

// Rule f: a hand move to the merge that skips the review says so on the
// merge card.
func TestSkippingTheReviewByHandSaysNotReviewed(t *testing.T) {
	f, dir := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Skip")
	hand(t, f, id, LaneBuilding, HandMove{})
	work := filepath.Join(dir, ".rig-roll", "tasks", id)
	os.WriteFile(filepath.Join(work, "x.txt"), []byte("x\n"), 0o644)
	git(t, work, "add", ".")
	git(t, work, "commit", "-q", "-m", "x")
	hand(t, f, id, LaneMerging, HandMove{})
	if s := item(t, f, id).Run.Skipped; strings.Join(s, " ") != "build review" {
		t.Fatalf("skipped %v", s)
	}
	run(f)
	waitFor(t, "the merge card", func() bool { d := pending(item(t, f, id)); return d != nil && d.Kind == "merge" })
	d := pending(item(t, f, id))
	if !strings.HasPrefix(d.Evidence[0], "Not run: build (Builder)") || !strings.HasPrefix(d.Evidence[1], "Not reviewed: review (Reviewer) did not run") {
		t.Fatalf("evidence %q", d.Evidence)
	}
	if got := laneOfTask(f, id); got != LaneMerging {
		t.Fatalf("the merge card sits in %s", got)
	}
}

// Rule g: done by hand is closed, not merged. Done is final (T-100): a
// task in Done goes nowhere, merged or closed.
func TestDoneByHandClosesAndStaysDone(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Close me")
	hand(t, f, id, LaneLead, HandMove{})
	hand(t, f, id, LaneDone, HandMove{})
	it := item(t, f, id)
	if it.Ended != EndClosed || it.State != "done" {
		t.Fatalf("ended %q state %q", it.Ended, it.State)
	}
	if _, err := f.MoveLaneByOwner(id, LaneWaiting, HandMove{Seen: LaneDone}); err == nil || err.Error() != id+" is done. File a new task for more work." {
		t.Fatalf("Done → Waiting: %v", err)
	}
}

// Rule h: blocked needs a named need; out by hand is "start anyway", with
// the need kept; the watchdog lets it go once the need is merged.
func TestBlockedNeedsANeedAndOutIsStartAnyway(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	a, b := newTask(f, "First"), newTask(f, "Second")
	if _, err := f.MoveLaneByOwner(b, LaneBlocked, HandMove{Seen: LaneWaiting}); err == nil || !strings.Contains(err.Error(), "Name the task") {
		t.Fatalf("%v", err)
	}
	hand(t, f, b, LaneBlocked, HandMove{Need: a})
	hand(t, f, b, LaneWaiting, HandMove{})
	if x := item(t, f, b); strings.Join(x.Needs, ",") != a || !movesHave(t, f, "Started anyway") {
		t.Fatalf("needs %v", x.Needs)
	}
	hand(t, f, b, LaneBlocked, HandMove{Need: a})
	f.mu.Lock()
	f.watchOnce()
	f.items[a].Ended = EndMerged
	f.watchOnce()
	f.mu.Unlock()
	if got := laneOfTask(f, b); got != LaneWaiting {
		t.Fatalf("after the need merged: %s", got)
	}
}

// Rule i: into a work lane under a hold the task waits there: here the
// spend limit asks the owner, as for any stage.
func TestAHandMoveIntoAWorkLaneObeysTheSpendLimit(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	f.mu.Lock()
	one := 1.0
	f.st.Config.SpendLimit = &one
	f.st.Spend[today()] = 5
	f.mu.Unlock()
	id := newTask(f, "Spend")
	hand(t, f, id, LaneBuilding, HandMove{})
	run(f)
	waitFor(t, "the spend card", func() bool { d := pending(item(t, f, id)); return d != nil && d.Kind == "spend" })
	if got := laneOfTask(f, id); got != LaneOwner {
		t.Fatalf("lane %s", got)
	}
}

// Rule i: with no free copy the task waits in its work lane, saying for
// whom.
func TestAHandMoveIntoABusyRoleWaitsInTheLane(t *testing.T) {
	f, _ := held(t, buildReview, "builder:implement:1:1", "reviewer:review")
	f.mu.Lock()
	f.busy["builder-1"] = "T-99" // another task's stage
	f.mu.Unlock()
	id := newTask(f, "Second")
	hand(t, f, id, LaneBuilding, HandMove{})
	run(f)
	waitFor(t, "waiting for the builder", func() bool { return strings.HasPrefix(item(t, f, id).Summary, "Waiting for Builder") })
	if got := item(t, f, id); got.Lane != LaneBuilding || got.LaneOwner != "builder" {
		t.Fatalf("lane %s owner %s", got.Lane, got.LaneOwner)
	}
}

// Rule j: the run's step follows the lane.
func TestAHandMoveSetsTheRunsStep(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Steps")
	for _, c := range []struct{ lane, step, stage string }{
		{LaneReviewing, "work", "review"}, {LaneLead, "route", "review"}, {LaneMerging, "merge", "review"}, {LanePlanning, "work", "understand"},
	} {
		hand(t, f, id, c.lane, HandMove{})
		if r := item(t, f, id).Run; r.Step != c.step || r.Stage != c.stage {
			t.Fatalf("%s: step %s stage %s", c.lane, r.Step, r.Stage)
		}
	}
}

// Rule k: the lane it stopped in is kept; Continue goes back there. When
// its branch is gone, the owner gets a card to start it again.
func TestContinueGoesBackToTheLaneItStoppedIn(t *testing.T) {
	f, dir := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Continue")
	hand(t, f, id, LaneReviewing, HandMove{})
	if err := f.stopTask(id, "you", ""); err != nil {
		t.Fatal(err)
	}
	x := item(t, f, id)
	if x.Lane != LaneStopped || x.LanePrev != LaneReviewing {
		t.Fatalf("lane %s prev %s", x.Lane, x.LanePrev)
	}
	hand(t, f, id, x.LanePrev, HandMove{})
	if err := f.stopTask(id, "you", ""); err != nil {
		t.Fatal(err)
	}
	branch := item(t, f, id).Branch
	git(t, dir, "branch", "-D", branch)
	hand(t, f, id, LaneReviewing, HandMove{})
	run(f)
	waitFor(t, "the owner's card", func() bool { c := runCard(item(t, f, id)); return c != nil && c.Kind == "lane" })
	c := runCard(item(t, f, id))
	if !strings.Contains(c.Question, "is gone") || laneOfTask(f, id) != LaneOwner {
		t.Fatalf("card %q in %s", c.Question, laneOfTask(f, id))
	}
}

// Rule l: after a restart the saved lane is kept and the watchdog finds
// its proof; a drain parks the task in its lane.
func TestARestartKeepsTheSavedLane(t *testing.T) {
	f, dir := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Restart")
	hand(t, f, id, LaneReviewing, HandMove{})
	gen := item(t, f, id).Gen
	f.Close()
	g := heldOpen(t, dir)
	x := item(t, g, id)
	if x.Lane != LaneReviewing || x.Gen != gen {
		t.Fatalf("after restart: %s gen %d (was %d)", x.Lane, x.Gen, gen)
	}
	g.mu.Lock()
	ok, what := g.proofOf(g.items[id])
	g.mu.Unlock()
	if !ok {
		t.Fatal(what)
	}
	g.SetDrain(true)
	g.step(id)
	if s := item(t, g, id).Summary; !strings.HasPrefix(s, drainWait) {
		t.Fatalf("not parked: %q", s)
	}
	if got := laneOfTask(g, id); got != LaneReviewing {
		t.Fatalf("the drain moved it to %s", got)
	}
}

// Rule m: Paused and State are written where they were; Lane follows them,
// and a hand move writes them from the lane.
func TestTheRunsFieldsAndTheLaneAgree(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Agree")
	hand(t, f, id, LaneBuilding, HandMove{})
	f.stopTask(id, "you", "")
	if x := item(t, f, id); x.Lane != LaneStopped {
		t.Fatalf("a stop left it in %s", x.Lane)
	}
	hand(t, f, id, LaneOwner, HandMove{})
	if x := item(t, f, id); x.Run.Paused != "decision" || x.State != "waiting" {
		t.Fatalf("owner: paused %q state %q", x.Run.Paused, x.State)
	}
}

// Rule n: the same lane, a work item, and the shared folder.
func TestHandMovesRefusedForOtherReasons(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Other")
	if _, err := f.MoveLaneByOwner(id, LaneWaiting, HandMove{Seen: LaneWaiting}); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("%v", err)
	}
	hand(t, f, id, LaneBuilding, HandMove{})
	f.mu.Lock()
	f.items["S-9"] = &Item{ID: "S-9", Kind: "work", Member: "builder", State: "open"}
	old := conv("T-50", "open", "", &Run{Step: "work", Stage: "build"})
	f.items["T-50"] = old
	f.shift(old, LaneOwner, "test", "old task")
	f.active = append(f.active, id)
	f.mu.Unlock()
	if _, err := f.MoveLaneByOwner("S-9", LaneDone, HandMove{Seen: ""}); err == nil || !strings.Contains(err.Error(), "piece of work") {
		t.Fatalf("%v", err)
	}
	if _, err := f.MoveLaneByOwner("T-50", LaneBuilding, HandMove{Seen: LaneOwner}); err == nil || !strings.Contains(err.Error(), "runs alone") {
		t.Fatalf("%v", err)
	}
	if _, err := f.MoveLane("builder", id, LaneLead, HandMove{Seen: LaneBuilding}); err == nil {
		t.Fatal("a builder moved a task")
	}
	f.mu.Lock()
	f.active = nil
	f.mu.Unlock()
}

// Rule n: a stuck task closed by the Lead goes to Done through Stopped.
func TestClosingFromAWorkLaneGoesThroughStopped(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Close")
	hand(t, f, id, LaneBuilding, HandMove{})
	f.mu.Lock()
	f.closeTask(f.items[id], "the Lead", "")
	f.mu.Unlock()
	if got := laneOfTask(f, id); got != LaneDone {
		t.Fatalf("lane %s", got)
	}
	var path []string
	for _, l := range moveLines(t, f) {
		if l.Task == id {
			path = append(path, l.To)
		}
	}
	if strings.Join(path, " ") != "waiting build stopped done" {
		t.Fatalf("path %v", path)
	}
}
