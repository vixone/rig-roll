package factory

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// askCard is the newest question card on an item.
func askCard(t *testing.T, f *Factory, id string) *Decision {
	t.Helper()
	var d *Decision
	for _, x := range item(t, f, id).Decisions {
		if x.Kind == "ask" {
			d = x
		}
	}
	if d == nil {
		t.Fatalf("no question card on %s", id)
	}
	return d
}

func inWaiting(f *Factory, id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, w := range f.waiting() {
		if w.Decision == id {
			return true
		}
	}
	return false
}

func logHas(t *testing.T, log string, parts ...string) bool {
	t.Helper()
	b, _ := os.ReadFile(log)
	for _, p := range parts {
		if !strings.Contains(string(b), p) {
			return false
		}
	}
	return true
}

func TestAutoModeQuestionGoesToTheLead(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	conversation(t, f)
	setAuto(t, f, true)
	out, err := f.AskOwner("builder", askWords("Keep the old name?"), []string{"Two callers use it."}, "T-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "The Lead has been asked") {
		t.Fatalf("reply to the member: %q", out)
	}
	d := askCard(t, f, "T-1")
	if d.To != "lead" || d.Answer != "" {
		t.Fatalf("card %+v", d)
	}
	if inWaiting(f, d.ID) {
		t.Fatal("a card held by the Lead is in the owner's waiting list")
	}
	if s := f.Summary(); strings.HasPrefix(s.Pill, "Waiting on you") {
		t.Fatalf("pill %q", s.Pill)
	}
	if sum := item(t, f, "T-1").summary(); sum.Wait != "lead" {
		t.Fatalf("summary wait %q", sum.Wait)
	}
	waitFor(t, "the Lead is asked", func() bool {
		return logHas(t, log, "Builder asks (card "+d.ID+"): Keep the old name?", "Two callers use it.", "team_card (action answer, card "+d.ID)
	})
	if out, err := f.CardAnswer("lead", d.ID, "other", "Rename it."); err != nil || !strings.Contains(out, d.ID) {
		t.Fatalf("%q %v", out, err)
	}
	d = askCard(t, f, "T-1")
	if d.By != "lead" || d.Answer != "other" || d.Text != "Rename it." {
		t.Fatalf("card %+v", d)
	}
	waitFor(t, "the builder gets the answer", func() bool {
		return logHas(t, log, "The Lead answered your question "+d.ID, "Rename it.")
	})
	if it := item(t, f, "T-1"); it.Summary != "The Lead answered: Rename it." {
		t.Fatalf("summary %q", it.Summary)
	}
	if err := f.Answer(d.ID, "yes", ""); err == nil || err.Error() != "This was already answered by the Lead." {
		t.Fatalf("owner after the Lead: %v", err)
	}
}

func TestAutoModeOffQuestionGoesToTheOwner(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	conversation(t, f)
	out, err := f.AskOwner("builder", askWords("Keep the old name?"), nil, "T-1")
	if err != nil || !strings.Contains(out, "The owner has been asked") {
		t.Fatalf("%q %v", out, err)
	}
	d := askCard(t, f, "T-1")
	if d.To != "" || !inWaiting(f, d.ID) {
		t.Fatalf("card %+v", d)
	}
	if _, err := f.CardAnswer("lead", d.ID, "yes", ""); err == nil || !strings.HasPrefix(err.Error(), "This card is not waiting on the Lead.") {
		t.Fatalf("Lead on an owner card: %v", err)
	}
}

func TestOwnerAnsweringFirstBeatsTheLead(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	// The task stays open, on its merge card, and the Lead's turn for the
	// question is still running when the owner answers.
	turn := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: "asks (card", Reply: "One moment.", Until: turn.File},
	)
	f := open(t, dir)
	conversation(t, f)
	cardShown(t, f, "T-1", "merge")
	setAuto(t, f, true)
	f.AskOwner("builder", askWords("Keep the old name?"), nil, "T-1")
	d := askCard(t, f, "T-1")
	waitFor(t, "the question with the Lead", func() bool { return logHas(t, log, "asks (card") })
	if err := f.Answer(d.ID, "no", ""); err != nil {
		t.Fatal(err)
	}
	if d = askCard(t, f, "T-1"); d.By != "you" {
		t.Fatalf("card %+v", d)
	}
	if _, err := f.CardAnswer("lead", d.ID, "yes", ""); err == nil || err.Error() != "This was already answered by the owner." {
		t.Fatalf("Lead after the owner: %v", err)
	}
	waitFor(t, "the asker told", func() bool { return logHas(t, log, "The owner answered your question "+d.ID) })
	// The line for the Lead starts no turn: it goes with the next one.
	themselves := "The owner answered " + d.ID + " themselves"
	f.mu.Lock()
	held := len(f.st.HeldNotes)
	for _, x := range f.st.LeadQueue {
		if strings.Contains(x.Prompt, themselves) {
			t.Errorf("a turn for the line: %+v", x)
		}
	}
	f.mu.Unlock()
	if held != 1 || logHas(t, log, themselves) {
		t.Fatalf("%d held lines", held)
	}
	turn.Open()
	f.TellLead("Hello.")
	waitFor(t, "the Lead told", func() bool { return logHas(t, log, themselves, "Hello.") })
	if err := f.Answer(d.ID, "yes", ""); err == nil || err.Error() != "This was already answered by you." {
		t.Fatalf("owner twice: %v", err)
	}
}

func TestOnlyTheLeadAnswersCards(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	conversation(t, f)
	setAuto(t, f, true)
	f.AskOwner("builder", askWords("Keep the old name?"), nil, "T-1")
	d := askCard(t, f, "T-1")
	for _, m := range []string{"analyst", "builder"} {
		if _, err := f.CardAnswer(m, d.ID, "yes", ""); err == nil || err.Error() != "Only the Lead can answer cards." {
			t.Fatalf("%s: %v", m, err)
		}
	}
	if _, err := f.CardAnswer("lead", d.ID, "maybe", ""); err == nil {
		t.Fatal("an unknown answer was taken")
	}
	if _, err := f.CardAnswer("lead", d.ID, "other", " "); err == nil {
		t.Fatal("other with no words was taken")
	}
	if _, err := f.CardAnswer("lead", "D-999", "yes", ""); err == nil {
		t.Fatal("an unknown card was taken")
	}
	if d = askCard(t, f, "T-1"); d.Answer != "" {
		t.Fatalf("card %+v", d)
	}
}

func TestTheLeadPassesAQuestionOn(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	conversation(t, f)
	setAuto(t, f, true)
	f.AskOwner("builder", askWords("Delete the old data?"), nil, "T-1")
	d := askCard(t, f, "T-1")
	if _, err := f.CardAnswer("lead", d.ID, "owner", ""); err != nil {
		t.Fatal(err)
	}
	if d = askCard(t, f, "T-1"); d.To != "" || d.Answer != "" || !inWaiting(f, d.ID) {
		t.Fatalf("card %+v", d)
	}
	if _, err := f.CardAnswer("lead", d.ID, "yes", ""); err == nil {
		t.Fatal("the Lead answered a card it passed on")
	}
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "answer", func() bool { return logHas(t, log, "The owner answered your question "+d.ID) })
}

func TestTheLeadsOwnQuestionGoesToTheOwner(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	conversation(t, f)
	setAuto(t, f, true)
	if _, err := f.AskOwner("lead", askWords("Ship it today?"), nil, "T-1"); err != nil {
		t.Fatal(err)
	}
	if d := askCard(t, f, "T-1"); d.To != "" || !inWaiting(f, d.ID) {
		t.Fatalf("card %+v", d)
	}
}

func TestSwitchingAutoOffHandsLeadCardsToTheOwner(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	conversation(t, f)
	setAuto(t, f, true)
	f.AskOwner("builder", askWords("Keep the old name?"), nil, "T-1")
	off := false
	if err := f.PatchConfig(ConfigPatch{Auto: &off}); err != nil {
		t.Fatal(err)
	}
	if d := askCard(t, f, "T-1"); d.To != "" || !inWaiting(f, d.ID) {
		t.Fatalf("card %+v", d)
	}
}

func TestAutoPromptsSayQuestionsGoToTheLead(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	setAuto(t, f, true)
	f.mu.Lock()
	builder, lead := f.composePrompt(f.member("builder"), f.work), f.composePrompt(f.member("lead"), f.work)
	f.mu.Unlock()
	if !strings.Contains(builder, "Auto mode is on: questions go to the Lead, who decides for the owner.") {
		t.Fatalf("builder prompt:\n%s", builder)
	}
	if !strings.Contains(lead, "(team_card)") || strings.Contains(lead, "questions go to the Lead, who decides") {
		t.Fatalf("lead prompt:\n%s", lead)
	}
}
