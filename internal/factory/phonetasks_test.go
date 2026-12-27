package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func phoneTask(t *testing.T, f *Factory, text, ref string) string {
	t.Helper()
	id, _, err := f.NewOutsideTask(text, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func theNews(t *testing.T, f *Factory, n int) []PhoneNews {
	t.Helper()
	got := f.PhoneNews()
	if len(got) != n {
		t.Fatalf("%d pieces of news, want %d: %+v", len(got), n, got)
	}
	return got
}

func TestATaskFromThePhoneIsMadeOnceAndNeedsNoTurnOfTheLead(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	id := phoneTask(t, f, "Fix the typo\nOn the start page.", "7:1:1")
	it := item(t, f, id)
	if it.Lane != LaneWaiting || it.Title != "Fix the typo" || it.Blocks[0].Who != "you" || it.Run.Request != "Fix the typo\nOn the start page." {
		t.Fatalf("the task: %+v", it)
	}
	var you []Event
	for _, e := range f.Since(0) {
		if e.Kind == "you" {
			you = append(you, e)
		}
	}
	if len(you) != 1 || you[0].Via != "phone" || you[0].About != id {
		t.Fatalf("the page's line: %+v", you)
	}
	f.mu.Lock()
	turns := len(f.st.LeadQueue)
	f.mu.Unlock()
	if turns != 0 {
		t.Fatalf("the Lead was given %d turns", turns)
	}

	// Read again, after a restart too: one task.
	if again := phoneTask(t, f, "Fix the typo", "7:1:1"); again != id {
		t.Fatalf("a second task %s", again)
	}
	f.Close()
	f = heldOpen(t, dir)
	if again := phoneTask(t, f, "Fix the typo", "7:1:1"); again != id || len(f.Items()) != 1 {
		t.Fatalf("after a restart: %s, %d items", again, len(f.Items()))
	}
	if _, _, err := f.NewOutsideTask("  \n ", "7:1:2", nil); err == nil {
		t.Fatal("an empty task was taken")
	}
	f.mu.Lock()
	f.st.Held = true
	f.mu.Unlock()
	if _, _, err := f.NewOutsideTask("More", "7:1:3", nil); err == nil || !strings.Contains(err.Error(), "held") {
		t.Fatalf("a held team: %v", err)
	}
	if s := f.PhoneStanding(); !s.Held {
		t.Fatalf("standing: %+v", s)
	}
}

func TestThePhoneSeesHowTheTeamStandsWhileTheLeadIsBusy(t *testing.T) {
	gate := pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: "slow one", Reply: "Done now.", Until: gate.File},
		pitest.Rule{Match: `Stage "understand"`, Reply: "Plan.", Until: gate.File},
	)
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	a := phoneTask(t, f, "First thing", "7:1:2")
	var s PhoneStanding
	waitFor(t, "the first task to run", func() bool {
		s = f.PhoneStanding()
		return len(s.Running) == 1 && strings.Contains(s.Running[0], ", Analyst")
	})
	if !strings.HasPrefix(s.Running[0], a+" First thing") || !strings.Contains(s.Running[0], "understand, Analyst") {
		t.Fatalf("running: %q", s.Running)
	}
	if _, _, err := f.SayOutside("slow one", "", "7:1:1", nil); err != nil {
		t.Fatal(err)
	}
	b := phoneTask(t, f, "Second thing", "7:1:3")
	f.AddSpend(1.5)
	waitFor(t, "the second in line or running", func() bool {
		s = f.PhoneStanding()
		return len(s.Running)+len(s.Waiting) == 2
	})
	if all := strings.Join(append(s.Running, s.Waiting...), "\n"); !strings.Contains(all, b+" Second thing") {
		t.Fatalf("standing: %s", all)
	}
	if s.Spent < 1.5 {
		t.Fatalf("spend: %+v", s)
	}
	f.mu.Lock()
	owner := 0
	for _, turn := range f.st.LeadQueue {
		if turn.Owner {
			owner++
		}
	}
	f.mu.Unlock()
	if owner != 1 {
		t.Fatalf("%d turns of the owner's words, want only the one he wrote", owner)
	}
	gate.Open()
}

func TestTheEndOfATaskIsNewsForThePhoneOnce(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	id := phoneTask(t, f, "Look it up", "7:1:1")
	theNews(t, f, 0)
	f.mu.Lock()
	it := f.items[id]
	it.Report = "Done: found it.\nVERDICT: accept"
	it.Run.Handover, it.Run.Work = "ready", "1. A\n2. B\n3. C"
	f.mu.Unlock()
	finish(f, id, LaneDone, EndNothingBuilt)
	f.Close()
	f = heldOpen(t, dir)
	n := theNews(t, f, 1)[0]
	if n.Item != id || n.Task != id+" Look it up" || n.How != "done" || !n.Phone || n.Send || n.Schedule != "" || n.Result != "1. A\n2. B\n3. C" || n.Report != "Done: found it." {
		t.Fatalf("news: %+v", n)
	}
	f.PhoneNewsSent(n.Item, n.Card)
	theNews(t, f, 0)

	stopped := phoneTask(t, f, "Stop me", "7:1:2")
	finish(f, stopped, LaneStopped, EndStopped)
	n = theNews(t, f, 1)[0]
	if n.How != "stopped" {
		t.Fatalf("news: %+v", n)
	}
	f.PhoneNewsSent(n.Item, n.Card)
	// Closed after it was told: no second word.
	finish(f, stopped, LaneDone, EndClosed)
	theNews(t, f, 0)

	failed := newTask(f, "break")
	f.mu.Lock()
	f.park(f.items[failed], LaneStopped, "")
	f.items[failed].Failed, f.items[failed].Summary = true, "Stopped: the model is down"
	f.saveItem(f.items[failed])
	f.mu.Unlock()
	n = theNews(t, f, 1)[0]
	if n.How != "failed" || n.Phone || n.Sentence != "The model is down." || n.Report != "" {
		t.Fatalf("news: %+v", n)
	}
}

func TestAScheduleThatSendsItsResultSaysAlsoThatItWaits(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	sc := daily(t, f)
	task, err := f.RunSchedule(sc)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(q string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.raiseCard(f.items[task], &Decision{Kind: "ask", From: "builder", Question: q})
		f.saveItem(f.items[task])
	}
	ask("Which shop?")
	theNews(t, f, 0)
	before := theSchedule(t, f, sc).Next
	if v, err := f.ChangeSchedule(sc, ScheduleChange{Send: new(true)}); err != nil || !v.Send || v.Next != before {
		t.Fatalf("switch: %+v, %v", v, err)
	}
	n := theNews(t, f, 1)[0]
	if n.How != "waiting" || n.Card == "" || !n.Send || n.Schedule != sc || n.When != "Every day at 08:00" || !strings.Contains(n.Report, "Which shop?") {
		t.Fatalf("news: %+v", n)
	}
	ask("And which colour?")
	f.PhoneNewsSent(n.Item, n.Card)
	theNews(t, f, 0) // once per card, the first that waits
	if err := f.Answer(n.Card, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if next := theNews(t, f, 1)[0]; next.Card == n.Card || !strings.Contains(next.Report, "which colour") {
		t.Fatalf("the next card: %+v", next)
	}
}

// What a task of the phone says at its end: the short report without the
// lines for rig-roll, and the whole result from the member who did the work,
// not the Reviewer's verdict.
func TestTheReportAndTheResultOfARun(t *testing.T) {
	const reviewed = `  start:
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
	dir := project(t, reviewed, "builder:implement", "reviewer:review")
	pitest.Use(t, verdictRules(pitest.Rule{Match: `Stage "review"`, Reply: "All is well.\nVERDICT: ready"})...)
	f := open(t, dir)
	id := phoneTask(t, f, "Make a file", "7:1:1")
	waitFor(t, "the merge card", func() bool { return item(t, f, id).Lane == LaneMerging && pending(item(t, f, id)) != nil })
	it := item(t, f, id)
	if it.Report == "" || strings.Contains(it.Report, "\n\n") || it.Run.Work != "Built it." {
		t.Fatalf("report %q, work %q", it.Report, it.Run.Work)
	}
}

// A task with a card is said with the cards, not in line as well.
func TestACardedTaskIsNotSaidTwice(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	id := newTask(f, "Ask me")
	f.mu.Lock()
	f.raiseCard(f.items[id], &Decision{Kind: "ask", From: "builder", Question: "Which one?"})
	f.saveItem(f.items[id])
	f.mu.Unlock()
	if s := f.PhoneStanding(); len(s.Cards) != 1 || len(s.Waiting) != 0 || len(s.Running) != 0 {
		t.Fatalf("standing: %+v", s)
	}
}
