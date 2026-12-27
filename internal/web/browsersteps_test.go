package web

import (
	"strings"
	"testing"
)

// A member's steps reach the browser: with no test hub the first one fails
// and the second is named as not run.
func TestBrowserStepsReachTheFactory(t *testing.T) {
	// rig-roll's own team, whose builder has a browser.
	e := startTemplate(t, "rig-roll", "../../factory")
	resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": "Steps", "project": e.project(), "template": "rig-roll"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do("POST", "/api/agent/browser", "", map[string]any{"action": "steps", "steps": []map[string]any{{"action": "open"}, {"action": "resize", "width": 400, "height": 900}}},
		map[string]string{"Authorization": "Bearer " + e.hub.AgentToken("steps", "builder"), "X-Rigroll-Factory": "steps", "X-Rigroll-Member": "builder"})
	if resp.StatusCode != 200 || !strings.Contains(string(b), "Stopped at step 1 of 2") || !strings.Contains(string(b), "Not run: 2. resize 400×900") {
		t.Fatalf("steps: %d %s", resp.StatusCode, b)
	}
}
