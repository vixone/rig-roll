package web

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

// teamReadParts are the parts of team_read, all first.
var teamReadParts = []string{"all", "team", "tasks", "cards", "scale", "money", "settings", "results", "flow", "actions"}

// seededTeam is the team team_read is measured on: the starter's four
// seats, each with a Pi's worth of tools, ten tasks and a Team size log
// of at least 100 lines.
func seededTeam(t *testing.T) *leadEnv {
	t.Helper()
	e := startLead(t)
	f := e.f()
	if n := len(f.Members()); n != 4 {
		t.Fatalf("the starter team has %d seats, want 4", n)
	}
	for _, m := range f.Members() {
		var tools []factory.ToolInfo
		for i := 0; i < 30; i++ {
			tools = append(tools, factory.ToolInfo{Name: fmt.Sprintf("tool_%02d", i), Active: true, Source: "extension",
				Description: strings.Repeat("What the tool does, in plain words. ", 10),
				Parameters:  `{"type":"object","properties":{"action":{"type":"string","description":"` + strings.Repeat("one of a few verbs ", 20) + `"}}}`})
		}
		f.SetTools(m.Name, tools)
	}
	for i := 1; i <= 10; i++ {
		e.lead("team_task", map[string]any{"action": "create", "title": fmt.Sprintf("Task number %d", i),
			"text": strings.Repeat(fmt.Sprintf("Task %d asks for a change to the page. ", i), 8), "reason": "seeding"})
	}
	for i := 0; i < 100; i++ {
		e.lead("team_seat", map[string]any{"action": "bounds", "member": "reviewer", "lowest": 1, "highest": 2 + i%2,
			"reason": fmt.Sprintf("seeding the Team size log, line %d", i)})
	}
	if n := len(f.Scale().Entries); n < 100 {
		t.Fatalf("the Team size log has %d lines, want 100", n)
	}
	return e
}

// TestTeamRead seeds one team and reads it every way the Lead can.
func TestTeamRead(t *testing.T) {
	e := seededTeam(t)
	for _, c := range []struct {
		name string
		run  func(*testing.T, *leadEnv)
	}{{"PartsStayShort", teamReadPartsStayShort}, {"LeavesTheDetailOut", teamReadLeavesTheDetailOut},
		{"ScaleLimit", teamReadScaleLimit}, {"OneSeatInFull", teamReadOneSeatInFull}} {
		t.Run(c.name, func(t *testing.T) {
			sub := *e.env
			sub.t = t
			c.run(t, &leadEnv{env: &sub, id: e.id})
		})
	}
}

// readSizes is the size in characters of each part of team_read.
func readSizes(e *leadEnv) map[string]int {
	out := map[string]int{}
	for _, what := range teamReadParts {
		out[what] = len(e.lead("team_read", map[string]any{"what": what}))
	}
	return out
}

// Every part of team_read is safe to call at any time: short enough that
// the Lead never has to stay away from one.
func teamReadPartsStayShort(t *testing.T, e *leadEnv) {
	sizes := readSizes(e)
	for _, what := range teamReadParts {
		t.Logf("team_read %s: %d characters", what, sizes[what])
		max := 6000
		if what == "all" {
			max = 20000
		}
		if sizes[what] > max {
			t.Errorf("team_read %s is %d characters, over %d", what, sizes[what], max)
		}
	}
}

// team and scale leave out prompts, tool texts and the old Team size lines.
func teamReadLeavesTheDetailOut(t *testing.T, e *leadEnv) {
	team := e.lead("team_read", map[string]any{"what": "team"})
	for _, no := range []string{"What the tool does", "tool_00", "promptSections", "## "} {
		if strings.Contains(team, no) {
			t.Errorf("team_read team carries %q: %s", no, team)
		}
	}
	for _, yes := range []string{`"name":"builder"`, `"name":"builder-1"`, `"context":`, `"model":`, `"thinking":`, `"leadQueue":`} {
		if !strings.Contains(team, yes) {
			t.Errorf("team_read team has no %s: %s", yes, team)
		}
	}
	if n := scaleLog(t, e, nil); n != 10 {
		t.Errorf("team_read scale gives %d log lines, want the newest 10", n)
	}
}

// scaleLog is how many Team size lines team_read scale gives with limit.
func scaleLog(t *testing.T, e *leadEnv, limit any) int {
	t.Helper()
	body := map[string]any{"what": "scale"}
	if limit != nil {
		body["limit"] = limit
	}
	var v struct {
		Scale struct {
			Log   []struct{ Seq int }     `json:"log"`
			Seats []struct{ Name string } `json:"seats"`
		} `json:"scale"`
	}
	out := e.lead("team_read", body)
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(v.Scale.Seats) != 4 {
		t.Errorf("team_read scale has %d seats: %s", len(v.Scale.Seats), out)
	}
	for i := 1; i < len(v.Scale.Log); i++ {
		if v.Scale.Log[i].Seq >= v.Scale.Log[i-1].Seq {
			t.Fatalf("the log is not newest first: %s", out)
		}
	}
	return len(v.Scale.Log)
}

// limit gives more Team size lines, one slice at a time.
func teamReadScaleLimit(t *testing.T, e *leadEnv) {
	for _, c := range []struct {
		limit any
		want  int
	}{{50, 50}, {5, 5}, {0, 10}, {-3, 10}, {1000, len(e.f().Scale().Entries)}} {
		if n := scaleLog(t, e, c.limit); n != c.want {
			t.Errorf("limit %v: %d lines, want %d", c.limit, n, c.want)
		}
	}
}

// member with what team gives that one seat in full, and no other.
func teamReadOneSeatInFull(t *testing.T, e *leadEnv) {
	e.lead("team_notes", map[string]any{"action": "add", "member": "builder", "text": "Use make.", "reason": "the owner said so"})
	builder, _, _ := e.f().PromptSections("builder")
	analyst, _, _ := e.f().PromptSections("analyst")
	if builder["role"] == "" || analyst["role"] == "" || builder["role"] == analyst["role"] {
		t.Fatalf("the starter's role sections: %q, %q", builder["role"], analyst["role"])
	}
	for _, who := range []string{"builder", "builder-1"} {
		out := e.lead("team_read", map[string]any{"what": "team", "member": who})
		var v struct {
			Team struct {
				Seat           factory.MemberInfo `json:"seat"`
				PromptSections map[string]string  `json:"promptSections"`
				Notes          int                `json:"notes"`
			} `json:"team"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if v.Team.Seat.Name != "builder" || v.Team.PromptSections["role"] != builder["role"] || v.Team.Notes != 1 || len(v.Team.Seat.Tools) != 30 {
			t.Fatalf("member %s: %s", who, out)
		}
		if v.Team.Seat.ToolsOff == nil {
			t.Errorf("member %s has no toolsOff: %s", who, out)
		}
		for _, other := range []string{`"name":"analyst"`, `"name":"reviewer"`, `"name":"lead"`, analyst["role"]} {
			if strings.Contains(out, other) {
				t.Errorf("member %s carries another seat (%.40q): %s", who, other, out)
			}
		}
	}
	// Without what, member means team.
	if out := e.lead("team_read", map[string]any{"member": "reviewer"}); !strings.Contains(out, `"promptSections"`) {
		t.Errorf("member without what: %s", out)
	}
	c, out := e.call("lead", "team_read", map[string]any{"what": "team", "member": "nobody"})
	if c == 200 || !strings.Contains(out, `no seat or copy called "nobody". Its seats: lead, analyst, builder, reviewer.`) {
		t.Errorf("unknown member: %d %s", c, out)
	}
	c, out = e.call("lead", "team_read", map[string]any{"what": "scale", "member": "builder"})
	if c == 200 || !strings.Contains(out, "member works with what team") {
		t.Errorf("member with scale: %d %s", c, out)
	}
	c, out = e.call("lead", "team_read", map[string]any{"what": "everything"})
	if c == 200 || !strings.Contains(out, "what is one of all, team, tasks") {
		t.Errorf("unknown what: %d %s", c, out)
	}
}
