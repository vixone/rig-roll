package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A team whose build stage, with a gate after it, is taken out while a saved
// task names it (T-168).
const goneBefore = `  start:
    to: understand
  stages:
    understand:
      worker: analyst
      prompt: Plan it.
      to: build
    build:
      worker: builder
      prompt: Build it.
      gates:
        approval:
          prompt: Is it right?
          outputs: approved or rejected
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      to: end
`

const goneStages = `  stages:
    understand:
      worker: analyst
      prompt: Plan it.
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      to: end
`

const goneAfter = "  start:\n    to: understand\n" + goneStages

const goneTwoWays = `  start:
    to:
      - stage: understand
        when: it needs a plan
      - stage: review
        when: it is built
` + goneStages

const goneText = "The stage build is no longer in the team. The task keeps its branch and hand-overs. When it goes on, "

func setBlueprint(t *testing.T, dir, blueprint string) {
	t.Helper()
	p := filepath.Join(DefDir(dir), "factory.yaml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	const mark = "blueprint:\n  worker: lead\n"
	head, _, ok := strings.Cut(string(b), mark)
	if !ok {
		t.Fatalf("no blueprint in %s", b)
	}
	if err := os.WriteFile(p, []byte(head+mark+blueprint), 0o644); err != nil {
		t.Fatal(err)
	}
}

// goneTask has a task at the build stage with a branch and a hand-over; set
// puts it where the test wants it. Then the stage is taken out and the team
// opened again.
func goneTask(t *testing.T, after string, set func(f *Factory, it *Item)) (*Factory, string) {
	t.Helper()
	f, dir := held(t, goneBefore, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Gone")
	hand(t, f, id, LaneBuilding, HandMove{})
	f.mu.Lock()
	it := f.items[id]
	it.Run.Handover, it.Run.From = "The plan.", "analyst"
	f.keepHandover(it, "understand", "analyst", "The plan.")
	set(f, it)
	f.saveItem(it)
	f.mu.Unlock()
	f.Close()
	setBlueprint(t, dir, after)
	return heldOpen(t, dir), id
}

func stepOn(t *testing.T, f *Factory, id string) {
	t.Helper()
	if ok, err := f.step(id); !ok || err != nil {
		t.Fatalf("the step: %v %v", ok, err)
	}
}

// goneSaid checks that the task says once what happens and kept its work.
func goneSaid(t *testing.T, f *Factory, id, next string) *Item {
	t.Helper()
	it, n := item(t, f, id), 0
	for _, b := range it.Blocks {
		if strings.Contains(b.Text, "is no longer in the team") {
			n++
			if b.Text != goneText+next {
				t.Errorf("it says %q", b.Text)
			}
		}
	}
	if n != 1 {
		t.Errorf("said %d times, want once", n)
	}
	if it.Branch == "" || it.Run.Handover != "The plan." || len(f.handoverFiles(id)) != 1 {
		t.Errorf("branch %q, hand-over %q, files %v", it.Branch, it.Run.Handover, f.handoverFiles(id))
	}
	return it
}

const goneFirst = "it starts again at understand."

func atFirst(t *testing.T, f *Factory, id string) *Item {
	t.Helper()
	it := goneSaid(t, f, id, goneFirst)
	if it.Lane != LanePlanning || it.Run.Step != "work" || it.Run.Stage != "understand" {
		t.Errorf("in %s at %s %q", it.Lane, it.Run.Step, it.Run.Stage)
	}
	return it
}

func TestAGoneStageInTheLeadsLane(t *testing.T) {
	f, id := goneTask(t, goneAfter, func(f *Factory, it *Item) {
		f.advance(it, "route", "build")
		f.goLane(it, LaneLead)
	})
	if it := goneSaid(t, f, id, goneFirst); it.Lane != LaneLead {
		t.Fatalf("in %s", it.Lane)
	}
	stepOn(t, f, id) // leaves the gone stage
	stepOn(t, f, id) // takes the one way from the start
	atFirst(t, f, id)
	run(f) // and the engine takes it to its end
	waitFor(t, "the end of the run", func() bool { return item(t, f, id).Lane == LaneDone })
	var stages []string
	for _, s := range item(t, f, id).Run.Log {
		stages = append(stages, s.Stage)
	}
	if strings.Join(stages, " ") != "understand review" {
		t.Errorf("it ran %q", stages)
	}
}

func TestAGoneStageInTheOwnersLane(t *testing.T) {
	gate := func(f *Factory, it *Item) {
		f.advance(it, "gates", "build")
		f.raise(it, &Decision{Kind: "gate", Gate: "approval", Question: "Is it right?"})
	}
	for _, answer := range []string{"yes", "no", "other"} {
		f, id := goneTask(t, goneAfter, gate)
		it := goneSaid(t, f, id, goneFirst)
		if it.Lane != LaneOwner {
			t.Fatalf("in %s", it.Lane)
		}
		if err := f.Answer(pending(it).ID, answer, "Use blue"); err != nil {
			t.Fatal(err)
		}
		stepOn(t, f, id)
		if answer == "no" {
			if it := goneSaid(t, f, id, goneFirst); it.Run.Step != "report" || !it.Run.Declined {
				t.Errorf("after No: at %s, declined %v", it.Run.Step, it.Run.Declined)
			}
			f.Close()
			continue
		}
		stepOn(t, f, id)
		it = atFirst(t, f, id)
		want := map[string]string{"yes": "approval: the owner said yes", "other": "approval: the owner answered: Use blue"}[answer]
		if strings.Join(it.Run.Answers, "|") != want {
			t.Errorf("answers %q, want %q", it.Run.Answers, want)
		}
		f.Close()
	}
}

func TestAGoneStageInBlocked(t *testing.T) {
	need := ""
	f, id := goneTask(t, goneAfter, func(f *Factory, it *Item) {
		f.mu.Unlock()
		need = newTask(f, "Needed")
		hand(t, f, it.ID, LaneOwner, HandMove{})
		hand(t, f, it.ID, LaneWaiting, HandMove{})
		f.mu.Lock()
		it.Needs = []string{need}
		f.block(it, "lead")
		it.Run.Step, it.Run.Stage = "work", "build" // as a task blocked in its stage
	})
	if it := goneSaid(t, f, id, goneFirst); it.Lane != LaneBlocked {
		t.Fatalf("in %s", it.Lane)
	}
	if _, err := f.Say("lead", "How is it?", id); err != nil {
		t.Fatal(err)
	}
	if it := item(t, f, id); it.Lane != LaneBlocked {
		t.Fatalf("a message took it to %s", it.Lane)
	}
	f.mu.Lock()
	f.items[need].Ended = EndMerged
	f.lookAtNeeds(f.items[id])
	f.mu.Unlock()
	stepOn(t, f, id)
	atFirst(t, f, id)
}

func TestAGoneStageInItsWorkLane(t *testing.T) {
	f, id := goneTask(t, goneAfter, func(f *Factory, it *Item) {
		it.Run.Fresh, it.Run.Conflict = true, &ConflictFix{Target: "main", Phase: "build"}
		it.Decisions = append(it.Decisions, &Decision{ID: "D-90", Kind: "ask", From: "builder", Stage: "build", Question: "Which name?", Answer: "other", Text: "Blue", By: "you"})
	})
	if it := goneSaid(t, f, id, goneFirst); it.Lane != LaneBuilding {
		t.Fatalf("in %s", it.Lane)
	}
	stepOn(t, f, id)
	stepOn(t, f, id)
	it := atFirst(t, f, id)
	notes := strings.Join(it.Run.Notes, "\n")
	if !strings.Contains(notes, `("Which name?"): Blue`) || !strings.Contains(notes, "The stage build, where this task was,") || strings.Contains(notes, "cut your last turn") {
		t.Errorf("notes %q", notes)
	}
	if it.Run.Fresh || it.Run.Asking || it.Run.Conflict != nil {
		t.Errorf("run %+v", it.Run)
	}
}

// A stopped task goes on too, and the end of a small task, which needs no
// stage, is reached as before.
func TestAGoneStageOfAStoppedAndOfASmallTask(t *testing.T) {
	f, id := goneTask(t, goneAfter, func(f *Factory, it *Item) { f.park(it, LaneStopped, "") })
	if err := f.Continue(id); err != nil {
		t.Fatal(err)
	}
	if s := item(t, f, id).Summary; s != "Continuing." {
		t.Errorf("Continue says %q", s)
	}
	stepOn(t, f, id)
	stepOn(t, f, id)
	atFirst(t, f, id)
	f.Close()

	f, id = goneTask(t, goneAfter, func(f *Factory, it *Item) {
		it.Run.Route = "small"
		f.advance(it, "route", "build")
	})
	stepOn(t, f, id)
	if it := item(t, f, id); it.Run.Step != "report" || strings.Contains(it.Blocks[len(it.Blocks)-1].Text, "no longer in the team") {
		t.Errorf("small: at %s, %q", it.Run.Step, it.Blocks[len(it.Blocks)-1].Text)
	}
}

// With no Lead and several ways to start, the owner chooses on a card.
func TestAGoneStageInATeamWithNoLead(t *testing.T) {
	for _, answer := range []string{"other", "no"} {
		f, id := goneTask(t, goneTwoWays, func(f *Factory, it *Item) {})
		goneSaid(t, f, id, "the Lead chooses where it starts again.")
		f.mu.Lock()
		lead := f.def.Foreman
		f.def.Foreman = ""
		it := f.items[id]
		it.Run.GoneTold, it.Blocks = "", nil
		f.mu.Unlock()
		stepOn(t, f, id)
		if ok, err := f.step(id); ok || err != nil {
			t.Fatalf("it waits: %v %v", ok, err)
		}
		d := pending(goneSaid(t, f, id, "you choose where it starts again."))
		if d == nil || d.Kind != "route" || strings.Join(d.Choices, " ") != "understand review" || laneOfTask(f, id) != LaneOwner {
			t.Fatalf("card %+v in %s", d, laneOfTask(f, id))
		}
		if err := f.Answer(d.ID, answer, "review"); err != nil {
			t.Fatal(err)
		}
		stepOn(t, f, id)
		want := map[string]string{"other": "work review", "no": "report "}[answer]
		if it := item(t, f, id); it.Run.Step+" "+it.Run.Stage != want {
			t.Errorf("%s: at %s %q, want %s", answer, it.Run.Step, it.Run.Stage, want)
		}
		f.mu.Lock()
		f.def.Foreman = lead
		f.mu.Unlock()
		f.Close()
	}
}

// duringTurn starts a step that asks the Lead, changes the blueprint while
// the Lead is on it, and gives the task after the step.
func duringTurn(t *testing.T, before, after, step string, rule pitest.Rule) *Item {
	t.Helper()
	dir := project(t, before, "analyst:spec", "builder:implement", "reviewer:review")
	turn := pitest.NewGate(t)
	rule.Until = turn.File
	pitest.Use(t, rule)
	f := heldOpen(t, dir)
	id := newTask(f, "Turn")
	hand(t, f, id, LaneLead, HandMove{})
	f.mu.Lock()
	f.advance(f.items[id], step, "")
	f.mu.Unlock()
	f.engine.Add(1)
	go f.leadLoop()
	done := make(chan error, 1)
	go func() {
		ok, err := f.step(id)
		if err == nil && !ok {
			t.Error("the run does not go on")
		}
		done <- err
	}()
	waitFor(t, "the Lead's turn", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.st.LeadQueue) > 0 && f.st.LeadQueue[0].Running
	})
	setBlueprint(t, dir, after)
	if err := f.Reload(); err != nil {
		t.Fatal(err)
	}
	turn.Open()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	return item(t, f, id)
}

func TestAStageGoneDuringTheLeadsTurn(t *testing.T) {
	ways := strings.Replace(goneTwoWays, "stage: understand", "stage: build", 1)
	ways = strings.Replace(ways, "    review:\n", "    build:\n      worker: builder\n      prompt: Build it.\n      to: review\n    review:\n", 1)
	it := duringTurn(t, ways, goneTwoWays, "route", pitest.Rule{Reply: "NEXT: build"})
	if it.Run.Step != "route" || it.Run.Stage != "" {
		t.Errorf("route: at %s %q", it.Run.Step, it.Run.Stage)
	}
	it = duringTurn(t, goneBefore, goneAfter, "size", pitest.Rule{Reply: "CRITERIA:\n1. It works\nSIZE: small"})
	if it.Run.Step != "restart" || it.Run.Route != "normal" {
		t.Errorf("size: at %s, route %q", it.Run.Step, it.Run.Route)
	}
}

// A stage taken out in Settings is told at once, once.
func TestAGoneStageIsToldOnReload(t *testing.T) {
	f, dir := held(t, goneBefore, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Reload")
	hand(t, f, id, LaneBuilding, HandMove{})
	f.mu.Lock()
	it := f.items[id]
	it.Run.Handover = "The plan."
	f.keepHandover(it, "understand", "analyst", "The plan.")
	f.mu.Unlock()
	setBlueprint(t, dir, goneAfter)
	for range 2 {
		if err := f.Reload(); err != nil {
			t.Fatal(err)
		}
	}
	if it := goneSaid(t, f, id, goneFirst); it.Lane != LaneBuilding {
		t.Errorf("in %s", it.Lane)
	}
}

// A run the owner said No to needs no stage: its end is reached as before.
func TestAGoneStageOfADeclinedTask(t *testing.T) {
	for _, step := range []string{"gates", "route"} {
		f, id := goneTask(t, goneAfter, func(f *Factory, it *Item) {
			it.Run.Declined = true
			f.advance(it, step, "build")
		})
		for i := 0; i < 2 && item(t, f, id).Run.Step != "report"; i++ {
			stepOn(t, f, id)
		}
		if it := item(t, f, id); it.Run.Step != "report" || !it.Run.Declined {
			t.Errorf("%s: at %s, declined %v", step, it.Run.Step, it.Run.Declined)
		}
		f.Close()
	}
}

// A stage taken out while its task waits, for an answer or a free copy,
// gets no turn: the task starts again as it said. One taken out while its
// review's verdict waits for rig-roll's check (reviewcheck.go) keeps that
// review, which was over, and gets no other turn.
func TestAStageGoneDuringItsWait(t *testing.T) {
	check, checking := heldCheck(t)
	for _, c := range []struct {
		name, role, words string
		turns             int // the turns the stage had before it went
		set               func(f *Factory, it *Item)
		end               func(f *Factory) error
	}{
		{"answer", "implement", "Waiting for your answer on D-90.", 0, func(f *Factory, it *Item) {
			it.Run.Asking = true
			it.Decisions = append(it.Decisions, &Decision{ID: "D-90", Kind: "ask", From: "builder", Stage: "build", Question: "Which name?"})
		}, func(f *Factory) error { return f.Answer("D-90", "other", "Blue") }},
		{"copy", "implement", "Waiting for ", 0, func(f *Factory, it *Item) {
			f.busy[f.member("builder").Copy] = "T-99"
		}, func(f *Factory) error {
			f.mu.Lock()
			f.releaseTask("T-99")
			f.mu.Unlock()
			return nil
		}},
		// The check runs beside the review (T-200), so the wait is the
		// held verdict. The words before it, "rig-roll is checking the
		// work", last a few milliseconds: too short to wait for.
		{"check", "review", "Reviewed; rig-roll's check still runs.", 1, func(f *Factory, it *Item) {
			f.st.Config.Check = check
		}, func(f *Factory) error { return os.Remove(checking) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, dir := held(t, goneBefore, "analyst:spec", "builder:"+c.role, "reviewer:review")
			id := newTask(f, "Wait")
			hand(t, f, id, LaneBuilding, HandMove{})
			f.mu.Lock()
			it := f.items[id]
			it.Run.Handover = "The plan."
			f.keepHandover(it, "understand", "analyst", "The plan.")
			c.set(f, it)
			f.mu.Unlock()
			type out struct {
				ok  bool
				err error
			}
			done := make(chan out, 1)
			go func() {
				ok, err := f.step(id)
				done <- out{ok, err}
			}()
			waitFor(t, c.words, func() bool { return strings.HasPrefix(item(t, f, id).Summary, c.words) })
			setBlueprint(t, dir, goneAfter)
			if c.name == "copy" { // its worker goes too
				os.RemoveAll(filepath.Join(DefDir(dir), "workers", "builder"))
			}
			if err := f.Reload(); err != nil {
				t.Fatal(err)
			}
			if err := c.end(f); err != nil {
				t.Fatal(err)
			}
			if o := <-done; !o.ok || o.err != nil {
				t.Fatalf("the step: %v %v", o.ok, o.err)
			}
			r := item(t, f, id).Run
			if r.Stage != "build" || r.Visits["build"] != c.turns || c.turns == 0 && (r.Step != "work" || r.WorkItem != "") {
				t.Errorf("the gone stage got a turn: at %s %q, work item %q, visits %v", r.Step, r.Stage, r.WorkItem, r.Visits)
			}
			stepOn(t, f, id)
			stepOn(t, f, id)
			if c.turns == 0 {
				it = atFirst(t, f, id)
			} else if it = item(t, f, id); it.Lane != LanePlanning || it.Run.Step != "work" || it.Run.Stage != "understand" || len(f.handoverFiles(id)) != 2 {
				// atFirst wants the plan alone; here the review is kept too.
				t.Errorf("in %s at %s %q, hand-overs %v", it.Lane, it.Run.Step, it.Run.Stage, f.handoverFiles(id))
			}
			if c.name == "answer" && !strings.Contains(strings.Join(it.Run.Notes, "\n"), `("Which name?"): Blue`) {
				t.Errorf("the answer is lost: %q", it.Run.Notes)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.busy) > 0 {
				t.Errorf("held: %v", f.busy)
			}
		})
	}
}
