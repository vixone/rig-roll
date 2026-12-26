package web

import (
	"strings"
	"testing"
)

// waitWorking waits until a member works. The hub is busy before that: the
// task a message opens counts as running before its member has the prompt.
func waitWorking(t *testing.T, e *env) {
	t.Helper()
	wait(t, "a member working", func() bool { return strings.Contains(strings.Join(e.hub.Busy(), "; "), " is working") })
}
