package factory

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// mergeRig is a held team with a fake clock for the Merging lane's
// watchdog, and a repair that counts its calls.
type mergeRig struct {
	t       *testing.T
	f       *Factory
	t0      time.Time
	repairs []string
	// moves says whether a repair gets the task moving (its check runs).
	moves bool
}

func newMergeRig(t *testing.T, auto bool) *mergeRig {
	t.Helper()
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	r := &mergeRig{t: t, f: f, t0: time.Now().UTC().Truncate(time.Second)}
	f.mu.Lock()
	f.st.Config.Auto = auto
	f.mu.Unlock()
	oldNow, oldRepair := mergeNow, mergeRepair
	t.Cleanup(func() { mergeNow, mergeRepair = oldNow, oldRepair })
	mergeRepair = func(f *Factory, id string) (bool, error) {
		r.repairs = append(r.repairs, id)
		if !r.moves {
			return false, errors.New("This factory has no check command. Set one in Settings, How work runs.")
		}
		f.mu.Lock()
		f.items[id].Checking = true
		f.mu.Unlock()
		return false, nil
	}
	return r
}

// merging puts a new task in Merging, as come in at t0.
func (r *mergeRig) merging(title string) string {
	r.t.Helper()
	id := newTask(r.f, title)
	hand(r.t, r.f, id, LaneBuilding, HandMove{})
	hand(r.t, r.f, id, LaneMerging, HandMove{})
	r.f.mu.Lock()
	r.f.items[id].LaneAt = r.t0.Format(time.RFC3339)
	r.f.mu.Unlock()
	return id
}

// at runs one watchdog pass at t0 plus d.
func (r *mergeRig) at(d time.Duration) {
	mergeNow = func() time.Time { return r.t0.Add(d) }
	r.f.watchMerging()
}

// every runs a pass every 30 seconds from one time to another.
func (r *mergeRig) every(from, to time.Duration) {
	for d := from; d <= to; d += 30 * time.Second {
		r.at(d)
	}
}

func (r *mergeRig) stuck(id string) []*LeadTurn {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	var out []*LeadTurn
	for _, x := range r.f.st.LeadQueue {
		if x.Kind == "stuck" && x.Task == id {
			out = append(out, x)
		}
	}
	return out
}

func (r *mergeRig) set(id string, do func(it *Item)) {
	r.f.mu.Lock()
	do(r.f.items[id])
	r.f.mu.Unlock()
}

// openCard raises a merge card on the task, asked at t0.
// In auto mode a merge card goes to the Lead first (T-124) and leaves
// Merging; it stays there only once the Lead passed it to the owner, so
// the card here is a passed one.
func (r *mergeRig) openCard(id string) {
	r.f.mu.Lock()
	it := r.f.items[id]
	r.f.raise(it, &Decision{Kind: "merge", Question: "Merge it?", Asked: r.t0.Format(time.RFC3339),
		Passed: true, Reason: "The owner decides this one."})
	it.LaneAt = r.t0.Format(time.RFC3339)
	r.f.mu.Unlock()
}

func TestTheMergingLaneNamesItsOwnerByMode(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	acts := func() string {
		for _, l := range f.Board().Lanes {
			if l.ID == LaneMerging {
				if l.Late != 45 {
					t.Errorf("Merging's late mark is %d minutes", l.Late)
				}
				return l.Acts
			}
		}
		t.Fatal("no Merging lane")
		return ""
	}
	if a := acts(); a != "rig-roll, then you" {
		t.Fatalf("auto off: %q", a)
	}
	yes, no := true, false
	if err := f.PatchConfig(ConfigPatch{Auto: &yes}); err != nil {
		t.Fatal(err)
	}
	if a := acts(); a != "rig-roll, then the Lead" {
		t.Fatalf("auto on: %q", a)
	}
	if err := f.PatchConfig(ConfigPatch{Auto: &no}); err != nil {
		t.Fatal(err)
	}
	if a := acts(); a != "rig-roll, then you" {
		t.Fatalf("auto off again: %q", a)
	}
}

func TestARunningCheckIsLeftAloneForAnHour(t *testing.T) {
	r := newMergeRig(t, true)
	id := r.merging("Checked")
	r.set(id, func(it *Item) { it.Checking = true })
	r.every(0, time.Hour)
	if len(r.repairs) != 0 || len(r.stuck(id)) != 0 || movesHave(t, r.f, "stood in Merging") {
		t.Fatalf("repairs %v, turns %d", r.repairs, len(r.stuck(id)))
	}
}

func TestATaskBehindAMovingTaskIsLeftAlone(t *testing.T) {
	r := newMergeRig(t, true)
	a, b := r.merging("First"), r.merging("Second")
	r.f.mu.Lock()
	ita, itb := r.f.items[a], r.f.items[b]
	ita.Checking = true
	r.f.mergeAhead(ita)
	if ahead := r.f.mergeAhead(itb); ahead != a {
		r.f.mu.Unlock()
		t.Fatalf("%s waits for %q, want %s", b, ahead, a)
	}
	r.f.mu.Unlock()
	r.every(0, time.Hour)
	if len(r.repairs) != 0 || len(r.stuck(a))+len(r.stuck(b)) != 0 {
		t.Fatalf("repairs %v, turns %d %d", r.repairs, len(r.stuck(a)), len(r.stuck(b)))
	}
}

func TestOneRepairAfterTwoMinutesGetsItMovingAndNoTurn(t *testing.T) {
	r := newMergeRig(t, true)
	r.moves = true
	id := r.merging("Idle")
	r.every(0, 90*time.Second)
	if len(r.repairs) != 0 {
		t.Fatalf("repaired before 2 minutes: %v", r.repairs)
	}
	r.every(2*time.Minute, time.Hour)
	if len(r.repairs) != 1 || r.repairs[0] != id {
		t.Fatalf("repairs %v, want one of %s", r.repairs, id)
	}
	n := 0
	for _, l := range moveLines(t, r.f) {
		if l.Why == id+" stood in Merging; check started again." {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d activity lines, want 1", n)
	}
	if len(r.stuck(id)) != 0 {
		t.Fatal("a Lead turn though the repair got it moving")
	}
}

func TestAFailedRepairGivesOneStuckTurnTenMinutesLater(t *testing.T) {
	r := newMergeRig(t, true)
	id := r.merging("Broken")
	r.every(0, 2*time.Minute)
	if len(r.repairs) != 1 {
		t.Fatalf("repairs %v", r.repairs)
	}
	r.every(150*time.Second, 11*time.Minute+30*time.Second)
	if n := len(r.stuck(id)); n != 0 {
		t.Fatalf("%d turns before 10 minutes after the repair", n)
	}
	r.at(12 * time.Minute)
	turns := r.stuck(id)
	if len(turns) != 1 {
		t.Fatalf("%d stuck turns, want 1", len(turns))
	}
	p := turns[0].Prompt
	for _, want := range []string{id, "12 minutes", "Last check: none", "no check command", "team_task recheck"} {
		if !strings.Contains(p, want) {
			t.Errorf("the turn lacks %q:\n%s", want, p)
		}
	}
	r.every(12*time.Minute+30*time.Second, time.Hour)
	if n := len(r.stuck(id)); n != 1 || len(r.repairs) != 1 {
		t.Fatalf("%d turns and repairs %v after more passes", n, r.repairs)
	}
	r.set(id, func(it *Item) {
		if it.AgeTold != it.LaneAt {
			t.Errorf("AgeTold %q, LaneAt %q", it.AgeTold, it.LaneAt)
		}
	})
}

func TestAnOpenMergeCardInAutoModeGetsOneStuckTurn(t *testing.T) {
	r := newMergeRig(t, true)
	id := r.merging("Carded")
	r.openCard(id)
	if laneOfTask(r.f, id) != LaneMerging {
		t.Fatalf("the card moved it to %s", laneOfTask(r.f, id))
	}
	r.every(0, 9*time.Minute+30*time.Second)
	if n := len(r.stuck(id)); n != 0 {
		t.Fatalf("%d turns before 10 minutes", n)
	}
	r.every(10*time.Minute, time.Hour)
	turns := r.stuck(id)
	if len(turns) != 1 || len(r.repairs) != 0 {
		t.Fatalf("%d turns, repairs %v", len(turns), r.repairs)
	}
	if !strings.Contains(turns[0].Prompt, "merge card D-") {
		t.Fatalf("the turn does not name the card:\n%s", turns[0].Prompt)
	}
}

func TestASecondStayInMergingIsToldAgain(t *testing.T) {
	r := newMergeRig(t, true)
	id := r.merging("Twice")
	r.openCard(id)
	r.every(0, 15*time.Minute)
	if n := len(r.stuck(id)); n != 1 {
		t.Fatalf("%d turns in the first stay", n)
	}
	hand(t, r.f, id, LaneBuilding, HandMove{})
	hand(t, r.f, id, LaneMerging, HandMove{})
	later := r.t0.Add(time.Hour)
	r.set(id, func(it *Item) { it.LaneAt = later.Format(time.RFC3339) })
	r.openCard(id) // the card asked at t0: long past 10 minutes
	r.set(id, func(it *Item) { it.LaneAt = later.Format(time.RFC3339) })
	r.at(time.Hour + time.Minute)
	if n := len(r.stuck(id)); n != 2 {
		t.Fatalf("%d turns after the second stay, want 2", n)
	}
}

func TestWithAutoModeOffNoLeadTurn(t *testing.T) {
	r := newMergeRig(t, false)
	broken := r.merging("Broken")
	r.every(0, 2*time.Hour)
	if len(r.repairs) != 1 || r.repairs[0] != broken {
		t.Fatalf("repairs %v, want one of %s", r.repairs, broken)
	}
	carded := r.merging("Carded")
	r.openCard(carded)
	r.every(2*time.Hour, 4*time.Hour)
	if len(r.stuck(broken))+len(r.stuck(carded)) != 0 {
		t.Fatal("a Lead turn with auto mode off")
	}
	if len(r.repairs) != 1 {
		t.Fatalf("repairs %v: a task behind an open card is not repaired", r.repairs)
	}
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	if r.f.items[carded].ownerPending() == nil {
		t.Fatal("the merge card does not wait on the owner")
	}
}

func TestAPassPastTheLanesLimitTellsATaskBehindAStuckOne(t *testing.T) {
	r := newMergeRig(t, true)
	a, b := r.merging("Ahead"), r.merging("Behind")
	r.openCard(a)
	r.f.mu.Lock()
	r.f.items[a].Decisions[0].Asked = r.t0.Add(time.Hour).Format(time.RFC3339) // not yet late
	r.f.mergeAhead(r.f.items[a])
	ahead := r.f.mergeAhead(r.f.items[b])
	r.f.mu.Unlock()
	if ahead != a {
		t.Fatalf("%s waits for %q", b, ahead)
	}
	r.every(0, 44*time.Minute)
	if len(r.stuck(b)) != 0 || len(r.repairs) != 0 {
		t.Fatalf("told or repaired before 45 minutes: %v", r.repairs)
	}
	r.every(45*time.Minute, time.Hour)
	if turns := r.stuck(b); len(turns) != 1 || !strings.Contains(turns[0].Prompt, "merge of "+a) {
		t.Fatalf("turns %+v", turns)
	}
}

// The Lead's prompt and the repository's own Lead say what a stuck turn
// asks of it.
func TestTheLeadIsToldWhatAStuckTurnAsks(t *testing.T) {
	f, dir := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	want := "On a stuck turn (a task stopped moving in Merging), look at the check result and the card"
	f.mu.Lock()
	p := f.composePrompt(f.member(f.def.Foreman), dir)
	f.mu.Unlock()
	if !strings.Contains(p, want) {
		t.Fatalf("the Lead's prompt lacks the stuck sentence")
	}
	b, err := os.ReadFile("../../factory/workers/lead/worker.md")
	if err != nil || !strings.Contains(string(b), "On a `stuck` turn (a task stopped moving in Merging), look at the check result and the card") {
		t.Fatalf("factory/workers/lead/worker.md lacks the stuck sentence: %v", err)
	}
}
