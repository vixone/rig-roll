package factory

import (
	"maps"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// Each copy carries its own context figure, so the chat's row shows the
// picked copy's and never another's (T-319).
func TestEachCopyHasItsOwnContextFigure(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement:2")
	pitest.Use(t)
	f := heldOpen(t, dir)
	want := map[string]int{"builder-1": 10, "builder-2": 42}
	for name, n := range want {
		m := f.Member(name)
		m.mu.Lock()
		m.ctx = ContextUsage{Tokens: n}
		m.mu.Unlock()
	}
	got := map[string]int{}
	for _, c := range roleInfo(t, f, "builder").Copies {
		got[c.Name] = c.Context.Tokens
	}
	if !maps.Equal(got, want) {
		t.Fatalf("copies show %v, want %v", got, want)
	}
}
