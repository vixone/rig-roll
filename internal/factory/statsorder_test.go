package factory

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// The reading asked for as Pi starts must not come in after the one of the
// first turn: the older, smaller context size would stay on the session, and
// a chat past its limit would not start fresh.
func TestAnOlderUsageReadingDoesNotOverwriteANewerOne(t *testing.T) {
	held, release := make(chan struct{}), make(chan struct{})
	let := sync.OnceFunc(func() { close(release) })
	var first atomic.Bool
	old := statsAnswered
	statsAnswered = func(m *Member) {
		if first.CompareAndSwap(false, true) {
			close(held)
			<-release
		}
	}
	t.Cleanup(func() { statsAnswered = old }) // after the team has closed
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	t.Cleanup(let) // before the team closes
	m := f.Member("builder")
	if err := m.ensure(); err != nil {
		t.Fatal(err)
	}
	<-held
	if _, _, err := m.askWith("first", nil, ""); err != nil {
		t.Fatal(err)
	}
	// Time for the turn's own reading to come in ahead of the held one, if
	// nothing keeps their order.
	time.Sleep(200 * time.Millisecond)
	let()
	statsRead(t)
	f.mu.Lock()
	kept := m.sess().Tokens
	f.mu.Unlock()
	m.mu.Lock()
	shown := m.ctx.Tokens
	m.mu.Unlock()
	// The fake Pi says 1000 before the first turn and 2000 after it.
	if kept != 2000 || shown != 2000 {
		t.Fatalf("the context size: %d on the session, %d on the meter, want 2000", kept, shown)
	}
}
