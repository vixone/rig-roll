package factory

import (
	"fmt"
	"testing"
	"time"
)

// The clock of old tasks moves a second at each reading here, so tasks stamped
// one by one, or from another clock, do not get the first reading.
func TestTasksKeptByOneAnswerGetOneTime(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	var listed []ListedTask
	var reply string
	for i := 1; i <= 3; i++ {
		id := later(t, f, "lead", fmt.Sprintf("Idea %d", i), "Think.")
		listed = append(listed, ListedTask{ID: id, Gen: f.items[id].Gen})
		reply += id + ": keep: still right.\n"
	}
	at := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	atClock(t, at)
	staleNow = func() time.Time { at = at.Add(time.Second); return at }
	want := rfc(at.Add(time.Second))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.judge(listed, reply)
	for _, l := range listed {
		if k := f.items[l.ID].Kept; k == nil || k.At != want {
			t.Errorf("%s kept %+v, want at %s", l.ID, k, want)
		}
	}
}
