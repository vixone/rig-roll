package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/builder"
	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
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
	// By lane (lanes, L1): the same rules, and the lane must be one.
	if c, b := call("task_move", "builder", map[string]string{"id": "T-1", "lane": "building", "seen": "waiting"}); c != http.StatusConflict || !strings.Contains(b, "Only the Lead can move tasks.") {
		t.Fatalf("builder lane: %d %s", c, b)
	}
	if c, b := call("task_move", "lead", map[string]string{"id": "T-9", "lane": "building", "seen": "waiting"}); c != http.StatusConflict || !strings.Contains(b, "There is no task T-9.") {
		t.Fatalf("lead lane: %d %s", c, b)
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

// The owner pins and bounds a role over the page's API, Origin checked and
// refused in plain words; the Scaling list reads them back.
func TestScaleRouteIsOriginCheckedAndPlain(t *testing.T) {
	e := start(t)
	id := e.create("Scale")
	path := "/api/f/" + id + "/roles/builder/scale"
	if resp, _ := e.do("PUT", path, "", map[string]any{"pin": 4, "anyway": true}, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("without Origin: %d", resp.StatusCode)
	}
	refused := func(p string, body map[string]any, want string) {
		t.Helper()
		resp, b := e.do("PUT", p, e.origin(), body, nil)
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), want) {
			t.Fatalf("%v: %d %s", body, resp.StatusCode, b)
		}
	}
	refused(path, map[string]any{"lowest": 3, "highest": 2}, "Builder: highest must be at least lowest.")
	refused(path, map[string]any{"lowest": 1}, "Give both lowest and highest.")
	refused(path, map[string]any{"pin": 4}, "Builder's highest is 3. Fix it at 4 anyway?")
	// The page asks the confirm field's words and sends the pin again.
	if _, b := e.do("PUT", path, e.origin(), map[string]any{"pin": 4}, nil); !strings.Contains(string(b), `"confirm":"Builder's highest is 3. Fix it at 4 anyway?"`) {
		t.Fatalf("no confirm: %s", b)
	}
	refused(path, map[string]any{}, "Send a fixed number")
	refused("/api/f/"+id+"/roles/lead/scale", map[string]any{"pin": 4}, "Lead leads the team and always runs as exactly one")
	if resp, b := e.do("PUT", path, e.origin(), map[string]any{"pin": 4, "anyway": true}, nil); resp.StatusCode != 200 {
		t.Fatalf("pin: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("PUT", "/api/f/"+id+"/roles/reviewer/scale", e.origin(), map[string]any{"lowest": 0, "highest": 2}, nil); resp.StatusCode != 200 {
		t.Fatalf("bounds: %d %s", resp.StatusCode, b)
	}
	_, b := e.do("GET", "/api/f/"+id+"/scale", "", nil, nil)
	var v factory.ScaleView
	json.Unmarshal(b, &v)
	if v.Pins["builder"] == nil || v.Pins["builder"].N != 4 || v.TeamCap != 6 || !strings.HasPrefix(v.Summary, "Team: ") || len(v.Entries) < 2 {
		t.Fatalf("the list: %s", b)
	}
	for _, r := range v.Roles {
		if r.Name == "reviewer" && (r.Lowest != 0 || r.Highest != 2) {
			t.Fatalf("reviewer: %+v", r)
		}
	}
}

// The page's scale control saves the range and the choice in one call;
// a refusal changes nothing, and past the new highest it asks first.
func TestTheScaleControlSavesInOneCall(t *testing.T) {
	e := start(t)
	id := e.create("Size")
	path := "/api/f/" + id + "/roles/builder/scale"
	put := func(body map[string]any) (int, string) {
		resp, b := e.do("PUT", path, e.origin(), body, nil)
		return resp.StatusCode, string(b)
	}
	builder := func() factory.ScaleRoleView {
		_, b := e.do("GET", "/api/f/"+id+"/scale", "", nil, nil)
		var v factory.ScaleView
		json.Unmarshal(b, &v)
		for _, r := range v.Roles {
			if r.Name == "builder" {
				return r
			}
		}
		t.Fatal("no builder")
		return factory.ScaleRoleView{}
	}
	if c, b := put(map[string]any{"lowest": 1, "highest": 4, "pin": 2}); c != 200 || !strings.Contains(b, "Builder is fixed at 2") {
		t.Fatalf("range and fixed: %d %s", c, b)
	}
	if r := builder(); r.Lowest != 1 || r.Highest != 4 || r.Pin == nil || r.Pin.N != 2 {
		t.Fatalf("%+v", r)
	}
	if c, b := put(map[string]any{"lowest": 1, "highest": 3, "pin": nil}); c != 200 || !strings.Contains(b, "back to rig-roll decides") {
		t.Fatalf("range and rig-roll decides: %d %s", c, b)
	}
	if r := builder(); r.Highest != 3 || r.Pin != nil {
		t.Fatalf("%+v", r)
	}
	c, b := put(map[string]any{"lowest": 1, "highest": 2, "pin": 3})
	if c != http.StatusBadRequest || !strings.Contains(b, `"confirm":"Builder's highest is 2. Fix it at 3 anyway?"`) {
		t.Fatalf("past highest: %d %s", c, b)
	}
	for _, body := range []map[string]any{
		{"lowest": 1, "highest": 3, "pin": 9, "anyway": true},
		{"lowest": 3, "highest": 1, "pin": nil},
		{"lowest": 1, "highest": 3, "pin": "two"},
	} {
		if c, b := put(body); c != http.StatusBadRequest {
			t.Fatalf("%v: %d %s", body, c, b)
		}
		if r := builder(); r.Lowest != 1 || r.Highest != 3 || r.Pin != nil {
			t.Fatalf("%v half applied: %+v", body, r)
		}
	}
	if c, b := put(map[string]any{"lowest": 1, "highest": 2, "pin": 3, "anyway": true}); c != 200 {
		t.Fatalf("anyway: %d %s", c, b)
	}
	if r := builder(); r.Highest != 2 || r.Pin == nil || r.Pin.N != 3 {
		t.Fatalf("%+v", r)
	}
	if resp, b := e.do("PUT", "/api/f/"+id+"/roles/lead/scale", e.origin(), map[string]any{"lowest": 1, "highest": 2, "pin": nil}, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "always runs as exactly one") {
		t.Fatalf("lead: %d %s", resp.StatusCode, b)
	}
}

// scale_role is the Lead's alone, within a role's highest, and never over
// an owner's pin.
func TestScaleRoleIsForTheLeadWithinHighest(t *testing.T) {
	e := start(t)
	id := e.create("Scale")
	call := func(member string, body map[string]any) (int, string) {
		resp, b := e.do("POST", "/api/agent/scale_role", "", body,
			map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(id, member), "X-Rigroll-Factory": id, "X-Rigroll-Member": member})
		return resp.StatusCode, string(b)
	}
	if c, b := call("builder-1", map[string]any{"role": "builder", "count": 1, "why": "x"}); c != http.StatusConflict || !strings.Contains(b, "Only the Lead can change how many copies") {
		t.Fatalf("builder: %d %s", c, b)
	}
	if c, b := call("lead", map[string]any{"role": "builder", "count": 4, "why": "four tasks"}); c != http.StatusConflict || !strings.Contains(b, "To go past them, use team_seat") {
		t.Fatalf("above highest: %d %s", c, b)
	}
	if c, b := call("lead", map[string]any{"role": "builder", "count": 1, "why": "one is enough"}); c != 200 || !strings.Contains(b, "Builder is fixed at 1") {
		t.Fatalf("within: %d %s", c, b)
	}
	if c, b := call("lead", map[string]any{"role": "builder", "count": "auto", "why": "done"}); c != 200 || !strings.Contains(b, "back to rig-roll decides") {
		t.Fatalf("auto: %d %s", c, b)
	}
	if resp, b := e.do("PUT", "/api/f/"+id+"/roles/builder/scale", e.origin(), map[string]any{"pin": 1}, nil); resp.StatusCode != 200 {
		t.Fatalf("owner pin: %d %s", resp.StatusCode, b)
	}
	if c, b := call("lead", map[string]any{"role": "builder", "count": "auto", "why": "done"}); c != http.StatusConflict || !strings.Contains(b, "Builder is fixed by the owner. Only the owner can change that") {
		t.Fatalf("over the owner's pin: %d %s", c, b)
	}
}

// The three scaling fields of Factory config are patched and read back on
// the factory, and bad values are refused in plain words.
func TestScalingConfigRoundTrips(t *testing.T) {
	e := start(t)
	id := e.create("Config")
	path := "/api/f/" + id + "/config"
	for body, want := range map[string]string{
		`{"teamCap": 0}`:         "The team cap is a number of copies, 1 or more",
		`{"idleMinutes": -1}`:    "Stop idle copies after a number of minutes",
		`{"slowAtPercent": 120}`: "Slow down at a percent of the daily limit, from 1 to 100.",
	} {
		var v any
		json.Unmarshal([]byte(body), &v)
		if resp, b := e.do("PATCH", path, e.origin(), v, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), want) {
			t.Fatalf("%s: %d %s", body, resp.StatusCode, b)
		}
	}
	if resp, b := e.do("PATCH", path, e.origin(), map[string]any{"teamCap": 4, "idleMinutes": 3, "slowAtPercent": 70}, nil); resp.StatusCode != 200 {
		t.Fatalf("patch: %d %s", resp.StatusCode, b)
	}
	_, b := e.do("GET", "/api/f/"+id, "", nil, nil)
	var v FactoryView
	json.Unmarshal(b, &v)
	if v.TeamCap != 4 || v.IdleMinutes != 3 || v.SlowAtPercent != 70 {
		t.Fatalf("read back: %d %v %d", v.TeamCap, v.IdleMinutes, v.SlowAtPercent)
	}
	for _, m := range v.Members {
		if m.Waits == nil {
			t.Fatalf("%s has no waits list", m.Name)
		}
	}
}

// The team-wide scaling switch is patched and read back in the sign.
func TestTheScalingSwitchRoundTrips(t *testing.T) {
	e := start(t)
	id := e.create("Switch")
	read := func() FactoryView {
		_, b := e.do("GET", "/api/f/"+id, "", nil, nil)
		var v FactoryView
		json.Unmarshal(b, &v)
		return v
	}
	if v := read(); !v.Scaling.Enabled || v.Scaling.Text == "" {
		t.Fatalf("by default: %+v", v.Scaling)
	}
	if resp, b := e.do("PATCH", "/api/f/"+id+"/config", e.origin(), map[string]any{"scaling": false}, nil); resp.StatusCode != 200 {
		t.Fatalf("patch: %d %s", resp.StatusCode, b)
	}
	if v := read(); v.Scaling.Enabled || v.Scaling.State != "off" || !strings.HasPrefix(v.Scaling.Text, "Scaling: off · switched off in Settings · ") {
		t.Fatalf("switched off: %+v", v.Scaling)
	}
}

// "Send to Builder-1 now" is checked like every change and refuses a
// message that is not waiting.
func TestSendNowRoute(t *testing.T) {
	e := start(t)
	id := e.create("Now")
	path := "/api/f/" + id + "/waiting/W-1/now"
	if resp, _ := e.do("POST", path, "", map[string]string{"copy": "builder-1"}, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("without Origin: %d", resp.StatusCode)
	}
	if resp, b := e.do("POST", path, e.origin(), map[string]string{"copy": "builder-1"}, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "no longer waiting") {
		t.Fatalf("unknown: %d %s", resp.StatusCode, b)
	}
}

// The Lead edits a task that waits in line; other members cannot, and a
// task that has started is refused in plain words. The owner's page route
// is Origin checked.
func TestTaskEditForTheLeadAndTheOwner(t *testing.T) {
	e := start(t)
	pitest.Use(t, pitest.Rule{Match: `Stage "understand"`, Reply: "Plan.", DelayMs: 8000})
	id := e.create("Edit")
	call := func(tool, member string, body map[string]string) (int, string) {
		resp, b := e.do("POST", "/api/agent/"+tool, "", body,
			map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(id, member), "X-Rigroll-Factory": id, "X-Rigroll-Member": member})
		return resp.StatusCode, string(b)
	}
	f := e.hub.Factory(id)
	// One Builder, and one Analyst before it, so T-2 waits in line while T-1
	// runs.
	for _, role := range []string{"analyst", "builder"} {
		if err := f.SetBounds(role, 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"Make alpha", "Make beta"} {
		if c, b := call("task_create", "lead", map[string]string{"text": text}); c != 200 {
			t.Fatalf("create: %d %s", c, b)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		it, _ := f.Item("T-1")
		if it != nil && it.Branch != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("T-1 did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if c, b := call("task_edit", "builder", map[string]string{"id": "T-2", "text": "Make zeta"}); c != http.StatusConflict || !strings.Contains(b, "Only the Lead can edit tasks.") {
		t.Fatalf("builder: %d %s", c, b)
	}
	if c, b := call("task_edit", "lead", map[string]string{"id": "T-1", "text": "Make zeta"}); c != http.StatusConflict || !strings.Contains(b, "T-1 has already started, so its text is locked. Its title can still be changed.") {
		t.Fatalf("running: %d %s", c, b)
	}
	// The title of a started task still changes: task_edit, team_task edit.
	if c, b := call("task_edit", "lead", map[string]string{"id": "T-1", "title": "Tasks: alpha is made"}); c != 200 || !strings.Contains(b, "Renamed T-1") {
		t.Fatalf("lead rename: %d %s", c, b)
	}
	if c, b := call("team_task", "lead", map[string]string{"action": "edit", "id": "T-1", "title": "Tasks: alpha is made at last", "reason": "clearer"}); c != 200 {
		t.Fatalf("team_task rename: %d %s", c, b)
	}
	if t1, _ := f.Item("T-1"); t1.Title != "Tasks: alpha is made at last" || t1.Run.Request != "Make alpha" {
		t.Fatalf("T-1 %q %q", t1.Title, t1.Run.Request)
	}
	if c, b := call("task_edit", "lead", map[string]string{"id": "T-2", "add": "in blue"}); c != 200 || !strings.Contains(b, "Edited T-2") {
		t.Fatalf("lead: %d %s", c, b)
	}
	path := "/api/f/" + id + "/items/T-2/edit"
	body := map[string]string{"title": "Make zeta", "text": "Make zeta instead"}
	if resp, _ := e.do("POST", path, "http://evil.example", body, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Origin: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", path, "", body, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("no Origin: %d", resp.StatusCode)
	}
	if resp, b := e.do("POST", path, e.origin(), body, nil); resp.StatusCode != 200 {
		t.Fatalf("owner: %d %s", resp.StatusCode, b)
	}
	it, _ := f.Item("T-2")
	if it.Title != "Make zeta" || it.Run.Request != "Make zeta instead" || len(it.Edits) != 2 || it.Edits[1].By != "you" {
		t.Fatalf("T-2 %q %q %+v", it.Title, it.Run.Request, it.Edits)
	}
	if resp, b := e.do("POST", "/api/f/"+id+"/items/T-1/edit", e.origin(), body, nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "T-1 has already started, so its text is locked.") {
		t.Fatalf("owner on running: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("POST", "/api/f/"+id+"/items/T-1/edit", e.origin(), map[string]string{"title": "alpha, my words"}, nil); resp.StatusCode != 200 {
		t.Fatalf("owner rename: %d %s", resp.StatusCode, b)
	}
	if t1, _ := f.Item("T-1"); t1.Title != "alpha, my words" || t1.Run.Request != "Make alpha" {
		t.Fatalf("T-1 after the owner's rename %q %q", t1.Title, t1.Run.Request)
	}
}

// addNearCopy gives a factory the owner's Builder2: a second implement seat
// that no stage names.
func addNearCopy(t *testing.T, e *env, id string) *factory.Factory {
	t.Helper()
	f := e.hub.Factory(id)
	workers := filepath.Join(factory.DefDir(f.Project), "workers")
	b, err := os.ReadFile(filepath.Join(workers, "builder", "worker.md"))
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(workers, "builder2"), 0o755)
	os.WriteFile(filepath.Join(workers, "builder2", "worker.md"), b, 0o644)
	if err := f.Reload(); err != nil {
		t.Fatal(err)
	}
	if f.Member("builder2") == nil {
		t.Fatal("no Builder2")
	}
	return f
}

// seat_remove is the Lead's alone, with a reason the owner reads.
func TestSeatRemoveIsForTheLeadWithAReason(t *testing.T) {
	e := start(t)
	id := e.create("Seats")
	f := addNearCopy(t, e, id)
	call := func(member string, body map[string]any) (int, string) {
		resp, b := e.do("POST", "/api/agent/seat_remove", "", body,
			map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(id, member), "X-Rigroll-Factory": id, "X-Rigroll-Member": member})
		return resp.StatusCode, string(b)
	}
	if c, b := call("builder-1", map[string]any{"role": "builder2", "why": "x"}); c != http.StatusConflict || !strings.Contains(b, "Only the Lead can remove a seat.") {
		t.Fatalf("builder: %d %s", c, b)
	}
	if c, b := call("lead", map[string]any{"role": "builder2"}); c != http.StatusConflict || !strings.Contains(b, "Say why") {
		t.Fatalf("no why: %d %s", c, b)
	}
	if c, b := call("lead", map[string]any{"role": "builder", "why": "x"}); c != http.StatusConflict || !strings.Contains(b, "only seat for the") {
		t.Fatalf("builder seat: %d %s", c, b)
	}
	if c, b := call("lead", map[string]any{"role": "builder2", "why": "the owner asked"}); c != 200 || !strings.Contains(b, "Builder2 is removed.") {
		t.Fatalf("remove: %d %s", c, b)
	}
	if f.Member("builder2") != nil {
		t.Fatal("Builder2 is still there")
	}
	found := false
	for _, ev := range f.Since(0) {
		found = found || ev.Member == "lead" && strings.HasPrefix(ev.Text, "The Lead removed Builder2: the owner asked.")
	}
	if !found {
		t.Fatal("the reason is not in the Lead's thread")
	}
}

// The owner's Remove this seat: Origin checked, the seat goes, a seat the
// team needs is refused.
func TestTheOwnerRemovesASeat(t *testing.T) {
	e := start(t)
	id := e.create("Seats")
	f := addNearCopy(t, e, id)
	path := "/api/f/" + id + "/roles/builder2"
	if resp, _ := e.do("DELETE", path, "http://evil.example", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("another origin: %d", resp.StatusCode)
	}
	if f.Member("builder2") == nil {
		t.Fatal("removed from another origin")
	}
	if resp, b := e.do("DELETE", "/api/f/"+id+"/roles/lead", e.origin(), nil, nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "leads the team and cannot be removed.") {
		t.Fatalf("lead: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("DELETE", path, e.origin(), nil, nil); resp.StatusCode != 200 || !strings.Contains(string(b), "its notes were added to Builder's notes.") {
		t.Fatalf("remove: %d %s", resp.StatusCode, b)
	}
	if f.Member("builder2") != nil {
		t.Fatal("Builder2 is still there")
	}
}

// A member keeps a note with an end and proposes a rule; only the page
// makes a note a rule, and the member finds notes by their words.
func TestNotesHaveRulesAnEndAndASearch(t *testing.T) {
	e := start(t)
	id := e.create("Memory")
	tool := func(name string, body map[string]any) string {
		t.Helper()
		resp, b := e.do("POST", "/api/agent/"+name, "", body,
			map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(id, "builder"), "X-Rigroll-Factory": id, "X-Rigroll-Member": "builder"})
		if resp.StatusCode != 200 {
			return "refused: " + string(b)
		}
		return string(b)
	}
	if out := tool("note_add", map[string]any{"text": "x", "until": "T-9"}); !strings.Contains(out, "There is no task T-9.") {
		t.Fatalf("an unknown task: %s", out)
	}
	if out := tool("note_add", map[string]any{"text": "A changed behaviour has a test.", "rule": true}); !strings.Contains(out, "Kept as N-1 and proposed to the owner as a rule.") {
		t.Fatalf("proposing: %s", out)
	}
	tool("note_add", map[string]any{"text": "Build with make."})
	page := func(method, path string, body any) int {
		resp, _ := e.do(method, "/api/f/"+id+"/members/builder"+path, e.origin(), body, nil)
		return resp.StatusCode
	}
	if code := page("POST", "/notes/N-1/rule", map[string]any{"on": true}); code != 200 {
		t.Fatalf("making a rule: %d", code)
	}
	if code := page("POST", "/rules", map[string]any{"text": "Never push."}); code != 200 {
		t.Fatalf("adding a rule: %d", code)
	}
	if code := page("POST", "/notes/N-7/rule", map[string]any{"on": true}); code != 404 {
		t.Fatalf("a note that is not there: %d", code)
	}
	list := tool("note_list", nil)
	for _, want := range []string{"N-1 (the owner's rule): A changed behaviour has a test.", "N-2: Build with make.", "N-3 (the owner's rule): Never push."} {
		if !strings.Contains(list, want) {
			t.Fatalf("no %q in %s", want, list)
		}
	}
	if out := tool("note_search", map[string]any{"words": "build MAKE"}); !strings.Contains(out, "N-2: Build with make.") || strings.Contains(out, "N-1") {
		t.Fatalf("search: %s", out)
	}
	if out := tool("note_search", map[string]any{"words": "nothing like this"}); !strings.Contains(out, "None of your notes holds all of these words.") {
		t.Fatalf("search with no match: %s", out)
	}
}
