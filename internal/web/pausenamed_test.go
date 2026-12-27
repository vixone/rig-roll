package web

import (
	"encoding/json"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

// The answers to Pause and Resume name a crew only when it has work.
func TestPauseAndResumeNameOnlyCrewsWithWork(t *testing.T) {
	e, crew := startCrew(t)
	turn := pitest.NewGate(t) // never opened: a turn that stays
	pitest.Use(t, pitest.Rule{Match: "CHAT-A", Reply: "Done.", Until: turn.File})
	self, helpers := e.hub.Factory(e.self), e.hub.Factory(crew)
	post := func(what string) string {
		t.Helper()
		resp, b := e.do("POST", "/api/f/"+e.self+"/"+what, e.origin(), map[string]any{}, nil)
		var out struct{ Said string }
		if err := json.Unmarshal(b, &out); resp.StatusCode != 200 || err != nil {
			t.Fatalf("%s: %d %s", what, resp.StatusCode, b)
		}
		return out.Said
	}
	// both pauses and resumes Self, and says what each answer added to its
	// first sentence.
	both := func(paused, resumed string) {
		t.Helper()
		said := post("pause")
		if first := self.PauseLine(); said != first+paused {
			t.Fatalf("pause: %q, want %q after %q", said, paused, first)
		}
		if p := helpers.Paused(); p == nil || p.From != e.self {
			t.Fatalf("crew: %+v", p)
		}
		if said := post("resume"); said != "Self is running again"+resumed+"." || helpers.Paused() != nil {
			t.Fatalf("resume: %q", said)
		}
	}

	both("", "") // an idle crew

	// A task that waits to start counts, until it is stopped by hand or sits
	// in the Backlog.
	post("pause")
	waits := func(title string) string {
		t.Helper()
		id, err := helpers.Say("lead", title, "")
		if err != nil {
			t.Fatal(err)
		}
		if said := post("pause"); !strings.HasSuffix(said, " by you. Helpers is paused too.") {
			t.Fatal(said)
		}
		return id
	}
	out := func() {
		t.Helper()
		if said := post("pause"); !strings.HasSuffix(said, " by you.") {
			t.Fatal(said)
		}
	}
	if _, err := helpers.StopTask("lead", waits("Make alpha"), "not now"); err != nil {
		t.Fatal(err)
	}
	out()
	if _, err := helpers.MoveLaneByOwner(waits("Make beta"), factory.LaneBacklog, factory.HandMove{Seen: factory.LaneWaiting}); err != nil {
		t.Fatal(err)
	}
	out()
	if said := post("resume"); said != "Self is running again." {
		t.Fatal(said)
	}
	wait(t, "Helpers idle", func() bool { return !helpers.HasWork() })

	// A member in the middle of a turn that the pause holds.
	chat := func(f *factory.Factory) {
		t.Helper()
		if _, err := f.Say("builder", "CHAT-A", ""); err != nil {
			t.Fatal(err)
		}
		wait(t, "the chat", func() bool { c, _ := f.WorkingOn("builder"); return c != "" })
	}
	chat(helpers)
	post("pause")
	if got := helpers.Hold("builder-1"); got != "wait" {
		t.Fatal(got)
	}
	if said := post("resume"); said != "Self is running again, and so is Helpers." {
		t.Fatal(said)
	}

	// Two crews with work.
	second, err := e.hub.MakeCrew(e.self, hub.CrewRequest{Name: "Second", Template: "starter", Prompt: "build it"})
	if err != nil {
		t.Fatal(err)
	}
	chat(e.hub.Factory(second.ID))
	both(" Helpers and Second are paused too.", ", and so are Helpers and Second")
}
