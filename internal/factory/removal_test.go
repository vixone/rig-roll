package factory

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// T-150: a check under way when the team closes for good ends before Close
// returns, so nothing makes the deleted folder again.
func TestNothingIsWrittenAfterCloseDuringARecheck(t *testing.T) {
	f, dir, _, hang := cardOnList(t)
	os.WriteFile(hang, nil, 0o644)
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the recheck to run", func() bool { return f.ChecksRunning() == 1 })
	if r := f.RunningTasks(); len(r) != 1 || r[0].ID != "T-1" || r[0].Title == "" {
		t.Fatalf("running %+v", r)
	}
	f.Close()
	if f.ChecksRunning() != 0 {
		t.Fatal("the check still runs after Close")
	}
	if err := os.RemoveAll(f.Dir()); err != nil {
		t.Fatal(err)
	}
	f.emit(Event{Kind: "note", Member: "lead", Text: "a late word"})
	f.notesEnded("T-1")
	if _, err := f.Recheck("T-1"); err == nil {
		t.Error("a closed team started a check")
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, ".rig-roll")); err == nil {
		t.Fatal("the team wrote after Close")
	}
}

// A second caller of Close waits for the first: a removal that meets the
// hub's own stop deletes nothing under a member that still ends.
func TestASecondCloseWaitsForTheFirst(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	f.mu.Lock() // the first Close cannot get on
	first, second := make(chan bool), make(chan bool)
	go func() { f.Close(); close(first) }()
	<-f.closed
	go func() { f.Close(); close(second) }()
	select {
	case <-second:
		t.Error("the second Close returned before the first")
	case <-time.After(50 * time.Millisecond):
	}
	f.mu.Unlock()
	<-first
	<-second
}
