package factory

import (
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A retro that the pause set aside, for the owner's message, holds no lock:
// notes are still written, and it comes again at Resume.
func TestAPauseSetsARetroAsideAndNotesAreStillWritten(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	gate := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "are you there", Reply: "Yes."},
		pitest.Rule{Match: retroMatch, Reply: retroReply(""), Until: gate.File},
	)
	f := open(t, dir)
	if _, err := f.RetroNow(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the retro running", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	f.Pause("you", "", "")
	f.Hold("lead")
	f.queueLeadNote("", "owner", "are you there", "", true, nil)
	f.Hold("lead") // its next look finds the owner waiting
	waitFor(t, "the owner answered", func() bool { return sentWith(t, log, "are you there") == 1 })
	noted := make(chan error, 1)
	go func() {
		_, err := f.AddNote("builder", "Keep this.")
		noted <- err
	}()
	select {
	case err := <-noted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("notes are locked by the retro set aside")
	}
	gate.Open()
	f.Resume()
	retroEntries(t, f, 1)
}

// pauseRig pauses a merge rig at t0; resume ends the pause an hour later.
func pauseRig(t *testing.T, r *mergeRig) (resume func()) {
	t.Helper()
	old := pauseNow
	t.Cleanup(func() { pauseNow = old })
	pauseNow = func() time.Time { return r.t0 }
	if err := r.f.Pause("you", "", ""); err != nil {
		t.Fatal(err)
	}
	return func() {
		pauseNow = func() time.Time { return r.t0.Add(time.Hour) }
		mergeNow = pauseNow
		r.f.Resume()
	}
}

// The Merging lane's watchdog does nothing while paused, and its limits do
// not count the paused time.
func TestAPauseStopsTheMergingWatchdog(t *testing.T) {
	r := newMergeRig(t, true)
	id := r.merging("Waits")
	r.at(0) // first seen not moving
	resume := pauseRig(t, r)
	r.every(time.Minute, time.Hour)
	if len(r.repairs) != 0 || len(r.stuck(id)) != 0 {
		t.Fatalf("while paused: repairs %v, turns %d", r.repairs, len(r.stuck(id)))
	}
	resume()
	r.at(time.Hour)
	if len(r.repairs) != 0 || len(r.stuck(id)) != 0 {
		t.Fatalf("at Resume: repairs %v, turns %d", r.repairs, len(r.stuck(id)))
	}
	r.at(time.Hour + 3*time.Minute)
	if len(r.repairs) != 1 {
		t.Fatalf("after Resume: repairs %v", r.repairs)
	}
}

// A merge card's wait for an answer does not count the paused time.
func TestAPauseCountsNoneOfAMergeCardsWait(t *testing.T) {
	r := newMergeRig(t, true)
	id := r.merging("Carded")
	r.openCard(id)
	resume := pauseRig(t, r)
	r.every(time.Minute, time.Hour)
	resume()
	r.every(time.Hour, time.Hour+9*time.Minute)
	if n := len(r.stuck(id)); n != 0 {
		t.Fatalf("told too soon: %d turns", n)
	}
	r.every(time.Hour+10*time.Minute, time.Hour+11*time.Minute)
	if n := len(r.stuck(id)); n != 1 {
		t.Fatalf("turns %d", n)
	}
}

// While paused no retro, noted turn or schedule starts; each does at Resume.
func TestNothingStartsByItselfWhilePaused(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	clock(t, "Europe/Berlin", "2026-03-28 07:00")
	id := daily(t, f)
	f.Pause("you", "", "")
	clock(t, "Europe/Berlin", "2026-03-28 08:00")
	tick(f)
	addMerged(f, 1, 20)
	f.retroDue()
	f.queueLeadNote("", "note", "NOTE-A", "", false, nil)
	time.Sleep(500 * time.Millisecond)
	if n := sentWith(t, log, "NOTE-A") + len(promptsMarked(t, log, "· retro]")) + len(tasksOf(f, id)); n != 0 {
		t.Fatalf("%d started while paused", n)
	}
	f.Resume()
	waitFor(t, "all three", func() bool {
		tick(f)
		return sentWith(t, log, "NOTE-A") == 1 && len(promptsMarked(t, log, "· retro]")) == 1 && len(tasksOf(f, id)) == 1
	})
}
