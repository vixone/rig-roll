package hub

import (
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// Another reason than work, the owner's phone, holds the computer awake with
// every team idle, and lets go when it is gone. Work holds it either way.
func TestTheComputerStaysAwakeForThePhone(t *testing.T) {
	turn := pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: "slow", Reply: "ok", Until: turn.File})
	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	if _, err := h.Create(CreateRequest{Name: "Other", Project: defined(t, true)}); err != nil {
		t.Fatal(err)
	}
	var phone atomic.Bool
	var holds, held atomic.Int32
	stop := h.StayAwake(20*time.Millisecond, phone.Load, func() func() {
		holds.Add(1)
		held.Add(1)
		return func() { held.Add(-1) }
	})
	defer stop()
	phone.Store(true)
	waitFor(t, "the hold for the phone", func() bool { return held.Load() == 1 })
	phone.Store(false)
	waitFor(t, "the release", func() bool { return held.Load() == 0 })

	h.Factory("other").SayWith("builder", "slow", "", nil, false)
	waitFor(t, "the hold for work", func() bool { return held.Load() == 1 })
	n := holds.Load()
	phone.Store(true)
	time.Sleep(100 * time.Millisecond)
	turn.Open()
	waitFor(t, "idle", func() bool { return len(h.Busy()) == 0 })
	time.Sleep(100 * time.Millisecond)
	if held.Load() != 1 || holds.Load() != n {
		t.Fatalf("held %d, %d times: the phone takes over from work without letting go", held.Load(), holds.Load()-n+1)
	}
	phone.Store(false)
	waitFor(t, "the last release", func() bool { return held.Load() == 0 })
}
