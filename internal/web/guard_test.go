package web

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

// Pi's hook reaches the fence with the member's own token.
func TestTheGuardRouteRefuses(t *testing.T) {
	e := start(t)
	id := e.create("Guarded")
	theirs := t.TempDir()
	if _, err := e.hub.Factory(id).OpenLinked("From them.", "Linked", factory.Origin{Project: theirs}, factory.LaneBacklog); err != nil {
		t.Fatal(err)
	}
	ask := func(body map[string]string) string {
		resp, b := e.do("POST", "/api/agent/guard", "", body,
			map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(id, "builder-1"), "X-Rigroll-Factory": id, "X-Rigroll-Member": "builder-1"})
		var out struct{ Result, Error string }
		json.Unmarshal(b, &out)
		if resp.StatusCode != 200 {
			t.Fatalf("%d %s", resp.StatusCode, b)
		}
		return out.Result
	}
	for _, body := range []map[string]string{
		{"tool": "write", "path": filepath.Join(theirs, "a.md")},
		{"tool": "bash", "command": "cd " + theirs + " && git commit -am x"},
	} {
		if got := ask(body); !strings.Contains(got, "may read but not change") {
			t.Errorf("%v: %q", body, got)
		}
	}
	if got := ask(map[string]string{"tool": "bash", "command": "ls"}); got != "" {
		t.Errorf("ls: %q", got)
	}
}
