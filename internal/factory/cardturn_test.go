package factory

import (
	"strings"
	"testing"
)

// cardTask makes a task in a held factory (no loops run, so a Lead turn
// stays in the queue) and raises a merge card on it whose check failed,
// as the merge step does. It gives the task and the card.
func cardTask(t *testing.T, f *Factory, title string) (string, string) {
	t.Helper()
	id := newTask(f, title)
	hand(t, f, id, LaneBuilding, HandMove{})
	hand(t, f, id, LaneMerging, HandMove{})
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	it.Branch = "rig-roll/" + id
	d := &Decision{Kind: "merge", Question: "Merge rig-roll/" + id + " into main?", Evidence: []string{"1 commit on rig-roll/" + id, "Changes new.txt"},
		Check: &CheckResult{Command: "go test ./...", Code: 1, Output: "--- FAIL: TestSomething\nFAIL rigroll/internal/x"}}
	f.raise(it, d)
	return id, d.ID
}

// cardTurns lists the Lead's turns of kind card.
func cardTurns(f *Factory) []leadTurn {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []leadTurn
	for _, t := range f.st.LeadQueue {
		if t.Kind == "card" {
			out = append(out, *t)
		}
	}
	return out
}

func placeOf(f *Factory, id string) *ItemSummary {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.summaryOf(f.items[id])
}

func cardOf(f *Factory, id string) *Decision {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, d := f.findDecision(id)
	c := *d
	return &c
}

// T-124: in auto mode a merge card whose check failed gets one Lead turn
// of its own, kind card, naming the card, the failed check and what the
// Lead can do; the task sits in the Lead's lane, and the owner's sign
// leaves it out. Answered before the turn runs, the turn goes.
func TestAFailedMergeCardGetsALeadTurnInAutoMode(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	setAuto(t, f, true)
	id, card := cardTask(t, f, "Add a file")
	turns := cardTurns(f)
	if len(turns) != 1 {
		t.Fatalf("%d card turns, want 1: %+v", len(turns), turns)
	}
	tn := turns[0]
	if tn.Task != id || tn.Card != card {
		t.Fatalf("turn %+v", tn)
	}
	for _, want := range []string{card, "Merge rig-roll/" + id + " into main?", "1 commit on", "failed (exit 1)", "--- FAIL: TestSomething",
		"team_task action recheck", "answer other", "answer no", "team_card action pass", "reason"} {
		if !strings.Contains(tn.Prompt, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, tn.Prompt)
		}
	}
	if d := cardOf(f, card); d.To != "lead" {
		t.Fatalf("card %+v is not held for the Lead", d)
	}
	s := placeOf(f, id)
	if laneOfTask(f, id) != LaneLead || s.Phase != PhaseWaitsLead || !strings.HasPrefix(s.PlaceText, "Waiting for the Lead") {
		t.Fatalf("lane %s, place %s %q", laneOfTask(f, id), s.Phase, s.PlaceText)
	}
	if sum := f.Summary(); len(sum.Waiting) != 0 || sum.Status == "waiting" {
		t.Fatalf("the owner's sign counts the held card: %+v %s", sum.Waiting, sum.Pill)
	}
	// Only one turn for one card, even when it is asked again.
	f.mu.Lock()
	it, d := f.findDecision(card)
	f.queueCardTurn(it, d)
	f.mu.Unlock()
	if n := len(cardTurns(f)); n != 1 {
		t.Fatalf("%d card turns after a second ask", n)
	}
	// Answered before the turn runs: the turn is gone.
	if _, err := f.LeadAnswer(card, "no", "", false); err != nil {
		t.Fatal(err)
	}
	if n := len(cardTurns(f)); n != 0 {
		t.Fatalf("%d card turns after the answer", n)
	}
}

// With auto mode off, the card waits on the owner and the Lead gets no turn.
func TestNoCardTurnWithAutoModeOff(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	id, card := cardTask(t, f, "Add a file")
	if n := len(cardTurns(f)); n != 0 {
		t.Fatalf("%d card turns with auto mode off", n)
	}
	if d := cardOf(f, card); d.To != "" {
		t.Fatalf("card %+v", d)
	}
	if laneOfTask(f, id) != LaneMerging || !inWaiting(f, card) {
		t.Fatalf("lane %s, waiting %v", laneOfTask(f, id), inWaiting(f, card))
	}
}

// An approve card is the owner's own Yes: no Lead turn, in auto mode too.
func TestNoCardTurnForAnApproveCard(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	setAuto(t, f, true)
	if _, err := f.AskApproval("settings.money", "Raise the daily limit to 20 USD", "the work needs it", `{"spendLimit":20}`, "It is done.", nil); err != nil {
		t.Fatal(err)
	}
	if n := len(cardTurns(f)); n != 0 {
		t.Fatalf("%d card turns for an approve card", n)
	}
	if w := f.Summary().Waiting; len(w) != 1 {
		t.Fatalf("waiting %+v", w)
	}
}

// The Lead hands a card on only with a reason; then it waits on the owner
// as before, in the merge lane, with the reason on the card, and its turn
// is gone. The owner's sign counts it, and not the card still held.
func TestTheLeadHandsACardOnWithAReason(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	setAuto(t, f, true)
	id, card := cardTask(t, f, "Add a file")
	_, other := cardTask(t, f, "Add another file")
	if _, err := f.LeadPass(card, " "); err == nil {
		t.Fatal("handed on without a reason")
	}
	if _, err := f.CardAnswer("lead", card, "owner", ""); err == nil {
		t.Fatal("handed on with card_answer without a reason")
	}
	if _, err := f.LeadPass(card, "The failing test is in the owner's own code."); err != nil {
		t.Fatal(err)
	}
	d := cardOf(f, card)
	if d.To != "" || !d.Passed || len(d.Evidence) == 0 || d.Evidence[0] != "The Lead handed this to you: The failing test is in the owner's own code." {
		t.Fatalf("card after the hand-on %+v", d)
	}
	s := placeOf(f, id)
	if laneOfTask(f, id) != LaneMerging || s.Phase != PhaseWaitsOwner || !strings.Contains(s.PlaceText, "merge card "+card) {
		t.Fatalf("lane %s, place %s %q", laneOfTask(f, id), s.Phase, s.PlaceText)
	}
	for _, tn := range cardTurns(f) {
		if tn.Card == card {
			t.Fatalf("the turn stayed: %+v", tn)
		}
	}
	if n := len(cardTurns(f)); n != 1 {
		t.Fatalf("%d card turns, want the other card's one", n)
	}
	sum := f.Summary()
	if len(sum.Waiting) != 1 || sum.Waiting[0].Decision != card || sum.Pill != "Waiting on you · 1 decision" {
		t.Fatalf("waiting %+v, pill %q (held: %s)", sum.Waiting, sum.Pill, other)
	}
	// The Lead's line names the card it handed on, not the one it holds.
	f.mu.Lock()
	line := f.leadCardsLine()
	f.mu.Unlock()
	if !strings.Contains(line, card) || strings.Contains(line, other) {
		t.Fatalf("cards line %q", line)
	}
}

// A hub restart keeps a card's turn, and the turn still names its card.
func TestACardTurnSurvivesARestart(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	setAuto(t, f, true)
	_, card := cardTask(t, f, "Add a file")
	f.Close()
	g := heldOpen(t, dir)
	g.mu.Lock()
	g.pruneLeadQueue()
	g.mu.Unlock()
	turns := cardTurns(g)
	if len(turns) != 1 || turns[0].Card != card {
		t.Fatalf("turns after the restart %+v", turns)
	}
}

// Switching auto mode off hands the held card to the owner and drops its
// turn.
func TestAutoOffHandsAHeldCardToTheOwner(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	setAuto(t, f, true)
	id, card := cardTask(t, f, "Add a file")
	if err := f.PatchConfig(ConfigPatch{Auto: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.pruneLeadQueue()
	f.mu.Unlock()
	if n := len(cardTurns(f)); n != 0 || !inWaiting(f, card) || laneOfTask(f, id) != LaneMerging {
		t.Fatalf("turns %d, waiting %v, lane %s", n, inWaiting(f, card), laneOfTask(f, id))
	}
}

// T-129 (merge of T-123 and T-124): a recheck's result on a card held for
// the Lead gives the Lead a turn of its own with the new result, now that
// the recheck ends in finishRecheck; an answered card gets none.
func TestARecheckOnAHeldCardGivesTheLeadATurn(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	setAuto(t, f, true)
	id, card := cardTask(t, f, "Add a file")
	f.mu.Lock()
	f.st.LeadQueue = nil
	f.mu.Unlock()
	f.finishRecheck(id, &CheckResult{Command: "go test ./...", Code: 1, Output: "--- FAIL: TestTheSecondRun"}, false)
	turns := cardTurns(f)
	if len(turns) != 1 || turns[0].Card != card || !strings.Contains(turns[0].Prompt, "TestTheSecondRun") {
		t.Fatalf("turns after the recheck: %+v", turns)
	}
	if _, err := f.LeadAnswer(card, "no", "", false); err != nil {
		t.Fatal(err)
	}
	f.finishRecheck(id, &CheckResult{Command: "go test ./...", Code: 1, Output: "late"}, false)
	if n := len(cardTurns(f)); n != 0 {
		t.Fatalf("%d card turns for an answered card", n)
	}
}
