package web

import (
	"strings"
	"testing"
)

// A copy the pause holds says so in its chat, not that a restart is coming.
func TestThePageSaysAHeldMemberWaitsForResume(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "pausedNow") + fn(t, src, "isHeld") + fn(t, src, "liveLine") + fn(t, src, "feedEntry") + `
const S = { fac: { pause: { by: 'you' } } };
const mem = { name: 'builder', held: ['builder-1'], copies: [{ name: 'builder-1', status: 'working' }] };
console.log(text(feedEntry({ k: 'tool', tool: 'bash', text: 'go test', copy: 'builder-1' }, {}, true)));
console.log(text(liveLine(mem, mem.copies[0], 'Builder')));
`
	got := node(t, js)
	for _, want := range []string{"Paused, goes on at Resume", "Builder is paused and goes on at Resume"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "restart") {
		t.Errorf("speaks of a restart:\n%s", got)
	}
}
