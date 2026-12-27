package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// Remove a stage (T-317): what led to it goes where it went.

var stageSeats = []string{"analyst:spec", "builder:implement", "reviewer:review"}

func definition(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(DefDir(dir), "factory.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// flow is the blueprint as one line: start>a a>b b>end.
func flow(f *Factory) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	root := f.def.Blueprint.Root
	out := []string{"start>" + root.Start[0].Stage}
	for _, s := range root.Stages {
		out = append(out, s.Name+">"+s.To[0].Stage)
	}
	return strings.Join(out, " ")
}

func TestRemovingAStageRetargetsWhatLedToIt(t *testing.T) {
	f, _ := held(t, goneBefore, stageSeats...)
	_, err := f.RemoveSeat("owner", "reviewer", "")
	if err == nil || !strings.Contains(err.Error(), "or remove the stage") {
		t.Fatalf("the seat's refusal: %v", err)
	}
	for _, c := range [][2]string{
		{"review", "start>understand understand>build build>end"},
		{"understand", "start>build build>end"}, // from the start
	} {
		if err := f.RemoveStage(c[0]); err != nil {
			t.Fatal(err)
		}
		if got := flow(f); got != c[1] {
			t.Fatalf("without %s: %s", c[0], got)
		}
	}
	if _, err := f.RemoveSeat("owner", "reviewer", ""); err != nil {
		t.Fatalf("no stage names it: %v", err)
	}
}

func TestRemovingAStageInTheMiddle(t *testing.T) {
	f, _ := held(t, goneBefore, stageSeats...)
	if err := f.RemoveStage("build"); err != nil {
		t.Fatal(err)
	}
	if got := flow(f); got != "start>understand understand>review review>end" {
		t.Fatalf("flow: %s", got)
	}
}

func TestARefusedStageRemovalChangesNothing(t *testing.T) {
	const byWhen = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      to:
        - stage: build
          when: changes are needed
        - stage: end
          when: it is ready
`
	const startByWhen = `  start:
    to:
      - stage: understand
        when: it needs a plan
      - stage: review
        when: it is built
` + goneStages
	const one = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: end
`
	const island = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: end
    review:
      worker: reviewer
      prompt: Review it.
      to: end
`
	for _, c := range []struct{ blueprint, stage, want string }{
		{byWhen, "build", "by condition"},
		{startByWhen, "understand", "by condition"},
		{one, "build", "only stage"},
		{island, "build", "nothing to start with"},
		{goneBefore, "test", "no stage"},
	} {
		f, dir := held(t, c.blueprint, stageSeats...)
		before := definition(t, dir)
		err := f.RemoveStage(c.stage)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: %v, want %q", c.stage, err, c.want)
		}
		if definition(t, dir) != before {
			t.Fatalf("%s: the refusal changed factory.yaml", c.stage)
		}
	}
}

// A review that can send work back goes too: what led to it goes its way on.
func TestRemovingAReviewThatSendsBack(t *testing.T) {
	f, _ := held(t, `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      to:
        - stage: build
          when: changes are needed
        - stage: end
          when: it is ready
`, stageSeats...)
	if err := f.RemoveStage("review"); err != nil {
		t.Fatal(err)
	}
	if got := flow(f); got != "start>build build>end" {
		t.Fatal(got)
	}
}

func TestAStageWithATaskAtItStays(t *testing.T) {
	for name, set := range map[string]func(f *Factory, it *Item){
		"at work":     func(f *Factory, it *Item) {},
		"at its gate": func(f *Factory, it *Item) { it.Run.Step = "gates" },
		"stopped":     func(f *Factory, it *Item) { f.park(it, LaneStopped, EndStopped) },
		"a clash": func(f *Factory, it *Item) {
			it.Run.Stage = "understand"
			it.Run.Conflict = &ConflictFix{Phase: "build", When: "stage", Resume: "build"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, dir := held(t, goneBefore, stageSeats...)
			id := newTask(f, "Waits")
			hand(t, f, id, LaneBuilding, HandMove{})
			f.mu.Lock()
			set(f, f.items[id])
			f.mu.Unlock()
			before := definition(t, dir)
			err := f.RemoveStage("build")
			if err == nil || !strings.Contains(err.Error(), id) {
				t.Fatalf("no refusal that names the task: %v", err)
			}
			if definition(t, dir) != before {
				t.Fatal("the refusal changed factory.yaml")
			}
			if name != "at work" {
				return
			}
			// The refusal's way out: a task moved to another stage lets go.
			hand(t, f, id, "understand", HandMove{})
			if err := f.RemoveStage("build"); err != nil {
				t.Fatalf("after the task moved to another stage: %v", err)
			}
		})
	}
}

// A task past its stages keeps no name of the removed one, after a restart
// too.
func TestATaskAtTheMergeLeavesTheRemovedStage(t *testing.T) {
	f, dir := held(t, goneBefore, stageSeats...)
	id := newTask(f, "Merges")
	hand(t, f, id, LaneBuilding, HandMove{})
	f.mu.Lock()
	f.advance(f.items[id], "merge", "review")
	f.saveItem(f.items[id])
	f.mu.Unlock()
	if err := f.RemoveStage("review"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	f = heldOpen(t, dir)
	it := item(t, f, id)
	if it.Run.Step != "merge" || it.Run.Stage != "build" || it.Run.GoneTold != "" {
		t.Fatalf("step %q stage %q told %q", it.Run.Step, it.Run.Stage, it.Run.GoneTold)
	}
}

// A finished task is not saved again: its day in "Done today" stays.
func TestRemovingAStageLeavesFinishedTasksAlone(t *testing.T) {
	f, _ := held(t, goneBefore, stageSeats...)
	merged, closed := newTask(f, "Merged"), newTask(f, "Closed")
	const then = "2020-01-02T03:04:05Z"
	f.mu.Lock()
	for _, id := range []string{merged, closed} {
		it := f.items[id]
		it.Run.Stage = "review"
		if id == merged {
			it.Run.Step = "done"
			f.park(it, LaneDone, "")
		} else {
			f.park(it, LaneDone, EndClosed)
		}
		it.Updated = then
	}
	f.mu.Unlock()
	if err := f.RemoveStage("review"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{merged, closed} {
		if it := item(t, f, id); it.Run.Stage != "review" || it.Updated != then {
			t.Errorf("%s: stage %q, updated %q", id, it.Run.Stage, it.Updated)
		}
	}
}

func TestRemovingALaterStageCutsNoTurn(t *testing.T) {
	const twoStages = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      to: end
`
	gate := pitest.NewGate(t)
	dir := project(t, twoStages, "builder:implement", "reviewer:review")
	log := pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: gate.File, Write: &pitest.Write{Path: "a.txt", Text: "a\n"}})
	f := open(t, dir)
	id := newTask(f, "Runs")
	f.wakeEngine()
	waitFor(t, "the build turn", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), `Stage \"build\"`)
	})
	if err := f.RemoveStage("review"); err != nil {
		t.Fatal(err)
	}
	gate.Open()
	d := cardShown(t, f, id, "merge")
	it := item(t, f, id)
	builds := 0
	for _, s := range it.Run.Log {
		if s.Stage == "review" {
			t.Fatalf("it went through review: %+v", it.Run.Log)
		}
		if s.Stage == "build" {
			builds++
		}
	}
	if d == nil || builds != 1 {
		t.Fatalf("card %v, %d build turns: %+v", d, builds, it.Run.Log)
	}
}

// A goal whose pieces are being built when the review stage goes is checked
// and reported; nobody reviews it.
func TestAGoalLosesItsReviewStageWhileItsPiecesAreBuilt(t *testing.T) {
	gate := pitest.NewGate(t)
	rules := append([]pitest.Rule{reportRule}, parts(1, gate.File)...)
	r := startGoal(t, goalsReviewed, "true", rules, pc(1))
	waitFor(t, "the piece at work", func() bool { return r.said("Add p1 part") > 0 && atWork(r.f) == 1 })
	if err := r.f.RemoveStage("review"); err != nil {
		t.Fatal(err)
	}
	gate.Open()
	r.card("merge")
	if n := leadTurnsRun(r.log, "report"); n != 1 {
		t.Errorf("%d report turns", n)
	}
	if n := r.said(`Stage \"review\"`); n != 0 {
		t.Errorf("reviewed %d times", n)
	}
}
