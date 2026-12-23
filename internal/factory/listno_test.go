package factory

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Every item event carries the team's next list number: also the one a sweep
// sends when it archives, and also when several come at once. Other events
// carry none.
func TestEveryItemEventHasTheNextListNumber(t *testing.T) {
	f, _, _, _, opened := agedTeam(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				f.mu.Lock()
				f.saveItem(f.items[opened])
				f.mu.Unlock()
				f.emit(Event{Kind: "item"})
				f.emit(Event{Kind: "member"})
			}
		}()
	}
	wg.Wait()
	at(t, time.Now().Add(days(32)))
	tidy(t, f)
	var last int64
	var bare int // item events with no item: the 160 above, then the sweep's
	for _, e := range f.Since(0) {
		if e.Kind != "item" {
			if e.List != 0 {
				t.Fatalf("a %s event has list number %d", e.Kind, e.List)
			}
			continue
		}
		if e.List != last+1 {
			t.Fatalf("list number %d after %d", e.List, last)
		}
		last = e.List
		if e.Item == nil {
			bare++
		}
	}
	if last < 320 || bare != 161 {
		t.Fatalf("%d item events, %d with no item", last, bare)
	}
}

// A move from a board that still shows a task in an old lane names Done,
// where the task is now, and changes nothing: neither the task nor the moves
// log. In the archive it is the same.
func TestAStaleMoveOfADoneTaskSaysItIsInDone(t *testing.T) {
	f, dir, merged, _, _ := agedTeam(t)
	refused := func(when string) {
		t.Helper()
		logs := func() (out string) {
			files, _ := filepath.Glob(filepath.Join(dir, ".rig-roll", "logs", "moves*"))
			more, _ := filepath.Glob(filepath.Join(dir, ".rig-roll", "logs", "*", "*"))
			for _, p := range append(files, more...) {
				b, _ := os.ReadFile(p)
				out += string(b)
			}
			return out
		}
		before, log := snapshot(f), logs()
		if log == "" {
			t.Fatalf("%s: no moves log found", when)
		}
		_, err := f.MoveLaneByOwner(merged, LaneLead, HandMove{Seen: LaneMerging, Sure: true})
		if err == nil || err.Error() != merged+" is now in Done. File a new task for more work." {
			t.Fatalf("%s: %v", when, err)
		}
		if snapshot(f) != before || logs() != log {
			t.Fatalf("%s: the refused move changed something", when)
		}
	}
	refused("in Done")
	at(t, time.Now().Add(days(32)))
	tidy(t, f)
	refused("in the archive")
}

// A refused move names the lane as the reader knows it: the owner's page
// says "Waiting on you".
func TestAStaleMoveNamesTheLaneAsTheReaderKnowsIt(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Whose lane")
	hand(t, f, id, LaneOwner, HandMove{})
	before := snapshot(f)
	_, owner := f.MoveLaneByOwner(id, LaneLead, HandMove{Seen: LaneWaiting})
	_, lead := f.MoveLane("lead", id, LaneLead, HandMove{Seen: LaneWaiting})
	if owner == nil || owner.Error() != id+" is now in Waiting on you." || lead == nil || lead.Error() != id+" is now in Waiting on the owner." {
		t.Fatalf("the owner reads %v, the Lead %v", owner, lead)
	}
	if snapshot(f) != before {
		t.Fatal("a refused move changed the task")
	}
}
