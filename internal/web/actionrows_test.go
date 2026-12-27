package web

import "testing"

// Every action that changes something says what it did: runAction puts that
// line in the team's activity.
func TestEveryChangingActionHasAnActivityLine(t *testing.T) {
	for _, a := range actions {
		if a.run != nil && !a.Read && a.did == nil {
			t.Errorf("%s changes something but has no activity line (did)", a.Name)
		}
	}
}
