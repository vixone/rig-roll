package web

import (
	"encoding/json"
	"strings"
	"testing"
)

// The Lead does with a tool what the page does with its routes; no other
// member may, and the message box tells the team the owner's time zone.
func TestTheLeadAndThePageKeepSchedules(t *testing.T) {
	e := startLead(t)
	base := "/api/f/" + e.id
	e.do("POST", base+"/say", e.origin(), map[string]any{"member": "lead", "text": "hi", "zone": "Asia/Tokyo"}, nil)

	got := e.lead("team_schedule", map[string]any{"action": "add", "text": "Find offers", "kind": "daily", "at": "08:00", "reason": "you asked"})
	if !strings.Contains(got, "SC-1 (on): Every day at 08:00, Asia/Tokyo, next ") || !strings.Contains(got, "08:00. Task: Find offers") {
		t.Fatalf("add: %s", got)
	}
	if got := e.lead("team_schedule", map[string]any{"action": "switch", "id": "SC-1", "enabled": false, "reason": "you asked"}); !strings.Contains(got, "SC-1 (off)") {
		t.Fatalf("switch: %s", got)
	}
	e.lead("team_schedule", map[string]any{"action": "change", "id": "SC-1", "kind": "every", "every": 2, "reason": "you asked"})
	if got := e.lead("team_schedule", map[string]any{"action": "list"}); !strings.Contains(got, "Every 2 hours") {
		t.Fatalf("list: %s", got)
	}
	if code, b := e.call("builder", "team_schedule", map[string]any{"action": "list"}); code == 200 {
		t.Fatalf("the builder listed them: %s", b)
	}
	e.refused("team_schedule", map[string]any{"action": "add", "text": "x", "kind": "cron", "cron": "often", "reason": "r"}, "cannot be read")

	resp, b := e.do("POST", base+"/schedules", e.origin(), map[string]any{"text": "Sweep", "kind": "weekdays", "at": "18:00", "zone": "Europe/Berlin"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("POST: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("POST", base+"/schedules/SC-2/run", e.origin(), map[string]any{}, nil); resp.StatusCode != 200 {
		t.Fatalf("run: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("PATCH", base+"/schedules/SC-2", e.origin(), map[string]any{"at": "half past"}, nil); resp.StatusCode != 400 {
		t.Fatalf("PATCH: %d %s", resp.StatusCode, b)
	}
	e.lead("team_schedule", map[string]any{"action": "remove", "id": "SC-1", "reason": "you asked"})
	_, b = e.do("GET", base+"/schedules", "", nil, nil)
	var list struct {
		Schedules []struct {
			ID, When, Zone string
			Run            struct{ Task, How string }
		}
	}
	if err := json.Unmarshal(b, &list); err != nil || len(list.Schedules) != 1 || list.Schedules[0].ID != "SC-2" || list.Schedules[0].Run.Task == "" {
		t.Fatalf("GET: %v %s", err, b)
	}
	e.do("DELETE", base+"/schedules/SC-2", e.origin(), nil, nil)
	if _, b := e.do("GET", base+"/schedules", "", nil, nil); !strings.Contains(string(b), `"schedules":[]`) {
		t.Fatalf("after remove: %s", b)
	}
}
