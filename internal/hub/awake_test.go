package hub

import (
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// awakeHub is a hub with the team "Other", and a hold that counts how often
// it was taken and how many are held now.
func awakeHub(t *testing.T, rules ...pitest.Rule) (h *Hub, holds, held *atomic.Int32, hold func() func()) {
	t.Helper()
	pitest.Use(t, rules...)
	h, _ = newHub(t)
	if _, err := h.Create(CreateRequest{Name: "Other", Project: defined(t, true)}); err != nil {
		t.Fatal(err)
	}
	holds, held = new(atomic.Int32), new(atomic.Int32)
	return h, holds, held, func() func() {
		holds.Add(1)
		held.Add(1)
		return func() { held.Add(-1) }
	}
}

// The computer is held awake from the start of a member's turn to its end,
// and not while every team is idle.
func TestTheComputerStaysAwakeWhileAMemberWorks(t *testing.T) {
	turn := pitest.NewGate(t)
	again := pitest.NewGate(t)
	h, holds, held, hold := awakeHub(t, pitest.Rule{Match: "slow", Reply: "ok", Until: turn.File}, pitest.Rule{Match: "once more", Reply: "ok", Until: again.File})
	stop := h.StayAwake(20*time.Millisecond, func() bool { return false }, hold)
	time.Sleep(100 * time.Millisecond)
	if holds.Load() != 0 {
		t.Fatal("held awake with every team idle")
	}
	h.Factory("other").SayWithMarks("builder", "slow", "", nil, nil, false)
	waitFor(t, "the hold", func() bool { return held.Load() == 1 })
	time.Sleep(100 * time.Millisecond)
	if holds.Load() != 1 {
		t.Fatalf("held %d times in one turn", holds.Load())
	}
	turn.Open()
	waitFor(t, "the release", func() bool { return held.Load() == 0 })

	// A stop in the middle of a turn lets go too.
	h.Factory("other").SayWithMarks("builder", "once more", "", nil, nil, false)
	waitFor(t, "the second hold", func() bool { return held.Load() == 1 })
	stop()
	if held.Load() != 0 {
		t.Fatal("still held after the stop")
	}
	again.Open()
}
