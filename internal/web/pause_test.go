package web

import (
	"strings"
	"testing"

	"rigroll/internal/hub"
)

// A team's pause takes its crews along, Resume wakes those only, and a crew
// never wakes its parent (T-331).
func TestPauseAndResumeATeamWithItsCrews(t *testing.T) {
	e, crew := startCrew(t)
	self, helpers := e.hub.Factory(e.self), e.hub.Factory(crew)
	post := func(id, what string) string {
		t.Helper()
		resp, b := e.do("POST", "/api/f/"+id+"/"+what, e.origin(), map[string]any{}, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("%s %s: %d %s", what, id, resp.StatusCode, b)
		}
		return string(b)
	}
	call := func(team, action, named string) string {
		t.Helper()
		c, b := e.lead(team, "team_pause", map[string]any{"action": action, "team": named})
		if c != 200 {
			t.Fatalf("%s: %d %s", action, c, b)
		}
		return b
	}

	if said := post(e.self, "pause"); !strings.Contains(said, "by you") || !strings.Contains(said, "Paused with it: Helpers.") {
		t.Fatal(said)
	}
	if p := helpers.Paused(); p == nil || p.From != e.self {
		t.Fatalf("crew: %+v", p)
	}
	if s := self.Summary(); s.Pause == nil || s.Pause.By != "you" {
		t.Fatalf("summary: %+v", s.Pause)
	}

	// The crew alone, on its own page: the parent stays paused and is named.
	const still = "Helpers goes on. Self is still paused: resume it on its own page or tell its Lead."
	if said := post(crew, "resume"); !strings.Contains(said, still) {
		t.Fatal(said)
	}
	if self.Paused() == nil || helpers.Paused() != nil {
		t.Fatal("Resume on the crew woke the parent, or not the crew")
	}
	// The same from its Lead's tool.
	call(crew, "pause", "")
	if said := call(crew, "resume", ""); !strings.Contains(said, still) || self.Paused() == nil {
		t.Fatal(said)
	}

	// A crew paused on its own stays paused through the parent's pause.
	call(crew, "pause", "")
	post(e.self, "resume")
	if self.Paused() != nil || helpers.Paused() == nil {
		t.Fatal("the crew's own pause was ended with the parent's")
	}
	post(e.self, "pause")
	post(e.self, "resume")
	if helpers.Paused() == nil {
		t.Fatal("the crew's own pause was ended with the parent's")
	}
	post(crew, "resume")

	// Resume on the team wakes what its pause held.
	if said := call(e.self, "pause", ""); !strings.Contains(said, "Paused with it: Helpers.") {
		t.Fatal(said)
	}
	if said := call(e.self, "resume", ""); !strings.Contains(said, "So does what was paused with it: Helpers.") || helpers.Paused() != nil {
		t.Fatal(said)
	}
	// The Lead of the team reaches the crew alone by name.
	if said := call(e.self, "pause", "Helpers"); !strings.Contains(said, "In the crew Helpers: ") || self.Paused() != nil || helpers.Paused() == nil {
		t.Fatal(said)
	}
	call(e.self, "resume", "Helpers")
	if helpers.Paused() != nil || !noted(helpers, "resumed the work") {
		t.Fatal("the crew did not go on")
	}

	// A crew made while its team is paused starts paused.
	post(e.self, "pause")
	second, err := e.hub.MakeCrew(e.self, hub.CrewRequest{Name: "Second", Template: "starter", Prompt: "build it"})
	if err != nil {
		t.Fatal(err)
	}
	if p := e.hub.Factory(second.ID).Paused(); p == nil || p.From != e.self {
		t.Fatalf("new crew: %+v", p)
	}

	if resp, b := e.do("POST", "/api/f/"+e.self+"/pause", e.origin(), map[string]any{"until": "soon"}, nil); resp.StatusCode != 409 || !strings.Contains(string(b), "Give the end as a time") {
		t.Fatal(resp.StatusCode, string(b))
	}
}

// Nothing starts during a pause, so the Copies window promises no new copy.
func TestAPausedTeamPromisesNoNewCopy(t *testing.T) {
	js := copiesJS(t) + `
console.log(scaleStatus(seat({}), false, 1, true));
console.log(scaleStatus(seat({ copies: [copy(1, 'T-2')] }), false, 2, true));
S.fac.pause = { at: 'x', by: 'you' };
S.scale.roles = [{ name: 'worker', waiting: 1 }];
console.log(cls(draw(seat({})), 'scale-status')[0].kids.join(''));
`
	want := "None runs now. 1 task waits. Work is paused, so no copy starts.\n" +
		"The one Worker is busy. 2 tasks wait. Work is paused, so no copy starts.\n" +
		"None runs now. 1 task waits. Work is paused, so no copy starts."
	if got := node(t, js); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}
