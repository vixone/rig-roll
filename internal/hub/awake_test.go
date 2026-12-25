package hub

import (
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// The computer is held awake from the start of a member's turn to its end,
// and not while every team is idle.
func TestTheComputerStaysAwakeWhileAMemberWorks(t *testing.T) {
	turn := pitest.NewGate(t)
	again := pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: "slow", Reply: "ok", Until: turn.File}, pitest.Rule{Match: "once more", Reply: "ok", Until: again.File})
	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	if _, err := h.Create(CreateRequest{Name: "Other", Project: defined(t, true)}); err != nil {
		t.Fatal(err)
	}
	var holds, held atomic.Int32
	stop := h.StayAwake(20*time.Millisecond, func() bool { return false }, func() func() {
		holds.Add(1)
		held.Add(1)
		return func() { held.Add(-1) }
	})
	time.Sleep(100 * time.Millisecond)
	if holds.Load() != 0 {
		t.Fatal("held awake with every team idle")
	}
	h.Factory("other").SayWith("builder", "slow", "", nil, false)
	waitFor(t, "the hold", func() bool { return held.Load() == 1 })
	time.Sleep(100 * time.Millisecond)
	if holds.Load() != 1 {
		t.Fatalf("held %d times in one turn", holds.Load())
	}
	turn.Open()
	waitFor(t, "the release", func() bool { return held.Load() == 0 })

	// A stop in the middle of a turn lets go too.
	h.Factory("other").SayWith("builder", "once more", "", nil, false)
	waitFor(t, "the second hold", func() bool { return held.Load() == 1 })
	stop()
	if held.Load() != 0 {
		t.Fatal("still held after the stop")
	}
	again.Open()
}
