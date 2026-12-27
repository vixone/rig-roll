package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

// sentTo lists the sessions a text was given to, as prompt or steer, in the
// fake Pi's log (each line starts with the session id). Words Pi refused are
// not given: rig-roll sends them again (a steer at the end of a turn).
func sentTo(t *testing.T, log, text string) []string {
	t.Helper()
	refused := map[string]int{}
	for _, id := range listedIn(log+".refused", text) {
		refused[id]++
	}
	var out []string
	for _, id := range listedIn(log, text) {
		if refused[id] > 0 {
			refused[id]--
			continue
		}
		out = append(out, id)
	}
	return out
}

// listedIn lists the sessions of the prompts and steers in a log that hold text.
func listedIn(log, text string) []string {
	b, _ := os.ReadFile(log)
	var out []string
	for line := range strings.SplitSeq(string(b), "\n") {
		id, cmd, _ := strings.Cut(line, " ")
		if (strings.Contains(cmd, `"type":"prompt"`) || strings.Contains(cmd, `"type":"steer"`)) && strings.Contains(cmd, text) {
			out = append(out, id)
		}
	}
	return out
}

func roleInfo(t *testing.T, f *Factory, name string) MemberInfo {
	t.Helper()
	for _, m := range f.Members() {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("no role %s", name)
	return MemberInfo{}
}

func copyNames(info MemberInfo) string {
	var out []string
	for _, c := range info.Copies {
		out = append(out, c.Name)
	}
	return strings.Join(out, " ")
}

// An older team: workers with no scale. It loads as roles of one copy each
// and runs on in its saved sessions.
func TestAnOldTeamAndStateLoadAndRun(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	old := map[string]any{
		"format": OldestFormat,
		"members": map[string]any{
			"lead":    map[string]any{"worker": "lead", "displayName": "", "cost": 0.5},
			"builder": map[string]any{"worker": "builder", "displayName": "", "cost": 0.25},
		},
		"sessions": map[string]any{
			"test-lead":        map[string]any{"id": "test-lead.2", "fresh": 2, "handover": "Where the Lead was."},
			"test-builder-T-9": map[string]any{"id": "test-builder-T-9", "work": "tasks/T-9"},
		},
		"config": map[string]any{}, "counters": map[string]any{}, "spend": map[string]any{},
	}
	if err := store.WriteJSON(filepath.Join(dir, ".rig-roll", "state.json"), old); err != nil {
		t.Fatal(err)
	}
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "understand"`, Reply: "Plan: add a file."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := openUnswept(t, dir) // T-9 is not there: a sweep would take its session
	for _, name := range []string{"lead", "analyst", "builder"} {
		info := roleInfo(t, f, name)
		if info.Lowest != 1 || info.Highest != 1 || len(info.Copies) != 1 {
			t.Fatalf("%s: %+v", name, info)
		}
	}
	if got := copyNames(roleInfo(t, f, "builder")); got != "builder-1" {
		t.Fatalf("builder's copies %q", got)
	}
	if got := copyNames(roleInfo(t, f, "lead")); got != "lead" {
		t.Fatalf("the Lead's copy %q", got)
	}
	f.mu.Lock()
	lead, task := f.st.Sessions["test-lead"], f.st.Sessions["test-builder-T-9"]
	cost := f.st.Members["builder"].Cost
	f.mu.Unlock()
	if lead == nil || lead.ID != "test-lead.2" || lead.Fresh != 2 || lead.Handover != "Where the Lead was." {
		t.Fatalf("the Lead's session %+v", lead)
	}
	if task == nil || task.Work != "tasks/T-9" || cost != 0.25 {
		t.Fatalf("the builder's session %+v, cost %v", task, cost)
	}
	f.Say("lead", "Add a file", "")
	cardShown(t, f, "T-1", "merge")
	// The Lead goes on in its own session, fresh start and all.
	if got := sentTo(t, log, "Write a short report"); len(got) != 1 || got[0] != "test-lead.2" {
		t.Fatalf("the report went to %v", got)
	}
	if got := sentTo(t, log, `Stage \"build\"`); len(got) != 1 || got[0] != "test-builder-T-1" {
		t.Fatalf("the build went to %v", got)
	}
}

// A role at lowest 2 starts with two copies; a restart brings back the same
// roles and counts.
func TestARestartKeepsTheRolesAndTheirCounts(t *testing.T) {
	dir := project(t, buildReview, "builder:implement:2:3", "reviewer:review")
	pitest.Use(t)
	f := open(t, dir)
	want := map[string]string{"lead": "lead", "builder": "builder-1 builder-2", "reviewer": "reviewer-1"}
	check := func(f *Factory) {
		t.Helper()
		for name, copies := range want {
			if got := copyNames(roleInfo(t, f, name)); got != copies {
				t.Fatalf("%s's copies %q, want %q", name, got, copies)
			}
		}
		if b := roleInfo(t, f, "builder"); b.Lowest != 2 || b.Highest != 3 {
			t.Fatalf("builder bounds %d..%d", b.Lowest, b.Highest)
		}
	}
	check(f)
	f.Close()
	check(open(t, dir))
}

// stopCopy takes an idle copy away as scaling does: its Pi ends, and the
// scaling pass starts a new copy where the role wants one.
func stopCopy(t *testing.T, f *Factory, name string) {
	t.Helper()
	f.mu.Lock()
	m := f.copyNamed(name)
	if m == nil || f.copyBusy(m) {
		f.mu.Unlock()
		t.Fatalf("%s cannot be stopped", name)
	}
	f.dropCopy(m)
	f.saveState()
	f.mu.Unlock()
	m.shutdown()
	f.scaleOnce()
}

// The owner's chat belongs to the role: after its copy is stopped, a new
// copy picks the same chat session up.
func TestARolesChatSurvivesACopyStopping(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	if _, err := f.Say("builder", "Remember the blue door", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the reply", func() bool { return !f.Member("builder").Busy() && len(sentTo(t, log, "blue door")) == 1 })
	first := f.Member("builder")
	stopCopy(t, f, "builder-1")
	if first.running() != nil {
		t.Fatal("the stopped copy's Pi still runs")
	}
	if f.Member("builder") == first || copyNames(roleInfo(t, f, "builder")) != "builder-1" {
		t.Fatal("no new copy took the stopped one's place")
	}
	if _, err := f.Say("builder", "What did you just do?", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the answer from the same session", func() bool {
		for _, e := range f.Since(0) {
			if e.Kind == "text" && e.Member == "builder" && strings.Contains(e.Text, "Remember the blue door") {
				return true
			}
		}
		return false
	})
	if got := sentTo(t, log, "What did you just do?"); len(got) != 1 || got[0] != "test-builder" {
		t.Fatalf("the chat went to %v", got)
	}
	f.mu.Lock()
	err := f.stoppedCopy("builder-2")
	f.mu.Unlock()
	if err == nil || err.Error() != "Builder-2 has stopped. Write to builder." {
		t.Fatalf("a copy that is not there: %v", err)
	}
}

// message_member to a role about a task reaches the copy on that task; to a
// copy that is gone, it says so; to a role whose copies are all busy, it
// waits for one.
func TestAMessageToARoleReachesTheCopyOnTheTask(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:2")
	build := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: build.File, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	f.Say("lead", "Make gamma", "")
	waitFor(t, "both copies at work", func() bool {
		return len(f.BusyWith()) == 2 && f.Member("builder-1").Busy() && f.Member("builder-2").Busy()
	})
	busy := f.BusyWith()
	out, err := f.MessageMember("lead", "builder", "Mind the beta edge case.", "T-2", false)
	if err != nil || out != "Delivered to Builder." {
		t.Fatalf("%q %v", out, err)
	}
	out, err = f.MessageMember("lead", "builder", "Gamma waits for you.", "T-3", false)
	if err != nil || out != "Queued for Builder: all copies are busy. It is given to the first that is free." {
		t.Fatalf("%q %v", out, err)
	}
	waitFor(t, "the message in T-2's session", func() bool { return len(sentTo(t, log, "Mind the beta edge case.")) == 1 })
	build.Open()
	if got := sentTo(t, log, "Mind the beta edge case."); got[0] != "test-builder-T-2" {
		t.Fatalf("it went to %v, want T-2's session", got)
	}
	var onT2 string
	for c, task := range busy {
		if task == "T-2" {
			onT2 = c
		}
	}
	waitFor(t, onT2+" answering it", func() bool {
		for _, e := range f.Since(0) {
			if e.Kind == "text" && e.Copy == onT2 && strings.Contains(e.Text, "Done: From Lead (lead) about T-2") {
				return true
			}
		}
		return false
	})
	if _, err := f.MessageMember("lead", "builder-3", "hi", "T-2", false); err == nil || err.Error() != "Builder-3 has stopped. Write to builder." {
		t.Fatalf("to a copy that is not there: %v", err)
	}
	waitFor(t, "the queued message in T-3's session", func() bool {
		got := sentTo(t, log, "Gamma waits for you.")
		return len(got) == 1 && got[0] == "test-builder-T-3"
	})
}

// A copy has just been given a task's stage but is not on the task's
// session yet (the stage puts it there a moment later): a message about the
// task given to it then goes to the task's session, not the one it was on.
func TestAMessageReachesTheTasksSessionBeforeItsStageMovesThere(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:2")
	log := pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	b1 := f.copyNamed("builder-1")
	f.putOnSession(b1, f.conversationSession("builder", "T-1"), "")
	f.busy["builder-1"] = "T-3"
	f.mu.Unlock()
	if _, err := f.deliver("builder", "T-3", "Gamma waits for you.", "", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the message given", func() bool { return len(sentTo(t, log, "Gamma waits for you.")) > 0 })
	if got := sentTo(t, log, "Gamma waits for you."); len(got) != 1 || got[0] != "test-builder-T-3" {
		t.Fatalf("it went to %v, want T-3's session", got)
	}
	f.mu.Lock()
	f.releaseMember("builder-1", "T-3")
	f.mu.Unlock()
}

// The answer to a question asked outside a stage goes to the role's session
// for the task, even when the copy that asked has stopped. (A stage waits
// for its own questions: asking_test.go.)
func TestACardAnswerReachesTheTasksSessionAfterTheAskerStopped(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 600, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the build done", func() bool {
		it := item(t, f, "T-1")
		return it.Run.Step == "merge" && f.BusyWith()["builder-1"] == "" && !f.Member("builder-1").Busy()
	})
	if _, err := f.AskOwner("builder-1", "Keep the old name?", nil, "T-1"); err != nil {
		t.Fatal(err)
	}
	var card *Decision
	for _, d := range item(t, f, "T-1").Decisions {
		if d.Kind == "ask" {
			card = d
		}
	}
	if card == nil || card.From != "builder" {
		t.Fatalf("the card %+v", card)
	}
	asker := f.Member("builder-1")
	stopCopy(t, f, "builder-1")
	if err := f.Answer(card.ID, "other", "Rename it."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the answer in T-1's session", func() bool {
		got := sentTo(t, log, "answered your question "+card.ID)
		return len(got) == 1 && got[0] == "test-builder-T-1"
	})
	if f.Member("builder-1") == asker {
		t.Fatal("the stopped copy took the answer")
	}
	if got, want := cwdOf(t, dir, "test-builder-T-1"), real(t, filepath.Join(dir, ".rig-roll", "tasks", "T-1")); got != want {
		t.Fatalf("the session ran in %s, want %s", got, want)
	}
}

// builder2Team is the owner's team as Add member left it: Builder2 beside
// Builder, which no stage names.
func builder2Team(t *testing.T) string {
	t.Helper()
	dir := project(t, buildOnly, "builder:implement", "builder2:implement")
	pitest.Use(t)
	notes := filepath.Join(dir, ".rig-roll", "notes")
	store.WriteJSON(filepath.Join(notes, "builder.json"), []Note{{ID: "N-1", Text: "Builder's own note.", At: "x"}})
	store.WriteJSON(filepath.Join(notes, "builder2.json"), []Note{{ID: "N-1", Text: "Run go vet too.", At: "y"}})
	return dir
}

func foldCard(t *testing.T, f *Factory) (*Item, *Decision) {
	t.Helper()
	for _, s := range f.Items() {
		if s.Kind == "team" {
			it := item(t, f, s.ID)
			return it, pending(it)
		}
	}
	t.Fatal("no card about Builder2")
	return nil, nil
}

func TestBuilder2BecomesASecondCopyOfBuilderOnYes(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	it, d := foldCard(t, f)
	if d == nil || d.Kind != "fold" || d.Question != "Builder2 is never given work. Make it a second copy of Builder instead?" ||
		!strings.Contains(d.Evidence[1], "Yes: Builder2 becomes a second copy of Builder: its notes join Builder's, its files move to .rig-roll/retired/builder2/, and Builder may run one more copy (up to 2).") ||
		d.Evidence[2] != "No: Builder2 stays as it is, and you are not asked again. You can still remove it later with Remove this seat in Settings, Members." {
		t.Fatalf("card %+v", d)
	}
	found := false
	for _, w := range f.Summary().Waiting {
		found = found || w.Decision == d.ID && w.Kind == "Team change"
	}
	if !found {
		t.Fatal("the card does not wait for the owner")
	}
	if _, err := f.CardAnswer("lead", d.ID, "yes", ""); err == nil {
		t.Fatal("the Lead answered the card")
	}
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "Builder2 folded", func() bool { return f.Member("builder2") == nil })
	retired := filepath.Join(dir, ".rig-roll", "retired", "builder2")
	for _, p := range []string{"worker/worker.md", "notes.json", "state.json"} {
		if _, err := os.Stat(filepath.Join(retired, p)); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	gone(t, filepath.Join(DefDir(dir), "workers", "builder2"))
	def, err := ofs.Load(DefDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	if w := def.Workers["builder"]; w.Lowest != 1 || w.Highest != 2 {
		t.Fatalf("builder %d..%d", w.Lowest, w.Highest)
	}
	if b := roleInfo(t, f, "builder"); b.Highest != 2 {
		t.Fatalf("builder's highest %d", b.Highest)
	}
	ns := f.Notes("builder")
	if len(ns) != 2 || ns[1].Text != "(from Builder2) Run go vet too." || ns[1].ID != "N-2" {
		t.Fatalf("notes %+v", ns)
	}
	waitFor(t, "the line on the card", func() bool {
		for _, b := range item(t, f, it.ID).Blocks {
			if b.Text == "Builder2 became a second copy of Builder." {
				return true
			}
		}
		return false
	})
	// Asked once: not again after a restart.
	f.Close()
	g := open(t, dir)
	for _, s := range g.Items() {
		if s.Kind == "team" && s.ID != it.ID {
			t.Fatalf("asked again: %+v", s)
		}
	}
}

func TestBuilder2StaysOnNoAndIsNotAskedAgain(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	it, d := foldCard(t, f)
	if err := f.Answer(d.ID, "no", ""); err != nil {
		t.Fatal(err)
	}
	if f.Member("builder2") == nil {
		t.Fatal("Builder2 went")
	}
	if _, err := os.Stat(filepath.Join(DefDir(dir), "workers", "builder2", "worker.md")); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, it.ID); got.State != "done" {
		t.Fatalf("the card's item %+v", got)
	}
	if ns := f.Notes("builder"); len(ns) != 1 {
		t.Fatalf("notes %+v", ns)
	}
	f.Close()
	g := open(t, dir)
	n := 0
	for _, s := range g.Items() {
		if s.Kind == "team" {
			n++
		}
	}
	if n != 1 || len(g.Summary().Waiting) != 0 {
		t.Fatalf("asked again: %d cards, waiting %+v", n, g.Summary().Waiting)
	}
}

// A copy's prompt names it as a copy and lists the roles with their bounds.
func TestACopysPromptNamesItAndTheRolesWithTheirBounds(t *testing.T) {
	dir := project(t, buildReview, "builder:implement:2:3", "reviewer:review")
	pitest.Use(t)
	f := open(t, dir)
	if _, err := f.Say("builder-2", "hello", ""); err != nil {
		t.Fatal(err)
	}
	prompt := filepath.Join(f.dir, "run", "builder-2.prompt.md")
	waitFor(t, "the prompt", func() bool { _, err := os.Stat(prompt); return err == nil })
	b, _ := os.ReadFile(prompt)
	for _, want := range []string{
		"You are Builder-2, a copy of Builder, in the factory",
		"- Builder (you): worker builder, implement, lowest 2, highest 3\n",
		"- Reviewer: worker reviewer, review, lowest 1, highest 1\n",
		"a message to one copy by its name (builder-2) reaches only that copy",
	} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("the prompt lacks %q:\n%s", want, b)
		}
	}
}
