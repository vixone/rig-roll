package factory

import (
	"strings"
	"testing"
	"time"

	"rigroll/internal/plan"
)

var limitPauseNow = time.Date(2026, 12, 26, 20, 24, 0, 0, time.UTC)

// claudeTeam is a team whose members run on Claude, at a fixed time.
func claudeTeam(t *testing.T, dir string) *Factory {
	t.Helper()
	pauseNow = func() time.Time { return limitPauseNow }
	t.Cleanup(func() { pauseNow = time.Now })
	f := heldOpen(t, dir)
	f.mu.Lock()
	f.st.OwnerZone = "UTC"
	for _, m := range f.members {
		m.liveModel = &ModelRef{Provider: "anthropic", ID: "claude-opus-5-5"}
		m.state().Model = m.liveModel
	}
	f.mu.Unlock()
	return f
}

// useOf is one limit of a view; a negative percent is not known, and a zero
// "in" gives no reset.
type useOf struct {
	label   string
	percent float64
	in      time.Duration
}

func claudeView(kind string, ws ...useOf) plan.View {
	p := plan.Provider{ID: "anthropic", Name: "Claude", Kind: kind}
	for _, w := range ws {
		l := plan.Limit{Label: w.label}
		if w.percent >= 0 {
			l.Percent = &w.percent
		}
		if w.in != 0 {
			l.ResetAt = limitPauseNow.Add(w.in).Format(time.RFC3339)
		}
		p.Limits = append(p.Limits, l)
	}
	return plan.View{Providers: []plan.Provider{p}}
}

func TestATeamPausesAtItsAccountLimit(t *testing.T) {
	f := claudeTeam(t, project(t, buildReview, "builder:implement", "reviewer:review"))
	day := 24 * time.Hour
	five, week := useOf{"5-hour", 92, time.Hour}, useOf{"Weekly", 95, 3 * day}
	for name, c := range map[string]struct {
		view  plan.View
		until time.Duration
	}{
		"5-hour":           {claudeView("plan", five), time.Hour},
		"at the percent":   {claudeView("plan", useOf{"5-hour", 90, time.Hour}), time.Hour},
		"weekly":           {claudeView("plan", week), 3 * day},
		"both":             {claudeView("plan", five, week), 3 * day},
		"under":            {claudeView("plan", useOf{"5-hour", 89.9, time.Hour}), 0},
		"unknown percent":  {claudeView("plan", useOf{"5-hour", -1, time.Hour}), 0},
		"unknown reset":    {claudeView("plan", useOf{"5-hour", 99, 0}), 0},
		"past reset":       {claudeView("plan", useOf{"5-hour", 99, -time.Minute}), 0},
		"a model's window": {claudeView("plan", useOf{"Fable", 99, time.Hour}), 0},
		"no window":        {claudeView("plan"), 0},
		"an API key":       {claudeView("key"), 0},
		"another account":  {plan.View{Providers: []plan.Provider{{ID: "openai-codex", Name: "ChatGPT", Kind: "plan", Limits: claudeView("plan", five).Providers[0].Limits}}}, 0},
	} {
		hit := f.LimitDue(c.view)
		switch {
		case c.until == 0:
			if hit != nil {
				t.Errorf("%s: pauses: %+v", name, hit)
			}
		case hit == nil:
			t.Errorf("%s: no pause", name)
		case hit.Until != limitPauseNow.Add(c.until).Format(time.RFC3339):
			t.Errorf("%s: until %s", name, hit.Until)
		}
	}
	off := 0
	if err := f.PatchConfig(ConfigPatch{PauseAtPercent: &off}); err != nil {
		t.Fatal(err)
	}
	if hit := f.LimitDue(claudeView("plan", five)); hit != nil || f.Summary().PauseAtPercent != 0 {
		t.Error("switched off, it pauses")
	}
	for _, bad := range []int{-1, 101} {
		if f.PatchConfig(ConfigPatch{PauseAtPercent: &bad}) == nil {
			t.Errorf("%d passed", bad)
		}
	}
}

// The owner is told once, a Resume wins for that window, also after a restart,
// and the next window pauses again.
func TestALimitPauseIsToldOnceAndResumeWins(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	f := claudeTeam(t, dir)
	if f.Summary().PauseAtPercent != 90 {
		t.Fatal("not on at 90")
	}
	view := claudeView("plan", useOf{"5-hour", 92, 66 * time.Minute})
	if !f.PauseAtLimit(f.LimitDue(view), "") {
		t.Fatal("not paused")
	}
	const words = "Work is paused since Dec 26 20:24 by rig-roll, until Dec 26 21:30. The Claude account's 5-hour limit is at 92%."
	if n := f.PhoneNews(); len(n) != 1 || n[0].Report != words+" New tasks wait." {
		t.Fatalf("phone: %+v", n)
	}
	f.PhoneNewsSent("pause", "")
	if f.LimitDue(view) != nil || len(f.PhoneNews()) != 0 || f.PauseLine() != words || f.Summary().Pause.Why == "" {
		t.Fatalf("paused twice or the page is not told why: %q", f.PauseLine())
	}
	if !f.Resume() || f.LimitDue(view) != nil {
		t.Fatal("the same window pauses again after Resume")
	}
	f.Close()

	f = claudeTeam(t, dir)
	// The provider's address and a model answer name a reset a little apart.
	for _, in := range []time.Duration{66 * time.Minute, 70 * time.Minute} {
		if f.LimitDue(claudeView("plan", useOf{"5-hour", 99, in})) != nil {
			t.Fatalf("after a restart, the same window pauses again (%v)", in)
		}
	}
	// The weekly window is another one: it pauses, and says what Resume does.
	hit := f.LimitDue(claudeView("plan", useOf{"5-hour", 99, 66 * time.Minute}, useOf{"Weekly", 91, 72 * time.Hour}))
	const week = "The Claude account's weekly limit is at 91%. The weekly reset can be days away; Resume goes on now and uses up what is left."
	if hit == nil || hit.Why != week {
		t.Fatalf("weekly: %+v", hit)
	}
	next := f.LimitDue(claudeView("plan", useOf{"5-hour", 93, 6 * time.Hour}))
	if next == nil || !f.PauseAtLimit(next, "") {
		t.Fatal("the next window does not pause")
	}
	f.PhoneNewsSent("pause", "")

	// It goes on by itself at the reset.
	pauseNow = func() time.Time { return limitPauseNow.Add(6 * time.Hour) }
	f.pauseDue()
	if n := f.PhoneNews(); f.Paused() != nil || len(n) != 1 || n[0].Report != "Work goes on: the account limit reset at Dec 27 02:24." {
		t.Fatalf("at the reset: %+v %+v", f.Paused(), n)
	}
}

// A pause the owner or the Lead made is left as it is.
func TestALimitLeavesAPauseAlone(t *testing.T) {
	f := claudeTeam(t, project(t, buildReview, "builder:implement", "reviewer:review"))
	view := claudeView("plan", useOf{"5-hour", 92, time.Hour})
	hit := f.LimitDue(view)
	if err := f.Pause("you", "", ""); err != nil {
		t.Fatal(err)
	}
	if f.LimitDue(view) != nil || f.PauseAtLimit(hit, "") || f.Paused().By != "you" || strings.Contains(f.PauseLine(), "limit") {
		t.Fatalf("the owner's pause was changed: %q", f.PauseLine())
	}
}
