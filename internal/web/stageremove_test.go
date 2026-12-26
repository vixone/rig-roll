package web

import (
	"slices"
	"strings"
	"testing"

	"rigroll/internal/hub"
)

// Remove a stage (T-317): the owner's route, the Lead's tool and the parent
// Lead's reach into its crew.

func (e *teamsEnv) stages(id string) string {
	var out []string
	for _, s := range e.hub.Factory(id).Def().Blueprint.Root.Stages {
		out = append(out, s.Name)
	}
	return strings.Join(out, " ")
}

func TestTheOwnerAndTheLeadRemoveAStage(t *testing.T) {
	e := startTeams(t)
	resp, b := e.do("DELETE", "/api/f/"+e.self+"/stages/review", e.origin(), nil, nil)
	if resp.StatusCode != 409 || !strings.Contains(string(b), "by condition") {
		t.Fatalf("review: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do("DELETE", "/api/f/"+e.self+"/stages/understand", e.origin(), nil, nil)
	if resp.StatusCode != 200 || e.stages(e.self) != "build review" {
		t.Fatalf("understand: %d %s, stages %s", resp.StatusCode, b, e.stages(e.self))
	}
	if !noted(e.hub.Factory(e.self), "You removed the stage understand from the blueprint.") {
		t.Fatal("no line for the owner's removal")
	}

	body := map[string]any{"action": "remove_stage", "stage": "understand"}
	if c, b := e.tool(e.other, "lead", "team_seat", body); c != 409 || !strings.Contains(b, "Say why") {
		t.Fatalf("no reason: %d %s", c, b)
	}
	if c, b := e.lead(e.other, "team_seat", body); c != 200 {
		t.Fatalf("the Lead: %d %s", c, b)
	}
	if !noted(e.hub.Factory(e.other), "The Lead removed the stage understand from the blueprint: the owner asked.") {
		t.Fatal("no line for the Lead's removal")
	}
}

func TestTheParentLeadRemovesAStageAndASeatInItsCrew(t *testing.T) {
	e := startTeams(t)
	made, err := e.hub.MakeCrew(e.self, hub.CrewRequest{Name: "Helpers", Template: "starter", Prompt: "Work handed over."})
	if err != nil {
		t.Fatal(err)
	}
	crew, f := made.ID, e.hub.Factory(made.ID)
	call := func(tool string, body map[string]any) (int, string) {
		t.Helper()
		body["team"] = "Helpers"
		return e.lead(e.self, tool, body)
	}
	if c, b := call("seat_remove", map[string]any{"role": "analyst"}); c != 409 || !strings.Contains(b, "or remove the stage") {
		t.Fatalf("a seat a stage names: %d %s", c, b)
	}
	if c, b := call("team_seat", map[string]any{"action": "remove_stage", "stage": "understand"}); c != 200 || e.stages(crew) != "build review" {
		t.Fatalf("remove_stage: %d %s, stages %s", c, b, e.stages(crew))
	}
	if c, b := call("seat_remove", map[string]any{"role": "analyst"}); c != 200 || !strings.Contains(b, "In the crew Helpers: ") {
		t.Fatalf("seat_remove: %d %s", c, b)
	}
	if slices.Contains(f.MemberNames(), "analyst") {
		t.Fatalf("still there: %v", f.MemberNames())
	}
	for _, want := range []string{
		"The Lead of Self removed the stage understand from the blueprint: the owner asked.",
		"The Lead of Self removed the seat analyst: the owner asked.",
	} {
		if !noted(f, want) {
			t.Errorf("the crew's activity lacks %q", want)
		}
	}
	if noted(f, "The Lead removed Analyst") || noted(f, "You removed") {
		t.Error("a line that names someone else")
	}
	// Only the parent's Lead reaches the crew.
	for _, c := range []struct{ fid, tool string }{{e.other, "team_seat"}, {e.other, "seat_remove"}} {
		body := map[string]any{"team": "Helpers", "action": "remove_stage", "stage": "review", "role": "builder"}
		if code, b := e.lead(c.fid, c.tool, body); code != 409 {
			t.Errorf("%s from another team: %d %s", c.tool, code, b)
		}
	}
}
