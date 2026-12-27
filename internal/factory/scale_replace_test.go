package factory

import (
	"testing"
	"time"
)

// A Pi that ended has its copy dropped and started again: both in one pass,
// for every such copy, so no message finds the copy away (T-423).

func TestEveryEndedCopyIsReplacedInOnePass(t *testing.T) {
	r := sRole("builder", 2, 2, 0, false, false)
	r.Copies[0].Ended, r.Copies[1].Ended = true, true
	want := "Stopped Builder-1: it ended unexpectedly.\nStopped Builder-2: it ended unexpectedly.\n" +
		"Started Builder-1 again: Builder-1 ended unexpectedly.\nStarted Builder-2 again: Builder-2 ended unexpectedly."
	if got := says(scale(input(t0, r))); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The moment after the loop's one pass over two ended Pis, built by hand.
func TestAMessageToACopyBeingReplacedArrives(t *testing.T) {
	dir, _ := mailTeam(t)
	old := scalePass
	t.Cleanup(func() { scalePass = old }) // before open: restored once its loops have ended
	f := open(t, dir)
	s := &mailSent{}
	mailWarm(t, f, dir, s)
	f.mu.Lock()
	f.scaleQuiet = true
	f.mu.Unlock()
	for _, c := range mailCopies {
		m := f.Member(c)
		p := m.running()
		if p == nil {
			t.Fatalf("%s has no Pi", c)
		}
		p.Stop(10 * time.Second)
		waitFor(t, c+"'s Pi seen to have ended", func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.status == "ended" && m.proc == nil
		})
	}
	passed := false
	f.mu.Lock()
	scalePass = func(in scaleInput) (out scaleOutput) { // one real pass, whoever runs it
		if !passed {
			passed, out = true, scale(in)
		}
		return out
	}
	f.scaleQuiet = false
	f.mu.Unlock()
	f.scaleOnce()
	for _, c := range mailCopies {
		s.send(t, f, c, "")
	}
	waitFor(t, "the messages to arrive", func() bool {
		lost, _, _, _ := s.count(dir)
		return lost == 0
	})
	time.Sleep(600 * time.Millisecond) // for a second copy of anything to show
	if lost, doubled, disordered, _ := s.count(dir); lost+doubled+disordered != 0 {
		t.Errorf("lost %d, doubled %d, out of order %d:\n%q", lost, doubled, disordered, userLines(dir))
	}
}
