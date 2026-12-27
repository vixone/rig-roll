package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A pause (T-331) holds the members, starts nothing and, at Resume, goes on
// in the same session and folder.
// A task that ends in a paused team starts no other: the next in line goes on
// saying that the work is paused.
func TestATaskThatEndsInAPauseLeavesTheNextQueued(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	build := heldBuild(t)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	if err := f.Pause("you", "", ""); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make beta", "")
	if _, err := f.StopTask("lead", "T-1", "not wanted"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "T-1 to end", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return !f.isActive("T-1") })
	if s := item(t, f, "T-2").Summary; s != pauseQueued {
		t.Fatalf("the next task says %q", s)
	}
	build.Open()
}

func TestAPauseHoldsMembersAndResumeGoesOnWhereItWas(t *testing.T) {
	dir := project(t, buildReview, "builder:implement:1:2", "reviewer:review")
	build := heldBuild(t, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right."})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.Say("lead", "Make gamma", "")
	waitFor(t, "a builder on T-2", func() bool { return f.BusyWith()["builder-2"] == "T-2" })
	if _, err := f.StopTask("lead", "T-2", "not wanted"); err != nil {
		t.Fatal(err)
	}

	if err := f.Pause("you", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := f.Hold("builder-1"); got != "wait" {
		t.Fatalf("a member's next call: %q", got)
	}
	waitFor(t, "nothing a rebuild waits for", func() bool { return len(f.Busy()) == 0 && f.DrainStages() == 0 && f.Quiet() })
	// A restart or a rebuild that is called off lets no member go.
	f.SetHold(true)
	f.SetHold(false)
	f.SetDrain(true)
	f.SetDrain(false)
	if got := f.Hold("builder-1"); got != "wait" || f.Paused() == nil {
		t.Fatalf("after a restart was called off: %q", got)
	}
	f.Say("lead", "Make beta", "")
	if s := item(t, f, "T-3").Summary; s != pauseQueued {
		t.Fatalf("a new task says %q", s)
	}
	f.mu.Lock()
	session := f.member("builder-1").sess().ID
	f.mu.Unlock()
	folder := item(t, f, "T-1").Work
	time.Sleep(1500 * time.Millisecond)

	if !f.Resume() || f.Paused() != nil {
		t.Fatal("not resumed")
	}
	if got := f.Hold("builder-1"); got != "go" {
		t.Fatalf("after Resume: %q", got)
	}
	f.mu.Lock()
	same := f.member("builder-1").sess().ID == session
	f.mu.Unlock()
	if !same || item(t, f, "T-1").Work != folder || f.BusyWith()["builder-1"] != "T-1" {
		t.Fatal("not the same session and folder")
	}
	build.Open()
	mergeAll(t, f, "T-1", "T-3")
	it := item(t, f, "T-1")
	if it.Run.Log[0].Seconds > 1 {
		t.Errorf("the pause counts as work: %v s", it.Run.Log[0].Seconds)
	}
	if n := it.Run.Visits["build"]; n != 1 {
		t.Errorf("visits %d", n)
	}
	if s := item(t, f, "T-2"); s.Run.Paused == "" {
		t.Error("the task stopped before the pause goes on")
	}
}

// While paused the next step does not start, and a restart keeps the pause.
func TestAPauseParksTheNextStepAndSurvivesARestart(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	build := heldBuild(t, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right."})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.Pause("you", "", "")
	build.Next() // the command under way ends
	waitFor(t, "T-1 parked after its build", func() bool {
		return item(t, f, "T-1").Summary == pauseSummary && len(active(f)) == 0
	})
	if p := placeOf(f, "T-1"); p.Place != "Paused" {
		t.Errorf("place %+v", p)
	}
	step := item(t, f, "T-1").Run.Step
	f.Close()

	f = open(t, dir)
	time.Sleep(300 * time.Millisecond)
	if p := f.Paused(); p == nil || p.By != "you" {
		t.Fatalf("after a restart: %+v", p)
	}
	if b := f.BusyWith(); len(b) != 0 || item(t, f, "T-1").Run.Step != step {
		t.Fatalf("it went on: busy %v, step %s", b, item(t, f, "T-1").Run.Step)
	}
	f.Resume()
	mergeAll(t, f, "T-1")
}

// The Lead answers the owner while the pause holds it on another turn: that
// turn is set aside and comes again at Resume.
func TestAPausedLeadStillAnswersTheOwner(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	note := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "NOTE-A", Reply: "Noted.", Until: note.File},
		pitest.Rule{Match: "are you there", Reply: "Yes."},
	)
	f := open(t, dir)
	f.queueLeadNote("", "note", "NOTE-A", "", false, nil)
	waitFor(t, "the Lead on the note", func() bool { return sentWith(t, log, "NOTE-A") == 1 })
	f.Pause("you", "", "")
	if got := f.Hold("lead"); got != "wait" {
		t.Fatalf("on a task's turn: %q", got)
	}
	f.queueLeadNote("", "owner", "are you there", "", true, nil)
	f.Hold("lead") // its next look finds the owner waiting
	waitFor(t, "the owner answered", func() bool { return sentWith(t, log, "are you there") == 1 })
	waitFor(t, "only the note left", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		q := f.st.LeadQueue
		return len(q) == 1 && q[0].Kind == "note" && !q[0].Running
	})
	time.Sleep(200 * time.Millisecond)
	if n := sentWith(t, log, "NOTE-A"); n != 1 {
		t.Fatalf("the note went again while paused: %d", n)
	}
	note.Open()
	f.Resume()
	waitFor(t, "the note again", func() bool { return sentWith(t, log, "paused the work while you were on this") == 1 })
}

// A turn outside any task that a restart cut is told to carry on.
func TestAPausedChatCutByARestartIsToldToCarryOn(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	gate := pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: "CHAT-A", Reply: "Done.", Until: gate.File})
	f := open(t, dir)
	f.Say("builder", "CHAT-A", "")
	waitFor(t, "the chat", func() bool { return sentWith(t, log, "CHAT-A") == 1 })
	f.Pause("you", "", "")
	f.Hold("builder-1")
	f.Close()

	f = open(t, dir)
	if sentWith(t, log, carryOnAfterPause) != 0 {
		t.Fatal("told before Resume")
	}
	f.Resume()
	waitFor(t, "carry on", func() bool { return sentWith(t, log, carryOnAfterPause) == 1 })
}

// A merge said Yes to waits for Resume.
func TestNoMergeWhilePaused(t *testing.T) {
	_, _, f := mergeCardUp(t)
	f.Pause("you", "", "")
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if it := item(t, f, "T-1"); it.MergeCommit != "" {
		t.Fatalf("merged %q", it.MergeCommit)
	}
	if p := placeOf(f, "T-1"); p.Place != "Paused" {
		t.Errorf("place %+v", p)
	}
	f.Resume()
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").MergeCommit != "" })
}

// A goal's Yes whose fresh check ends during a pause merges at Resume.
func TestNoGoalMergeWhenItsFreshCheckEndsInAPause(t *testing.T) {
	ran, gate := filepath.Join(t.TempDir(), "ran"), pitest.NewGate(t)
	check := "if test -f owner.txt; then echo x >>" + ran + "; while test ! -f " + gate.File + ".open; do sleep 0.05; done; fi"
	now := pitest.NewGate(t)
	now.Open()
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(1, now.File)...), pc(1))
	d := r.card("merge")
	r.onMain("owner.txt", "x\n") // the owner's branch moves after the check
	r.answer(d, "yes", "")
	waitFor(t, "the fresh check", func() bool { _, err := os.Stat(ran); return err == nil })
	r.f.Pause("you", "", "")
	gate.Open()
	waitFor(t, "the check over", func() bool { it := r.goal(); return !it.Merging })
	if it := r.goal(); r.has("main", "p1.txt") || !strings.HasPrefix(it.Summary, pauseWait) {
		t.Fatalf("merged while paused: %q", it.Summary)
	}
	r.f.Resume()
	r.merged()
	if b, _ := os.ReadFile(ran); string(b) != "x\n" {
		t.Errorf("the check's result was not kept: ran %q", b)
	}
}

func TestAPauseEndsAtTheTimeNamedAndNotAtMidnight(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	f := heldOpen(t, dir)
	now := time.Date(2026, 12, 26, 23, 0, 0, 0, time.UTC)
	pauseNow = func() time.Time { return now }
	t.Cleanup(func() { pauseNow = time.Now })
	f.mu.Lock()
	f.st.OwnerZone = "UTC"
	f.mu.Unlock()

	f.Pause("you", "", "")
	if n := f.PhoneNews(); len(n) != 1 || !strings.Contains(n[0].Report, "Work is paused since Dec 26 23:00 by you.") {
		t.Fatalf("news %+v", n)
	}
	f.PhoneNewsSent("pause", "")
	now = now.Add(48 * time.Hour)
	f.pauseDue()
	if f.Paused() == nil || len(f.PhoneNews()) != 0 {
		t.Fatal("a pause with no end ended, or is told twice")
	}

	until, err := f.PauseEnd("00:30")
	if err != nil || until != "2026-12-29T00:30:00Z" {
		t.Fatalf("until %q, %v", until, err)
	}
	f.Pause("you", until, "")
	now = now.Add(2 * time.Hour)
	f.pauseDue()
	if f.Paused() != nil {
		t.Fatal("still paused past its end")
	}
	n := f.PhoneNews()
	if len(n) != 1 || n[0].How != "resumed" {
		t.Fatalf("news %+v", n)
	}
	f.PhoneNewsSent("pause", "")
	if len(f.PhoneNews()) != 0 {
		t.Fatal("told twice")
	}

	// A crew paused with its team tells nothing.
	f.Pause("you", now.Add(time.Minute).Format(time.RFC3339), "parent")
	if len(f.PhoneNews()) != 0 {
		t.Fatal("a crew told of the pause")
	}
	now = now.Add(time.Hour)
	f.pauseDue()
	if f.Paused() != nil || len(f.PhoneNews()) != 0 {
		t.Fatal("a crew told of its end")
	}

	for _, bad := range []string{"2026-01-01 10:00", "soon", "5h"} {
		if _, err := f.PauseEnd(bad); err == nil {
			t.Errorf("PauseEnd(%q) passed", bad)
		}
	}
}

func TestAPauseEndsAtTheFiveHourReset(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	f := heldOpen(t, dir)
	f.mu.Lock()
	for _, m := range f.members {
		m.liveModel = &ModelRef{Provider: "anthropic", ID: "claude-opus-5-5"}
		m.state().Model = m.liveModel
	}
	f.mu.Unlock()
	claude(t, f, "0.92")
	until, err := f.PauseEnd("5h")
	if err != nil {
		t.Fatal(err)
	}
	at, _ := time.Parse(time.RFC3339, until)
	if d := time.Until(at); d < 55*time.Minute || d > 65*time.Minute {
		t.Fatalf("resets in %v", d)
	}
}
