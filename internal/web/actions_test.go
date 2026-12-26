package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// Every page route that changes something, and every member tool, stands
// in the table of actions: with a Lead tool, or with why it has none. A new
// page action without a Lead tool fails here.
func TestEveryPageActionHasALeadTool(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	route := regexp.MustCompile(`HandleFunc\("([A-Z]+) ([^"]+)"`)
	var routes []string
	for _, p := range files {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(p)
		for _, m := range route.FindAllStringSubmatch(string(b), -1) {
			if m[1] != "GET" {
				routes = append(routes, m[1]+" "+m[2])
			}
		}
	}
	if len(routes) < 20 {
		t.Fatalf("found only %d routes: %v", len(routes), routes)
	}
	b, err := os.ReadFile("../factory/rigroll-tools.ts")
	if err != nil {
		t.Fatal(err)
	}
	ts := string(b)
	var tools []string
	for _, m := range regexp.MustCompile(`registerTool\(\{\s*name: "(\w+)"`).FindAllStringSubmatch(ts, -1) {
		tools = append(tools, m[1])
	}
	for _, m := range regexp.MustCompile(`group\(\s*"(\w+)"`).FindAllStringSubmatch(ts, -1) {
		tools = append(tools, m[1])
	}
	for _, gap := range coverageGaps(routes, tools, ts, actions) {
		t.Error(gap)
	}
}

// coverageGaps is what TestEveryPageActionHasALeadTool finds wrong. A route
// or a tool with no row is a gap. A row may name a route or a tool that is
// not there (yet): work on another branch may bring it, and the row is
// ready for it when the two meet.
func coverageGaps(routes, tools []string, ts string, table []*action) []string {
	var gaps []string
	for _, r := range routes {
		var rows []*action
		for _, a := range table {
			if a.Route == r {
				rows = append(rows, a)
			}
		}
		if len(rows) == 0 {
			gaps = append(gaps, r+" is a page action with no row in the table of actions (actions.go): give it a Lead tool, or a Why")
		}
		for _, a := range rows {
			if a.Tool == "" && a.Why == "" {
				gaps = append(gaps, r+" ("+a.Name+") has neither a Lead tool nor a Why")
			}
		}
	}
	has := map[string]bool{}
	for _, n := range tools {
		has[n] = true
		found := false
		for _, a := range table {
			if a.Tool == n {
				found = true
			}
		}
		if !found {
			gaps = append(gaps, "the tool "+n+" has no row in the table of actions")
		}
	}
	names := map[string]bool{}
	for _, a := range table {
		if names[a.Name] {
			gaps = append(gaps, "two rows are called "+a.Name)
		}
		names[a.Name] = true
		if a.Verb != "" && has[a.Tool] && !strings.Contains(ts, `"`+a.Verb+`"`) {
			gaps = append(gaps, a.Name+": rigroll-tools.ts does not offer the action "+a.Verb)
		}
		if a.Route != "" && a.Tool == "" && a.Why == "" {
			gaps = append(gaps, a.Name+" has a route and neither a tool nor a Why")
		}
	}
	return gaps
}

// A row for a route or tool another branch brings is fine; a route or a
// tool without a row is not.
func TestCoverageAcceptsARowAheadOfItsRoute(t *testing.T) {
	table := []*action{
		{Name: "a.here", Tool: "here_tool", Route: "POST /here"},
		{Name: "a.ahead", Tool: "later_tool", Route: "DELETE /later"},
		{Name: "a.group", Tool: "later_group", Verb: "go"},
	}
	if g := coverageGaps([]string{"POST /here"}, []string{"here_tool"}, "", table); len(g) != 0 {
		t.Fatalf("rows ahead of their route and tool: %v", g)
	}
	g := coverageGaps([]string{"POST /here", "PUT /new"}, []string{"here_tool", "new_tool"}, "", table)
	if len(g) != 2 || !strings.Contains(g[0], "PUT /new is a page action with no row") || !strings.Contains(g[1], "the tool new_tool has no row") {
		t.Fatalf("gaps: %v", g)
	}
	if g := coverageGaps(nil, []string{"later_group"}, "", table); len(g) != 1 || !strings.Contains(g[0], "does not offer the action go") {
		t.Fatalf("a missing verb: %v", g)
	}
}

// T-55's Remove this seat, route and tool, has its row, so the two
// branches pass together.
func TestRemoveASeatHasItsRow(t *testing.T) {
	a := actionFor("seat_remove", "")
	if a == nil || a.Route != "DELETE /api/f/{id}/roles/{role}" || a.Member {
		t.Fatalf("row: %+v", a)
	}
	if g := coverageGaps([]string{"DELETE /api/f/{id}/roles/{role}"}, []string{"seat_remove"}, "", actions); len(g) != 0 {
		t.Fatalf("gaps: %v", g)
	}
}

type leadEnv struct {
	*env
	id string
}

func (e *leadEnv) call(member, tool string, body map[string]any) (int, string) {
	e.t.Helper()
	resp, b := e.do("POST", "/api/agent/"+tool, "", body,
		map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(e.id, member), "X-Rigroll-Factory": e.id, "X-Rigroll-Member": member})
	var out struct{ Result, Error string }
	json.Unmarshal(b, &out)
	return resp.StatusCode, out.Result + out.Error
}

func (e *leadEnv) lead(tool string, body map[string]any) string {
	e.t.Helper()
	c, b := e.call("lead", tool, body)
	if c != 200 {
		e.t.Fatalf("%s %v: %d %s", tool, body, c, b)
	}
	return b
}

func (e *leadEnv) refused(tool string, body map[string]any, want string) {
	e.t.Helper()
	c, b := e.call("lead", tool, body)
	if c != http.StatusConflict || !strings.Contains(b, want) {
		e.t.Fatalf("%s %v: %d %s, want %q", tool, body, c, b, want)
	}
}

func (e *leadEnv) f() *factory.Factory { return e.hub.Factory(e.id) }

// activity waits for a line in the team's activity.
func (e *leadEnv) activity(want string) {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, ev := range e.f().Since(0) {
			if ev.Kind == "note" && strings.Contains(ev.Text, want) {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	var got []string
	for _, ev := range e.f().Since(0) {
		if ev.Kind == "note" {
			got = append(got, ev.Text)
		}
	}
	e.t.Fatalf("no activity line %q in %q", want, got)
}

func startLead(t *testing.T) *leadEnv {
	e := start(t)
	return &leadEnv{env: e, id: e.create("Parity")}
}

// Every one of the Lead's grouped actions is refused for every other member.
func TestLeadActionsAreRefusedForOtherMembers(t *testing.T) {
	e := startLead(t)
	n := 0
	for _, a := range actions {
		if a.run == nil || a.Member {
			continue
		}
		for _, m := range []string{"analyst", "builder", "reviewer", "builder-1"} {
			c, b := e.call(m, a.Tool, map[string]any{"action": a.Verb, "reason": "try", "member": "builder"})
			want := "Only the Lead can use " + a.Tool + "."
			if a.Name == "seat.remove" { // no crew named: SeatRemoveTool answers
				want = "Only the Lead can remove a seat."
			}
			if c != http.StatusConflict || b != want {
				t.Fatalf("%s %s by %s: %d %s", a.Tool, a.Verb, m, c, b)
			}
			n++
		}
	}
	if n < 30*4 {
		t.Fatalf("only %d calls", n)
	}
}

// Each action reaches the factory for the Lead: none is refused as not the
// Lead's.
func TestTheLeadCanDoWhatTheOwnerCan(t *testing.T) {
	e := startLead(t)
	for _, a := range actions {
		if a.run == nil || a.Member {
			continue
		}
		c, b := e.call("lead", a.Tool, map[string]any{"action": a.Verb, "reason": "the owner asked", "member": "reviewer"})
		if strings.Contains(b, "Only the Lead") || strings.Contains(b, "needs an action") || c == http.StatusNotFound || c == http.StatusUnauthorized {
			t.Fatalf("%s %s: %d %s", a.Tool, a.Verb, c, b)
		}
	}
	// And some in full.
	e.lead("team_seat", map[string]any{"action": "set", "member": "builder", "thinking": "high", "reason": "harder work"})
	e.activity("The Lead changed Builder's settings (thinking high): harder work.")
	e.lead("team_seat", map[string]any{"action": "bounds", "member": "builder", "lowest": 1, "highest": 3, "reason": "three tasks wait"})
	e.activity("The Lead set Builder's lowest to 1 and highest to 3: three tasks wait. To undo: Settings, Members sets them back.")
	e.lead("team_seat", map[string]any{"action": "scale", "member": "builder", "count": 4, "anyway": true, "reason": "a big day"})
	e.activity("The Lead fixed Builder at 4 copies: a big day. To undo: Automatic on its tab gives it back.")
	if p := e.f().Scale().Pins["builder"]; p == nil || p.N != 4 || p.By != "lead" {
		t.Fatalf("pin %+v", p)
	}
	e.lead("team_settings", map[string]any{"action": "set", "teamCap": 8, "idleMinutes": 3, "reason": "more room"})
	if c := e.f().Config(); *c.TeamCap != 8 || *c.IdleSeconds != 180 {
		t.Fatalf("config %+v", c)
	}
	e.activity("The Lead changed the team's settings (team cap 8, idle wait 3 minutes): more room.")
	e.lead("team_notes", map[string]any{"action": "add", "member": "builder", "text": "Use make.", "reason": "the owner said so"})
	if out := e.lead("team_notes", map[string]any{"action": "list", "member": "builder"}); !strings.Contains(out, "N-1: Use make.") {
		t.Fatalf("notes: %s", out)
	}
	e.lead("team_notes", map[string]any{"action": "remove", "member": "builder", "id": "N-1", "reason": "old"})
	if len(e.f().Notes("builder")) != 0 {
		t.Fatal("the note is still there")
	}
	out := e.lead("team_read", map[string]any{})
	var v map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, k := range []string{"team", "tasks", "cards", "scale", "money", "settings", "actions"} {
		if v[k] == nil {
			t.Fatalf("team_read has no %s: %s", k, out)
		}
	}
	if !strings.Contains(string(v["team"]), `"name":"builder"`) || !strings.Contains(string(v["actions"]), `"how":"asks the owner"`) {
		t.Fatalf("team_read: %s", out)
	}
}

// The guards that protect the team from a mistaken Lead, in plain words.
func TestTheLeadsGuards(t *testing.T) {
	e := startLead(t)
	e.refused("team_seat", map[string]any{"action": "set", "member": "builder", "thinking": "high"}, "Say why, in a few plain words (reason)")
	e.refused("team_seat", map[string]any{"reason": "x"}, "team_seat needs an action: one of set, order, stop")
	for _, verb := range []string{"stop", "fresh", "compact"} {
		e.refused("team_seat", map[string]any{"action": verb, "member": "lead", "reason": "x"}, "You are the Lead: you cannot ")
	}
	for _, body := range []map[string]any{{"action": "scale", "count": 2}, {"action": "bounds", "lowest": 1, "highest": 2}} {
		body["member"], body["reason"] = "lead", "x"
		e.refused("team_seat", body, "You are the Lead: you cannot scale yourself: the Lead always runs as exactly one.")
	}
	e.refused("team_seat", map[string]any{"action": "scale", "member": "builder", "count": 0, "anyway": true, "reason": "x"},
		"Builder works the build stage of the blueprint, so the Lead cannot fix it at 0 copies")
	e.refused("team_seat", map[string]any{"action": "scale", "member": "builder", "count": 4, "reason": "x"}, "To go past them, use team_seat (action scale) with anyway true")
	e.refused("team_seat", map[string]any{"action": "set", "member": "lead", "toolsOff": []string{"team_seat"}, "reason": "x"},
		"You are the Lead: you cannot change your own tools or prompt; the owner can, on your tab.")
	e.refused("team_seat", map[string]any{"action": "set", "member": "lead", "sections": map[string]string{"role": "x"}, "reason": "x"},
		"You are the Lead: you cannot change your own tools or prompt")
	e.lead("team_seat", map[string]any{"action": "set", "member": "lead", "thinking": "high", "reason": "harder thinking"})
	e.refused("team_card", map[string]any{"action": "answer", "card": "D-9", "answer": "yes", "reason": "x"}, "There is no decision D-9.")
}

// What needs the owner's approval becomes an approve card; it runs on Yes,
// not on No, once for the same call, never by auto mode or the Lead, and at
// once when the owner lets the Lead.
func TestApproveCards(t *testing.T) {
	e := startLead(t)
	e.do("PATCH", "/api/f/"+e.id+"/config", e.origin(), map[string]any{"auto": true}, nil)
	money := map[string]any{"action": "money", "spendLimit": 25, "reason": "a long run today"}
	out := e.lead("team_settings", money)
	m := regexp.MustCompile(`card (D-\d+) \((C-\d+)\)`).FindStringSubmatch(out)
	if m == nil || !strings.Contains(out, "Nothing is done until they answer") {
		t.Fatalf("no card: %s", out)
	}
	card, item := m[1], m[2]
	if c := e.f().Config(); c.SpendLimit != nil {
		t.Fatalf("changed before the Yes: %v", *c.SpendLimit)
	}
	if again := e.lead("team_settings", money); !strings.Contains(again, "waits on the owner already, on card "+card) {
		t.Fatalf("second call: %s", again)
	}
	reworded := map[string]any{"reason": "a long run, today", "spendLimit": 25, "action": "money"}
	if again := e.lead("team_settings", reworded); !strings.Contains(again, "waits on the owner already, on card "+card) {
		t.Fatalf("reworded call: %s", again)
	}
	e.activity("The Lead asks you to approve: change the money settings (daily limit $25) (" + card + "). Reason: a long run today")
	e.refused("team_card", map[string]any{"action": "answer", "card": card, "answer": "yes", "reason": "x"}, "Only the owner answers it")
	e.refused("card_answer", map[string]any{"card": card, "answer": "yes"}, "Only the owner answers it")
	// Auto mode leaves it for the owner.
	time.Sleep(100 * time.Millisecond)
	if it, _ := e.f().Item(item); it.Decisions[0].Answer != "" {
		t.Fatalf("answered by %s", it.Decisions[0].By)
	}
	if resp, b := e.do("POST", "/api/f/"+e.id+"/decisions/"+card, e.origin(), map[string]string{"answer": "yes"}, nil); resp.StatusCode != 200 {
		t.Fatalf("yes: %d %s", resp.StatusCode, b)
	}
	e.activity("On your Yes, the Lead changed the money settings (daily limit $25): a long run today.")
	waitFor(t, func() bool { c := e.f().Config(); return c.SpendLimit != nil && *c.SpendLimit == 25 })
	waitFor(t, func() bool {
		it, _ := e.f().Item(item)
		return strings.Contains(it.Decisions[0].Result, "The owner said Yes to "+card) && it.State == "done"
	})

	// No: nothing is done.
	out = e.lead("team_settings", map[string]any{"action": "auto", "auto": false, "reason": "I want to check each step"})
	card = regexp.MustCompile(`card (D-\d+)`).FindStringSubmatch(out)[1]
	e.do("POST", "/api/f/"+e.id+"/decisions/"+card, e.origin(), map[string]string{"answer": "no"}, nil)
	e.activity("The owner said No to " + card)
	if !e.f().Config().Auto {
		t.Fatal("auto mode was switched off on a No")
	}

	// The owner lets the Lead change the money without asking.
	list := func() []ActionInfo {
		_, b := e.do("GET", "/api/f/"+e.id+"/actions", "", nil, nil)
		var v struct{ Ask []ActionInfo }
		json.Unmarshal(b, &v)
		return v.Ask
	}
	if l := list(); len(l) != 6 || l[0].Key != factory.ActMoney || l[0].Free {
		t.Fatalf("the list: %+v", l)
	}
	e.do("PATCH", "/api/f/"+e.id+"/config", e.origin(), map[string]any{"leadFree": map[string]bool{factory.ActMoney: true}}, nil)
	if l := list(); !l[0].Free {
		t.Fatalf("not free: %+v", l)
	}
	if out := e.lead("team_settings", map[string]any{"action": "money", "spendLimit": 30, "reason": "more today"}); out != "Changed." {
		t.Fatalf("free: %s", out)
	}
	if c := e.f().Config(); *c.SpendLimit != 30 {
		t.Fatalf("limit %v", *c.SpendLimit)
	}
	e.activity("The Lead changed the money settings (daily limit $30): more today.")
	// The list itself always asks.
	if out := e.lead("team_settings", map[string]any{"action": "lead_free", "leadFree": map[string]bool{"settings.auto": true}, "reason": "x"}); !strings.Contains(out, "needs the owner's Yes") {
		t.Fatalf("lead_free: %s", out)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Stopping a copy at work needs anyway, so the Lead never cuts a stage
// short without saying so.
func TestTheLeadStopsAWorkingCopyOnlyWithAnyway(t *testing.T) {
	e0 := start(t)
	turn := pitest.NewGate(t) // never opened: the stop ends the turn
	pitest.Use(t, pitest.Rule{Match: "Take your time", Reply: "done", Until: turn.File})
	e := &leadEnv{env: e0, id: e0.create("Busy")}
	if resp, b := e.do("POST", "/api/f/"+e.id+"/say", e.origin(), map[string]string{"member": "builder", "text": "Take your time"}, nil); resp.StatusCode != 200 {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	waitFor(t, func() bool { c, _ := e.f().WorkingOn("builder"); return c != "" })
	e.refused("team_seat", map[string]any{"action": "stop", "member": "builder", "reason": "wrong task"}, "Builder is working now, and stopping it would cut that work short. Send it again with anyway true")
	e.lead("team_seat", map[string]any{"action": "stop", "member": "builder", "anyway": true, "reason": "wrong task"})
	e.activity("The Lead stopped Builder's turn: wrong task. To undo: Continue on the task goes on from there.")
}
