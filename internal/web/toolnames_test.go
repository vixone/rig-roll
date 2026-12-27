package web

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// A task is created, edited, moved and stopped with the tool of its own. A
// team whose prompt still says team_task for one of these gets it done too.
func TestTaskActionsWorkByTheToolAndByTheOldName(t *testing.T) {
	e := start(t)
	turn := pitest.NewGate(t) // never opened: T-1 stays at work
	pitest.Use(t, pitest.Rule{Match: "", Reply: "Slow.", Until: turn.File})
	fid := e.create("Names")
	f := e.hub.Factory(fid)
	e.do("POST", "/api/f/"+fid+"/say", e.origin(), map[string]any{"member": "lead", "text": "First", "new": true}, nil)
	call := func(tool string, body map[string]any) string {
		t.Helper()
		code, out := e.tool(fid, "lead", tool, body)
		if code != 200 {
			t.Fatalf("%s %v: %d %s", tool, body, code, out)
		}
		return out
	}
	is := func(id, title, lane string) {
		t.Helper()
		if it, ok := f.Item(id); !ok || it.Title != title || it.Lane != lane {
			t.Fatalf("%s: %+v, want %q in %s", id, it, title, lane)
		}
	}
	for i, old := range []bool{false, true} {
		tool := func(verb string, body map[string]any) string {
			t.Helper()
			if !old {
				return call("task_"+verb, body)
			}
			body["action"], body["reason"] = verb, "as the old prompt says"
			return call("team_task", body)
		}
		a, b := []string{"T-2", "T-4"}[i], []string{"T-3", "T-5"}[i]
		tool("create", map[string]any{"title": "A", "text": "A"})
		tool("create", map[string]any{"title": "B", "text": "B"})
		tool("edit", map[string]any{"id": b, "title": "B2"})
		is(b, "B2", factory.LaneWaiting)
		if line := tool("move", map[string]any{"id": b, "where": "first"}); strings.Index(line, b) > strings.Index(line, a) {
			t.Fatalf("old %v: %s is not before %s: %s", old, b, a, line)
		}
		tool("stop", map[string]any{"id": a})
		is(a, "A", factory.LaneStopped)
		tool("stop", map[string]any{"id": b})
	}
	_, out := e.tool(fid, "lead", "team_task", map[string]any{"action": "drop", "reason": "x"})
	if !strings.Contains(out, "one of close, reopen, continue, recheck, hand, take_back.") {
		t.Fatalf("offered: %s", out)
	}

	var read struct {
		Actions []struct{ Tool, Action string }
	}
	_, out = e.tool(fid, "lead", "team_read", map[string]any{"what": "actions"})
	var res struct{ Result string }
	if err := json.Unmarshal([]byte(out), &res); err == nil && res.Result != "" {
		out = res.Result
	}
	if err := json.Unmarshal([]byte(out), &read); err != nil {
		t.Fatal(err, out)
	}
	said := map[string]bool{}
	for _, a := range read.Actions {
		said[strings.TrimSpace(a.Tool+" "+a.Action)] = true
	}
	for _, verb := range []string{"create", "edit", "move", "stop"} {
		if !said["task_"+verb] || said["team_task "+verb] {
			t.Errorf("team_read offers %s as: %v", verb, said)
		}
	}
}

// team_card answers and passes on a member's question; card_answer, the old
// name, still does both.
func TestAMembersQuestionIsAnsweredAndPassedByBothNames(t *testing.T) {
	e := start(t)
	pitest.Use(t)
	fid := e.create("Questions")
	f := e.hub.Factory(fid)
	e.do("PATCH", "/api/f/"+fid+"/config", e.origin(), map[string]any{"auto": true}, nil)
	if code, out := e.tool(fid, "lead", "task_create", map[string]any{"text": "Later", "lane": factory.LaneBacklog}); code != 200 {
		t.Fatalf("create: %d %s", code, out)
	}
	for _, c := range []struct {
		tool string
		body map[string]any
		want string
	}{
		{"team_card", map[string]any{"action": "answer", "answer": "yes", "reason": "clear"}, "Answered"},
		{"team_card", map[string]any{"action": "pass", "reason": "money"}, "owner"},
		{"card_answer", map[string]any{"answer": "yes"}, "Answered"},
		{"card_answer", map[string]any{"answer": "owner", "text": "money"}, "owner"},
	} {
		said, err := f.AskOwner("builder", factory.CardWords{Question: "Which colour, " + c.tool + " " + c.want + "?", Why: "Only you know.", Yes: "It goes on.", No: "It stays."}, nil, "T-1")
		if err != nil {
			t.Fatal(err)
		}
		card := regexp.MustCompile(`D-\d+`).FindString(said)
		c.body["card"] = card
		code, out := e.tool(fid, "lead", c.tool, c.body)
		if code != http.StatusOK || !strings.Contains(out, c.want) || strings.Contains(out, "already") {
			t.Fatalf("%s %v after %q: %d %s", c.tool, c.body, said, code, out)
		}
	}
}
