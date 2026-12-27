package web

import (
	"strings"
	"testing"
)

// The Lead sets what comes when a member's chat is full, and reads it.
func TestTheLeadSetsCompactionForAMember(t *testing.T) {
	e := startLead(t)
	e.lead("team_seat", map[string]any{"action": "set", "member": "builder", "whenFull": "compact", "handoverTokens": 367000, "reason": "cheaper"})
	team := e.lead("team_read", map[string]any{"what": "team"})
	if !strings.Contains(team, `"handoverTokens":367000,"whenFull":"compact"`) || !strings.Contains(team, `"handoverTokens":175000,"whenFull":"fresh"`) {
		t.Fatalf("team_read: %s", team)
	}
	e.activity("compaction at 367000 tokens")
	e.lead("team_seat", map[string]any{"action": "set", "member": "builder", "handoverTokens": 200000, "reason": "sooner"})
	e.activity("compaction at 200000 tokens")
	e.lead("team_seat", map[string]any{"action": "set", "member": "builder", "whenFull": "fresh", "reason": "back"})
	e.activity("(fresh start)")
	e.refused("team_seat", map[string]any{"action": "set", "member": "builder", "whenFull": "compact", "handoverTokens": 1000, "reason": "x"}, "50,000 tokens or more")
}
