package factory

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// Goals: one task, split by the Lead into pieces that workers build side by
// side once the owner says Yes on the plan card.

const goalsBlueprint = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: end
x-rig-roll:
  goals: true
`

// goalProject is a goals team with a builder that runs up to ten copies.
func goalProject(t *testing.T) string {
	t.Helper()
	return project(t, goalsBlueprint, "builder:implement:1:10")
}

// splitGate holds the Lead's split turns until the test has filed the pieces.
func splitGate(t *testing.T) (pitest.Gate, pitest.Rule) {
	g := pitest.NewGate(t)
	return g, pitest.Rule{Match: "Split it into pieces", Reply: "Filed.", Until: g.File}
}

func splitRunning(f *Factory) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.st.LeadQueue {
		if t.Kind == "split" && t.Running {
			return true
		}
	}
	return false
}

// pc is piece n: it owns n.txt and needs the pieces named.
func pc(n int, needs ...string) Piece {
	k := fmt.Sprintf("p%d", n)
	return Piece{Key: k, Title: "Add " + k + " part", What: "Write " + k + ".txt.", Done: k + ".txt holds a line.", Files: []string{k + ".txt"}, Needs: needs}
}

// planned starts a goal, files pieces in the Lead's turn and waits for the card.
func planned(t *testing.T, f *Factory, g pitest.Gate, pieces ...Piece) *Decision {
	t.Helper()
	f.Say("lead", "Build the whole thing", "")
	waitFor(t, "the split turn", func() bool { return splitRunning(f) })
	if _, err := f.GoalSplit("lead", "", pieces); err != nil {
		t.Fatal(err)
	}
	g.Next()
	return planShown(t, f, "T-1")
}

func planShown(t *testing.T, f *Factory, id string) *Decision {
	t.Helper()
	waitFor(t, "plan card on "+id, func() bool { d := pending(item(t, f, id)); return d != nil && d.Kind == "plan" })
	return pending(item(t, f, id))
}

// pieceTasks are the tasks of the goal's pieces, in the order of the split.
func pieceTasks(t *testing.T, f *Factory, goal string) []*Item {
	t.Helper()
	var out []*Item
	for _, p := range item(t, f, goal).Goal.Pieces {
		if p.Task != "" {
			out = append(out, item(t, f, p.Task))
		}
	}
	return out
}

func taskCount(f *Factory) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, it := range f.items {
		if isTask(it) {
			n++
		}
	}
	return n
}

// atWork counts the pieces a member works on now.
func atWork(f *Factory) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	held := map[string]bool{}
	for _, id := range f.busy {
		if it := f.items[id]; it != nil && it.PartOf != "" {
			held[id] = true
		}
	}
	return len(held)
}

func TestOneLeadTurnFilesTwentyPiecesAndNothingStartsBeforeYes(t *testing.T) {
	dir := goalProject(t)
	g, rule := splitGate(t)
	log := pitest.Use(t, rule)
	f := open(t, dir)
	auto := true
	f.PatchConfig(ConfigPatch{Auto: &auto})
	var pieces []Piece
	for i := 1; i <= 20; i++ {
		pieces = append(pieces, pc(i))
	}
	d := planned(t, f, g, pieces...)

	if d.Plan == nil || d.Plan.Workers != 6 || d.Plan.Cap != 100 {
		t.Fatalf("plan numbers %+v", d.Plan)
	}
	if d.To != "" {
		t.Errorf("the card is held for %q in auto mode", d.To)
	}
	all := d.Question + "\n" + strings.Join(d.Evidence, "\n")
	for _, want := range []string{"20 pieces", "6 workers", "$100", "p20", "Add p20 part", "p20.txt holds a line", "Write p7.txt"} {
		if !strings.Contains(all, want) {
			t.Errorf("the card lacks %q:\n%s", want, all)
		}
	}
	if _, err := f.LeadAnswer(d.ID, "yes", "", false); err == nil || !strings.Contains(err.Error(), "Only the owner") {
		t.Errorf("the Lead answered the plan card: %v", err)
	}
	if _, err := f.CardAnswer("lead", d.ID, "yes", ""); err == nil {
		t.Error("card_answer answered the plan card")
	}
	if n := taskCount(f); n != 1 {
		t.Errorf("%d tasks before the Yes", n)
	}
	if b, _ := os.ReadFile(log); strings.Count(string(b), "Split it into pieces") != 1 {
		t.Errorf("not one split turn")
	}

	f.Close()
	f = open(t, dir)
	d = planShown(t, f, "T-1")
	if n := taskCount(f); n != 1 {
		t.Errorf("%d tasks after a restart, before the Yes", n)
	}
}

func TestASplitIsRefusedWithWhatIsWrong(t *testing.T) {
	dir := goalProject(t)
	g, rule := splitGate(t)
	pitest.Use(t, rule)
	f := open(t, dir)
	f.Say("lead", "Build it", "")
	waitFor(t, "the split turn", func() bool { return splitRunning(f) })

	two := func(a, b []string, needs ...string) []Piece {
		x, y := pc(1), pc(2, needs...)
		x.Files, y.Files = a, b
		return []Piece{x, y}
	}
	refused := func(name string, pieces []Piece, want ...string) {
		t.Helper()
		_, err := f.GoalSplit("lead", "T-1", pieces)
		if err == nil {
			t.Errorf("%s: filed", name)
			return
		}
		for _, w := range want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q lacks %q", name, err, w)
			}
		}
		if item(t, f, "T-1").Goal != nil {
			t.Fatalf("%s: a refused split filed something", name)
		}
	}
	refused("same file", two([]string{"a/x.go"}, []string{"a/x.go"}), "p1", "p2", "a/x.go")
	refused("folder", two([]string{"a/"}, []string{"a/x.go"}), "p1", "p2", "a/x.go")
	refused("folder, other way", two([]string{"a/b/c.go"}, []string{"a"}), "p1", "p2", "a/b/c.go")
	refused("written differently", two([]string{"./A//x.go"}, []string{`a\y\..\x.go`}), "p1", "p2", "x.go")
	refused("whole project", two([]string{"."}, []string{"b.go"}), "p1", "p2", "b.go")
	circle := []Piece{pc(1, "p3"), pc(2, "p1"), pc(3, "p2")}
	refused("circle", circle, "circle", "p1", "p2", "p3")
	refused("itself", []Piece{pc(1, "p1")}, "p1")
	refused("unknown need", []Piece{pc(1, "p9")}, "p9")
	refused("same key", []Piece{pc(1), pc(1)}, "p1")
	refused("none", nil, "piece")
	bare := pc(1)
	bare.Done = " "
	refused("no done", []Piece{bare}, "p1", "done")
	bare = pc(1)
	bare.Files = nil
	refused("no files", []Piece{bare}, "p1", "file")
	refused("pattern", two([]string{"a/*.go"}, []string{"b.go"}), "a/*.go")
	refused("outside", two([]string{"../x"}, []string{"b.go"}), "../x")

	// One need through another orders them, so they may share a file.
	chain := []Piece{pc(1), pc(2, "p1"), pc(3, "p2")}
	chain[2].Files = []string{"p1.txt"}
	if _, err := f.GoalSplit("lead", "T-1", chain); err != nil {
		t.Fatalf("corrected split: %v", err)
	}
	g.Next()
	if d := planShown(t, f, "T-1"); !strings.Contains(d.Question, "3 pieces") {
		t.Errorf("card: %s", d.Question)
	}
	if _, err := f.GoalSplit("lead", "T-1", chain); err == nil {
		t.Error("a split while the card is open was taken")
	}
}

func TestThePlanCardsNumbersAndNoAndOther(t *testing.T) {
	dir := goalProject(t)
	g, rule := splitGate(t)
	pitest.Use(t, rule)
	f := open(t, dir)
	d := planned(t, f, g, pc(1), pc(2))

	num := func(w int) *int { return &w }
	money := func(c float64) *float64 { return &c }
	for name, p := range map[string]PlanAnswer{
		"no workers": {Workers: num(0)}, "too many": {Workers: num(11)},
		"no cap": {Cap: money(0)}, "negative cap": {Cap: money(-5)},
		"good workers, bad cap": {Workers: num(3), Cap: money(0)},
	} {
		if err := f.AnswerWith(d.ID, "yes", "", false, p); err == nil {
			t.Errorf("%s: answered", name)
		}
	}
	if got := planShown(t, f, "T-1"); got.Plan.Workers != 6 || got.Plan.Cap != 100 {
		t.Fatalf("a refused answer changed the numbers: %+v", got.Plan)
	}

	// Other goes to the Lead, whose new split replaces the old one.
	if err := f.AnswerWith(d.ID, "other", "Make it one piece", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a new split turn", func() bool { return splitRunning(f) })
	f.mu.Lock()
	var prompt string
	for _, lt := range f.st.LeadQueue {
		if lt.Running {
			prompt = lt.Prompt
		}
	}
	f.mu.Unlock()
	if !strings.Contains(prompt, "Make it one piece") {
		t.Errorf("the Lead did not get the owner's words:\n%s", prompt)
	}
	if _, err := f.GoalSplit("lead", "", []Piece{pc(3)}); err != nil {
		t.Fatal(err)
	}
	g.Next()
	d = planShown(t, f, "T-1")
	if got := item(t, f, "T-1").Goal.Pieces; len(got) != 1 || got[0].Key != "p3" {
		t.Fatalf("pieces %+v", got)
	}

	// No starts nothing, also after a restart.
	if err := f.AnswerWith(d.ID, "no", "", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stopped", func() bool { return item(t, f, "T-1").Lane == LaneStopped })
	f.Close()
	f = open(t, dir)
	if n := taskCount(f); n != 1 || item(t, f, "T-1").Lane != LaneStopped {
		t.Fatalf("%d tasks, goal in %s", n, item(t, f, "T-1").Lane)
	}
	// Continue has the Lead plan again.
	if err := f.Continue("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a third split turn", func() bool { return splitRunning(f) })
}

// builtPieces holds the builder's turns until the gate opens, and has each piece
// write its own file.
func builtPieces(t *testing.T, n int) (pitest.Gate, []pitest.Rule) {
	g := pitest.NewGate(t)
	// The Lead's report turn names the piece too, so it comes first.
	rules := []pitest.Rule{{Match: "Then judge each criterion", Reply: "1: met – seen.\nVERDICT: accept"}}
	for i := n; i >= 1; i-- { // p12 before p1
		k := fmt.Sprintf("p%d", i)
		rules = append(rules, pitest.Rule{Match: "Add " + k + " part", Reply: "Built it.", Until: g.File, Write: &pitest.Write{Path: k + ".txt", Text: k + "\n"}})
	}
	return g, rules
}

// mergeAll says Yes on every merge card until done holds.
func mergePieces(t *testing.T, f *Factory, goal string, done func() bool) {
	t.Helper()
	waitFor(t, "the pieces to merge", func() bool {
		for _, p := range pieceTasks(t, f, goal) {
			if d := pending(p); d != nil && d.Kind == "merge" && !p.Checking {
				f.AnswerWith(d.ID, "yes", "", false)
			}
		}
		return done()
	})
}

func leadTurnsRun(log string, kinds ...string) int {
	b, _ := os.ReadFile(log)
	n := 0
	for _, k := range kinds {
		n += strings.Count(string(b), "· "+k+"]")
	}
	return n
}

func TestPiecesGoToWorkersUpToTheCardsNumberWithNoLeadTurn(t *testing.T) {
	dir := goalProject(t)
	sg, split := splitGate(t)
	bg, rules := builtPieces(t, 5)
	log := pitest.Use(t, append([]pitest.Rule{split}, rules...)...)
	f := open(t, dir)
	d := planned(t, f, sg, pc(1), pc(2), pc(3), pc(4), pc(5, "p1"))
	two := 2
	if err := f.AnswerWith(d.ID, "yes", "", false, PlanAnswer{Workers: &two}); err != nil {
		t.Fatal(err)
	}
	if c := lastKind(item(t, f, "T-1"), "plan"); !strings.Contains(c.Question, "up to 2 workers") {
		t.Errorf("the answered card: %s", c.Question)
	}
	waitFor(t, "five pieces", func() bool { return len(pieceTasks(t, f, "T-1")) == 5 })
	waitFor(t, "two pieces at work", func() bool { return atWork(f) == 2 })
	goal := item(t, f, "T-1")
	if goal.Goal.Workers != 2 || goal.Goal.Cap != 100 || goal.Lane != LaneBlocked || len(goal.Needs) != 5 {
		t.Fatalf("goal %+v lane %s needs %v", goal.Goal, goal.Lane, goal.Needs)
	}
	// The page offers Stop for a task that is running or in line.
	if c, _ := f.Item("T-1"); c.Active != "queued" {
		t.Errorf("a goal that waits for its pieces is %q, so it has no Stop", c.Active)
	}
	p := pieceTasks(t, f, "T-1")
	if p[4].Lane != LaneBlocked || p[0].PartOf != "T-1" || len(p[4].Needs) != 1 || p[4].Needs[0] != p[0].ID {
		t.Fatalf("p5 %s needs %v", p[4].Lane, p[4].Needs)
	}
	if len(p[0].Run.Criteria) == 0 || !strings.Contains(p[0].Run.Criteria[len(p[0].Run.Criteria)-1].Text, "p1.txt holds a line") {
		t.Errorf("criteria %+v", p[0].Run.Criteria)
	}
	never := func() {
		t.Helper()
		if n := atWork(f); n > 2 {
			t.Fatalf("%d pieces at work, the card says 2", n)
		}
	}
	for range 20 {
		never()
	}

	// The same after a restart.
	f.Close()
	f = open(t, dir)
	waitFor(t, "two pieces at work again", func() bool { never(); return atWork(f) == 2 })
	bg.Open()
	mergePieces(t, f, "T-1", func() bool { never(); it := item(t, f, "T-1"); return it.State == "done" && it.Result != nil })

	for _, p := range pieceTasks(t, f, "T-1") {
		if p.Ended != EndMerged {
			t.Errorf("%s ended %q", p.ID, p.Ended)
		}
	}
	goal = item(t, f, "T-1")
	if goal.Ended != EndMerged || !strings.Contains(goal.Summary, "5 pieces") {
		t.Errorf("goal ended %q: %s", goal.Ended, goal.Summary)
	}
	if n := leadTurnsRun(log, "size", "brief", "route", "gate"); n != 0 {
		t.Errorf("%d Lead turns to hand out pieces", n)
	}
}

func TestStopAGoalAndContinueIt(t *testing.T) {
	dir := goalProject(t)
	sg, split := splitGate(t)
	bg, rules := builtPieces(t, 4)
	log := pitest.Use(t, append([]pitest.Rule{split}, rules...)...)
	f := open(t, dir)
	d := planned(t, f, sg, pc(1), pc(2), pc(3), pc(4))
	three := 3
	if err := f.AnswerWith(d.ID, "yes", "", false, PlanAnswer{Workers: &three}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "three at work", func() bool { return atWork(f) == 3 })
	// The first piece finishes and merges; the fourth takes its place.
	bg.Next()
	var first string
	waitFor(t, "one merged", func() bool {
		for _, p := range pieceTasks(t, f, "T-1") {
			if d := pending(p); d != nil && d.Kind == "merge" && !p.Checking {
				f.AnswerWith(d.ID, "yes", "", false)
			}
			if p.Ended == EndMerged {
				first = p.ID
				return true
			}
		}
		return false
	})
	waitFor(t, "three at work again", func() bool { return atWork(f) == 3 })

	if err := f.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	stopped := func() {
		t.Helper()
		for _, p := range pieceTasks(t, f, "T-1") {
			if p.ID != first && p.Lane != LaneStopped {
				t.Fatalf("%s is in %s", p.ID, p.Lane)
			}
		}
		if goal := item(t, f, "T-1"); goal.Lane != LaneStopped {
			t.Fatalf("the goal is in %s", goal.Lane)
		}
	}
	waitFor(t, "all turns ended", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.active) == 0 && len(f.ending) == 0
	})
	stopped()
	// Reopen, the page's Continue, goes on with the pieces: none is lost.
	goal := item(t, f, "T-1")
	f.mu.Lock()
	for _, n := range f.needsOf(goal) {
		if n.Lost {
			t.Errorf("%s shows as lost under a stopped goal", n.ID)
		}
	}
	f.mu.Unlock()
	if said := goal.Blocks[len(goal.Blocks)-1].Text; !strings.Contains(said, "Reopen it to go on") {
		t.Errorf("the stopped goal says %q", said)
	}
	for _, p := range pieceTasks(t, f, "T-1") {
		// The merged one's branch is tidied away, as any merged branch.
		if p.ID != first {
			if p.Branch == "" {
				t.Errorf("%s has no branch", p.ID)
				continue
			}
			git(t, dir, "rev-parse", "--verify", p.Branch)
		}
	}
	f.Close()
	bg, rules = builtPieces(t, 4)
	log = pitest.Use(t, rules...)
	f = open(t, dir)
	f.wakeEngine()
	for range 20 {
		if atWork(f) != 0 {
			t.Fatal("a piece started on a stopped goal")
		}
	}
	stopped()

	if err := f.Continue("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "three at work", func() bool { return atWork(f) == 3 })
	bg.Open()
	mergePieces(t, f, "T-1", func() bool { return item(t, f, "T-1").State == "done" })
	b, _ := os.ReadFile(log)
	for _, p := range pieceTasks(t, f, "T-1") {
		if p.Ended != EndMerged {
			t.Errorf("%s ended %q", p.ID, p.Ended)
		}
		if p.ID == first && strings.Contains(string(b), "# "+first+":") {
			t.Errorf("the finished piece %s was built again", first)
		}
	}
}

func TestATeamWithoutGoalsCannotSplit(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := heldOpen(t, dir)
	id := newTask(f, "One thing")
	_, err := f.GoalSplit("lead", id, []Piece{pc(1)})
	if err == nil || !strings.Contains(err.Error(), "does not ask for goals") {
		t.Errorf("err %v", err)
	}
	f.mu.Lock()
	env := strings.Join(f.memberEnv(f.member("lead")), " ")
	f.mu.Unlock()
	if strings.Contains(env, "RIGROLL_GOALS") {
		t.Errorf("env %s", env)
	}

	g := heldOpen(t, goalProject(t))
	g.mu.Lock()
	lead, builder := strings.Join(g.memberEnv(g.member("lead")), " "), strings.Join(g.memberEnv(g.member("builder")), " ")
	g.mu.Unlock()
	if !strings.Contains(lead, "RIGROLL_GOALS=1") || strings.Contains(builder, "RIGROLL_GOALS") {
		t.Errorf("lead %q builder %q", lead, builder)
	}
}

func TestOnlyTheLeadOfAGoalsTeamGetsTheSplitTool(t *testing.T) {
	list := `console.log(Object.keys(tools).join(","));`
	t.Setenv("RIGROLL_GOALS", "")
	if got := extRunAs(t, true, "", list); strings.Contains(got, "goal_split") {
		t.Errorf("without goals: %s", got)
	}
	t.Setenv("RIGROLL_GOALS", "1")
	if got := extRunAs(t, true, "", list); !strings.Contains(got, "goal_split") {
		t.Errorf("with goals: %s", got)
	}
	if got := extRunAs(t, false, "", list); strings.Contains(got, "goal_split") {
		t.Errorf("a member: %s", got)
	}
}

// A goal writes no files, so it never waits for the other tasks to end, as a
// task in the shared folder would: its pieces are released while others work.
func TestAGoalGoesOnWhileOtherTasksWork(t *testing.T) {
	dir := goalProject(t)
	sg, split := splitGate(t)
	_, rules := builtPieces(t, 2)
	pitest.Use(t, append([]pitest.Rule{split}, rules...)...)
	f := open(t, dir)
	d := planned(t, f, sg, pc(1))
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a piece at work", func() bool { return atWork(f) == 1 })

	f.Say("lead", "Build another thing", "")
	waitFor(t, "the second split turn", func() bool { return splitRunning(f) })
	second := ""
	f.mu.Lock()
	for _, t := range f.st.LeadQueue {
		if t.Kind == "split" && t.Running {
			second = t.Task
		}
	}
	f.mu.Unlock()
	if _, err := f.GoalSplit("lead", second, []Piece{pc(2)}); err != nil {
		t.Fatal(err)
	}
	sg.Next()
	d = planShown(t, f, second)
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both pieces at work", func() bool { return atWork(f) == 2 })
}
