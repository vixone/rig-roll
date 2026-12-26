package web

import "testing"

// A schedule changed in two ways at once says both in the activity.
func TestASwitchOfTwoThingsSaysBoth(t *testing.T) {
	e := startLead(t)
	e.lead("team_schedule", map[string]any{"action": "add", "text": "Find offers", "kind": "daily", "at": "08:00", "reason": "you asked"})
	e.lead("team_schedule", map[string]any{"action": "switch", "id": "SC-1", "enabled": false, "send": false, "reason": "you asked"})
	e.activity("switched off the schedule SC-1 and switched off sending the result of SC-1")
}
