package web

import (
	"strings"
	"testing"
)

// Server support is beta: the page says so where servers are.

func TestTheServerWindowSaysBeta(t *testing.T) {
	src := pageScript(t)
	if !strings.Contains(fn(t, src, "serverWindow"), "betaMark()") {
		t.Error("the window has no Beta mark")
	}
	if !strings.Contains(fn(t, src, "betaMark"), "'Beta'") {
		t.Error("the mark does not say Beta")
	}
}
