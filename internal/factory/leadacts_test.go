package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The Lead answers a card rig-roll raised itself (the fold card) with
// team_card, as the owner could.
func TestTheLeadAnswersAFoldCard(t *testing.T) {
	dir := builder2Team(t)
	pitest.Use(t)
	f := open(t, dir)
	fit, d := foldCard(t, f)
	if _, err := f.CardAnswer("lead", d.ID, "no", ""); err == nil || !strings.Contains(err.Error(), "use team_card") {
		t.Fatalf("card_answer says where to go: %v", err)
	}
	if out, err := f.LeadAnswer(d.ID, "no", "", false); err != nil || out != "Answered "+d.ID+"." {
		t.Fatalf("%q %v", out, err)
	}
	it := item(t, f, fit.ID)
	d = it.Decisions[0]
	f.mu.Lock()
	folds := f.st.Folds["builder2"]
	f.mu.Unlock()
	if d.Answer != "no" || d.By != "lead" || it.State != "done" || folds != "no" {
		t.Fatalf("card %+v, item %s", d, it.State)
	}
}

// Spend and link cards stay the owner's unless the owner lets the Lead.
func TestMoneyAndLinkCardsNeedTheOwnersLeave(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	raise := func(kind string) string {
		f.mu.Lock()
		defer f.mu.Unlock()
		it := &Item{ID: f.nextID("C"), Kind: "team", Member: "lead", Title: kind, State: "open", Created: now()}
		f.items[it.ID] = it
		d := &Decision{Kind: kind, Question: "Go on?"}
		f.raiseCard(it, d)
		return d.ID
	}
	spend, link, merge := raise("spend"), raise("link"), raise("merge")
	if _, err := f.LeadAnswer(merge, "yes", "", false); err == nil || !strings.Contains(err.Error(), "Yes on a merge card changes the owner's checkout") {
		t.Fatalf("merge: %v", err)
	}
	if _, err := f.LeadAnswer(spend, "no", "", false); err == nil || !strings.Contains(err.Error(), "This card is about the daily spend limit, which stays the owner's") ||
		!strings.Contains(err.Error(), `"Change the daily limit and the slow-down point" under "The Lead may do without asking" in Settings`) {
		t.Fatalf("spend: %v", err)
	}
	if _, err := f.LeadAnswer(link, "no", "", false); err == nil || !strings.Contains(err.Error(), "passes work on to another team") {
		t.Fatalf("link: %v", err)
	}
	if err := f.PatchConfig(ConfigPatch{LeadFree: map[string]bool{ActMoney: true, ActLinks: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.LeadAnswer(spend, "no", "", false); err != nil {
		t.Fatalf("spend with leave: %v", err)
	}
	if _, err := f.LeadAnswer(link, "no", "", false); err != nil {
		t.Fatalf("link with leave: %v", err)
	}
	f.PatchConfig(ConfigPatch{LeadFree: map[string]bool{ActMerge: true}})
	if _, err := f.LeadAnswer(merge, "yes", "", false); err != nil {
		t.Fatalf("merge with leave: %v", err)
	}
	// The leave is kept over a restart, and taken back with false.
	f.Close()
	f = open(t, dir)
	if !f.LeadMay(ActMoney) || !f.LeadMay(ActLinks) || !f.LeadMay(ActMerge) {
		t.Fatal("the leave was not kept")
	}
	f.PatchConfig(ConfigPatch{LeadFree: map[string]bool{ActLinks: false}})
	if f.LeadMay(ActLinks) || !f.LeadMay(ActMoney) {
		t.Fatalf("%v", f.Config().LeadFree)
	}
}

// An approve card is never answered by the Lead or auto mode; the same
// call gives the same card; Yes runs the action through OnApprove and tells
// the Lead.
func TestApproveCardRunsOnlyOnTheOwnersYes(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	ran := make(chan string, 2)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, OnApprove: func(f *Factory, action, args string) (string, error) {
		ran <- action + " " + args
		return "done it", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	autoOn(t, f)
	out, err := f.AskApproval("team.delete", "remove the team", "the owner said so", `{"action":"delete_team"}`, nil)
	if err != nil || !strings.Contains(out, "card D-1 (C-1)") {
		t.Fatalf("%q %v", out, err)
	}
	if again, _ := f.AskApproval("team.delete", "remove the team", "again", `{"action":"delete_team"}`, nil); !strings.Contains(again, "on card D-1 (C-1)") {
		t.Fatalf("second: %q", again)
	}
	if _, err := f.LeadAnswer("D-1", "yes", "", false); err == nil || !strings.Contains(err.Error(), "Only the owner answers it") {
		t.Fatalf("lead: %v", err)
	}
	if _, err := f.CardAnswer("lead", "D-1", "yes", ""); err == nil {
		t.Fatal("card_answer answered it")
	}
	found := false
	for _, w := range f.Summary().Waiting {
		found = found || w.Decision == "D-1" && w.Kind == "The Lead asks"
	}
	if !found {
		t.Fatal("the card does not wait on the owner")
	}
	if err := f.Answer("D-1", "yes", ""); err != nil {
		t.Fatal(err)
	}
	if got := <-ran; got != `team.delete {"action":"delete_team"}` {
		t.Fatalf("ran %q", got)
	}
	waitFor(t, "the result", func() bool {
		return strings.Contains(item(t, f, "C-1").Decisions[0].Result, "The owner said Yes to D-1 (The Lead asks: remove the team?). Done: done it")
	})
	// A new call after the answer is a new card; No runs nothing.
	if out, _ := f.AskApproval("team.delete", "remove the team", "again", `{"action":"delete_team"}`, nil); !strings.Contains(out, "card D-2") {
		t.Fatalf("after: %q", out)
	}
	f.Answer("D-2", "no", "")
	waitFor(t, "No", func() bool { return strings.Contains(item(t, f, "C-2").Decisions[0].Result, "Nothing was done.") })
	select {
	case got := <-ran:
		t.Fatalf("ran on No: %s", got)
	default:
	}
}

// The Lead's own close and reopen say "the Lead" and its reason.
func TestTheLeadClosesAndReopensATask(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	g := stage(t, dir, f, conv("T-1", "open", "Stuck.", &Run{Step: "done"}),
		conv("T-2", "done", "Stopped by you.", &Run{Step: "work", Stage: "build", Paused: "stopped"}))
	if err := g.SetItemStateBy("T-1", "done", "the Lead", "left over"); err != nil {
		t.Fatal(err)
	}
	if it := item(t, g, "T-1"); it.State != "done" || it.Summary != "Closed by the Lead: left over." {
		t.Fatalf("%s %q", it.State, it.Summary)
	}
	// Closed, it is in Done, which is final (T-100).
	if err := g.SetItemStateBy("T-1", "open", "the Lead", "the owner wants it after all"); err == nil || err.Error() != "T-1 is done. File a new task for more work." {
		t.Fatalf("the Lead reopened a closed task: %v", err)
	}
	// A stopped task the Lead reopens says "the Lead" and its reason.
	if err := g.SetItemStateBy("T-2", "open", "the Lead", "the owner wants it after all"); err != nil {
		t.Fatal(err)
	}
	// The engine may already have put the task back to work, so the live
	// summary can have moved on; the history keeps the reopen line.
	if it := item(t, g, "T-2"); !hasBlock(it, "Reopened by the Lead: the owner wants it after all. T-2 is back in the queue") {
		t.Fatalf("no reopen line in the history: %q", it.Summary)
	}
}

// A copy at work is found, so the Lead is not let cut it short unawares.
func TestWorkingOnFindsABusyCopy(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	if c, _ := f.WorkingOn("builder"); c != "" {
		t.Fatalf("idle builder works: %s", c)
	}
	f.mu.Lock()
	f.busy["builder-1"] = "T-4"
	f.mu.Unlock()
	defer func() { f.mu.Lock(); delete(f.busy, "builder-1"); f.mu.Unlock() }()
	if c, task := f.WorkingOn("builder"); c != "Builder" || task != "T-4" {
		t.Fatalf("%q %q", c, task)
	}
	if st := f.StageFor("builder"); st == "" {
		t.Fatal("no stage for builder")
	}
}

// The Lead's prompt says it can do what the owner can, what asks first,
// and when to say "I can't"; other members are not told so.
func TestTheLeadsPromptSaysItCanDoWhatTheOwnerCan(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.mu.Lock()
	lead, builder := f.composePrompt(f.member("lead"), f.work), f.composePrompt(f.member("builder"), f.work)
	f.mu.Unlock()
	for _, want := range []string{
		"## What you can do", "You can do whatever the owner can do to this team on the page",
		"When the owner asks for something, do it and say what you did.",
		"the daily limit and the slow-down point, auto mode on or off, removing the whole team, links to other teams",
		"Do not ask twice, and do not answer those cards.", "never push to a remote or merge by hand",
		"Say \"I can't\" only for these", "\"The Lead may do without asking\" in Settings",
		"- team_read:", "Every part answers short, so it is safe to call at any time",
		"For one seat in full (its prompt sections, tools and notes count), add member, e.g. builder, with what team.",
		"For more Team size lines, add limit with what scale, as with results.", "- team_seat, team_task, team_card, team_settings, team_links, team_notes:",
	} {
		if !strings.Contains(lead, want) {
			t.Errorf("the Lead's prompt lacks %q", want)
		}
	}
	if strings.Contains(builder, "## What you can do") || strings.Contains(builder, "team_read") {
		t.Error("the builder is told of the Lead's tools")
	}
}
