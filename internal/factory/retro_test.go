package factory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

const retroMatch = "Look back at how the team worked"

func retroReply(last string, proposals ...string) string {
	return "Here is what I see.\n\n```json\n{\"proposals\": [" + strings.Join(proposals, ", ") + "], \"last\": " + quoted(last) + "}\n```"
}

func quoted(s string) string { b, _ := json.Marshal(s); return string(b) }

func proposal(change string) string {
	return `{"shows": "Merging holds tasks 16 min.", "change": ` + change + `, "figure": "median time in Merging, under 8 min"}`
}

const (
	taskChange = `{"type": "task", "title": "Merging: waiting merges share a check", "text": "Check them together.\n` + "```sh\\ngo test\\n```" + `"}`
	sizeChange = `{"type": "setting", "setting": "team_size", "role": "builder", "lowest": 1, "highest": 3}`
	ruleChange = `{"type": "rule", "member": "builder", "text": "A changed behaviour has a test."}`
)

// mergedItem is a task that was merged at a time.
func mergedItem(id string, at time.Time) *Item {
	it := conv(id, "done", "Merged into main.", &Run{Step: "done"})
	it.Ended, it.Lane = EndMerged, LaneDone
	it.Result = &Result{Ended: at.UTC().Format(time.RFC3339), Merged: true, Seconds: 600, Cost: 2}
	return it
}

func addMerged(f *Factory, from, to int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := from; i <= to; i++ {
		it := mergedItem(fmt.Sprintf("T-%d", i), time.Now())
		it.Created = now()
		f.items[it.ID] = it
		f.saveItem(it)
		f.st.Counters["T"] = max(f.st.Counters["T"], i)
	}
}

// promptsMarked are the Lead's prompts whose header line holds mark.
func promptsMarked(t *testing.T, log, mark string) []string {
	t.Helper()
	all, _ := leadPrompts(t, log)
	var out []string
	for _, p := range all {
		if strings.Contains(firstLine(p), mark) {
			out = append(out, p)
		}
	}
	return out
}

func retroState(f *Factory) retro {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *f.st.Retro
}

func retroCards(f *Factory) []*Decision {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Decision
	for _, c := range f.openCards() {
		if c.d.Kind == "retro" {
			d := *c.d
			out = append(out, &d)
		}
	}
	return out
}

// retroEntries waits for n entries of kind retro, newest first.
func retroEntries(t *testing.T, f *Factory, n int) []LogEntry {
	t.Helper()
	var es []LogEntry
	waitFor(t, fmt.Sprintf("%d retro entries", n), func() bool {
		p, err := f.logSearch(LogQuery{Kind: "retro"})
		es = p.Entries
		return err == nil && len(es) >= n
	})
	if len(es) != n {
		t.Fatalf("%d retro entries, want %d", len(es), n)
	}
	return es
}

func said(f *Factory, text string) bool {
	for _, e := range f.Since(0) {
		if strings.Contains(e.Text, text) {
			return true
		}
	}
	return false
}

func retroRig(t *testing.T, reply string) (*Factory, string, string) {
	t.Helper()
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: reply})
	return open(t, dir), log, dir
}

// The 20th merge starts one retro: a real task's merge, after 19 others.
// Neither the next merge nor a restart starts it again.
func TestTheTwentiethMergeStartsOneRetro(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: retroMatch, Reply: retroReply("")},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	addMerged(f, 1, 19)
	f.retroDue()
	if r := retroState(f); r.Mark != 0 || len(leadQueue(f)) != 0 {
		t.Fatalf("a retro after 19: %+v", r)
	}
	id, err := f.Say("lead", "Add a file", "")
	if err != nil {
		t.Fatal(err)
	}
	c := mergeCardOf(t, f, id)
	if err := f.Answer(pending(c).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	es := retroEntries(t, f, 1)
	if es[0].Title != "Retro 1: no proposal" || es[0].By != "rig-roll" {
		t.Fatalf("entry %+v", es[0])
	}
	if p := promptsMarked(t, log, "· retro]"); len(p) != 1 || !strings.Contains(p[0], "Tasks merged: 20 (of 20 that ended)") {
		t.Fatalf("prompts %q", p)
	}
	addMerged(f, 30, 30)
	f.retroDue()
	f.Close()
	g := open(t, dir)
	g.retroDue()
	if r := retroState(g); r.Mark != 20 || r.N != 1 || len(leadQueue(g)) != 0 {
		t.Fatalf("after the restart: %+v, queue %+v", r, leadQueue(g))
	}
	if p := promptsMarked(t, log, "· retro]"); len(p) != 1 {
		t.Fatalf("%d retros, want 1", len(p))
	}
}

// A retro a restart cut comes again once, as the same turn; it is not asked
// for a second time.
func TestARestartKeepsTheRetroThatRan(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: retroReply(""), DelayMs: 60000})
	f := open(t, dir)
	addMerged(f, 1, 20)
	f.retroDue()
	waitFor(t, "the retro running", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	id := leadQueue(f)[0].Turn
	f.Close()
	log := pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: retroReply("")})
	g := open(t, dir)
	retroEntries(t, g, 1)
	p := promptsMarked(t, log, "· retro]")
	if len(p) != 1 || !strings.Contains(p[0], "· "+id+" · retro]") || len(leadQueue(g)) != 0 {
		t.Fatalf("prompts %q", p)
	}
}

// A team from before retros starts its count at what is merged already.
func TestAnOlderTeamCountsFromNow(t *testing.T) {
	f, _, dir := retroRig(t, retroReply(""))
	addMerged(f, 1, 50)
	f.mu.Lock()
	f.st.Retro = nil
	f.saveState()
	f.mu.Unlock()
	f.Close()
	g := open(t, dir)
	if r := retroState(g); r.Mark != 50 || len(leadQueue(g)) != 0 {
		t.Fatalf("%+v", r)
	}
}

// A merged task whose file is set aside as damaged leaves the count, and the
// mark goes down with it, so the next retro does not come late.
func TestADamagedTaskFileDoesNotDelayTheRetro(t *testing.T) {
	f, _, dir := retroRig(t, retroReply(""))
	addMerged(f, 1, 20)
	f.retroDue()
	retroEntries(t, f, 1)
	path := f.itemPath("T-3")
	f.Close()
	if err := os.WriteFile(path, []byte("{cut"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := open(t, dir)
	if r := retroState(g); r.Mark != 19 || len(leadQueue(g)) != 0 {
		t.Fatalf("%+v", r)
	}
	addMerged(g, 21, 40)
	g.retroDue()
	retroEntries(t, g, 2)
}

// 0 switches the retro off; Retro now still starts one, and never a second
// while one is with the Lead.
func TestRetroNowAndTheSetting(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	rules, note := heldNote(t, pitest.Rule{Match: retroMatch, Reply: retroReply("")})
	log := pitest.Use(t, rules...)
	f := open(t, dir)
	if n := f.Summary().RetroEvery; n != 20 {
		t.Fatalf("the default is %d", n)
	}
	if err := f.PatchConfig(ConfigPatch{RetroEvery: ptr(-1)}); err == nil {
		t.Fatal("took -1")
	}
	if err := f.PatchConfig(ConfigPatch{RetroEvery: ptr(0)}); err != nil {
		t.Fatal(err)
	}
	addMerged(f, 1, 25)
	f.retroDue()
	if len(leadQueue(f)) != 0 || f.Summary().RetroEvery != 0 {
		t.Fatal("a retro while it is off")
	}
	f.TellLead("slow note")
	waitFor(t, "the Lead on the note", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	out, err := f.RetroNow()
	if err != nil || !strings.HasPrefix(out, "Retro 1 waits for the Lead") {
		t.Fatalf("%q %v", out, err)
	}
	if _, err := f.RetroNow(); err == nil || !strings.Contains(err.Error(), "with the Lead already") {
		t.Fatalf("a second one: %v", err)
	}
	f.PatchConfig(ConfigPatch{RetroEvery: ptr(5)})
	f.retroDue()
	note.Open()
	retroEntries(t, f, 1)
	if p := promptsMarked(t, log, "· retro]"); len(p) != 1 {
		t.Fatalf("%d retros", len(p))
	}
	// The count starts again at Retro now.
	addMerged(f, 26, 29)
	f.retroDue()
	if len(leadQueue(f)) != 0 {
		t.Fatal("due after 4 of 5")
	}
	addMerged(f, 30, 30)
	f.retroDue()
	retroEntries(t, f, 2)
}

// The retro waits behind the owner's message and the tasks' turns that came
// after it, also when a restart cut it.
func TestTheRetroWaitsBehindEverythingElse(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	rules, note := heldNote(t, pitest.Rule{Match: retroMatch, Reply: retroReply("")}, pitest.Rule{Match: "a word from me", Reply: "Yes."})
	log := pitest.Use(t, rules...)
	f := open(t, dir)
	f.TellLead("slow note")
	waitFor(t, "the Lead on the note", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	if _, err := f.RetroNow(); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make one", "")
	f.SayWithMarks("lead", "a word from me", "", nil, nil, false)
	waitFor(t, "all of them waiting", func() bool { return len(leadQueue(f)) == 4 })
	var kinds []string
	for _, q := range leadQueue(f) {
		kinds = append(kinds, q.Kind)
	}
	if strings.Join(kinds, " ") != "note owner size retro" {
		t.Fatalf("order %v", kinds)
	}
	note.Open()
	retroEntries(t, f, 1)
	prompts, _ := leadPrompts(t, log)
	if at := indexOf(prompts, "· retro]"); at < indexOf(prompts, "· size]") || at < indexOf(prompts, "· owner]") {
		t.Fatalf("the Lead took them as %q", prompts)
	}

	g := &Factory{leadWait: map[string]chan leadResult{}}
	g.st.LeadQueue = []*leadTurn{{ID: "L-1", Kind: "retro", Cut: true}, {ID: "L-2", Kind: "route", Task: "T-1"}}
	if n := g.nextLeadTurn(); n != nil {
		t.Fatalf("took %s while a task's turn is on its way back", n.ID)
	}
	g.leadWait["L-2"] = make(chan leadResult, 1)
	if n := g.nextLeadTurn(); n == nil || n.ID != "L-2" {
		t.Fatalf("took %+v", n)
	}
	g.st.LeadQueue = g.st.LeadQueue[:1]
	if n := g.nextLeadTurn(); n == nil || n.ID != "L-1" {
		t.Fatalf("took %+v", n)
	}
}

// The turn's words: this period's figures, the period before, the tasks
// sent back more than once, the last proposals and the refusals.
func TestWhatTheRetroIsGiven(t *testing.T) {
	f, _, _ := retroRig(t, "")
	at := time.Now().UTC().Truncate(time.Second)
	stamp := func(h int) string { return at.Add(time.Duration(-h) * time.Hour).Format(time.RFC3339) }
	var b strings.Builder
	for _, l := range []MoveLine{
		mv(stamp(50), "T-1", "old", LaneMerging), mv(stamp(48), "T-1", LaneMerging, LaneDone), // before the one before
		mv(stamp(40), "T-2", "old", LaneMerging), mv(stamp(37), "T-2", LaneMerging, LaneDone), // the period before: 3 h
		mv(stamp(26), "T-3", "old", LaneReviewing), mv(stamp(25), "T-3", LaneReviewing, LaneBuilding), // sent back before
		mv(stamp(10), "T-3", LaneBuilding, LaneReviewing), mv(stamp(9), "T-3", LaneReviewing, LaneBuilding), // and since
		mv(stamp(9), "T-4", "old", LaneReviewing), mv(stamp(8), "T-4", LaneReviewing, LaneBuilding), // once only
		mv(stamp(7), "T-5", "old", LaneMerging), mv(stamp(6), "T-5", LaneMerging, LaneDone), // this period: 1 h
	} {
		j, _ := json.Marshal(l)
		b.Write(append(j, '\n'))
	}
	log := f.movesPath(at.Format(time.RFC3339))
	if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.def = testDef // with a review stage
	for id, h := range map[string]int{"T-1": 48, "T-2": 37, "T-5": 6} {
		f.items[id] = mergedItem(id, at.Add(time.Duration(-h)*time.Hour))
	}
	f.items["T-3"] = &Item{ID: "T-3", Kind: "conversation", Title: "Three", State: "open"}
	f.items["C-1"] = &Item{ID: "C-1", Kind: "team", Decisions: []*Decision{{ID: "D-1", Kind: "retro", Answer: "yes", AnsweredAt: "2026-12-22T10:00:00Z", Result: "Builder runs 1 to 3 copies now."}}}
	f.mu.Unlock()
	if _, err := f.logAdd("owner", LogIn{Kind: "decision", Title: retroNo + "run Builder on x/y", Why: "The owner's reason: too dear."}); err != nil {
		t.Fatal(err)
	}
	f.logAdd("lead", LogIn{Kind: "decision", Title: "Unrelated", Why: "it says No to a retro proposal: nothing"})
	r := retro{N: 2, Prev: stamp(45), At: stamp(24), Last: []retroProposal{{Shows: "Building waits.", Figure: "median time in Waiting, under 10 min", Card: "D-1",
		Change: retroChange{Type: "setting", Setting: "team_size", Role: "builder", Lowest: ptr(1), Highest: ptr(3)}}}}
	p := f.retroPrompt(r, at.Format(time.RFC3339), "")
	now, rest, ok := strings.Cut(p, "## The same figures for the period before")
	if !ok {
		t.Fatal(p)
	}
	before, rest, _ := strings.Cut(rest, "## Tasks sent back more than once")
	for _, c := range []struct{ in, want string }{
		{now, "Retro 3."}, {now, "## The figures since the last retro (" + stamp(24) + ")"}, {now, "Tasks merged: 1 (of 1 that ended)"},
		{now, "Merging and check: 1 stays, median 1 h, 9 in 10 under 1 h, total 1 h"}, {now, "Sent back by the review's verdict: 2 times"}, {now, "Sent back for a clash with merged work: 0 times"},
		{before, "Tasks merged: 1 (of 1 that ended)"}, {before, "Merging and check: 1 stays, median 3 h, 9 in 10 under 3 h, total 3 h"}, {before, "Sent back by the review's verdict: 1 times"},
		{rest, `T-3 "Three": 2 times (2 by the review's verdict, 0 for a clash)`},
		{rest, "Let Builder run 1 to 3 copies. The figures showed: Building waits. Should move: median time in Waiting, under 10 min. Answer: the owner said Yes on 2026-12-22T10:00:00Z. Builder runs 1 to 3 copies now."},
		{rest, "- run Builder on x/y (E-1): The owner's reason: too dear."},
		{rest, "- builder (Builder): lowest 1, highest 1, model"}, {rest, "Fewer than three is fine"},
	} {
		if !strings.Contains(c.in, c.want) {
			t.Errorf("lacks %q in:\n%s", c.want, c.in)
		}
	}
	if strings.Contains(rest, "T-4 ") || strings.Contains(rest, "Unrelated") {
		t.Errorf("too much:\n%s", rest)
	}
}

// Three of four proposals become cards; Yes carries out a task, a setting
// and a rule; the entry names them; the next retro is given them.
func TestTheOwnersYesCarriesEachKindOut(t *testing.T) {
	f, log, _ := retroRig(t, retroReply("No earlier one.", proposal(taskChange), proposal(sizeChange), proposal(ruleChange), proposal(`{"type": "task", "title": "The fourth", "text": "x"}`)))
	if _, err := f.RetroNow(); err != nil {
		t.Fatal(err)
	}
	e := retroEntries(t, f, 1)[0]
	cards := retroCards(f)
	if len(cards) != 3 {
		t.Fatalf("%d cards", len(cards))
	}
	for _, want := range []string{"1. File the task “Merging: waiting merges share a check” in the Backlog (card " + cards[0].ID + ")", "2. Let Builder run 1 to 3 copies", "3. Give Builder the rule",
		"Should move: median time in Merging, under 8 min.", "1 more was dropped", "The last retro's proposals: No earlier one."} {
		if !strings.Contains(e.Why, want) {
			t.Errorf("the entry lacks %q:\n%s", want, e.Why)
		}
	}
	if strings.Contains(e.Title+e.Why, "The fourth") || !strings.HasPrefix(e.Title, "Retro 1: file the task") {
		t.Errorf("entry %+v", e)
	}
	waitFor(t, "the activity", func() bool { return said(f, "Retro 1: 3 proposals wait on you") })
	if ev := cards[0].Evidence; len(ev) != 3 || !strings.Contains(ev[0], "Merging holds tasks 16 min.") || !strings.Contains(ev[1], "```sh\ngo test\n```") || !strings.Contains(ev[2], "under 8 min") {
		t.Fatalf("evidence %q", ev)
	}
	if ev := cards[1].Evidence[1]; !strings.Contains(ev, "at least 1 and at most 3 copies (now 1 and 1)") {
		t.Fatalf("evidence %q", ev)
	}
	if err := f.Answer(cards[0].ID, "other", "something else"); err == nil || !strings.Contains(err.Error(), "Yes or No") {
		t.Fatalf("Other: %v", err)
	}
	for _, c := range cards {
		if err := f.Answer(c.ID, "yes", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Answer(cards[0].ID, "yes", ""); err == nil {
		t.Fatal("a second Yes was taken")
	}
	task := item(t, f, "T-1")
	if task.Lane != LaneBacklog || task.Title != "Merging: waiting merges share a check" || !strings.Contains(task.Run.Request, "Check them together.") {
		t.Fatalf("task %s %q %q", task.Lane, task.Title, task.Run.Request)
	}
	if w := f.Def().Workers["builder"]; w.Lowest != 1 || w.Highest != 3 {
		t.Fatalf("builder %d-%d", w.Lowest, w.Highest)
	}
	if got := rulesOf(f, "builder"); got != "- A changed behaviour has a test." || len(f.Notes("builder")) != 0 {
		t.Fatalf("rules %q", got)
	}
	if _, d := f.findDecision(cards[0].ID); d.By != "you" || !strings.Contains(d.Result, "Created T-1") {
		t.Fatalf("card %+v", d)
	}
	if len(retroCards(f)) != 0 || len(f.Summary().Waiting) != 0 {
		t.Fatal("a card still waits")
	}
	if _, err := f.RetroNow(); err != nil {
		t.Fatal(err)
	}
	retroEntries(t, f, 2)
	if p := promptsMarked(t, log, "· retro]"); len(p) != 2 || !strings.Contains(p[1], "Let Builder run 1 to 3 copies. The figures showed: Merging holds tasks 16 min. Should move: median time in Merging, under 8 min. Answer: the owner said Yes") {
		t.Fatalf("the second prompt: %q", p)
	}
}

// The model and the check command are settings too. A Yes that does not
// work leaves the card open and says why.
func TestModelAndCheckAndAYesThatFails(t *testing.T) {
	f, _, _ := retroRig(t, retroReply("",
		proposal(`{"type": "setting", "setting": "model", "role": "builder", "model": "fake/other"}`),
		proposal(`{"type": "setting", "setting": "check", "command": "go vet ./...\ngo test ./..."}`),
		proposal(ruleChange)))
	f.RetroNow()
	retroEntries(t, f, 1)
	cards := retroCards(f)
	if !strings.Contains(cards[1].Evidence[1], "go vet ./...\ngo test ./...\nNow: none") {
		t.Fatalf("evidence %q", cards[1].Evidence[1])
	}
	for _, c := range cards[:2] {
		if err := f.Answer(c.ID, "yes", ""); err != nil {
			t.Fatal(err)
		}
	}
	f.mu.Lock()
	model := f.roleModel("builder")
	f.mu.Unlock()
	if model != "fake/other" || f.Config().Check != "go vet ./...\ngo test ./..." {
		t.Fatalf("model %s, check %q", model, f.Config().Check)
	}
	// The member's prompt cannot be read: the rule cannot be kept.
	prompt := f.workerPath("builder")
	if err := os.Rename(prompt, prompt+".away"); err != nil {
		t.Fatal(err)
	}
	if err := f.Answer(cards[2].ID, "yes", ""); err == nil || !strings.HasSuffix(err.Error(), "The card stays open.") {
		t.Fatalf("a rule that could not be kept: %v", err)
	}
	if open := retroCards(f); len(open) != 1 || open[0].ID != cards[2].ID {
		t.Fatalf("open %+v", open)
	}
	if err := os.Rename(prompt+".away", prompt); err != nil {
		t.Fatal(err)
	}
	if err := f.Answer(cards[2].ID, "yes", ""); err != nil {
		t.Fatalf("again: %v", err)
	}
}

// No changes nothing; it goes into the decisions log with the reason, and
// the next retro is told.
func TestTheOwnersNoIsRememberedWithItsReason(t *testing.T) {
	f, log, _ := retroRig(t, retroReply("", proposal(sizeChange)))
	f.RetroNow()
	retroEntries(t, f, 1)
	card := retroCards(f)[0]
	if err := f.Answer(card.ID, "no", "One Builder is enough."); err != nil {
		t.Fatal(err)
	}
	p, _ := f.logSearch(LogQuery{Kind: "decision"})
	if len(p.Entries) != 1 || p.Entries[0].Title != "No to a retro proposal: let Builder run 1 to 3 copies" || p.Entries[0].By != "owner" || !strings.Contains(p.Entries[0].Why, "The owner's reason: One Builder is enough.") {
		t.Fatalf("log %+v", p.Entries)
	}
	if w := f.Def().Workers["builder"]; w.Highest != 1 {
		t.Fatal("No changed the team")
	}
	f.RetroNow()
	es := retroEntries(t, f, 2)
	if !strings.Contains(es[0].Why, "The Lead did not say whether their figures moved.") {
		t.Fatalf("entry %q", es[0].Why)
	}
	pr := promptsMarked(t, log, "· retro]")[1]
	for _, want := range []string{"Answer: the owner said No: One Builder is enough.", "- let Builder run 1 to 3 copies (" + p.Entries[0].ID + "): The owner's reason: One Builder is enough."} {
		if !strings.Contains(pr, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, pr)
		}
	}
}

// An answer rig-roll cannot read makes no card and says so; the last
// proposals and the period stay for the next retro.
func TestAnUnreadableRetroMakesNoCard(t *testing.T) {
	f, _, _ := retroRig(t, "I propose to be faster.")
	last := []retroProposal{{Shows: "x", Figure: "y", Change: retroChange{Type: "setting", Setting: "check", Command: "true"}}}
	f.mu.Lock()
	f.st.Retro.Last, f.st.Retro.At = last, "2026-12-20T00:00:00Z"
	f.mu.Unlock()
	f.RetroNow()
	e := retroEntries(t, f, 1)[0]
	if e.Title != "Retro 1: the Lead's answer could not be read" {
		t.Fatalf("entry %+v", e)
	}
	waitFor(t, "the activity", func() bool { return said(f, "could not be read, so it made no card: it has no json block.") })
	if r := retroState(f); len(retroCards(f)) != 0 || r.N != 1 || r.At != "2026-12-20T00:00:00Z" || len(r.Last) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestReadingARetrosAnswer(t *testing.T) {
	f, _, _ := retroRig(t, "")
	read := func(reply string) (int, error) {
		a, err := parseRetro(reply)
		if err != nil {
			return 0, err
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		for i := range a.Proposals {
			if err := f.checkProposal(&a.Proposals[i]); err != nil {
				return 0, err
			}
		}
		return len(a.Proposals), nil
	}
	if n, err := read(retroReply("fine")); n != 0 || err != nil {
		t.Errorf("no proposal: %d %v", n, err)
	}
	if n, err := read(retroReply("fine", proposal(taskChange), proposal(ruleChange))); n != 2 || err != nil {
		t.Errorf("two: %d %v", n, err)
	}
	for reply, want := range map[string]string{
		"":                              "no json block",
		"```json\n{\"proposals\": [":    "does not parse",
		"```json\n{\"last\": \"x\"}```": "no list of proposals",
		retroReply("", `{"change": `+taskChange+`, "figure": "y"}`):                                                           "what the figures show",
		retroReply("", `{"shows": "x", "change": `+taskChange+`}`):                                                            "the figure that should move",
		retroReply("", proposal(`{"type": "task", "title": "x"}`)):                                                            "a title and a text",
		retroReply("", proposal(`{"type": "setting", "setting": "team_size", "role": "nobody", "lowest": 1, "highest": 2}`)):  `no seat "nobody"`,
		retroReply("", proposal(`{"type": "setting", "setting": "team_size", "role": "lead", "lowest": 1, "highest": 2}`)):    "exactly one",
		retroReply("", proposal(`{"type": "setting", "setting": "team_size", "role": "builder", "highest": 2}`)):              "lowest and highest",
		retroReply("", proposal(`{"type": "setting", "setting": "team_size", "role": "builder", "lowest": 3, "highest": 2}`)): "highest must be at least lowest",
		retroReply("", proposal(`{"type": "setting", "setting": "model", "role": "builder", "model": "fast"}`)):               "provider/id",
		retroReply("", proposal(`{"type": "setting", "setting": "check"}`)):                                                   "empty",
		retroReply("", proposal(`{"type": "setting", "setting": "spendLimit"}`)):                                              "not a task, a setting",
		retroReply("", proposal(`{"type": "rule", "member": "builder"}`)):                                                     "needs a text",
	} {
		if _, err := read(reply); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", reply, err, want)
		}
	}
}

// One proposal that cannot be read does not take the others with it.
func TestOneBadProposalLeavesTheOthers(t *testing.T) {
	f, _, _ := retroRig(t, retroReply("", proposal(`{"type": "magic"}`), proposal(ruleChange)))
	f.RetroNow()
	e := retroEntries(t, f, 1)[0]
	if len(retroCards(f)) != 1 || !strings.Contains(e.Why, "Could not be read, so no card: proposal 1:") {
		t.Fatalf("%d cards, %q", len(retroCards(f)), e.Why)
	}
}

// In auto mode too the card waits on the owner: it is not held for the
// Lead, who can neither answer it, pass it, nor close its item.
func TestTheLeadCannotAnswerARetroCardInAutoMode(t *testing.T) {
	f, _, _ := retroRig(t, retroReply("", proposal(taskChange)))
	setAuto(t, f, true)
	f.PatchConfig(ConfigPatch{LeadFree: map[string]bool{ActMoney: true, ActLinks: true, ActMerge: true}})
	f.RetroNow()
	retroEntries(t, f, 1)
	card := retroCards(f)[0]
	if card.To != "" {
		t.Fatalf("held for %q", card.To)
	}
	w := f.Summary().Waiting
	if len(w) != 1 || w[0].Kind != "Retro proposal" || w[0].Decision != card.ID {
		t.Fatalf("waiting %+v", w)
	}
	for _, a := range []string{"yes", "no", "other"} {
		if _, err := f.CardAnswer("lead", card.ID, a, "mine"); err == nil || !strings.Contains(err.Error(), "Only the owner answers it") {
			t.Errorf("card_answer %s: %v", a, err)
		}
		if _, err := f.LeadAnswer(card.ID, a, "mine", true); err == nil || !strings.Contains(err.Error(), "Only the owner answers it") {
			t.Errorf("team_card %s: %v", a, err)
		}
	}
	if out, err := f.LeadPass(card.ID, "x"); err != nil || !strings.Contains(out, "waits on the owner already") {
		t.Errorf("pass: %q %v", out, err)
	}
	if _, err := f.UpdateItem("lead", w[0].Item, "done", ""); err == nil {
		t.Error("item_update hid the card")
	}
	if err := f.SetItemStateBy(w[0].Item, "done", "the Lead", "tidy"); err == nil {
		t.Error("team_task close hid the card")
	}
	f.mu.Lock()
	list := strings.Join(f.cardsList(), "\n")
	f.mu.Unlock()
	if !strings.Contains(list, "only the owner answers it") {
		t.Errorf("task_list: %s", list)
	}
	if _, err := f.logAdd("lead", LogIn{Kind: "retro", Title: "mine"}); err == nil {
		t.Error("the Lead wrote a retro entry")
	}
	if len(retroCards(f)) != 1 {
		t.Fatal("the card is gone")
	}
}
