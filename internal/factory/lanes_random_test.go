package factory

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"testing"

	"rigroll/internal/worktree"
)

// The seeded random test of the lanes (§9): hand moves, stage hand-overs,
// card answers, Lead answers, stops, Continue and restarts mixed over
// several tasks. The engine's own part is played by the test with the
// engine's own calls (takeMember's hold, releaseMember, f.moved, raise,
// saveItem), so every move goes through lanes.go. After every step the
// five invariants of the task hold, and a task in Done stays there.

// simStage is a stage a copy works for a task, noted at the count (gen)
// the engine saw when it sent it.
type simStage struct {
	task, copy string
	gen        int
}

// simTurn is a Lead turn a run waits on.
type simTurn struct {
	id, task string
	gen      int
}

type laneSim struct {
	t      *testing.T
	f      *Factory
	dir    string
	rnd    *rand.Rand
	lanes  []string // the team's
	next   []string // its stages
	tasks  []string
	done   []string // tasks that reached Done: final, so they stay there
	stages []simStage
	turns  []simTurn
	step   int
	lates  int
}

// The same test for every template, and once for a project without git.
// Each is a test of its own: as one test the five held a test place for 14
// seconds, and apart they run side by side.
//
// Near the guard's 3 s line, and over it on a busy machine: 5,000 moves,
// and every move saves the task. LANES_STEPS sets another count.
func TestLanesHoldUnderRandomMovesFactory(t *testing.T) {
	randomMoves(t, template(t, "factory", true))
}

func TestLanesHoldUnderRandomMovesStarter(t *testing.T) {
	randomMoves(t, template(t, "starter", true))
}

func TestLanesHoldUnderRandomMovesDebug(t *testing.T) {
	randomMoves(t, template(t, "debug", true))
}

func TestLanesHoldUnderRandomMovesSolo(t *testing.T) {
	randomMoves(t, template(t, "solo", true))
}

func TestLanesHoldUnderRandomMovesWithoutGit(t *testing.T) {
	randomMoves(t, template(t, "starter", false))
}

func randomMoves(t *testing.T, dir string) {
	steps := 5000
	if n, err := strconv.Atoi(os.Getenv("LANES_STEPS")); err == nil {
		steps = n
	}
	seed := int64(89)
	if n, err := strconv.ParseInt(os.Getenv("LANES_SEED"), 10, 64); err == nil {
		seed = n
	}
	s := &laneSim{t: t, dir: dir, rnd: rand.New(rand.NewSource(seed))}
	s.f = heldOpen(t, dir)
	s.lanes = laneIDs(s.f.lanes())
	for _, st := range s.f.def.Blueprint.Root.Stages {
		s.next = append(s.next, st.Name)
	}
	for i := 0; i < 6; i++ {
		s.tasks = append(s.tasks, newTask(s.f, fmt.Sprintf("Random %d", i+1)))
	}
	counts := map[string]int{}
	for s.step = 1; s.step <= steps; s.step++ {
		op := s.pick()
		counts[op]++
		s.do(op)
		s.check(op)
	}
	t.Logf("seed %d, %d steps: %v; %d late answers dropped", seed, steps, counts, s.lates)
	if s.lates == 0 {
		t.Error("no late answer was dropped")
	}
	reached, byHand := map[string]bool{}, 0
	for _, l := range moveLines(t, s.f) {
		if !l.Refused && l.From != l.To {
			reached[l.To] = true
			if l.Who == "owner" {
				byHand++
			}
		}
	}
	for _, l := range s.lanes {
		if !reached[l] {
			t.Errorf("no task ever moved to %s", l)
		}
	}
	t.Logf("%d moves by hand made", byHand)
	for _, op := range []string{"hand", "refused", "take", "handover", "ask", "answer", "card", "reply", "stop", "continue", "restart", "reorder", "merge", "away"} {
		if counts[op] == 0 {
			t.Errorf("the run never did %s", op)
		}
	}
}

func (s *laneSim) pick() string {
	ops := []string{"hand", "hand", "hand", "refused", "take", "take", "handover", "handover", "ask", "ask", "answer", "answer", "reorder",
		"card", "reply", "reply", "stop", "continue", "merge", "merge", "away"}
	if s.step%250 == 0 {
		return "restart"
	}
	return ops[s.rnd.Intn(len(ops))]
}

// any is a task of the run: one still going, or now and then one in Done,
// to try to move it out.
func (s *laneSim) any() string {
	if len(s.done) > 0 && s.rnd.Intn(5) == 0 {
		return s.done[s.rnd.Intn(len(s.done))]
	}
	return s.tasks[s.rnd.Intn(len(s.tasks))]
}

func (s *laneSim) lane(id string) string { return laneOfTask(s.f, id) }

func (s *laneSim) do(op string) {
	f, t := s.f, s.t
	switch op {
	case "away":
		// A task goes to another team, and from there it comes back, or
		// never went after all.
		id := s.any()
		if s.lane(id) != LaneHanded {
			if _, err := f.CanHand(id); err == nil {
				if err := f.Hand(id, Away{Key: fmt.Sprintf("k%d", s.step), Team: "x", Name: "X", Status: AwayThere}); err != nil {
					t.Fatalf("step %d: handing %s: %v", s.step, id, err)
				}
			}
			return
		}
		a, _ := f.AwayOf(id)
		if !f.git || s.rnd.Intn(2) == 0 {
			f.Unhand(id, a.Key, "not after all")
			return
		}
		commit, err := worktree.Head(s.dir, "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		branch := f.NewBranch(id)
		f.SetAway(id, a.Key, func(x *Away) { x.Branch, x.Commit = branch, commit })
		if err := f.HandBack(id, a.Key, "Done."); err != nil {
			t.Fatalf("step %d: %s back: %v", s.step, id, err)
		}
	case "hand":
		id := s.any()
		to := s.lanes[s.rnd.Intn(len(s.lanes))]
		o := HandMove{Seen: s.lane(id), Sure: s.rnd.Intn(4) > 0, Need: s.any()}
		before := snapshot(f)
		if _, err := f.MoveLaneByOwner(id, to, o); err != nil {
			s.same(before, err)
		}
	case "refused":
		// A hand move from a lane the mover saw a while ago, or to a lane
		// the table does not allow: refused, nothing changed.
		id := s.any()
		from := s.lane(id)
		o := HandMove{Seen: s.lanes[s.rnd.Intn(len(s.lanes))], Need: s.any()}
		to := s.lanes[s.rnd.Intn(len(s.lanes))]
		if o.Seen == from && f.laneAllowed(from, to) {
			o.Seen = "" // still refused: no seen
		}
		before := snapshot(f)
		if _, err := f.MoveLaneByOwner(id, to, o); err == nil {
			t.Fatalf("step %d: %s %s → %s (seen %q) was allowed", s.step, id, from, to, o.Seen)
		} else {
			s.same(before, err)
		}
	case "take":
		// The engine gives a task in a work lane a free copy of its
		// stage's role, as takeMember does.
		id := s.any()
		f.mu.Lock()
		it := f.items[id]
		if workLane(it.Lane) && it.Run.Step == "work" && f.holder(id) == nil && it.Run.Paused == "" {
			st := f.stageOf(it.Run.Stage)
			has := false
			for _, l := range f.st.LeadQueue {
				has = has || l.Task == id
			}
			if st != nil && st.Worker == f.def.Foreman && !has {
				// A stage the Lead works itself is one of its turns.
				l := &LeadTurn{ID: f.nextID("L"), Task: id, Kind: "stage", Prompt: "x", At: now()}
				f.st.LeadQueue = append(f.st.LeadQueue, l)
				f.leadWait[l.ID] = make(chan leadResult, 1)
				s.turns = append(s.turns, simTurn{l.ID, id, it.Gen})
			} else if st != nil && st.Worker != f.def.Foreman {
				if m := f.freeCopy(it, f.role(st.Worker)); m != nil {
					f.busy[m.Copy] = id
					f.saveItem(it)
					s.stages = append(s.stages, simStage{id, m.Copy, it.Gen})
				}
			}
		}
		f.mu.Unlock()
	case "handover":
		// A copy hands over: the engine lets the copy go, then goes on
		// only when the task has not moved since (rule b).
		if len(s.stages) == 0 {
			return
		}
		i := s.rnd.Intn(len(s.stages))
		st := s.stages[i]
		s.stages = append(s.stages[:i], s.stages[i+1:]...)
		f.mu.Lock()
		it := f.items[st.task]
		f.releaseMember(st.copy, st.task)
		if f.moved(it, st.gen, "stage hand-over") {
			s.late()
		} else {
			f.advance(it, "gates", it.Run.Stage)
			f.saveItem(it)
		}
		f.mu.Unlock()
	case "ask":
		// The run of a task in the Lead's lane asks its turn.
		id := s.any()
		f.mu.Lock()
		it := f.items[id]
		kind := map[string]string{"size": "size", "gates": "gate", "route": "route", "report": "report"}[it.Run.Step]
		has := false
		for _, l := range f.st.LeadQueue {
			has = has || l.Task == id
		}
		if it.Lane == LaneLead && kind != "" && !has && runCard(it) == nil {
			l := &LeadTurn{ID: f.nextID("L"), Task: id, Kind: kind, Prompt: "x", At: now()}
			f.st.LeadQueue = append(f.st.LeadQueue, l)
			f.leadWait[l.ID] = make(chan leadResult, 1)
			s.turns = append(s.turns, simTurn{l.ID, id, it.Gen})
		}
		f.mu.Unlock()
	case "answer":
		// The Lead answers a turn; the run acts on it only when the task
		// has not moved since.
		if len(s.turns) == 0 {
			return
		}
		i := s.rnd.Intn(len(s.turns))
		tu := s.turns[i]
		s.turns = append(s.turns[:i], s.turns[i+1:]...)
		f.mu.Lock()
		it := f.items[tu.task]
		ch := f.leadWait[tu.id]
		f.removeTurn(tu.id)
		delete(f.leadWait, tu.id)
		switch {
		case ch == nil || f.moved(it, tu.gen, "Lead answer"):
			s.late()
		case it.Run.Step == "work": // a stage the Lead worked
			f.advance(it, "gates", it.Run.Stage)
			f.saveItem(it)
		case it.Run.Step == "report":
			f.advance(it, "merge", it.Run.Stage)
			f.saveItem(it)
		default:
			next := append([]string{"end"}, s.next...)[s.rnd.Intn(len(s.next)+1)]
			f.goTo(it, next)
			f.saveItem(it)
		}
		f.mu.Unlock()
	case "card":
		// The run raises a card: from a work lane or the Lead's lane a
		// gate, route or limit card; at the merge the merge card.
		id := s.any()
		f.mu.Lock()
		it := f.items[id]
		has := false
		for _, l := range f.st.LeadQueue {
			has = has || l.Task == id
		}
		switch {
		case it.Run.Paused != "" || runCard(it) != nil || has || f.holder(id) != nil:
		case it.Lane == LaneMerging && it.Run.Step == "merge":
			f.raise(it, &Decision{Kind: "merge", Question: "Merge?"})
		case workLane(it.Lane) || it.Lane == LaneLead:
			f.raise(it, &Decision{Kind: []string{"gate", "route", "limit"}[s.rnd.Intn(3)], Question: "Go on?", Choices: s.next[:1]})
		}
		f.mu.Unlock()
	case "reply":
		// The owner answers a card: an open one, or one already closed.
		id := s.any()
		f.mu.Lock()
		var cards []string
		for _, d := range f.items[id].Decisions {
			cards = append(cards, d.ID)
		}
		f.mu.Unlock()
		if len(cards) == 0 {
			return
		}
		c := cards[s.rnd.Intn(len(cards))]
		ans := []string{"yes", "no", "other"}[s.rnd.Intn(3)]
		f.AnswerWith(c, ans, "your words", true)
	case "merge":
		// rig-roll merges a task whose merge card got its Yes.
		id := s.any()
		f.mu.Lock()
		it := f.items[id]
		if !f.git && it.Run.Step == "merge" && f.inLine(it) {
			// Nothing to merge: the run ends.
			f.finish(it, it.Ended)
			f.saveItem(it)
		}
		if d := lastKind(it, "merge"); it.Lane == LaneMerging && it.Run.Step == "merge" && d != nil && d.Answer == "yes" && !d.Used {
			d.Used = true
			f.finish(it, EndMerged)
			f.dropWork(it)
			f.saveItem(it)
		}
		f.mu.Unlock()
	case "stop":
		f.stopTask(s.any(), "you", "the random test")
	case "continue":
		f.Continue(s.any())
	case "reorder":
		// The owner moves a new task in line: only that order changes.
		f.mu.Lock()
		line := idsOf(f.newLine())
		f.mu.Unlock()
		if len(line) < 2 {
			return
		}
		a, b := s.rnd.Intn(len(line)), s.rnd.Intn(len(line)-1)
		if b >= a {
			b++
		}
		where := []string{"first", "last", "before", "after"}[s.rnd.Intn(4)]
		if _, err := f.MoveTaskByOwner(line[a], where, line[b]); err != nil {
			t.Fatalf("step %d: %s %s %s: %v", s.step, line[a], where, line[b], err)
		}
		f.mu.Lock()
		now := idsOf(f.newLine())
		f.mu.Unlock()
		at := map[string]int{}
		for i, id := range now {
			at[id] = i
		}
		if where == "first" && at[line[a]] != 0 || where == "last" && at[line[a]] != len(now)-1 ||
			where == "before" && at[line[a]] != at[line[b]]-1 || where == "after" && at[line[a]] != at[line[b]]+1 {
			t.Fatalf("step %d: %s %s %s gave %v", s.step, line[a], where, line[b], now)
		}
	case "restart":
		f.mu.Lock()
		line, merges := fmt.Sprint(idsOf(f.line())), fmt.Sprint(idsOf(f.mergeLine()))
		f.mu.Unlock()
		defer func() {
			s.f.mu.Lock()
			defer s.f.mu.Unlock()
			if now := fmt.Sprint(idsOf(s.f.line())); now != line {
				t.Fatalf("step %d: the line was %s and is %s after a restart", s.step, line, now)
			}
			if now := fmt.Sprint(idsOf(s.f.mergeLine())); now != merges {
				t.Fatalf("step %d: the merge line was %s and is %s after a restart", s.step, merges, now)
			}
		}()
		f.Close()
		s.stages, s.turns = nil, nil
		s.f = heldOpen(t, s.dir)
	}
}

func (s *laneSim) late() { s.lates++ }

// same checks that a refused move changed nothing.
func (s *laneSim) same(before string, err error) {
	var stops *ErrMoveStops
	if after := snapshot(s.f); after != before {
		s.t.Fatalf("step %d: a refused move (%v, stops %v) changed something", s.step, err, errors.As(err, &stops))
	}
}

// check holds the five invariants after every step, and that Done is
// final (T-100). A task that reaches Done is set aside and a new one takes
// its place, so the run keeps tasks to move.
func (s *laneSim) check(op string) {
	s.invariants(op)
	f := s.f
	f.mu.Lock()
	var kept, fresh []string
	for _, id := range s.tasks {
		if f.items[id].Lane == LaneDone {
			s.done = append(s.done, id)
			fresh = append(fresh, f.items[id].Title)
			continue
		}
		kept = append(kept, id)
	}
	f.mu.Unlock()
	s.tasks = kept
	for _, title := range fresh {
		s.tasks = append(s.tasks, newTask(f, title+" again"))
	}
}

func (s *laneSim) invariants(op string) {
	f, t := s.f, s.t
	f.mu.Lock()
	defer f.mu.Unlock()
	where := fmt.Sprintf("step %d (%s)", s.step, op)
	// 6. Done is final: a task that reached Done is in Done at every later
	// step.
	for _, id := range s.done {
		if l := f.items[id].Lane; l != LaneDone {
			t.Fatalf("%s: %s reached Done earlier and is now in %s", where, id, l)
		}
	}
	all := append(append([]string(nil), s.tasks...), s.done...)
	// 1. Each task has exactly one lane: a lane, and the one its run means.
	for _, id := range all {
		it := f.items[id]
		if !f.hasLane(it.Lane) {
			t.Fatalf("%s: %s has no lane", where, id)
		}
		if now := laneSays(f, it); now != it.Lane {
			t.Fatalf("%s: %s is in %s, its run says %s (step %s, paused %q, state %s)", where, id, it.Lane, now, it.Run.Step, it.Run.Paused, it.State)
		}
	}
	// 7. The line is the lanes: each open task has a rank of its own, the
	// parked ones have none, and the ones that wait on no card are in line.
	ranks := map[float64]string{}
	for _, id := range all {
		it := f.items[id]
		if parked(it.Lane) != (it.Rank == 0) {
			t.Fatalf("%s: %s in %s has rank %v", where, id, it.Lane, it.Rank)
		}
		if o := ranks[it.Rank]; it.Rank != 0 && o != "" {
			t.Fatalf("%s: %s and %s share rank %v", where, o, id, it.Rank)
		}
		ranks[it.Rank] = id
		if in := !parked(it.Lane) && it.Lane != LaneOwner && runCard(it) == nil; in != f.inLine(it) {
			t.Fatalf("%s: %s in %s: in line %v, want %v", where, id, it.Lane, f.inLine(it), in)
		}
	}
	if len(f.laneRefused) > 0 {
		t.Fatalf("%s: the table refused an engine move: %+v", where, f.laneRefused)
	}
	// 2. At most one copy holds a task, only in its work lane.
	held := map[string]int{}
	for c, id := range f.busy {
		held[id]++
		if it := f.items[id]; it != nil && !workLane(it.Lane) {
			t.Fatalf("%s: %s holds %s in %s", where, c, id, it.Lane)
		}
	}
	for id, n := range held {
		if n > 1 {
			t.Fatalf("%s: %d copies hold %s", where, n, id)
		}
	}
	// 3. Every open run card and every queued run turn sits with a task in
	// the matching lane.
	for _, id := range all {
		it := f.items[id]
		for _, d := range it.Decisions {
			if !runKinds[d.Kind] || d.Answer != "" || d.Withdrawn {
				continue
			}
			want := LaneOwner
			if d.Kind == "merge" {
				want = LaneMerging
			} else if d.To == "lead" {
				want = LaneLead
			}
			if it.Lane != want {
				t.Fatalf("%s: card %s (%s) of %s, which is in %s", where, d.ID, d.Kind, id, it.Lane)
			}
		}
	}
	for _, l := range f.st.LeadQueue {
		if it := f.items[l.Task]; it != nil && driven(l.Kind) && (l.Kind == "stage" && !workLane(it.Lane) || l.Kind != "stage" && it.Lane != LaneLead) {
			t.Fatalf("%s: Lead turn %s (%s) of %s, which is in %s", where, l.ID, l.Kind, l.Task, it.Lane)
		}
	}
	// 5. One watchdog pass leaves every task with its lane's proof.
	f.watchOnce()
	ids := append([]string(nil), all...)
	sort.Strings(ids)
	for _, id := range ids {
		if ok, what := f.proofOf(f.items[id]); !ok {
			t.Fatalf("%s: after a watchdog pass %s in %s has no proof: %s", where, id, f.items[id].Lane, what)
		}
	}
	// The watchdog's own moves keep invariant 1.
	for _, id := range all {
		it := f.items[id]
		if now := laneSays(f, it); now != it.Lane {
			t.Fatalf("%s: after the watchdog %s is in %s, its run says %s", where, id, it.Lane, now)
		}
	}
}
