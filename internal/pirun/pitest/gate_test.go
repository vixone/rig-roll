package pitest

import (
	"sync"
	"sync/atomic"
	"testing"

	"rigroll/internal/pirun/fakepi/fake"
)

// Next lets one turn go on, also when several wait at the gate: macOS lets
// two removes of one file both succeed.
func TestAGateLetsOneWaitingTurnGoOn(t *testing.T) {
	g := NewGate(t)
	for range 200 {
		g.Next()
		var took atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 4 {
			wg.Go(func() {
				<-start
				if fake.Claim(g.File) {
					took.Add(1)
				}
			})
		}
		close(start)
		wg.Wait()
		if n := took.Load(); n != 1 {
			t.Fatalf("%d turns went on for one Next", n)
		}
	}
}
