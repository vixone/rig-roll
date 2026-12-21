package factory

import (
	"os"
	"path/filepath"
	"testing"

	"rigroll/internal/store"
)

// T-83: a restart could leave Checking saved as true with nothing running;
// Recheck then said "The check is already running." for good.
func TestASavedCheckingFlagDoesNotOutliveARestart(t *testing.T) {
	f, dir := checked(t, "true")
	f.Close()
	p := f.itemPath("T-1")
	var it Item
	if _, err := store.ReadJSON(p, &it); err != nil {
		t.Fatal(err)
	}
	it.Checking = true
	if err := store.WriteJSON(p, &it); err != nil {
		t.Fatal(err)
	}
	f = open(t, dir)
	if got := item(t, f, "T-1"); got.Checking {
		t.Fatal("Checking is still set after the restart")
	}
	if err := f.Recheck("T-1"); err != nil {
		t.Fatalf("recheck after the restart: %v", err)
	}
	waitFor(t, "the check result", func() bool {
		it := item(t, f, "T-1")
		d := pending(it)
		return !it.Checking && d != nil && d.Check != nil && d.Check.OK
	})
}

// A recheck cut short by a restart leaves the card without a result and
// marks it, so the page can say so; a finished check leaves no mark.
func TestARecheckCutShortByARestartIsMarked(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "hang")
	// Hangs only while the mark file is there.
	check := "if [ -f " + mark + " ]; then sleep 60; fi; echo done"
	f, dir := checked(t, check)
	it := item(t, f, "T-1")
	if it.CheckStopped || pending(it).Check == nil {
		t.Fatalf("a finished check: stopped %v, card check %+v", it.CheckStopped, pending(it).Check)
	}
	os.WriteFile(mark, nil, 0o644)
	if err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the recheck to run", func() bool { return f.ChecksRunning() == 1 })
	if d := pending(item(t, f, "T-1")); d.Check != nil {
		t.Fatalf("the card keeps the old result while the recheck runs: %+v", d.Check)
	}
	f.Close()
	os.Remove(mark)
	f = open(t, dir)
	it = item(t, f, "T-1")
	if it.Checking || !it.CheckStopped || pending(it) == nil || pending(it).Check != nil {
		t.Fatalf("after the restart: checking %v, stopped %v, card %+v", it.Checking, it.CheckStopped, pending(it))
	}
	if err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the check result", func() bool { d := pending(item(t, f, "T-1")); return d.Check != nil && d.Check.OK })
	if it := item(t, f, "T-1"); it.CheckStopped || it.Checking {
		t.Fatalf("after the new check: stopped %v, checking %v", it.CheckStopped, it.Checking)
	}
}
