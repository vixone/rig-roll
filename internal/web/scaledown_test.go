package web

import (
	"strings"
	"testing"
)

// The Copies window says for Highest what it says for a fixed number while
// a seat runs past it (T-315).
func TestTheScaleStatusLineSaysADrain(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "isOff") + fn(t, src, "offText") + fn(t, src, "scaleMost") + fn(t, src, "scaleStatus") + `
const cs = [{ displayName: 'Builder-1' }, { displayName: 'Builder-2' }, { displayName: 'Builder-3' }];
console.log([{ lowest: 1, highest: 2, copies: cs }, { lowest: 2, highest: 2, copies: cs }, { lowest: 1, highest: 3, copies: cs }].map((m) => scaleStatus(m)).concat([scaleStatus({ lowest: 1, highest: 2, copies: cs }, true)]).join('\n'));
`
	got := strings.Split(node(t, js), "\n")
	drain := "3 run, Highest is 2: an idle copy stops at once; a working one finishes its stage first, then stops."
	for i, past := range []bool{true, true, false, false} {
		if strings.HasSuffix(got[i], drain) != past {
			t.Errorf("line %d: %q", i, got[i])
		}
		if past && strings.Contains(got[i], "stays at 2") {
			t.Errorf("line %d says it stays and drains: %q", i, got[i])
		}
	}
}
