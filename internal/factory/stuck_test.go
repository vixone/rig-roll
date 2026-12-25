package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// stage puts items into a factory, then restarts it: what rig-roll finds
// on start.
func stage(t *testing.T, dir string, f *Factory, items ...*Item) *Factory {
	t.Helper()
	f.mu.Lock()
	for _, it := range items {
		if it.Created == "" {
			it.Created = now()
		}
		f.items[it.ID] = it
		f.saveItem(it)
	}
	f.st.Counters["T"] = 20
	f.saveState()
	f.mu.Unlock()
	f.Close()
	return open(t, dir)
}

func conv(id, state, summary string, r *Run) *Item {
	if r != nil && r.Visits == nil {
		r.Visits = map[string]int{}
	}
	return &Item{ID: id, Kind: "conversation", Member: "lead", Title: "Task " + id, State: state, Summary: summary, Run: r}
}

func taken(f *Factory, id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inLine(f.items[id]) || f.isActive(id)
}

// Every way a task came to be open and out of line before lanes were the
// one store. The lane settles each when the team opens: a finished run is
// done, a closed or stopped one is Stopped with its Continue, one whose card
// went goes on. Only a task with no run is stuck. The Lead's task_list shows
// the same as the page, cards included.
func TestAnOpenTaskIsWhereItsLaneSays(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	g := stage(t, dir, f,
		// The old Reopen: a finished task set open, never put in line.
		conv("T-1", "open", "Reopened by you.", &Run{Step: "done"}),
		// Its card went, and the run never went on.
		conv("T-2", "waiting", "Old question?", &Run{Step: "start", Paused: "decision"}),
		// Closed part way, then set open.
		conv("T-3", "open", "Reopened by you.", &Run{Step: "work", Stage: "build", Paused: "closed"}),
		// Stopped at a stage: it keeps its Continue.
		conv("T-4", "open", "Stopped at build. Press Continue to go on.", &Run{Step: "work", Stage: "build", Paused: "stopped"}),
		// Waiting, with no card left.
		conv("T-5", "waiting", "Merge?", &Run{Step: "done"}),
		// Nothing to run at all.
		conv("T-6", "open", "Reopened by you.", nil),
	)
	for _, id := range []string{"T-1", "T-5"} {
		if it := item(t, g, id); it.Stuck || it.State != "done" || it.Lane != LaneDone {
			t.Fatalf("%s: stuck %v state %q lane %q", id, it.Stuck, it.State, it.Lane)
		}
	}
	if it := item(t, g, "T-2"); it.Stuck || it.Run.Paused == "decision" || it.State == "waiting" {
		t.Fatalf("T-2 was not put back in line: %+v %+v", it, it.Run)
	}
	for _, id := range []string{"T-3", "T-4"} {
		if it := item(t, g, id); it.Stuck || it.Lane != LaneStopped || it.State != "open" || it.Run.Paused != "stopped" {
			t.Fatalf("%s: stuck %v state %q lane %q paused %q", id, it.Stuck, it.State, it.Lane, it.Run.Paused)
		}
	}
	if err := g.SetItemState("T-4", "open"); err == nil || err.Error() != "T-4 is open already." {
		t.Fatalf("Reopen on an open task: %v", err)
	}
	var stuck []string
	for _, s := range g.Items() {
		if s.Stuck {
			stuck = append(stuck, s.ID)
		}
	}
	if got := strings.Join(stuck, " "); got != "T-6" {
		t.Fatalf("the list marks %q stuck", got)
	}
	list := g.QueueList()
	for _, want := range []string{
		"Open, not in line:",
		`- T-3 "Task T-3" (stopped: needs the owner's Continue)`,
		`- T-6 "Task T-6" (stuck: nothing will run it. Close it with task_stop, or tell the owner to press Run it)`,
		"Open cards:",
		`on C-1 "Builder2 and Builder": Builder2 is never given work.`,
		"(waits on the owner; you may answer it with team_card)",
	} {
		if !strings.Contains(list, want) {
			t.Fatalf("task_list has no %q:\n%s", want, list)
		}
	}
	// Run it: a finished run sits in Done, which is final (T-100); one
	// with nothing to run says so.
	if err := g.Continue("T-1"); err == nil || err.Error() != "T-1 is done. File a new task for more work." {
		t.Fatalf("Run it on a finished run: %v", err)
	}
	if err := g.Continue("T-6"); err == nil || err.Error() != "T-6 has nothing to run. Close it." {
		t.Fatalf("Run it with no run: %v", err)
	}
	if err := g.SetItemState("T-6", "open"); err == nil || err.Error() != "T-6 has nothing to run. Close it." {
		t.Fatalf("Reopen with no run: %v", err)
	}
	// The Lead closes a stuck task, with its reason; others cannot.
	if _, err := g.StopTask("builder", "T-6", ""); err == nil {
		t.Fatal("a builder closed a task")
	}
	if _, err := g.StopTask("lead", "T-6", "an old one, done in T-28"); err != nil {
		t.Fatal(err)
	}
	if it := item(t, g, "T-6"); it.State != "done" || it.Ended != EndClosed || it.Summary != "Closed by the Lead: an old one, done in T-28." || !hasBlock(it, "Nothing was merged.") {
		t.Fatalf("T-6 after the Lead's close: %+v", it)
	}
	if _, err := g.StopTask("lead", "T-6", ""); err == nil || err.Error() != "T-6 is already finished." {
		t.Fatalf("closing it again: %v", err)
	}
}

// With nothing open, task_list still says so in words, and the cards on the
// owner are told to the Lead once, in its next turn.
func TestTheLeadIsToldOfCardsOnTheOwnerOnce(t *testing.T) {
	dir := builder2Team(t)
	log := pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	first, second := f.leadCardsLine(), f.leadCardsLine()
	f.st.Told = nil
	f.mu.Unlock()
	if first != `Waiting on the owner, not on you: C-1 "Builder2 and Builder" (D-1). Until the owner answers, do not say that nothing is waiting.` || second != "" {
		t.Fatalf("lines %q then %q", first, second)
	}
	f.Say("lead", "Hello", "")
	waitFor(t, "the Lead's first turn", func() bool { return len(sentTo(t, log, "Hello")) > 0 })
	f.Say("lead", "Again", "")
	waitFor(t, "the Lead's second turn", func() bool { return len(sentTo(t, log, "Again")) > 0 })
	if n := len(sentTo(t, log, "Waiting on the owner, not on you: C-1")); n != 1 {
		t.Fatalf("the card was told %d times", n)
	}
}

func TestTaskListSaysWhenNothingWaits(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	if got := f.QueueList(); got != "Running: nothing.\nNo tasks are waiting in line.\nNo task is stuck and no card is waiting.\nTeam: Builder ×1 (1 to 1). Scaling is on." {
		t.Fatalf("list %q", got)
	}
}

// Reopen on a finished task is refused, however it ended: Done is final
// and more work is a new task (T-100). The page tells how each one ended.
func TestReopenLeavesAFinishedTaskDone(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: "Make beta", Reply: "Built beta.", Write: &pitest.Write{Path: "beta.txt", Text: "beta\n"}},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Answer(mergeCard(t, f, "T-1").ID, "yes", "")
	waitFor(t, "T-1 merged", func() bool { it := item(t, f, "T-1"); return it.State == "done" && it.Result != nil })
	f.Say("lead", "Make beta", "")
	f.Answer(mergeCard(t, f, "T-2").ID, "no", "")
	waitFor(t, "T-2 not merged", func() bool { it := item(t, f, "T-2"); return it.State == "done" && it.Result != nil })
	want := map[string]string{"T-1": EndMerged, "T-2": EndNotMerged}
	for id, end := range want {
		it := item(t, f, id)
		if it.Ended != end {
			t.Fatalf("%s ended %q, want %q (%s)", id, it.Ended, end, it.Summary)
		}
		if r := it.Result; r == nil || r.Merged != (end == EndMerged) {
			t.Fatalf("%s result %+v", id, r)
		}
	}
	for _, id := range []string{"T-1", "T-2"} {
		if err := f.SetItemState(id, "open"); err == nil || err.Error() != id+" is done. File a new task for more work." {
			t.Fatalf("%s Reopen: %v", id, err)
		}
		if it := item(t, f, id); it.State != "done" || it.Lane != LaneDone || taken(f, id) {
			t.Fatalf("%s after Reopen: %+v %+v", id, it, it.Run)
		}
	}
}

func TestATaskThatBuiltNothingSaysSo(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Nothing to do."})
	f := open(t, dir)
	f.Say("lead", "Make nothing", "")
	waitFor(t, "T-1 done", func() bool { return item(t, f, "T-1").State == "done" })
	if it := item(t, f, "T-1"); it.Ended != EndNothingBuilt {
		t.Fatalf("ended %q", it.Ended)
	}
	if err := f.SetItemState("T-1", "open"); err == nil || err.Error() != "T-1 is done. File a new task for more work." {
		t.Fatalf("Reopen: %v", err)
	}
}

// Tasks saved before Item.Ended get it from what they say.
func TestOldTasksGetHowTheyEnded(t *testing.T) {
	cases := []struct {
		it   *Item
		want string
	}{
		{conv("T-1", "done", "Merged into main.", &Run{Step: "done"}), EndMerged},
		{conv("T-2", "done", "Merge refused; the branch x is kept.", &Run{Step: "done"}), EndRefused},
		{conv("T-3", "done", notMerged, &Run{Step: "done"}), EndNotMerged},
		{conv("T-4", "done", "Stopped by you.", &Run{Step: "work", Paused: "stopped"}), EndStopped},
		{conv("T-5", "done", "Closed by you.", &Run{Step: "done"}), EndClosed},
		{&Item{ID: "T-6", Kind: "conversation", State: "done", Summary: "Added it.", Run: &Run{Step: "done"}, Blocks: []Block{{Who: "rig-roll", Text: noCommits}}}, EndNothingBuilt},
		{conv("T-7", "done", "Added it.", &Run{Step: "done"}), ""},
		{conv("T-8", "open", "Merged into main.", &Run{Step: "done"}), ""},
	}
	for _, c := range cases {
		if got := endedOf(c.it); got != c.want {
			t.Errorf("%s: %q, want %q", c.it.ID, got, c.want)
		}
	}
}

// When a task starts, the tasks behind it get their new place in line.
func TestTheLineTagsFollowTheQueue(t *testing.T) {
	f := &Factory{items: map[string]*Item{}, shut: false}
	f.log.init()
	f.dir = t.TempDir()
	for _, id := range []string{"T-1", "T-2", "T-3"} {
		f.items[id] = conv(id, "open", "Queued.", &Run{Step: "start"})
	}
	lineUp(f, nil, "T-1", "T-2", "T-3")
	f.saveState()
	seq := int64(0)
	if es := f.Since(0); len(es) > 0 {
		seq = es[len(es)-1].Seq
	}
	f.active = []string{"T-1"}
	f.saveState()
	got := map[string]int{}
	for _, e := range f.Since(seq) {
		if e.Kind == "item" && e.Item != nil {
			got[e.Item.ID] = e.Item.Queue
		}
	}
	if len(got) != 3 || got["T-1"] != 0 || got["T-2"] != 1 || got["T-3"] != 2 {
		t.Fatalf("item events %v", got)
	}
}

// A Yes on a fold card is recorded only once the change worked: a change
// that failed leaves the card open, to be answered again.
func TestAFailedFoldLeavesTheCardOpen(t *testing.T) {
	dir := builder2Team(t)
	f := open(t, dir)
	it, d := foldCard(t, f)
	retired := filepath.Join(dir, ".rig-roll", "retired", "builder2")
	os.MkdirAll(retired, 0o755)
	err := f.Answer(d.ID, "yes", "")
	if err == nil || !strings.Contains(err.Error(), "could not be made a copy of Builder") || !strings.Contains(err.Error(), "The card stays open.") {
		t.Fatalf("answer: %v", err)
	}
	c := item(t, f, it.ID)
	if p := pending(c); p == nil || p.ID != d.ID || p.Used || c.State != "waiting" || !hasBlock(c, "answer it again once that is put right") {
		t.Fatalf("after a failed fold: %+v", c)
	}
	f.mu.Lock()
	asked := f.st.Folds["builder2"]
	f.mu.Unlock()
	if asked != "asked" {
		t.Fatalf("folds %q", asked)
	}
	if f.Member("builder2") == nil {
		t.Fatal("Builder2 went")
	}
	os.RemoveAll(retired)
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if c := item(t, f, it.ID); pending(c) != nil || c.State != "done" || !hasBlock(c, "Builder2 became a second copy of Builder.") {
		t.Fatalf("after the second Yes: %+v", c)
	}
}

// A bad field changes nothing, not even the name.
func TestABadSettingChangesNothing(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{Name: ptr("New name"), TeamCap: ptr(0)}); err == nil {
		t.Fatal("a team cap of 0 was taken")
	}
	if err := f.PatchConfig(ConfigPatch{Name: ptr("New name"), HandoverAt: ptr(-1)}); err == nil {
		t.Fatal("a handover limit below 0 was taken")
	}
	if f.Name != "Test" {
		t.Fatalf("the name changed to %q", f.Name)
	}
}

// A copy cannot message itself through its own role: the copy on the task
// is the sender.
func TestACopyCannotMessageItself(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:2")
	slowBuild(t, 1500)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "a builder on T-1", func() bool {
		for _, task := range f.BusyWith() {
			if task == "T-1" {
				return true
			}
		}
		return false
	})
	var me string
	for c, task := range f.BusyWith() {
		if task == "T-1" {
			me = c
		}
	}
	m := f.Member(me) // never f.Member (f.mu) while holding m.mu: the scaling loop takes them the other way
	m.mu.Lock()
	m.current = "T-1"
	m.mu.Unlock()
	if _, err := f.MessageMember(me, "builder", "Hello, me", "T-1"); err == nil || err.Error() != "That is you." {
		t.Fatalf("to itself: %v", err)
	}
	// About no task, the other copy takes it.
	f.Member(me).mu.Lock()
	f.Member(me).current = ""
	f.Member(me).mu.Unlock()
	got, err := f.MessageMember(me, "builder", "Hello, other", "")
	if err != nil || got != "Delivered to Builder." {
		t.Fatalf("to the other copy: %q %v", got, err)
	}
}

// The team line keeps a role's name as written; a size change of a copy
// with an open question of its own does not stop it.
func TestTheTeamLineKeepsNames(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	f.scaleNote("builder", "Builder is back to rig-roll decides, by you.")
	f.scaleNote("builder", "Started Builder-1: 1 stage waiting for Builder.")
	line := f.teamLine(0)
	f.st.ScaleLog = f.st.ScaleLog[:len(f.st.ScaleLog)-1]
	two := f.teamLine(0)
	f.mu.Unlock()
	if line != "Team: Builder ×1 (1 to 1; started Builder-1: 1 stage waiting). Scaling is on." {
		t.Fatalf("line %q", line)
	}
	if two != "Team: Builder ×1 (1 to 1; Builder is back to rig-roll decides, by you). Scaling is on." {
		t.Fatalf("line %q", two)
	}
}

func TestAScaleStopSparesACopyWithAnOpenQuestion(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	m := f.Member("builder-1")
	if m == nil {
		t.Fatal("no builder-1")
	}
	old := scalePass
	t.Cleanup(func() { scalePass = old })
	f.mu.Lock()
	it := conv("T-9", "waiting", "?", &Run{Step: "work", Stage: "build"})
	it.Decisions = []*Decision{{ID: "D-9", Kind: "ask", From: "builder", Question: "Which way?"}}
	f.items["T-9"] = it
	f.active = append(f.active, "T-9")
	m.mu.Lock()
	m.current = "T-9"
	m.mu.Unlock()
	scalePass = func(in ScaleInput) ScaleOutput {
		return ScaleOutput{Stops: []ScaleStop{{Role: "builder", Copy: "builder-1", Reason: "Stopped Builder-1: idle."}}}
	}
	f.mu.Unlock()
	f.scaleOnce()
	if got := copiesOf(f, "builder"); got != "builder-1" {
		t.Fatalf("a copy with an open question was stopped: %q", got)
	}
	f.mu.Lock()
	f.active = nil
	f.mu.Unlock()
}

// A saved Lead turn whose task now goes on at another step would wait for
// ever: it is dropped on start.
func TestALeadTurnAtAnotherStepIsDropped(t *testing.T) {
	f := &Factory{items: map[string]*Item{}}
	f.items["T-1"] = conv("T-1", "open", "", &Run{Step: "work", Stage: "build"})
	f.items["T-2"] = conv("T-2", "open", "", &Run{Step: "route"})
	f.items["T-1"].Lane, f.items["T-2"].Lane = LaneBuilding, LaneLead
	f.st.LeadQueue = []*LeadTurn{
		{ID: "L-1", Task: "T-1", Kind: "route"},
		{ID: "L-2", Task: "T-2", Kind: "route"},
		{ID: "L-3", Task: "T-1", Kind: "stage"},
		{ID: "L-4", Task: "T-1", Kind: "note"},
	}
	f.dropOrphanTurns()
	var ids []string
	for _, t := range f.st.LeadQueue {
		ids = append(ids, t.ID)
	}
	if got := strings.Join(ids, " "); got != "L-2 L-3 L-4" {
		t.Fatalf("kept %s", got)
	}
}

// T-124: in auto mode a card the Lead may answer is the Lead's to settle,
// so the line at the start of its turn leaves it out; with auto mode off
// the same card waits on the owner and is named.
func TestTheCardsLineLeavesOutACardTheLeadMayAnswer(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	_, card := cardTask(t, f, "Add a file") // raised with auto mode off: on the owner
	autoOn(t, f)
	f.mu.Lock()
	line := f.leadCardsLine()
	f.mu.Unlock()
	if line != "" {
		t.Fatalf("auto on: the line names a card the Lead may answer: %q", line)
	}
	off := false
	f.PatchConfig(ConfigPatch{Auto: &off})
	f.mu.Lock()
	line = f.leadCardsLine()
	f.mu.Unlock()
	if !strings.Contains(line, card) {
		t.Fatalf("auto off: the line %q does not name %s", line, card)
	}
}

// The Lead's prompt in auto mode and its worker file say, in one
// sentence, that a card which reaches it is its to settle, and that it
// hands a card on only with a reason.
func TestTheLeadIsToldACardIsItsToSettle(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	autoOn(t, f)
	f.mu.Lock()
	lead, builder := f.composePrompt(f.member("lead"), f.work), f.composePrompt(f.member("builder"), f.work)
	f.mu.Unlock()
	if !strings.Contains(lead, CardSettleRule) || strings.Contains(builder, CardSettleRule) {
		t.Fatalf("the rule is in the Lead's prompt %v, in the Builder's %v", strings.Contains(lead, CardSettleRule), strings.Contains(builder, CardSettleRule))
	}
	for _, w := range []string{"yours to settle", "only with a reason"} {
		if !strings.Contains(CardSettleRule, w) {
			t.Errorf("the rule lacks %q", w)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "factory", "workers", "lead", "worker.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), CardSettleRule) {
		t.Error("factory/workers/lead/worker.md lacks the rule")
	}
}
