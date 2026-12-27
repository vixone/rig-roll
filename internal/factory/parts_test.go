package factory

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// Parts of a plan (parts.go): the Lead splits them into tasks built side by
// side.

const twoParts = "The plan.\n\nPART A: write a.txt.\nPART B: write b.txt.\n\nPARTS:\nA | Write a | files: a.txt | needs: -\nB | Write b | files: b.txt | needs: -\n"

const splitYes = "SPLIT: yes\nPART A covers: 1\n1. a.txt holds a line.\nPART B covers: 2\n1. b.txt holds a line."

const partsTurn = "names parts that can be built side by side"

// partsProject is a team whose builder runs up to three copies.
func partsProject(t *testing.T, blueprint string) string {
	t.Helper()
	return project(t, blueprint, "analyst:spec", "builder:implement:1:3")
}

// partsRules has the analyst hand over the plan and the Lead answer the
// split; each builder writes its part's file.
func partsRules(written, answer string, more ...pitest.Rule) []pitest.Rule {
	return append(more,
		pitest.Rule{Match: "Is this small?", Reply: "CRITERIA:\n1. a.txt is there.\n2. b.txt is there.\nSIZE: normal"},
		pitest.Rule{Match: partsTurn, Reply: answer},
		pitest.Rule{Match: "The blueprint has a gate here", Reply: "QUESTION: Start building?\n- Two files change\nASK: yes"},
		pitest.Rule{Match: "only part A", Reply: "Built A.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"}},
		pitest.Rule{Match: "only part B", Reply: "Built B.", Write: &pitest.Write{Path: "b.txt", Text: "b\n"}},
		pitest.Rule{Match: "only part C", Reply: "Built C.", Write: &pitest.Write{Path: "c.txt", Text: "c\n"}},
		pitest.Rule{Match: `Stage "understand"`, Reply: written},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
}

func setAuto(t *testing.T, f *Factory, on bool) {
	t.Helper()
	if err := f.PatchConfig(ConfigPatch{Auto: &on}); err != nil {
		t.Fatal(err)
	}
}

// taskIDs are the ids of the first nine items that are tasks, in order.
func taskIDs(f *Factory) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for n := 1; n < 10; n++ {
		if id := fmt.Sprintf("T-%d", n); isTask(f.items[id]) {
			out = append(out, id)
		}
	}
	return strings.Join(out, " ")
}

// sentWith counts the prompts the fake Pis got that hold s.
func sentWith(t *testing.T, log, s string) int {
	t.Helper()
	b, _ := os.ReadFile(log)
	n := 0
	for line := range strings.SplitSeq(string(b), "\n") {
		if strings.Contains(line, `"type":"prompt"`) && strings.Contains(line, s) {
			n++
		}
	}
	return n
}

func critLine(it *Item) string {
	var out []string
	for _, c := range it.Run.Criteria {
		out = append(out, c.Text)
	}
	return strings.Join(out, " / ")
}

func saidLine(it *Item, s string) bool {
	for _, b := range it.Blocks {
		if strings.Contains(b.Text, s) {
			return true
		}
	}
	return false
}

// partsBuilt waits until each task is built and at its merge. Which of them is
// asked first is not fixed.
func partsBuilt(t *testing.T, f *Factory, ids ...string) {
	t.Helper()
	for _, id := range ids {
		waitFor(t, id+" is built", func() bool { x, ok := f.Item(id); return ok && x.Run.Step == "merge" })
	}
}

// splitInTwo checks that T-1 kept part A and T-2 has part B.
func splitInTwo(t *testing.T, f *Factory) {
	t.Helper()
	partsBuilt(t, f, "T-1", "T-2")
	a, b := item(t, f, "T-1"), item(t, f, "T-2")
	if got := taskIDs(f); got != "T-1 T-2" {
		t.Fatalf("tasks: %s", got)
	}
	if critLine(a) != "a.txt holds a line." || critLine(b) != "b.txt holds a line." {
		t.Fatalf("criteria: %q and %q", critLine(a), critLine(b))
	}
	if a.Split == nil || !a.Split.Filed || a.Split.Keep != "A" || a.Split.Parts[0].Task != "T-1" || a.Split.Parts[1].Task != "T-2" {
		t.Fatalf("split: %+v", a.Split)
	}
	if b.SplitFrom == nil || b.SplitFrom.Task != "T-1" || b.SplitFrom.Key != "B" || b.Title != "Write b" {
		t.Fatalf("split from: %+v", b.SplitFrom)
	}
	if !saidLine(a, "Split into T-2 (part B, Write b)") {
		t.Fatal("T-1 does not say it was split")
	}
}

func TestAPlansPartsBecomeTasks(t *testing.T) {
	dir := partsProject(t, linear)
	log := pitest.Use(t, partsRules(twoParts, splitYes)...)
	f := open(t, dir)
	setAuto(t, f, true)
	f.Say("lead", "Write a and b", "")
	splitInTwo(t, f)
	for what, want := range map[string]int{partsTurn: 1, `Stage \"understand\"`: 1, "Is this small?": 1, "rig-roll reads the end of your hand-over": 1} {
		if n := sentWith(t, log, what); n != want {
			t.Errorf("%q was sent %d times, want %d", what, n, want)
		}
	}
	for id, only := range map[string]string{"T-1": "only part A of the plan. The rest is built by part B in T-2", "T-2": "only part B of the plan. The rest is built by part A in T-1"} {
		brief, _ := os.ReadFile(f.briefPath(id))
		if !strings.Contains(string(brief), only) {
			t.Errorf("%s's brief:\n%s", id, brief)
		}
	}
	// The part goes straight to the build, with the plan.
	if sentWith(t, log, "Handed to you by Analyst") != 2 {
		t.Error("each builder gets the plan as handed over")
	}
	f.mu.Lock()
	b := f.items["T-2"]
	accept, files := f.acceptPrompt(b), f.handoverFiles("T-2")
	f.mu.Unlock()
	if !strings.Contains(accept, "only part B") || len(files) == 0 || !strings.HasSuffix(files[0], "00-understand.md") {
		t.Errorf("acceptance: %s\nhand-overs: %v", accept, files)
	}
	for _, line := range moveLines(t, f) {
		if line.Refused {
			t.Errorf("a move was refused: %+v", line)
		}
	}
}

func TestAPlanBuiltAsOne(t *testing.T) {
	for name, c := range map[string]struct {
		plan, answer, line string
		turns              int
	}{
		"the Lead says no": {twoParts, "SPLIT: no", "The Lead kept the plan as one task.", 1},
		"none":             {"The plan.\n\nParts that can run side by side: none worth it.\n\nPARTS: none", splitYes, "", 0},
		"no block":         {"The plan. One builder is enough.", splitYes, "", 0},
		"one part":         {"PARTS:\nA | Write a | files: a.txt | needs: -", splitYes, "", 0},
		"a chain":          {"PARTS:\nA | a | files: a.txt | needs: -\nB | b | files: b.txt | needs: A", splitYes, "Each part waits for another", 0},
		"a shared file":    {"PARTS:\nA | a | files: a.txt | needs: -\nB | b | files: a.txt | needs: -", splitYes, "A owns a.txt", 0},
		"a bad row":        {"PARTS:\nA | a | files: a.txt\nB | b | files: b.txt | needs: -", splitYes, "four fields", 0},
		"a bad answer":     {twoParts, "SPLIT: yes\nPART A covers: 1\n1. a.\nPART B covers: 1\n1. b.", "criterion 2 of the task is covered by no part", 2},
	} {
		t.Run(name, func(t *testing.T) {
			dir := partsProject(t, linear)
			log := pitest.Use(t, partsRules(c.plan, c.answer)...)
			f := open(t, dir)
			setAuto(t, f, true)
			f.Say("lead", "Write a and b", "")
			cardShown(t, f, "T-1", "merge")
			a := item(t, f, "T-1")
			if taskIDs(f) != "T-1" || sentWith(t, log, partsTurn) != c.turns {
				t.Fatalf("tasks %s, %d turns", taskIDs(f), sentWith(t, log, partsTurn))
			}
			if critLine(a) != "a.txt is there. / b.txt is there." {
				t.Fatalf("criteria: %s", critLine(a))
			}
			if c.line != "" && !saidLine(a, c.line) {
				for _, b := range a.Blocks {
					t.Log(b.Text)
				}
				t.Fatalf("T-1 does not say %q", c.line)
			}
		})
	}
}

func TestReadSplit(t *testing.T) {
	parts := []Part{{Key: "A"}, {Key: "B"}}
	for reply, want := range map[string]string{
		"Yes, split it.\n\n**SPLIT:** yes\n\n**PART A** covers: 1, 2\n- one\n- two\n\nPART B covers: none\n1) three\n\nThat is all.\n- not a criterion": "",
		"I think so.": "it has no line SPLIT: yes or SPLIT: no",
		"SPLIT: yes\nPART A covers: 1, 2\n1. one":                                             "part B has no criteria",
		"SPLIT: yes\nPART C covers: 1, 2\n1. one":                                             "the plan has no part C",
		"SPLIT: yes\nPART A covers: 1, 2\n1. a\n2. b\n3. c\n4. d\n5. e\n6. f\nPART B covers:": "part A has more than 5 criteria",
	} {
		yes, why := readSplit(reply, parts, 2)
		if why != want || yes != (want == "") {
			t.Errorf("%q: %v %q", reply, yes, why)
		}
	}
	readSplit("SPLIT: yes\nPART A covers: 1, 2\n- one\n\nA note.\n- no\nPART B covers:\n1. two", parts, 2)
	if strings.Join(parts[0].Criteria, " ") != "one" || strings.Join(parts[1].Criteria, " ") != "two" {
		t.Errorf("parts: %+v", parts)
	}
}

// Where a split is not possible, nothing is asked: the run is as before.
func TestNoSplitWhereItIsNotPossible(t *testing.T) {
	dir := partsProject(t, linear)
	pitest.Use(t)
	f := heldOpen(t, dir)
	f.mu.Lock()
	defer f.mu.Unlock()
	stage := f.stageOf("understand")
	builder := f.role("builder")
	for name, c := range map[string]func(it *Item) func(){
		"no git":   func(*Item) func() { f.git = false; return func() { f.git = true } },
		"one copy": func(*Item) func() { builder.Highest = 1; return func() { builder.Highest = 3 } },
		"pinned to one": func(*Item) func() {
			f.st.Pins = map[string]*Pin{"builder": {N: 1}}
			return func() { f.st.Pins = nil }
		},
		"scaling off": func(*Item) func() { f.st.Config.NoScale = true; return func() { f.st.Config.NoScale = false } },
		"handed over": func(it *Item) func() { it.Origin = &Origin{Handed: true}; return func() {} },
		"a goal":      func(it *Item) func() { it.Goal = &Goal{}; return func() {} },
		"a piece":     func(it *Item) func() { it.PartOf = "T-9"; return func() {} },
		"a goals team": func(*Item) func() {
			f.def.Goals = true
			return func() { f.def.Goals = false }
		},
		"a research team": func(*Item) func() {
			f.def.Report = true
			return func() { f.def.Report = false }
		},
		// A plan that came back after a review or a merge card.
		"built already": func(it *Item) func() { it.Run.Log = []StageRun{{Stage: "build"}}; return func() {} },
		"split before":  func(it *Item) func() { it.Split = &Split{One: true}; return func() {} },
		"a part":        func(it *Item) func() { it.SplitFrom = &SplitFrom{}; return func() {} },
	} {
		it := &Item{ID: "T-1", Kind: "conversation", Run: &Run{Handover: twoParts}}
		if parts, _ := f.partsDue(it, stage); len(parts) != 2 {
			t.Fatalf("before %s: %v", name, parts)
		}
		undo := c(it)
		if parts, bad := f.partsDue(it, stage); parts != nil || bad != "" || f.partsAsk(it, stage) != "" {
			t.Errorf("%s: asked about %v %s", name, parts, bad)
		}
		undo()
	}
}

func TestABuilderOfOneCopyGetsNoPartsTurn(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, partsRules(twoParts, splitYes)...)
	f := open(t, dir)
	setAuto(t, f, true)
	f.Say("lead", "Write a and b", "")
	cardShown(t, f, "T-1", "merge")
	if taskIDs(f) != "T-1" || sentWith(t, log, partsTurn) != 0 || sentWith(t, log, "rig-roll reads the end of your hand-over") != 0 {
		t.Fatal("a team with one builder was asked about parts")
	}
}

// gateCard waits for T-1's card of a gate and gives it back.
func gateCard(t *testing.T, f *Factory, gate string) *Decision {
	t.Helper()
	waitFor(t, "the "+gate+" card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Gate == gate })
	return pending(item(t, f, "T-1"))
}

func TestAskModeShowsTheSplitBeforeTheYes(t *testing.T) {
	for _, c := range []struct {
		name, blueprint, gate, reply, answer, tasks string
	}{
		{"yes", gated, "plan-approval", "", "yes", "T-1 T-2"},
		{"own words", gated, "plan-approval", "", "other", "T-1"},
		{"no", gated, "plan-approval", "", "no", "T-1"},
		{"no gate, yes", linear, partsGate, "", "yes", "T-1 T-2"},
		{"no gate, no", linear, partsGate, "", "no", "T-1"},
		{"the gate does not apply", gated, partsGate, "ASK: no", "yes", "T-1 T-2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := partsProject(t, c.blueprint)
			var more []pitest.Rule
			if c.reply != "" {
				more = append(more, pitest.Rule{Match: "The blueprint has a gate here", Reply: c.reply})
			}
			pitest.Use(t, partsRules(twoParts, splitYes, more...)...)
			f := open(t, dir)
			setAuto(t, f, false)
			f.Say("lead", "Write a and b", "")
			d := gateCard(t, f, c.gate)
			ev := strings.Join(d.Evidence, "\n")
			if !strings.Contains(ev, "Part A, Write a: stays in this task.") || !strings.Contains(ev, "Part B, Write b: a task of its own, started at once.") {
				t.Fatalf("the card does not show the split: %s", ev)
			}
			if taskIDs(f) != "T-1" {
				t.Fatalf("filed before the Yes: %s", taskIDs(f))
			}
			if err := f.Answer(d.ID, c.answer, "Keep it together."); err != nil {
				t.Fatal(err)
			}
			if c.name == "no" {
				waitFor(t, "T-1 ends", func() bool { return item(t, f, "T-1").State == "done" })
			} else {
				partsBuilt(t, f, "T-1") // T-2's merge card may be asked first
			}
			if taskIDs(f) != c.tasks {
				t.Fatalf("tasks %s, want %s", taskIDs(f), c.tasks)
			}
		})
	}
}

func TestWhatWaitedForTheTaskWaitsForItsParts(t *testing.T) {
	dir := partsProject(t, linear)
	g := pitest.NewGate(t)
	pitest.Use(t, partsRules(twoParts, splitYes, pitest.Rule{Match: partsTurn, Reply: splitYes, Until: g.File})...)
	f := open(t, dir)
	setAuto(t, f, true)
	f.Say("lead", "Write a and b", "")
	waitFor(t, "the parts turn", func() bool { return leadRunning(f, "parts") })
	// While the Lead looks at the plan it files no task itself.
	if _, err := f.CreateTaskIn("lead", "Part B by hand", "Part B", "", ""); err == nil || !strings.Contains(err.Error(), "rig-roll files this plan's parts") {
		t.Fatalf("task_create in the parts turn: %v", err)
	}
	f.mu.Lock()
	before := f.openTask(LaneWaiting, "After T-1", "Old waiter", "you", nil, nil, nil, "T-1")
	f.mu.Unlock()
	g.Open()
	partsBuilt(t, f, "T-1", "T-3")
	if got := strings.Join(item(t, f, before).Needs, " "); before != "T-2" || got != "T-1 T-3" {
		t.Fatalf("%s needs %s", before, got)
	}
	if _, err := f.CreateTaskIn("lead", "New waiter", "After T-1", "", "", "T-1"); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "T-4"); strings.Join(got.Needs, " ") != "T-1 T-3" || got.Lane != LaneBlocked {
		t.Fatalf("T-4 %s needs %v", got.Lane, got.Needs)
	}
	// Naming fewer later is the owner's say.
	if _, err := f.EditTaskByOwnerWith("T-4", TaskEdit{Needs: &[]string{"T-1"}}); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "T-4").Needs; strings.Join(got, " ") != "T-1" {
		t.Fatalf("after the edit T-4 needs %v", got)
	}
}

func leadRunning(f *Factory, kind string) bool { return runningTurn(f, kind).Running }

// runningTurn is a copy of the Lead's running turn of a kind, or a zero one.
func runningTurn(f *Factory, kind string) leadTurn {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.st.LeadQueue {
		if t.Kind == kind && t.Running {
			return *t
		}
	}
	return leadTurn{}
}

func TestAGateTurnOfASplitTaskFilesNoTask(t *testing.T) {
	dir := partsProject(t, gated)
	g := pitest.NewGate(t)
	pitest.Use(t, partsRules(twoParts, splitYes, pitest.Rule{Match: "The blueprint has a gate here", Reply: "ASK: yes", Until: g.File})...)
	f := open(t, dir)
	setAuto(t, f, false)
	f.Say("lead", "Write a and b", "")
	waitFor(t, "the gate turn", func() bool { return leadRunning(f, "gate") })
	if _, err := f.CreateTaskIn("lead", "Part B by hand", "Part B", "", ""); err == nil {
		t.Fatal("task_create in the gate turn of a split task")
	}
	g.Open()
	gateCard(t, f, "plan-approval")
	if _, err := f.CreateTaskIn("lead", "Other work", "Something else", "", ""); err != nil {
		t.Fatalf("a later turn: %v", err)
	}
}

// Restarts between the plan, the Lead's answer and the filing: every part
// is there exactly once.
func TestARestartKeepsEveryPartOnce(t *testing.T) {
	const three = twoParts + "C | Write c | files: c.txt | needs: A\n"
	const yes = splitYes + "\nPART C covers:\n1. c.txt holds a line."
	check := func(t *testing.T, f *Factory) {
		t.Helper()
		partsBuilt(t, f, "T-1", "T-2")
		waitFor(t, "T-3", func() bool { _, ok := f.Item("T-3"); return ok })
		c := item(t, f, "T-3")
		if got := taskIDs(f); got != "T-1 T-2 T-3" || c.SplitFrom.Key != "C" || c.Lane != LaneBlocked || strings.Join(c.Needs, " ") != "T-1" {
			t.Fatalf("tasks %s; T-3 %+v %s needs %v", got, c.SplitFrom, c.Lane, c.Needs)
		}
		if a := item(t, f, "T-1"); !a.Split.Filed || critLine(a) != "a.txt holds a line." {
			t.Fatalf("T-1 %+v %s", a.Split, critLine(a))
		}
	}
	t.Run("before the answer", func(t *testing.T) {
		dir := partsProject(t, linear)
		g := pitest.NewGate(t)
		pitest.Use(t, partsRules(three, yes, pitest.Rule{Match: partsTurn, Reply: yes, Until: g.File})...)
		f := open(t, dir)
		setAuto(t, f, true)
		f.Say("lead", "Write a and b", "")
		waitFor(t, "the parts turn", func() bool { return leadRunning(f, "parts") })
		f.Close()
		pitest.Use(t, partsRules(three, yes)...)
		check(t, open(t, dir))
	})
	// The other points: the run is driven by hand up to the saved split.
	for name, more := range map[string]func(f *Factory, it *Item){
		"the split saved": func(*Factory, *Item) {},
		"one part filed": func(f *Factory, it *Item) {
			p := it.Split.part("B")
			f.openTask(LaneWaiting, "Part B", p.Title, "lead", nil, nil, func(x *Item) {
				x.SplitFrom = &SplitFrom{Task: it.ID, Key: "B", Criteria: p.Criteria, Plan: it.Run.Handover, Stage: "understand"}
			})
		},
		"all filed, not marked": func(f *Factory, it *Item) {
			f.fileParts(it)
			it.Split.Filed = false
			f.saveItem(it)
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := partsProject(t, linear)
			pitest.Use(t, partsRules(three, yes)...)
			f := heldOpen(t, dir)
			setAuto(t, f, true)
			f.engine.Add(1)
			go f.leadLoop()
			id := newTask(f, "Write a and b")
			for range 20 {
				if it := item(t, f, id); it.Split != nil {
					break
				}
				if _, err := f.step(id); err != nil {
					t.Fatal(err)
				}
			}
			f.mu.Lock()
			it := f.items[id]
			if it.Split == nil || it.Split.Filed {
				t.Fatalf("not stopped at the saved split: %+v", it.Split)
			}
			more(f, it)
			f.mu.Unlock()
			f.Close()
			holdEngine = false
			check(t, open(t, dir))
		})
	}
	t.Run("the card open", func(t *testing.T) {
		dir := partsProject(t, linear)
		pitest.Use(t, partsRules(three, yes)...)
		f := open(t, dir)
		setAuto(t, f, false)
		f.Say("lead", "Write a and b", "")
		gateCard(t, f, partsGate)
		f.Close()
		f = open(t, dir)
		d := gateCard(t, f, partsGate)
		if err := f.Answer(d.ID, "yes", ""); err != nil {
			t.Fatal(err)
		}
		check(t, f)
	})
}

func TestAMovedBackTaskDropsItsUnfiledSplit(t *testing.T) {
	// To the start of the line, and to the planning stage's own lane.
	for _, lane := range []string{LaneWaiting, "understand"} {
		t.Run(lane, func(t *testing.T) {
			dir := partsProject(t, linear)
			pitest.Use(t, partsRules(twoParts, splitYes, pitest.Rule{Match: `Stage "understand"`, Reply: twoParts, Once: true}, pitest.Rule{Match: `Stage "understand"`, Reply: "PARTS: none"})...)
			f := open(t, dir)
			setAuto(t, f, false)
			f.Say("lead", "Write a and b", "")
			gateCard(t, f, partsGate)
			if _, err := f.MoveLaneByOwner("T-1", lane, HandMove{Seen: item(t, f, "T-1").Lane}); err != nil {
				t.Fatal(err)
			}
			// Another card for the parts would be the old split.
			waitFor(t, "a card after the new plan", func() bool {
				d := pending(item(t, f, "T-1"))
				return d != nil && d.Kind == "merge" || d != nil && len(item(t, f, "T-1").Run.Log) > 1
			})
			if d, a := pending(item(t, f, "T-1")), item(t, f, "T-1"); d.Kind != "merge" || taskIDs(f) != "T-1" || a.Split != nil {
				t.Fatalf("card %q, tasks %s, split %+v", d.Question, taskIDs(f), a.Split)
			}
		})
	}
}

// A split with a part already filed is finished, whatever the step.
func TestAHalfFiledSplitIsKept(t *testing.T) {
	part := &Item{SplitFrom: &SplitFrom{Task: "T-1", Key: "B"}}
	f := &Factory{items: map[string]*Item{}}
	for _, step := range []string{"restart", "start"} {
		it := &Item{ID: "T-1", Run: &Run{Step: step}, Split: &Split{}}
		f.items["T-2"] = part
		f.dropSplit(it)
		if it.Split == nil {
			t.Errorf("%s: the half-filed split was dropped", step)
		}
		delete(f.items, "T-2")
		f.dropSplit(it)
		if it.Split != nil {
			t.Errorf("%s: the unfiled split was kept", step)
		}
	}
}

func TestAnEditedPartIsPlannedAgain(t *testing.T) {
	const three = twoParts + "C | Write c | files: c.txt | needs: A\n"
	const yes = splitYes + "\nPART C covers:\n1. c.txt holds a line."
	dir := partsProject(t, linear)
	log := pitest.Use(t, partsRules(three, yes)...)
	f := open(t, dir)
	setAuto(t, f, true)
	f.Say("lead", "Write a and b", "")
	partsBuilt(t, f, "T-1", "T-2")
	waitFor(t, "T-3", func() bool { _, ok := f.Item("T-3"); return ok })
	if _, err := f.EditTaskByOwnerWith("T-3", TaskEdit{Text: "Write d.txt instead."}); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "T-3").SplitFrom; got.Task != "T-1" || got.Key != "C" || got.Plan != "" || got.Criteria != nil {
		t.Fatalf("split from: %+v", got)
	}
	// Merge A, which C needs; B's merge card may be asked first.
	waitFor(t, "T-1 is merged", func() bool {
		for _, id := range []string{"T-2", "T-1"} {
			if d := pending(item(t, f, id)); d != nil && d.Kind == "merge" {
				if err := f.Answer(d.ID, "yes", ""); err != nil {
					t.Fatal(err)
				}
			}
		}
		return item(t, f, "T-1").State == "done"
	})
	partsBuilt(t, f, "T-3")
	c := item(t, f, "T-3")
	if strings.Contains(critLine(c), "c.txt") || critLine(c) == "" {
		t.Errorf("criteria: %q", critLine(c))
	}
	if n := sentWith(t, log, `Stage \"understand\"`); n != 2 {
		t.Errorf("planned %d times, want 2", n)
	}
	brief, _ := os.ReadFile(f.briefPath("T-3"))
	if !strings.Contains(string(brief), "its request was changed since") || strings.Contains(string(brief), "Build and judge only") {
		t.Errorf("brief:\n%s", brief)
	}
}
