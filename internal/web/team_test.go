package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/builder"
)

func TestAgentToolsNeedTheMembersOwnToken(t *testing.T) {
	e := start(t)
	id := e.create("Tools")
	call := func(member, token string) (*http.Response, []byte) {
		return e.do("POST", "/api/agent/note_add", "", map[string]string{"text": "Build with make."},
			map[string]string{"Authorization": "Bearer " + token, "X-Rigroll-Factory": id, "X-Rigroll-Member": member})
	}
	if resp, _ := call("builder", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: %d", resp.StatusCode)
	}
	if resp, _ := call("builder", e.hub.AgentToken(id, "reviewer")); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("another member's token: %d", resp.StatusCode)
	}
	resp, b := call("builder", e.hub.AgentToken(id, "builder"))
	if resp.StatusCode != 200 || !strings.Contains(string(b), "N-1") {
		t.Fatalf("own token: %d %s", resp.StatusCode, b)
	}
	// A copy calls with its own name and token; its note is the role's.
	resp, b = call("builder-1", e.hub.AgentToken(id, "builder-1"))
	if resp.StatusCode != 200 || !strings.Contains(string(b), "N-2") {
		t.Fatalf("a copy's own token: %d %s", resp.StatusCode, b)
	}
	if resp, _ := call("builder-1", e.hub.AgentToken(id, "builder-2")); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("another copy's token: %d", resp.StatusCode)
	}
	if resp, _ := e.do("DELETE", "/api/f/"+id+"/members/builder/notes/N-2", e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("removing the copy's note from the role: %d", resp.StatusCode)
	}
	// The page sees the note, and only the page can remove it.
	resp, b = e.do("GET", "/api/f/"+id+"/members/builder/notes", "", nil, nil)
	var notes []struct{ ID, Text string }
	json.Unmarshal(b, &notes)
	if len(notes) != 1 || notes[0].Text != "Build with make." {
		t.Fatalf("notes: %s", b)
	}
	if resp, _ := e.do("DELETE", "/api/f/"+id+"/members/builder/notes/N-1", "", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("removal without Origin: %d", resp.StatusCode)
	}
	if resp, _ := e.do("DELETE", "/api/f/"+id+"/members/builder/notes/N-1", e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("removal: %d", resp.StatusCode)
	}
	// Another host is still refused, token or not.
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/agent/note_list", strings.NewReader("{}"))
	req.Host = "evil.example"
	req.Header.Set("Authorization", "Bearer "+e.hub.AgentToken(id, "builder"))
	req.Header.Set("X-Rigroll-Factory", id)
	req.Header.Set("X-Rigroll-Member", "builder")
	r2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode != http.StatusForbidden {
		t.Fatalf("another host: %d", r2.StatusCode)
	}
}

func TestRevealOnlyInsideTheProject(t *testing.T) {
	e := start(t)
	id := e.create("Reveal")
	outside := filepath.Join(t.TempDir(), "x.txt")
	os.WriteFile(outside, []byte("x"), 0o644)
	resp, b := e.do("POST", "/api/f/"+id+"/reveal", e.origin(), map[string]string{"path": outside}, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("outside: %d %s", resp.StatusCode, b)
	}
}

func TestUploadKeepsTheFileInTheFactory(t *testing.T) {
	e := start(t)
	id := e.create("Upload")
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/f/"+id+"/uploads?name=shot.png", strings.NewReader("PNGDATA"))
	req.Header.Set("Origin", e.origin())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Path string }
	json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(out.Path, filepath.Join(".rig-roll", "uploads")) {
		t.Fatalf("upload: %d %q", resp.StatusCode, out.Path)
	}
	if b, _ := os.ReadFile(out.Path); string(b) != "PNGDATA" {
		t.Fatalf("stored %q", b)
	}
}

func TestBuilderToolsNeedTheBuildersToken(t *testing.T) {
	e := start(t)
	srvB, err := builder.New(builder.Options{Hub: e.hub, URL: "http://" + e.host, Token: "builder-secret"})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Builder, e.srv.BuilderToken = srvB, "builder-secret"
	resp, b := e.do("POST", "/api/builder/chats", e.origin(), map[string]string{"kind": "factory"}, nil)
	var c struct{ ID string }
	json.Unmarshal(b, &c)
	if resp.StatusCode != 200 || c.ID == "" {
		t.Fatalf("open: %d %s", resp.StatusCode, b)
	}
	body := map[string]any{"name": "X", "folder": t.TempDir(), "template": "starter"}
	if resp, _ := e.do("POST", "/api/builder/tool/propose_factory", "", body, map[string]string{"X-Rigroll-Chat": c.ID}); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", "/api/builder/tool/propose_factory", "", body, map[string]string{"Authorization": "Bearer " + e.hub.AgentToken("x", "lead"), "X-Rigroll-Chat": c.ID}); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a member's token: %d", resp.StatusCode)
	}
	resp, b = e.do("POST", "/api/builder/tool/propose_factory", "", body, map[string]string{"Authorization": "Bearer builder-secret", "X-Rigroll-Chat": c.ID})
	if resp.StatusCode != 200 {
		t.Fatalf("builder's token: %d %s", resp.StatusCode, b)
	}
	// Confirming is the page's, not the builder's.
	if resp, _ := e.do("POST", "/api/builder/chats/"+c.ID+"/confirm", "", map[string]string{}, map[string]string{"Authorization": "Bearer builder-secret"}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("confirm without the page's Origin: %d", resp.StatusCode)
	}
	resp, b = e.do("POST", "/api/builder/chats/"+c.ID+"/confirm", e.origin(), map[string]string{}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("confirm: %d %s", resp.StatusCode, b)
	}
}

func TestMembersCanBeReordered(t *testing.T) {
	e := start(t)
	id := e.create("Order")
	path := "/api/f/" + id + "/members-order"
	_, b := e.do("GET", "/api/f/"+id, "", nil, nil)
	var fac struct{ Members []struct{ Name string } }
	json.Unmarshal(b, &fac)
	if len(fac.Members) < 3 {
		t.Fatalf("members: %s", b)
	}
	var order []string
	for _, m := range fac.Members {
		order = append(order, m.Name)
	}
	n := len(order)
	order[n-1], order[1] = order[1], order[n-1]
	if resp, _ := e.do("PUT", path, "", map[string]any{"order": order}, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("without Origin: %d", resp.StatusCode)
	}
	if resp, b := e.do("PUT", path, e.origin(), map[string]any{"order": order[1:]}, nil); resp.StatusCode != 400 {
		t.Fatalf("a short list: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("PUT", path, e.origin(), map[string]any{"order": order}, nil); resp.StatusCode != 200 {
		t.Fatalf("with Origin: %d %s", resp.StatusCode, b)
	}
	_, b = e.do("GET", "/api/f/"+id, "", nil, nil)
	fac.Members = nil
	json.Unmarshal(b, &fac)
	for i, m := range fac.Members {
		if m.Name != order[i] {
			t.Fatalf("member %d is %s, want %s", i, m.Name, order[i])
		}
	}
}

func TestTaskCreateIsForTheLeadOnly(t *testing.T) {
	e := start(t)
	id := e.create("Tasks")
	call := func(member string) int {
		resp, _ := e.do("POST", "/api/agent/task_create", "", map[string]string{"text": "Fix the footer"},
			map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(id, member), "X-Rigroll-Factory": id, "X-Rigroll-Member": member})
		return resp.StatusCode
	}
	if c := call("builder"); c != http.StatusConflict {
		t.Fatalf("builder: %d", c)
	}
	if c := call("lead"); c != 200 {
		t.Fatalf("lead: %d", c)
	}
}

func TestTaskStopIsForTheLeadOnly(t *testing.T) {
	e := start(t)
	id := e.create("Tasks")
	call := func(member, tool string, body map[string]string) (int, string) {
		resp, b := e.do("POST", "/api/agent/"+tool, "", body,
			map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(id, member), "X-Rigroll-Factory": id, "X-Rigroll-Member": member})
		return resp.StatusCode, string(b)
	}
	if c, b := call("lead", "task_create", map[string]string{"text": "Fix the footer"}); c != 200 {
		t.Fatalf("create: %d %s", c, b)
	}
	stop := map[string]string{"id": "T-1", "reason": "not needed"}
	if c, b := call("builder", "task_stop", stop); c != http.StatusConflict || !strings.Contains(b, "Only the Lead can stop tasks.") {
		t.Fatalf("builder: %d %s", c, b)
	}
	if c, b := call("lead", "task_stop", stop); c != 200 || !strings.Contains(b, "Stopped T-1.") {
		t.Fatalf("lead: %d %s", c, b)
	}
}

func TestCardAnswerIsForTheLeadOnly(t *testing.T) {
	e := start(t)
	id := e.create("Cards")
	call := func(member string) (int, string) {
		resp, b := e.do("POST", "/api/agent/card_answer", "", map[string]string{"card": "D-1", "answer": "yes"},
			map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(id, member), "X-Rigroll-Factory": id, "X-Rigroll-Member": member})
		return resp.StatusCode, string(b)
	}
	if c, b := call("builder"); c != http.StatusConflict || !strings.Contains(b, "Only the Lead can answer cards.") {
		t.Fatalf("builder: %d %s", c, b)
	}
	if c, b := call("lead"); c != http.StatusConflict || !strings.Contains(b, "There is no decision D-1") {
		t.Fatalf("lead: %d %s", c, b)
	}
}

func TestTaskMoveAndListAreForTheLeadOnly(t *testing.T) {
	e := start(t)
	id := e.create("Line")
	call := func(tool, member string, body map[string]string) (int, string) {
		resp, b := e.do("POST", "/api/agent/"+tool, "", body,
			map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(id, member), "X-Rigroll-Factory": id, "X-Rigroll-Member": member})
		return resp.StatusCode, string(b)
	}
	if c, b := call("task_move", "builder", map[string]string{"id": "T-1", "where": "first"}); c != http.StatusConflict || !strings.Contains(b, "Only the Lead can move tasks.") {
		t.Fatalf("builder: %d %s", c, b)
	}
	if c, b := call("task_move", "lead", map[string]string{"id": "T-9", "where": "first"}); c != http.StatusConflict || !strings.Contains(b, "There is no task T-9.") {
		t.Fatalf("lead: %d %s", c, b)
	}
	if c, b := call("task_list", "builder", map[string]string{}); c != http.StatusConflict {
		t.Fatalf("builder list: %d %s", c, b)
	}
	if c, b := call("task_list", "lead", map[string]string{}); c != 200 || !strings.Contains(b, "No tasks are waiting in line.") {
		t.Fatalf("lead list: %d %s", c, b)
	}
}

func TestOwnersMoveIsOriginCheckedAndSaysWhatIsWrong(t *testing.T) {
	e := start(t)
	id := e.create("Move")
	path := "/api/f/" + id + "/items/T-9/move"
	if resp, _ := e.do("POST", path, "http://evil.example", map[string]string{"where": "first"}, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Origin: %d", resp.StatusCode)
	}
	resp, b := e.do("POST", path, e.origin(), map[string]string{"where": "first"}, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "There is no task T-9.") {
		t.Fatalf("unknown task: %d %s", resp.StatusCode, b)
	}
}

func TestResultsComeWithTotalsAndALimit(t *testing.T) {
	e := start(t)
	id := e.create("Results")
	for _, q := range []string{"?limit=2", "?limit=abc", "?limit=-3", ""} {
		resp, b := e.do("GET", "/api/f/"+id+"/results"+q, "", nil, nil)
		var p struct {
			Rows   []any          `json:"rows"`
			Total  *int           `json:"total"`
			Totals map[string]any `json:"totals"`
		}
		if resp.StatusCode != 200 || json.Unmarshal(b, &p) != nil || p.Rows == nil || p.Total == nil || p.Totals == nil {
			t.Fatalf("%q: %d %s", q, resp.StatusCode, b)
		}
	}
}
