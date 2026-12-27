package factory

import (
	"fmt"
	"testing"
	"time"
)

// All factories lists what ended in every team (T-425): each team gives its
// newest ended tasks, a goal's pieces left out.
func TestNewsAreTheNewestEndedTasks(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := func(n int, lane, partOf string) string {
		id := newTask(f, fmt.Sprint("task ", n))
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items[id]
		f.park(it, lane, "")
		it.LaneAt, it.PartOf = t0.Add(time.Duration(n)*time.Minute).Format(time.RFC3339), partOf
		return id
	}
	var ids []string
	for n := range 22 {
		ids = append(ids, end(n, LaneDone, ""))
	}
	failed := end(30, LaneStopped, "")
	f.mu.Lock()
	f.items[failed].Failed, f.items[failed].Summary = true, "Stopped: the model is down"
	f.mu.Unlock()
	end(40, LaneDone, failed) // a goal's piece
	newTask(f, "open")

	got := f.News()
	if len(got) != NewsKept {
		t.Fatalf("%d news, want %d", len(got), NewsKept)
	}
	if a := got[0]; a.ID != failed || !a.Failed || a.Lane != LaneStopped || a.Title != "task 30" || a.Summary != "Stopped: the model is down" || a.EndedAt != "2026-01-01T00:30:00Z" || a.Member == "" {
		t.Errorf("newest %+v", a)
	}
	if got[1].ID != ids[21] || got[NewsKept-1].ID != ids[3] {
		t.Errorf("order: %s first, %s last", got[1].ID, got[NewsKept-1].ID)
	}
}
