package factory

import (
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The top bar's pill names the member and item it is about, so the page can
// open them on a click.
func TestPillPointsAtTheWork(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "understand"`, Reply: "never", DelayMs: 60000, Once: true})
	f := open(t, dir)
	if s := f.Summary(); s.PillMember != "" || s.PillItem != "" {
		t.Fatalf("idle pill points somewhere: %+v", s)
	}
	f.Say("lead", "Long job", "")
	waitFor(t, "analyst working", func() bool {
		s := f.Summary()
		return s.Status == "working" && s.PillMember == "analyst"
	})
	s := f.Summary()
	wi, ok := f.Item(s.PillItem)
	if !ok || wi.Member != "analyst" || wi.Parent != "T-1" {
		t.Fatalf("pill item %q: %+v", s.PillItem, wi)
	}
	f.Stop("analyst")
}

func TestPillPointsAtTheDecision(t *testing.T) {
	dir := project(t, gated, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "The blueprint has a gate here", Reply: "QUESTION: Go?\nASK: yes"})
	f := open(t, dir)
	f.Say("lead", "Do the thing", "")
	waitFor(t, "gate card", func() bool { return pending(item(t, f, "T-1")) != nil })
	s := f.Summary()
	if s.Status != "waiting" || s.PillItem != s.Waiting[0].Item {
		t.Fatalf("summary %+v", s)
	}
	if it := item(t, f, s.PillItem); s.PillMember == "" || it.Member != s.PillMember {
		t.Fatalf("pill member %q, item member %q", s.PillMember, it.Member)
	}
	f.Answer(pending(item(t, f, "T-1")).ID, "no", "")
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
}
