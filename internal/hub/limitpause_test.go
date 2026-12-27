package hub

import (
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/plan"
)

// used has a member's answer say how full Claude's 5-hour window is.
func used(h *Hub, percent float64, in time.Duration) {
	h.Plan().Seen(plan.Anthropic, []plan.Reading{{Label: "5-hour", Percent: percent, ResetAt: time.Now().Add(in)}})
}

// The hub pauses a team and its crews at the account's limit, and Resume on
// the team wakes them for good (T-380).
func TestAtTheAccountLimitATeamAndItsCrewsPause(t *testing.T) {
	t.Setenv("ANTHROPIC_OAUTH_TOKEN", "t")
	was := limitEvery
	limitEvery = 20 * time.Millisecond
	t.Cleanup(func() { limitEvery = was })
	h, _ := crewOwner(t, defined(t, true), crewRules(0)...)
	if _, err := h.MakeCrew("a", crewAsked); err != nil {
		t.Fatal(err)
	}
	a, crew := h.Factory("a"), h.Factory("a-crew")
	onClaude := func(f *factory.Factory) {
		on := "anthropic/claude-opus-5-5"
		for _, m := range f.Summary().Members {
			if err := f.PatchMember(m.Name, factory.MemberPatch{Model: &on}); err != nil {
				t.Fatal(err)
			}
		}
	}
	onClaude(a)
	onClaude(crew)
	paused := func(f *factory.Factory) bool { return f.Paused() != nil }

	used(h, 92, time.Hour)
	waitFor(t, "both paused", func() bool { return paused(a) && paused(crew) })
	if p := crew.Paused(); p.From != "a" || !strings.Contains(p.Why, "Claude account's 5-hour limit is at 92%") {
		t.Fatalf("crew: %+v", p)
	}
	if n := crew.PhoneNews(); len(n) != 0 {
		t.Fatalf("the crew tells the owner too: %+v", n)
	}
	// A crew made during the pause starts paused, with the same words.
	second := crewAsked
	second.Name = "Second"
	if _, err := h.MakeCrew("a", second); err != nil {
		t.Fatal(err)
	}
	if p := h.Factory("second").Paused(); p == nil || p.From != "a" || p.Why == "" {
		t.Fatalf("new crew: %+v", p)
	}

	if _, err := h.ResumeTeam("a"); err != nil {
		t.Fatal(err)
	}
	h.pauseAtLimits()
	if paused(a) || paused(crew) || paused(h.Factory("second")) {
		t.Fatal("the same window paused again, or Resume left a crew")
	}
	// Nor does it pause a crew made afterwards, which follows its team.
	third := crewAsked
	third.Name = "Third"
	if _, err := h.MakeCrew("a", third); err != nil {
		t.Fatal(err)
	}
	onClaude(h.Factory("third"))
	h.pauseAtLimits()
	if paused(h.Factory("third")) {
		t.Fatal("a new crew paused for the window its team went on through")
	}

	// The next window: a crew the owner paused stays paused on its own.
	if _, err := h.PauseTeam("a-crew", "you", ""); err != nil {
		t.Fatal(err)
	}
	used(h, 95, 6*time.Hour)
	waitFor(t, "the team again", func() bool { return paused(a) })
	if p := crew.Paused(); p.From != "" || p.Why != "" {
		t.Fatalf("the owner's pause of the crew was changed: %+v", p)
	}
	if _, err := h.ResumeTeam("a"); err != nil {
		t.Fatal(err)
	}
	if !paused(crew) {
		t.Fatal("the team's Resume ended the crew's own pause")
	}
}

// A crew a limit paused by itself is taken along by the owner's pause of its
// team, so it does not go on under a paused team.
func TestTheOwnersPauseTakesACrewALimitPaused(t *testing.T) {
	h, _ := crewOwner(t, defined(t, true), crewRules(0)...)
	if _, err := h.MakeCrew("a", crewAsked); err != nil {
		t.Fatal(err)
	}
	crew := h.Factory("a-crew")
	crew.PauseAtLimit(&factory.LimitHit{Until: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), Why: "The limit."}, "")
	if _, err := h.PauseTeam("a", "you", ""); err != nil {
		t.Fatal(err)
	}
	if p := crew.Paused(); p.From != "a" || p.Until != "" || p.Why != "" || p.By != "you" {
		t.Fatalf("crew: %+v", p)
	}
}
