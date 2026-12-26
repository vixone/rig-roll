package factory

import (
	"math"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// asking is where the asking turns of askRig wait: ask lets one end once it
// has asked, however slow the computer is.
var asking pitest.Gate

// askRig opens a build and review team in auto mode whose Builder ends its
// first turn, once it has asked, on words that are no hand-over; the turn
// that brings the answer builds, unless the answer is "One.", which it waits
// on again. more rules go first.
func askRig(t *testing.T, more ...pitest.Rule) (*Factory, string, string) {
	t.Helper()
	asking = pitest.NewGate(t)
	dir := project(t, buildReview, "builder:implement:1:2", "reviewer:review")
	log := pitest.Use(t, append(more,
		pitest.Rule{Match: "One.", Reply: "Waiting again.", Until: asking.File},
		pitest.Rule{Match: "waited for your question", Reply: "Built it after the answer.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: `Stage "build"`, Reply: "Waiting for the answer.", Until: asking.File},
		pitest.Rule{Match: `Stage "review"`, Reply: "Looks right."})...)
	f := open(t, dir)
	setAuto(t, f, true)
	return f, log, dir
}

// buildAsks starts T-1 and has its Builder ask in the build's first turn.
func buildAsks(t *testing.T, f *Factory, log string) string {
	t.Helper()
	if _, err := f.Say("lead", "Make alpha", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the build's first turn", func() bool { return briefs(t, log, "build") == 1 })
	return ask(t, f, "Which name?")
}

func ask(t *testing.T, f *Factory, q string) string {
	t.Helper()
	copyName := ""
	for c, id := range f.BusyWith() {
		if id == "T-1" {
			copyName = c
		}
	}
	out, err := f.AskOwner(copyName, q, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "starts your next turn in this stage") {
		t.Fatalf("the member is told %q", out)
	}
	asking.Next()
	return askCard(t, f, "T-1").ID
}

// promptsWith counts the prompts and steers sent that hold all parts.
func promptsWith(t *testing.T, log string, parts ...string) int {
	t.Helper()
	n := 0
	for _, who := range []string{"test-builder-T-1", "test-reviewer-T-1", "test-builder", "test-reviewer"} {
		list, _ := promptsOn(t, log, who)
	next:
		for _, p := range list {
			for _, part := range parts {
				if !strings.Contains(p.text, part) {
					continue next
				}
			}
			n++
		}
	}
	return n
}

func briefs(t *testing.T, log, stage string) int {
	return promptsWith(t, log, `Stage "`+stage+`" of the blueprint`)
}

func waitsOn(t *testing.T, f *Factory, words string) {
	t.Helper()
	waitFor(t, words, func() bool { return item(t, f, "T-1").Summary == words })
	if s := placeOf(f, "T-1"); s.PlaceText != words {
		t.Fatalf("the task's line says %q, want %q", s.PlaceText, words)
	}
}

// builtOnce waits for the review and holds the one path there: one build
// brief, one turn with the answers, one review whose brief has its words.
func builtOnce(t *testing.T, f *Factory, log string, turns int) {
	t.Helper()
	waitFor(t, "the merge", func() bool { return item(t, f, "T-1").Run.Step == "merge" || item(t, f, "T-1").State == "done" })
	if n := briefs(t, log, "build"); n != 1 {
		t.Fatalf("%d build briefs, want 1", n)
	}
	if n := promptsWith(t, log, "waited for your question"); n != turns {
		t.Fatalf("%d turns with an answer, want %d", n, turns)
	}
	if n := briefs(t, log, "review"); n != 1 {
		t.Fatalf("%d review briefs, want 1", n)
	}
	if n := promptsWith(t, log, `Stage "review"`, "Built it after the answer."); n != 1 {
		t.Fatal("the review's brief lacks the last turn's message")
	}
	if n := promptsWith(t, log, "[T-1]", "answered your question"); n != 0 {
		t.Fatal("the answer was also sent as a message outside the stage")
	}
	runLog := item(t, f, "T-1").Run.Log
	if len(runLog) != 2 || runLog[0].Stage != "build" || runLog[1].Stage != "review" {
		t.Fatalf("stages %+v", runLog)
	}
}

func buildingThroughout(t *testing.T, f *Factory) {
	t.Helper()
	n := 0
	for _, l := range moveLines(t, f) {
		if l.Task == "T-1" && !l.Refused && l.To == LaneBuilding && l.From != LaneBuilding {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("T-1 came into Building %d times, want 1: %+v", n, moveLines(t, f))
	}
}

func notHeld(t *testing.T, f *Factory) {
	t.Helper()
	waitFor(t, "no copy held", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.busy) == 0 && len(f.ending) == 0
	})
}

// Criterion 1 and 4: ask, end the turn, wait, answer, second turn. The
// waiting is named on the task's line and is no working time.
func TestAStageWaitsForItsQuestionsAnswer(t *testing.T) {
	f, log, _ := askRig(t)
	d := buildAsks(t, f, log)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	if s := placeOf(f, "T-1"); s.Phase != PhaseWaitsLead || s.Place != "Waits for the Lead" {
		t.Fatalf("place %s %q", s.Phase, s.Place)
	}
	it := item(t, f, "T-1")
	if it.Lane != LaneBuilding || it.LaneOwner != "lead" || it.Run.Handover == "Waiting for the answer." {
		t.Fatalf("lane %s, owner %s, hand-over %q", it.Lane, it.LaneOwner, it.Run.Handover)
	}
	copyName := it.Run.Members["builder"]
	if f.BusyWith()[copyName] != "T-1" {
		t.Fatalf("%s does not keep the task: %v", copyName, f.BusyWith())
	}
	worked := it.Run.Worked // the first turn
	time.Sleep(1500 * time.Millisecond)
	if laneOfTask(f, "T-1") != LaneBuilding || briefs(t, log, "review") != 0 {
		t.Fatal("the task went on before the answer")
	}
	answered := time.Now()
	if _, err := f.CardAnswer("lead", d, "other", "Call it alpha."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the build's end", func() bool { return len(item(t, f, "T-1").Run.Log) > 0 })
	// The second turn took this long at most, however busy the machine is.
	most := math.Round(worked + time.Since(answered).Seconds())
	builtOnce(t, f, log, 1)
	buildingThroughout(t, f)
	if promptsWith(t, log, "waited for your question", "The Lead answered your question "+d, "Call it alpha.") != 1 {
		t.Fatal("the second turn does not bring the answer")
	}
	b := item(t, f, "T-1").Run.Log[0]
	if b.Copy != copyName || b.Seconds > most {
		t.Fatalf("the build is recorded as %+v, its two turns took %.0f s at most: the wait of 1.5 s counts", b, most)
	}
}

// A question in the second turn waits the same way.
func TestASecondQuestionWaitsToo(t *testing.T) {
	f, log, _ := askRig(t)
	d := buildAsks(t, f, log)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	f.CardAnswer("lead", d, "other", "One.")
	waitFor(t, "the second turn", func() bool { return promptsWith(t, log, "waited for your question", "One.") == 1 })
	d2 := ask(t, f, "And which size?")
	waitsOn(t, f, "Waiting for the Lead's answer on "+d2+".")
	f.CardAnswer("lead", d2, "other", "Small.")
	builtOnce(t, f, log, 2)
	buildingThroughout(t, f)
	if promptsWith(t, log, "Small.", "One.") != 0 {
		t.Fatal("the first answer was given twice")
	}
}

// Criterion 2: the answer comes while the asking turn still runs, and that
// turn may end without a word.
func TestAnAnswerBeforeTheTurnEndsStartsTheNextTurn(t *testing.T) {
	for name, reply := range map[string]string{"with words": "Waiting for the answer.", "without a word": ""} {
		t.Run(name, func(t *testing.T) {
			turn := pitest.NewGate(t)
			f, log, _ := askRig(t, pitest.Rule{Match: `Stage "build"`, Reply: reply, Until: turn.File})
			d := buildAsks(t, f, log)
			if _, err := f.CardAnswer("lead", d, "yes", ""); err != nil {
				t.Fatal(err)
			}
			turn.Open()
			builtOnce(t, f, log, 1)
			buildingThroughout(t, f)
		})
	}
}

// Criterion 3, the card is withdrawn: the stage goes on and says so.
func TestAWithdrawnQuestionLetsTheStageGoOn(t *testing.T) {
	f, log, _ := askRig(t)
	d := buildAsks(t, f, log)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	f.mu.Lock()
	it, c := f.findDecision(d)
	c.Withdrawn = true
	f.saveItem(it)
	f.free.Broadcast()
	f.mu.Unlock()
	builtOnce(t, f, log, 1)
	if promptsWith(t, log, "was closed without an answer") != 1 {
		t.Fatal("the member is not told that its question was closed")
	}
	notHeld(t, f)
}

// The task is stopped while it waits: the copy is free, and Reopen starts
// the stage again, once.
func TestStoppingATaskThatWaitsForAnAnswer(t *testing.T) {
	f, log, _ := askRig(t)
	d := buildAsks(t, f, log)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	if err := f.stopTask("T-1", "you", ""); err != nil {
		t.Fatal(err)
	}
	notHeld(t, f)
	it := item(t, f, "T-1")
	if it.Lane != LaneStopped || it.Run.Asking || pending(it) != nil || briefs(t, log, "review") != 0 {
		t.Fatalf("lane %s, asking %v, card %v", it.Lane, it.Run.Asking, pending(it))
	}
	asking.Open() // the stage that starts again asks nothing
	if err := f.SetItemState("T-1", "open"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the review", func() bool { return briefs(t, log, "review") == 1 })
	if n := briefs(t, log, "build"); n != 2 {
		t.Fatalf("%d build briefs, want one before the stop and one after", n)
	}
}

// The task is moved by hand while it waits: the copy is free, the review
// starts once, and the late answer starts no build.
func TestMovingATaskThatWaitsForAnAnswer(t *testing.T) {
	review := pitest.NewGate(t)
	f, log, _ := askRig(t, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.", Until: review.File})
	d := buildAsks(t, f, log)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	hand(t, f, "T-1", LaneReviewing, HandMove{})
	waitFor(t, "the review", func() bool { return briefs(t, log, "review") == 1 })
	for c := range f.BusyWith() {
		if strings.HasPrefix(c, "builder") {
			t.Fatalf("%s is still held", c)
		}
	}
	if it := item(t, f, "T-1"); it.Run.Asking || it.Lane != LaneReviewing {
		t.Fatalf("asking %v in %s", it.Run.Asking, it.Lane)
	}
	if _, err := f.CardAnswer("lead", d, "yes", ""); err != nil {
		t.Fatal(err)
	}
	review.Open()
	waitFor(t, "the merge", func() bool { return item(t, f, "T-1").Run.Step == "merge" || item(t, f, "T-1").State == "done" })
	if b, r, a := briefs(t, log, "build"), briefs(t, log, "review"), promptsWith(t, log, "waited for your question"); b != 1 || r != 1 || a != 0 {
		t.Fatalf("%d build briefs, %d review briefs, %d answer turns", b, r, a)
	}
	notHeld(t, f)
}

// An answer that comes after the stage was cut goes into its next brief.
func TestAnAnswerAfterACutStageIsInTheNextBrief(t *testing.T) {
	f, _ := held(t, buildReview, "builder:implement", "reviewer:review")
	id := newTask(f, "Make alpha")
	hand(t, f, id, LaneBuilding, HandMove{})
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	it.Decisions = append(it.Decisions,
		&Decision{ID: "D-1", Kind: "ask", Stage: "build", Question: "Which name?", Answer: "other", Text: "Alpha.", By: "lead"},
		&Decision{ID: "D-2", Kind: "ask", Stage: "build", Question: "Old?", Withdrawn: true},
		&Decision{ID: "D-3", Kind: "ask", Stage: "build", Question: "Open?"})
	lines := tellAnswers(it, "The Lead")
	if len(lines) != 1 || !strings.Contains(lines[0], `The Lead answered your question D-1 ("Which name?"): Alpha.`) {
		t.Fatalf("lines %q", lines)
	}
	if n := newAsks(it); len(n) != 1 || n[0].ID != "D-3" {
		t.Fatalf("still to wait for: %+v", n)
	}
	toldAnswers(it)
	if n := stageAsks(it); len(n) != 1 || n[0].ID != "D-3" {
		t.Fatalf("not used up: %+v", n)
	}
}

// The Lead passes the card to the owner: the task still waits, in the
// owner's words, and his answer starts the turn.
func TestTheOwnerTakesOverAStagesQuestion(t *testing.T) {
	f, log, _ := askRig(t)
	d := buildAsks(t, f, log)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	if _, err := f.CardAnswer("lead", d, "owner", "It is your name."); err != nil {
		t.Fatal(err)
	}
	waitsOn(t, f, "Waiting for your answer on "+d+".")
	if s := placeOf(f, "T-1"); s.Phase != PhaseWaitsOwner || s.Place != "Waits for you" {
		t.Fatalf("place %s %q", s.Phase, s.Place)
	}
	if it := item(t, f, "T-1"); it.Lane != LaneBuilding || it.LaneOwner != "you" || !inWaiting(f, d) {
		t.Fatalf("lane %s, owner %s", it.Lane, it.LaneOwner)
	}
	if err := f.Answer(d, "other", "Alpha."); err != nil {
		t.Fatal(err)
	}
	builtOnce(t, f, log, 1)
	buildingThroughout(t, f)
	if promptsWith(t, log, "The owner answered your question "+d) != 1 {
		t.Fatal("the turn does not say who answered")
	}
	if promptsWith(t, log, "passed your question") != 0 {
		t.Fatal("the pass started a turn of its own")
	}
}

// The owner answers a card the Lead holds.
func TestTheOwnerAnswersAQuestionTheLeadHolds(t *testing.T) {
	f, log, _ := askRig(t)
	d := buildAsks(t, f, log)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	if err := f.Answer(d, "yes", ""); err != nil {
		t.Fatal(err)
	}
	builtOnce(t, f, log, 1)
	notHeld(t, f)
}

// A restart while the question is open: the task waits again with its card
// and no copy, and the answer starts the turn; no second brief is sent.
func TestARestartWhileAStageWaitsForAnAnswer(t *testing.T) {
	f, log, dir := askRig(t)
	d := buildAsks(t, f, log)
	words := "Waiting for the Lead's answer on " + d + "."
	waitsOn(t, f, words)
	f.Close()
	f = open(t, dir)
	waitsOn(t, f, words)
	time.Sleep(300 * time.Millisecond)
	if b := f.BusyWith(); len(b) != 0 {
		t.Fatalf("held after the restart: %v", b)
	}
	if it := item(t, f, "T-1"); it.Lane != LaneBuilding || pending(it) == nil {
		t.Fatalf("lane %s, card %v", it.Lane, pending(it))
	}
	if _, err := f.CardAnswer("lead", d, "yes", ""); err != nil {
		t.Fatal(err)
	}
	builtOnce(t, f, log, 1)
	buildingThroughout(t, f)
	notHeld(t, f)
}

// A restart that cuts the asking turn itself: the stage waits for the
// answer, and is not briefed a second time.
func TestARestartInTheAskingTurn(t *testing.T) {
	cut := pitest.NewGate(t) // never opened: the restart cuts the turn
	f, log, dir := askRig(t, pitest.Rule{Match: `Stage "build"`, Reply: "Waiting for the answer.", Until: cut.File})
	d := buildAsks(t, f, log)
	f.Close()
	f = open(t, dir)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	f.CardAnswer("lead", d, "yes", "")
	builtOnce(t, f, log, 1)
	if promptsWith(t, log, "waited for your question", "rig-roll restarted") != 1 {
		t.Fatal("the member is not told that its turn was cut")
	}
}

// A rebuild does not wait for the answer: the task parks without its copy,
// says what it waits for, and goes on after the drain.
func TestADrainWhileAStageWaitsForAnAnswer(t *testing.T) {
	f, log, _ := askRig(t)
	d := buildAsks(t, f, log)
	words := "Waiting for the Lead's answer on " + d + "."
	waitsOn(t, f, words)
	f.SetDrain(true)
	notHeld(t, f)
	waitsOn(t, f, words)
	if _, err := f.CardAnswer("lead", d, "yes", ""); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if promptsWith(t, log, "waited for your question") != 0 {
		t.Fatal("a turn started while the rebuild waits")
	}
	f.SetDrain(false)
	builtOnce(t, f, log, 1)
}

// A question the Lead asks in a stage of its own waits for the owner.
func TestALeadsStageWaitsForItsQuestion(t *testing.T) {
	dir := project(t, "  start:\n    to: decide\n  stages:\n    decide:\n      worker: lead\n      prompt: Decide it.\n      to: end\n")
	turn := pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: "waited for your question", Reply: "Decided after the answer."},
		pitest.Rule{Match: `Stage "decide"`, Reply: "Asked.", Until: turn.File})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the stage's turn", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.askStage(f.items["T-1"], f.member("lead")) == "decide"
	})
	if _, err := f.AskOwner("lead", "Which?", nil, "T-1"); err != nil {
		t.Fatal(err)
	}
	turn.Open()
	d := askCard(t, f, "T-1").ID
	waitsOn(t, f, "Waiting for your answer on "+d+".")
	if err := f.Answer(d, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the hand-over", func() bool { return item(t, f, "T-1").Run.Handover == "Decided after the answer." })
}

// freshAnswer checks that the answers went to a fresh session of the line
// and that only the first of them brought the stage's brief, as it was sent.
func freshAnswer(t *testing.T, log, line, brief string) {
	t.Helper()
	list, _ := promptsOn(t, log, line)
	first, again := "", 0
	for _, p := range list {
		switch {
		case strings.Contains(p.text, "waited for your question"):
			if p.sess == line {
				t.Fatalf("the answer went to the old session %s", p.sess)
			}
			if strings.Contains(p.text, "You are in a fresh session") {
				again++
				if !strings.Contains(p.text, first) {
					t.Fatalf("the brief is not as it was sent:\n%s", p.text)
				}
			}
		case strings.Contains(p.text, brief):
			first = p.text
		}
	}
	if first == "" || again != 1 {
		t.Fatalf("brief sent %v, brought along %d times, want 1", first != "", again)
	}
}

// The context passes the limit in the asking turn: the answer starts a
// fresh session, which gets the stage's brief along. A second answer in the
// same session does not bring it again.
func TestAnAnswerInAFreshSessionBringsTheBrief(t *testing.T) {
	f, log, _ := askRig(t)
	d := buildAsks(t, f, log)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	m := f.Member(item(t, f, "T-1").Run.Members["builder"])
	setHandover(t, f, 1500)
	waitFor(t, "a full context", m.overThreshold)
	if out, err := f.CardAnswer("lead", d, "other", "One."); err != nil || !strings.Contains(out, "next turn of the stage") {
		t.Fatalf("%q %v", out, err)
	}
	waitFor(t, "the second turn", func() bool { return promptsWith(t, log, "waited for your question", "One.") == 1 })
	setHandover(t, f, 0) // the next answer stays in this session
	d2 := ask(t, f, "And which size?")
	waitsOn(t, f, "Waiting for the Lead's answer on "+d2+".")
	f.CardAnswer("lead", d2, "other", "Small.")
	waitFor(t, "the merge", func() bool { return item(t, f, "T-1").Run.Step == "merge" || item(t, f, "T-1").State == "done" })
	freshAnswer(t, log, "test-builder-T-1", `Stage "build" of the blueprint`)
	if r := item(t, f, "T-1").Run; r.Brief != "" || r.BriefIn != "" {
		t.Fatal("the brief is kept after the hand-over")
	}
}

// The owner starts the waiting member fresh by hand.
func TestAMemberStartedFreshWhileItWaitsGetsTheBrief(t *testing.T) {
	f, log, _ := askRig(t)
	d := buildAsks(t, f, log)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	if err := f.Member(item(t, f, "T-1").Run.Members["builder"]).Fresh("you asked for it"); err != nil {
		t.Fatal(err)
	}
	f.CardAnswer("lead", d, "yes", "")
	waitFor(t, "the merge", func() bool { return item(t, f, "T-1").Run.Step == "merge" || item(t, f, "T-1").State == "done" })
	freshAnswer(t, log, "test-builder-T-1", `Stage "build" of the blueprint`)
}

// The Lead's session starts fresh in idle time while its stage waits.
func TestTheLeadStartedFreshWhileItsStageWaitsGetsTheBrief(t *testing.T) {
	dir := project(t, "  start:\n    to: decide\n  stages:\n    decide:\n      worker: lead\n      prompt: Decide it.\n      to: end\n")
	turn := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "waited for your question", Reply: "Decided after the answer."},
		pitest.Rule{Match: `Stage "decide"`, Reply: "Asked.", Until: turn.File})
	f := open(t, dir)
	setHandover(t, f, 1500)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the stage's turn", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.askStage(f.items["T-1"], f.member("lead")) == "decide"
	})
	if _, err := f.AskOwner("lead", "Which?", nil, "T-1"); err != nil {
		t.Fatal(err)
	}
	turn.Open()
	d := askCard(t, f, "T-1").ID
	waitsOn(t, f, "Waiting for your answer on "+d+".")
	before := item(t, f, "T-1").Run.BriefIn
	waitFor(t, "a fresh session", func() bool { return before != "" && sessionOf(f, "lead") != before })
	if err := f.Answer(d, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the hand-over", func() bool { return item(t, f, "T-1").Run.Handover == "Decided after the answer." })
	n := 0
	list, _ := promptsOn(t, log, "test-lead")
	for _, p := range list {
		if strings.Contains(p.text, "waited for your question") && strings.Contains(p.text, `Stage "decide" of the blueprint`) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the brief came along %d times, want 1", n)
	}
}

// Auto mode is switched off while a stage waits: the line names the card
// and the owner at once.
func TestAutoModeOffWhileAStageWaitsForTheLead(t *testing.T) {
	f, log, _ := askRig(t)
	d := buildAsks(t, f, log)
	waitsOn(t, f, "Waiting for the Lead's answer on "+d+".")
	off := false
	if err := f.PatchConfig(ConfigPatch{Auto: &off}); err != nil {
		t.Fatal(err)
	}
	want := "Waiting for your answer on " + d + "."
	if it := item(t, f, "T-1"); it.Summary != want || it.LaneOwner != "you" {
		t.Fatalf("summary %q, owner %s", it.Summary, it.LaneOwner)
	}
	if err := f.Answer(d, "yes", ""); err != nil {
		t.Fatal(err)
	}
	builtOnce(t, f, log, 1)
}
