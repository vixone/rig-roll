package factory

import (
	"strings"
	"testing"
	"time"
)

// The board and the page's list send the task a merge waits for as data, for
// the plain wait and for a clash; the task whose turn it is has none.
func TestAMergeWaitIsSentAsData(t *testing.T) {
	needsTrial(t)
	f, _ := heldLine(t, "blocker.txt", "same.txt", "same.txt")
	see := func(id string, want *Held) {
		t.Helper()
		got := map[string]*Held{}
		for _, c := range f.Board().Tasks {
			if c.ID == id {
				got["board"] = c.Held
			}
		}
		for _, s := range f.Items() {
			if s.ID == id {
				got["list"] = s.Held
			}
		}
		for _, where := range []string{"board", "list"} {
			if h := got[where]; (h == nil) != (want == nil) || h != nil && *h != *want {
				t.Fatalf("%s of %s: %+v, want %+v", where, id, h, want)
			}
		}
	}
	see("T-2", &Held{ID: "T-1", Place: "Merging and check"})
	see("T-1", nil)
	clashedAgo(f, "T-3", time.Minute)
	f.wakeEngine()
	waitFor(t, "T-2 held for the clash", func() bool { return strings.HasPrefix(item(t, f, "T-2").Summary, "T-3"+clashWait) })
	see("T-2", &Held{ID: "T-3", Place: "Merging and check", Clash: true, Files: "same.txt"})
}
