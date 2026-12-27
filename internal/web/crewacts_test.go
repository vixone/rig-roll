package web

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
)

// startCrew is startTeams with the crew Helpers made for Self.
func startCrew(t *testing.T) (*teamsEnv, string) {
	t.Helper()
	e := startTeams(t)
	out, err := e.hub.MakeCrew(e.self, hub.CrewRequest{Name: "Helpers", Template: "starter", Prompt: "build it"})
	if err != nil {
		t.Fatal(err)
	}
	return e, out.ID
}

// lead calls a tool as the Lead of fid, with a reason.
func (e *teamsEnv) lead(fid, tool string, body map[string]any) (int, string) {
	e.t.Helper()
	if body["reason"] == nil {
		body["reason"] = "the owner asked"
	}
	return e.tool(fid, "lead", tool, body)
}

// shape is a team's settings and seats, to see what a call changed.
func (e *teamsEnv) shape(id string) string {
	e.t.Helper()
	f := e.hub.Factory(id)
	var out []string
	for _, body := range []map[string]any{{"what": "settings"}, {"member": "builder"}, {"member": "lead"}} {
		c, b := e.lead(id, "team_read", body)
		if c != 200 {
			e.t.Fatalf("team_read: %d %s", c, b)
		}
		out = append(out, b)
	}
	sum := f.Summary()
	for _, r := range f.Scale().Roles {
		pin := 0
		if r.Pin != nil {
			pin = r.Pin.N
		}
		out = append(out, strings.Join([]string{r.Name, strconv.Itoa(r.Lowest), strconv.Itoa(r.Highest), strconv.Itoa(pin)}, " "))
	}
	return strings.Join(append(out, strconv.Itoa(sum.TeamCap), strconv.Itoa(int(sum.BaseLimit))), "\n")
}

func noted(f *factory.Factory, want string) bool {
	return slices.ContainsFunc(f.Since(0), func(ev factory.Event) bool { return ev.Kind == "note" && strings.Contains(ev.Text, want) })
}

func TestTheLeadSetsUpItsCrew(t *testing.T) {
	e, crew := startCrew(t)
	f := e.hub.Factory(crew)
	parent := e.shape(e.self)
	do := func(team, tool string, body map[string]any) {
		t.Helper()
		body["team"] = team
		if c, b := e.lead(e.self, tool, body); c != 200 || !strings.Contains(b, "In the crew Helpers: ") {
			t.Fatalf("%s %v: %d %s", tool, body, c, b)
		}
	}
	has := func(member, want string) {
		t.Helper()
		c, b := e.lead(e.self, "team_read", map[string]any{"team": "helpers", "member": member})
		if c != 200 || !strings.Contains(b, want) {
			t.Fatalf("%s: %d lacks %q: %s", member, c, want, b)
		}
	}

	do("Helpers", "team_seat", map[string]any{"action": "set", "member": "builder", "model": "anthropic/claude-haiku-4-5", "thinking": "high"})
	has("builder", "claude-haiku-4-5")
	has("builder", `"thinking":"high"`)
	do(crew, "team_seat", map[string]any{"action": "set", "member": "builder", "toolsOff": []string{"send_file"}, "sections": map[string]string{"facts": "Zebras live here."}})
	has("builder", "Zebras live here.")
	for _, m := range f.Members() {
		if want := m.Name == "builder"; slices.Contains(m.ToolsOff, "send_file") != want {
			t.Fatalf("tools off: %s %v", m.Name, m.ToolsOff)
		}
	}
	// The crew's Lead too: the guard on one's own seat is not about a crew.
	do("helpers", "team_seat", map[string]any{"action": "set", "member": "lead", "thinking": "low", "sections": map[string]string{"facts": "Okapis too."}})
	has("lead", "Okapis too.")
	do("helpers", "team_seat", map[string]any{"action": "bounds", "member": "builder", "lowest": 2, "highest": 10})
	do("helpers", "team_settings", map[string]any{"action": "set", "check": "true", "teamCap": 14, "tasksAtOnce": 3, "scaling": false})
	do("helpers", "team_seat", map[string]any{"action": "scale", "member": "builder", "count": 7})
	do("helpers", "team_settings", map[string]any{"action": "money", "spendLimit": 0, "slowAtPercent": 60})
	do("helpers", "team_settings", map[string]any{"action": "auto", "auto": true})

	sum := f.Summary()
	if sum.Check != "true" || sum.TeamCap != 14 || sum.TasksAtOnce != 3 || sum.BaseLimit != 0 || sum.SlowAtPercent != 60 || !sum.Auto || sum.Scaling.Enabled {
		t.Fatalf("the crew's settings: %+v", sum)
	}
	for _, r := range f.Scale().Roles {
		if r.Name == "builder" && (r.Lowest != 2 || r.Highest != 10 || r.Pin == nil || r.Pin.N != 7) {
			t.Fatalf("builder: %+v", r)
		}
	}
	if got := e.shape(e.self); got != parent {
		t.Fatalf("the parent changed:\n%s\nwas\n%s", got, parent)
	}
	if len(e.hub.Factory(e.self).Summary().Waiting) != 0 {
		t.Fatal("a card for a change of the crew")
	}
	for _, want := range []string{
		"The Lead of Self changed Builder's settings (model anthropic/claude-haiku-4-5, thinking high): the owner asked.",
		"The Lead of Self set Builder's lowest to 2 and highest to 10: the owner asked.",
		"The Lead of Self changed the money settings (daily limit $0, slow down at 60%): the owner asked.",
	} {
		if !noted(f, want) {
			t.Errorf("the crew's activity lacks %q", want)
		}
	}
	// The crew's Lead hears of what concerns its work.
	wait(t, "the crew's Lead to be told of the copies", func() bool {
		b, _ := os.ReadFile(e.log)
		return strings.Contains(string(b), "set Builder's lowest to 2 and highest to 10")
	})
	if b, _ := os.ReadFile(e.log); strings.Contains(string(b), "thinking high): the owner asked") {
		t.Error("the crew's Lead got a turn for a model and thinking change")
	}

	c, b := e.lead(e.self, "team_read", map[string]any{"team": "helpers", "what": "actions"})
	if c != 200 || strings.Contains(b, "team_links") || strings.Contains(b, `"action":"stop"`) || !strings.Contains(b, `"action":"money"`) || !strings.Contains(b, "off: asks the owner") {
		t.Fatalf("actions: %d %s", c, b)
	}
}

func TestOnlyTheCrewsOwnLeadReachesIt(t *testing.T) {
	e, crew := startCrew(t)
	before := e.shape(crew) + e.shape(e.self) + e.shape(e.other)
	refused := func(fid, member, tool string, body map[string]any, want string) {
		t.Helper()
		body["reason"] = "try"
		if c, b := e.tool(fid, member, tool, body); c != 409 || !strings.Contains(b, want) {
			t.Fatalf("%s %s %v: %d %s, want %q", member, tool, body, c, b, want)
		}
	}
	const not = "is not a crew made for this team"
	set := func(team string) map[string]any {
		return map[string]any{"team": team, "action": "set", "member": "builder", "thinking": "high"}
	}
	refused(e.self, "lead", "team_seat", set("Other"), not) // another team
	refused(e.self, "lead", "team_read", map[string]any{"team": "Other"}, not)
	if _, err := e.hub.AddLinkWhen(e.self, e.other, "x", true, "", "hand"); err != nil {
		t.Fatal(err)
	}
	refused(e.self, "lead", "team_seat", set("Other"), "a link does not count") // only linked
	refused(e.self, "lead", "team_settings", map[string]any{"team": e.other, "action": "money", "spendLimit": 0}, not)
	refused(crew, "lead", "team_read", map[string]any{"team": "Self"}, not) // towards the parent
	refused(crew, "lead", "team_seat", set(e.self), not)
	refused(e.other, "lead", "team_seat", set("Helpers"), not)
	refused(e.self, "builder", "team_seat", set("Helpers"), "Only the Lead")

	const only = "For a crew you can use only"
	for _, c := range []struct {
		tool string
		body map[string]any
	}{
		{"team_seat", map[string]any{"action": "stop", "member": "builder"}},
		{"team_seat", map[string]any{"action": "fresh", "member": "builder"}},
		{"team_seat", map[string]any{"action": "add_stage", "stage": "x"}},
		{"team_seat", map[string]any{"action": "set", "member": "builder", "displayName": "Bo"}},
		{"team_seat", map[string]any{"action": "set", "member": "builder", "handoverTokens": 0}},
		{"team_settings", map[string]any{"action": "set", "name": "Mine"}},
		{"team_settings", map[string]any{"action": "set", "check": "true", "route": false}},
		{"team_settings", map[string]any{"action": "lead_free", "leadFree": map[string]bool{factory.ActMoney: true}}},
		{"team_settings", map[string]any{"action": "tidy"}},
		{"skill_propose", map[string]any{"member": "builder", "address": "o/r"}},
		{"team_links", map[string]any{"action": "add", "to": "Other"}},
		{"team_card", map[string]any{"action": "answer", "card": "D-1", "answer": "yes"}},
		{"team_task", map[string]any{"action": "create", "title": "x"}},
		{"team_new", map[string]any{"action": "crew", "name": "More"}},
	} {
		c.body["team"] = "Helpers"
		refused(e.self, "lead", c.tool, c.body, only)
	}
	// The crew's own refusals hold, its Rules among them.
	refused(e.self, "lead", "team_seat", map[string]any{"team": "Helpers", "action": "set", "member": "builder", "sections": map[string]string{"rules": "none"}}, "Rules")
	refused(e.self, "lead", "team_seat", map[string]any{"team": "Helpers", "action": "scale", "member": "lead", "count": 2}, "exactly one")
	if got := e.shape(crew) + e.shape(e.self) + e.shape(e.other); got != before {
		t.Fatalf("a refused call changed a team:\n%s\nwas\n%s", got, before)
	}
	if len(e.hub.Factory(e.self).Summary().Waiting) != 0 {
		t.Fatal("a card for a refused call")
	}
}

func TestWhatReachesPastACrewWaitsForTheOwner(t *testing.T) {
	e, crew := startCrew(t)
	f, self := e.hub.Factory(crew), e.hub.Factory(e.self)
	on := true
	if err := f.PatchConfig(factory.ConfigPatch{Auto: &on}); err != nil {
		t.Fatal(err)
	}
	// What the owner lets the Lead do in its own team does not carry over.
	if err := self.PatchConfig(factory.ConfigPatch{LeadFree: map[string]bool{"settings.auto": true, "team.delete": true}}); err != nil {
		t.Fatal(err)
	}
	card := func(body map[string]any) string {
		t.Helper()
		body["team"] = "Helpers"
		c, b := e.lead(e.self, "team_settings", body)
		m := regexp.MustCompile(`card (D-\d+)`).FindStringSubmatch(b)
		if c != 200 || m == nil {
			t.Fatalf("no card: %d %s", c, b)
		}
		return m[1]
	}
	answer := func(card, a string) {
		t.Helper()
		if resp, b := e.do("POST", "/api/f/"+e.self+"/decisions/"+card, e.origin(), map[string]string{"answer": a}, nil); resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", a, resp.StatusCode, b)
		}
	}
	if c, b := e.lead(e.self, "team_settings", map[string]any{"team": "Helpers", "action": "send_to", "sendTo": "crew-work"}); c != 409 {
		t.Fatalf("a crew has no git address: %d %s", c, b)
	}

	off := card(map[string]any{"action": "auto", "auto": false})
	send := card(map[string]any{"action": "send_to", "sendTo": ""})
	gone := card(map[string]any{"action": "delete_team"})
	// A link for the crew is team_links, as for any team, and asks the same.
	links := len(e.hub.Links()) // MakeCrew made the one that hands work over
	if c, b := e.lead(e.self, "team_links", map[string]any{"action": "add", "from": crew, "to": e.other, "prompt": "pass it on"}); c != 200 || !regexp.MustCompile(`card D-\d+`).MatchString(b) {
		t.Fatalf("no card for a link: %d %s", c, b)
	}
	if len(e.hub.Links()) != links {
		t.Fatal("linked before the owner's Yes")
	}
	if !f.Summary().Auto || e.hub.Factory(crew) == nil || noted(f, "switched auto mode off") || len(self.Summary().Waiting) != 4 {
		t.Fatal("something was done before the owner's Yes")
	}
	if !noted(self, "in the crew Helpers, switch auto mode off") {
		t.Error("the card does not name the crew")
	}
	answer(off, "yes")
	wait(t, "the crew's auto mode off", func() bool { return !f.Summary().Auto })
	wait(t, "the crew's line about auto mode", func() bool { return noted(f, "On the owner's Yes, the Lead of Self switched auto mode off") })
	answer(send, "yes")
	wait(t, "the line about sending", func() bool { return noted(f, "turned sending merged work off") })
	answer(gone, "yes")
	wait(t, "the crew to be gone", func() bool { return e.hub.Factory(crew) == nil })
	if e.hub.Factory(e.self) == nil || noted(self, "turned sending merged work off:") {
		t.Fatal("the parent was touched")
	}
}

// Ids are used again: a new team must not get a removed team's crews.
func TestARemovedTeamsIdDoesNotReachItsCrews(t *testing.T) {
	e, _ := startCrew(t)
	if err := e.hub.Remove(e.self); err != nil {
		t.Fatal(err)
	}
	out, err := e.hub.Create(hub.CreateRequest{Name: "Self", Project: e.project(), Template: "starter"})
	if err != nil || out.ID != e.self {
		t.Fatal(out, err)
	}
	if c, b := e.lead(out.ID, "team_read", map[string]any{"team": "Helpers"}); c != 409 || !strings.Contains(b, "is not a crew made for this team") {
		t.Fatalf("%d %s", c, b)
	}
}
