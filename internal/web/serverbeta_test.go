package web

import (
	"strings"
	"testing"
)

// Server support is beta (T-213): the page says so where servers are.

func TestTheServerWindowAndAServersHeadingSayBeta(t *testing.T) {
	src := pageScript(t)
	for _, name := range []string{"serverWindow", "serverSection"} {
		if !strings.Contains(fn(t, src, name), "betaMark()") {
			t.Errorf("%s has no Beta mark", name)
		}
	}
	if !strings.Contains(fn(t, src, "betaMark"), "'Beta'") {
		t.Error("the mark does not say Beta")
	}
}
