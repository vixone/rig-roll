package web

import (
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// The mark "not for merging" (T-385) passes through task_create, task_edit,
// team_task and the page's edit route; left out, an edit leaves it.
func TestTheMarkPassesThroughTheToolsAndTheRoute(t *testing.T) {
	e := start(t)
	turn := pitest.NewGate(t) // never opened
	pitest.Use(t, pitest.Rule{Match: "", Reply: "Slow.", Until: turn.File})
	fid := e.create("Mark")
	f := e.hub.Factory(fid)
	tool := func(name string, body map[string]any) {
		t.Helper()
		if code, out := e.tool(fid, "lead", name, body); code != 200 {
			t.Fatalf("%s: %d %s", name, code, out)
		}
	}
	marked := func(id string, want bool) {
		t.Helper()
		if it, ok := f.Item(id); !ok || it.NoMerge != want {
			t.Fatalf("%s: marked %v, want %v", id, ok && it.NoMerge, want)
		}
	}
	tool("task_create", map[string]any{"text": "Study", "lane": factory.LaneBacklog, "noMerge": true})
	marked("T-1", true)
	tool("team_task", map[string]any{"action": "create", "reason": "asked", "text": "Audit", "lane": factory.LaneBacklog, "noMerge": true})
	marked("T-2", true)
	tool("task_edit", map[string]any{"id": "T-1", "noMerge": false})
	marked("T-1", false)
	tool("team_task", map[string]any{"action": "edit", "reason": "asked", "id": "T-1", "noMerge": true})
	marked("T-1", true)
	tool("task_edit", map[string]any{"id": "T-1", "add": "and look further"})
	marked("T-1", true)
	for _, on := range []bool{false, true} {
		resp, b := e.do("POST", "/api/f/"+fid+"/items/T-1/edit", e.origin(), map[string]any{"noMerge": on}, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("%d %s", resp.StatusCode, b)
		}
		marked("T-1", on)
	}
}
