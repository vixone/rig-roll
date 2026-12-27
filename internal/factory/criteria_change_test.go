package factory

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The Lead replaces the criteria of a started task (criteria.go, T-300).

const (
	newMet  = "Fine.\n1: met – seen the new one\n2: met – seen the other\nVERDICT: ready"
	newSeen = "Fine.\n1: met – seen the new one\n2: met – seen the other\nJUDGED: criteria version 1\nVERDICT: ready"
	// verdictWays with a gate after the review, to hold a reviewed task.
	gatedReview = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build.
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      gates:
        look:
          prompt: Look at it.
          outputs: approved or rejected
      to: end
`
)

var newTwo = []string{"a.txt is there", "one full test run is enough"}

// changeAuto is the Lead's task_edit in auto mode, without switching the
// team to it, so that no card is answered on the way.
func changeAuto(t *testing.T, f *Factory, id string) {
	t.Helper()
	changeTo(t, f, id, newTwo)
}

func changeTo(t *testing.T, f *Factory, id string, list []string) {
	t.Helper()
	f.mu.Lock()
	it, next, err := f.checkCriteria(criteriaArgs{ID: id, Criteria: list, Reason: "The owner cut it short."})
	if err == nil {
		f.applyCriteria(it, next, "The owner cut it short.")
	}
	f.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
}

func briefFile(f *Factory, id string) string {
	b, _ := os.ReadFile(f.briefPath(id))
	return string(b)
}

func textsOf(it *Item) string { return strings.Join(criteriaTexts(it.Run.Criteria), "|") }

func chatSays(it *Item, words string) bool {
	return slices.ContainsFunc(it.Blocks, func(b Block) bool { return strings.Contains(b.Text, words) })
}

func wantJudgedNew(t *testing.T, it *Item) {
	t.Helper()
	d := pending(it)
	if textsOf(it) != strings.Join(newTwo, "|") || marksOf(it) != "met|met" || d.Kind != "merge" || d.Evidence[0] != "Met 2 of 2." || len(d.Criteria) != 2 || d.Criteria[1].Text != newTwo[1] {
		t.Fatalf("criteria %q, marks %q, card %+v", textsOf(it), marksOf(it), d)
	}
}

func TestCriteriaChangeIsRefused(t *testing.T) {
	f, _ := acceptRig(t)
	f.Say("lead", "Make it", "")
	it := mergeCardOf(t, f, "T-1")
	for _, c := range []struct {
		member, id, want string
		e                TaskEdit
	}{
		{"builder", "T-1", "Only the Lead", TaskEdit{Criteria: newTwo, Reason: "why"}},
		{"lead", "T-1", "Say why", TaskEdit{Criteria: newTwo, Reason: " "}},
		{"lead", "T-1", "1 to 5", TaskEdit{Criteria: []string{}, Reason: "why"}},
		{"lead", "T-1", "1 to 5", TaskEdit{Criteria: []string{"a", "b", "c", "d", "e", "f"}, Reason: "why"}},
		{"lead", "T-1", "on their own", TaskEdit{Criteria: newTwo, Reason: "why", Title: "New"}},
		{"lead", "T-1", "nothing changed", TaskEdit{Criteria: criteriaTexts(it.Run.Criteria), Reason: "why"}},
		{"lead", "T-9", "T-9", TaskEdit{Criteria: newTwo, Reason: "why"}},
	} {
		if _, err := f.EditTaskWith(c.member, c.id, c.e); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %+v: %v, want %q", c.member, c.e, err, c.want)
		}
	}
	refused := func(want string, change func()) {
		t.Helper()
		f.mu.Lock()
		x := f.items["T-1"]
		old, run := *x, *x.Run
		change()
		_, _, err := f.checkCriteria(criteriaArgs{ID: "T-1", Criteria: newTwo, Reason: "why"})
		*x.Run, x.State, x.Merging = run, old.State, old.Merging
		f.mu.Unlock()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
	refused("has ended", func() { f.items["T-1"].State = "done" })
	refused("no criteria yet", func() { f.items["T-1"].Run.Criteria = nil })
	refused("being merged", func() { f.items["T-1"].Merging = true })
}

func TestCriteriaChangedDuringTheBuild(t *testing.T) {
	turn := pitest.NewGate(t)
	f, log := acceptRig(t,
		pitest.Rule{Match: criteriaNoteMark, Reply: "Built it."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"},
			Tools: []map[string]any{{"name": "bash", "args": map[string]any{}, "until": turn.File}}},
		pitest.Rule{Match: `Stage "review"`, Reply: newMet},
	)
	f.Say("lead", "Make it", "")
	waitFor(t, "the build", func() bool { return len(sentAs(log, "prompt", `Stage \"build\"`)) == 1 })
	changeAuto(t, f, "T-1")
	waitFor(t, "the builder to be told", func() bool { return len(sentAs(log, "steer", criteriaNoteMark)) == 1 })
	if note := sentAs(log, "steer", criteriaNoteMark)[0]; !strings.Contains(note, newTwo[1]) || strings.Contains(note, "JUDGED") {
		t.Fatalf("note %s", note)
	}
	b := briefFile(f, "T-1")
	now, earlier, _ := strings.Cut(b, earlierHead)
	if !strings.Contains(now, "2. "+newTwo[1]) || strings.Contains(now, "the tests pass") || !strings.Contains(earlier, "the tests pass") || !strings.Contains(earlier, "The owner cut it short.") {
		t.Fatalf("brief.md:\n%s", b)
	}
	turn.Open()
	it := mergeCardOf(t, f, "T-1")
	wantJudgedNew(t, it)
	all, _ := os.ReadFile(log)
	if !stageHas(string(all), "review", "2. "+newTwo[1]) || !stageHas(string(all), "review", "changed these criteria on") || stageHas(string(all), "review", "the tests pass") {
		t.Fatal("the review brief does not have the new criteria")
	}
	if !chatSays(it, "changed what counts as done (criteria 1, 2 and 3): The owner cut it short.") {
		t.Fatalf("chat %+v", it.Blocks)
	}
	if it.Run.Visits["build"] != 1 || stagesOf(it) != "build review" {
		t.Fatalf("visits %v, stages %q", it.Run.Visits, stagesOf(it))
	}
}

// A Reviewer at work is told, and a verdict that does not say it judged the
// new criteria does not count.
func TestCriteriaChangedDuringTheReview(t *testing.T) {
	for name, c := range map[string]struct {
		afterNote string
		reviews   int
	}{
		"old verdict": {allMet, 2},
		"new verdict": {newSeen, 1},
	} {
		t.Run(name, func(t *testing.T) {
			turn := pitest.NewGate(t)
			f, log := acceptRig(t,
				pitest.Rule{Match: criteriaNoteMark, Reply: c.afterNote},
				pitest.Rule{Match: `Stage "review"`, Once: true, Reply: allMet,
					Tools: []map[string]any{{"name": "bash", "args": map[string]any{}, "until": turn.File}}},
				pitest.Rule{Match: `Stage "review"`, Reply: newMet},
			)
			f.Say("lead", "Make it", "")
			waitFor(t, "the review", func() bool { return len(sentAs(log, "prompt", `Stage \"review\"`)) == 1 })
			changeAuto(t, f, "T-1")
			waitFor(t, "the reviewer to be told", func() bool { return len(sentAs(log, "steer", "JUDGED: criteria version 1")) == 1 })
			turn.Open()
			it := mergeCardOf(t, f, "T-1")
			wantJudgedNew(t, it)
			if n := len(sentAs(log, "prompt", `Stage \"review\"`)); n != c.reviews || it.Run.Visits["review"] != 1 || chatSays(it, "does not count") != (c.reviews == 2) {
				t.Fatalf("%d reviews, visits %v", n, it.Run.Visits)
			}
		})
	}
}

func TestCriteriaChangedWhileTheLeadJudges(t *testing.T) {
	turn := pitest.NewGate(t)
	f, log := acceptRig(t,
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\n1: met – x\n2: not met – y\n3: met – z\nVERDICT: ready"},
		pitest.Rule{Match: "Then judge each criterion", Once: true, Until: turn.File, Reply: "Report.\n1: met – a\n2: met – b\n3: met – c\nVERDICT: back build – 2"},
		pitest.Rule{Match: "Then judge each criterion", Reply: "Report.\n1: met – new\n2: met – new\nVERDICT: accept"},
	)
	f.Say("lead", "Make it", "")
	waitFor(t, "the report turn", func() bool { return leadKinds(t, log)["report"] == 1 })
	changeAuto(t, f, "T-1")
	turn.Open()
	it := mergeCardOf(t, f, "T-1")
	wantJudgedNew(t, it)
	if k := leadKinds(t, log); k["report"] != 2 || it.Run.SentBack != 0 {
		t.Fatalf("Lead turns %v, sent back %d", k, it.Run.SentBack)
	}
}

// wordsOfTheNote are only in the note to a member, not in a brief.
const wordsOfTheNote = "criteria of this task were changed"

// builtAgain waits for the send-back to the Builder and checks that its brief
// carries no note from the stages before.
func builtAgain(t *testing.T, log string) {
	t.Helper()
	builds := func() []string { return sentAs(log, "prompt", `Stage \"build\"`) }
	waitFor(t, "the second build", func() bool { return len(builds()) == 2 })
	if b := builds()[1]; strings.Contains(b, wordsOfTheNote) || strings.Contains(b, "You are reviewing") {
		t.Fatalf("an old note reached the Builder: %s", b)
	}
}

// The note to a Reviewer is not for the Builder it sends the work back to.
func TestCriteriaNoteOfAReviewStaysThere(t *testing.T) {
	turn := pitest.NewGate(t)
	f, log := acceptRig(t,
		pitest.Rule{Match: criteriaNoteMark, Reply: "1: not met – x\n2: met – y\nJUDGED: criteria version 1\nVERDICT: changes needed"},
		pitest.Rule{Match: `Stage "review"`, Once: true, Reply: allMet,
			Tools: []map[string]any{{"name": "bash", "args": map[string]any{}, "until": turn.File}}},
		pitest.Rule{Match: `Stage "review"`, Reply: newMet},
	)
	f.Say("lead", "Make it", "")
	waitFor(t, "the review", func() bool { return len(sentAs(log, "prompt", `Stage \"review\"`)) == 1 })
	changeAuto(t, f, "T-1")
	waitFor(t, "the reviewer to be told", func() bool { return len(sentAs(log, "steer", criteriaNoteMark)) == 1 })
	turn.Open()
	builtAgain(t, log)
}

// A note given in the last stage is gone once the stage is handed over, so a
// later send-back does not call a replaced list the one that counts.
func TestCriteriaNoteDoesNotWaitForALaterSendBack(t *testing.T) {
	turn := pitest.NewGate(t)
	f, log := acceptRig(t,
		pitest.Rule{Match: criteriaNoteMark, Reply: newSeen},
		pitest.Rule{Match: `Stage "review"`, Once: true, Reply: allMet,
			Tools: []map[string]any{{"name": "bash", "args": map[string]any{}, "until": turn.File}}},
		pitest.Rule{Match: `Stage "review"`, Reply: newMet},
		pitest.Rule{Match: "Then judge each criterion", Once: true, Reply: "Report.\n1: met – a\n2: not met – b\nVERDICT: back build – 2"},
		pitest.Rule{Match: "Then judge each criterion", Reply: "Report.\n1: met – a\n2: met – b\nVERDICT: accept"},
	)
	f.Say("lead", "Make it", "")
	waitFor(t, "the review", func() bool { return len(sentAs(log, "prompt", `Stage \"review\"`)) == 1 })
	changeAuto(t, f, "T-1")
	waitFor(t, "the reviewer to be told", func() bool { return len(sentAs(log, "steer", criteriaNoteMark)) == 1 })
	turn.Open()
	mergeCardOf(t, f, "T-1")
	changeTo(t, f, "T-1", []string{"a.txt is there", "no full test run is needed"})
	builtAgain(t, log)
}

// A member that waits for an answer goes on in the same session, on a brief
// with the old list, so the turn says the new one.
func TestCriteriaChangedWhileTheStageWaitsForAnAnswer(t *testing.T) {
	turn := pitest.NewGate(t)
	f, log := acceptRig(t,
		pitest.Rule{Match: "waited for your question", Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"}},
		pitest.Rule{Match: `Stage "build"`, Reply: "Waiting.", Until: turn.File},
		pitest.Rule{Match: `Stage "review"`, Reply: newMet},
	)
	setAuto(t, f, true)
	f.Say("lead", "Make it", "")
	waitFor(t, "the build", func() bool { return len(sentAs(log, "prompt", `Stage \"build\"`)) == 1 })
	d := ask(t, f, "Which name?")
	changeAuto(t, f, "T-1")
	turn.Open()
	waitFor(t, "the question to wait", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.items["T-1"].Run.Asking
	})
	if _, err := f.CardAnswer("lead", d, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the answer's turn", func() bool { return len(sentAs(log, "prompt", "waited for your question")) == 1 })
	if p := sentAs(log, "prompt", "waited for your question")[0]; !strings.Contains(p, wordsOfTheNote) || !strings.Contains(p, newTwo[1]) {
		t.Fatalf("the turn does not give the new criteria: %s", p)
	}
}

// With auto mode off the owner says Yes on a card first. A review made before
// the change does not count at the end: the Lead judges the new criteria.
func TestCriteriaChangeAsksTheOwner(t *testing.T) {
	dir := project(t, gatedReview, "builder:implement", "reviewer:review")
	log := pitest.Use(t, acceptRules(
		pitest.Rule{Match: "The blueprint has a gate here", Reply: "QUESTION: Good so far?\nASK: yes"},
		pitest.Rule{Match: "Then judge each criterion", Reply: "Report.\n1: met – new\n2: met – new\nVERDICT: accept"},
	)...)
	f := open(t, dir)
	f.PatchConfig(ConfigPatch{Check: new("exit 0")})
	f.Say("lead", "Make it", "")
	gateUp := func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "gate" }
	waitFor(t, "the gate", gateUp)
	before := textsOf(item(t, f, "T-1"))

	ask := func(answer string) {
		t.Helper()
		out, err := f.EditTaskWith("lead", "T-1", TaskEdit{Criteria: newTwo, Reason: "The owner cut it short."})
		m := regexp.MustCompile(`card (D-\d+) \((C-\d+)\)`).FindStringSubmatch(out)
		if err != nil || m == nil {
			t.Fatalf("%q %v", out, err)
		}
		if textsOf(item(t, f, "T-1")) != before {
			t.Fatal("changed before the Yes")
		}
		card, on := m[1], m[2]
		ev := strings.Join(pending(item(t, f, on)).Evidence, "\n")
		if !strings.Contains(ev, "Now 3: the tests pass") || !strings.Contains(ev, "New 2: "+newTwo[1]) {
			t.Fatalf("evidence %s", ev)
		}
		if err := f.Answer(card, answer, ""); err != nil {
			t.Fatal(err)
		}
		waitFor(t, answer, func() bool { return item(t, f, on).Decisions[0].Result != "" })
	}
	ask("no")
	if textsOf(item(t, f, "T-1")) != before {
		t.Fatal("changed on No")
	}
	ask("yes")
	if it := item(t, f, "T-1"); textsOf(it) != strings.Join(newTwo, "|") {
		t.Fatalf("criteria %q", textsOf(it))
	}
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil { // the gate
		t.Fatal(err)
	}
	wantJudgedNew(t, mergeCardOf(t, f, "T-1"))
	if k := leadKinds(t, log); k["report"] != 1 {
		t.Fatalf("Lead turns %v", k)
	}
}

func TestCriteriaChangedWhileTheMergeCardIsOpen(t *testing.T) {
	f, log := acceptRig(t,
		pitest.Rule{Match: "Then judge each criterion", Reply: "Report.\n1: met – new\n2: met – new\nVERDICT: accept"},
	)
	f.Say("lead", "Make it", "")
	old := pending(mergeCardOf(t, f, "T-1"))
	changeAuto(t, f, "T-1")
	waitFor(t, "a new merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" && d.ID != old.ID })
	it := item(t, f, "T-1")
	wantJudgedNew(t, it)
	i := slices.IndexFunc(it.Decisions, func(d *Decision) bool { return d.ID == old.ID })
	if !it.Decisions[i].Withdrawn || leadKinds(t, log)["report"] != 1 {
		t.Fatalf("old card %+v", it.Decisions[i])
	}
}

// A part or a piece whose brief is made again keeps the Lead's newer list.
func TestARebuiltBriefKeepsTheNewCriteria(t *testing.T) {
	f, _ := acceptRig(t)
	f.Say("lead", "Make it", "")
	mergeCardOf(t, f, "T-1")
	changeAuto(t, f, "T-1")
	mergeCardOf(t, f, "T-1")
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items["T-1"]
	it.SplitFrom = &SplitFrom{Task: "T-9", Key: "a", Criteria: []string{"the part's old one"}}
	f.setBrief(it, "")
	f.pieceBrief(it, Piece{Done: "the piece's old one"})
	if got := textsOf(it); got != strings.Join(newTwo, "|") || !strings.Contains(briefFile(f, "T-1"), "earlier 2: the readme names it") {
		t.Fatalf("criteria %q\n%s", got, briefFile(f, "T-1"))
	}
}
