package web

import (
	"regexp"
	"strings"
	"testing"
)

// The Lead changes when the team pauses at an account's limit as it changes
// the daily limit: with the owner's Yes (T-380).
func TestTheLeadChangesThePauseAtALimitOnTheOwnersYes(t *testing.T) {
	e := startLead(t)
	e.refused("team_settings", map[string]any{"action": "set", "pauseAtPercent": 0, "reason": "x"}, "are changed with action money")
	out := e.lead("team_settings", map[string]any{"action": "money", "pauseAtPercent": 0, "reason": "use it all"})
	m := regexp.MustCompile(`card (D-\d+)`).FindStringSubmatch(out)
	if m == nil || e.f().Summary().PauseAtPercent != 90 {
		t.Fatalf("no card, or changed before the Yes: %s", out)
	}
	e.activity("change the money settings (pause at the account limit off)")
	if resp, b := e.do("POST", "/api/f/"+e.id+"/decisions/"+m[1], e.origin(), map[string]string{"answer": "yes"}, nil); resp.StatusCode != 200 {
		t.Fatalf("yes: %d %s", resp.StatusCode, b)
	}
	wait(t, "the pause to be off", func() bool { return e.f().Summary().PauseAtPercent == 0 })
	if got := e.lead("team_read", map[string]any{"what": "money"}); !strings.Contains(got, `"pauseAtPercent":0`) {
		t.Fatal(got)
	}
}

// A value typed for one team is not saved to or shown for the next one.
func TestEveryTeamSettingDraftIsDroppedOnAnotherTeam(t *testing.T) {
	src := pageScript(t)
	forget := fn(t, src, "forgetTeam")
	keys := regexp.MustCompile(`key: '(cfg\w+)'`).FindAllStringSubmatch(src, -1)
	if len(keys) == 0 {
		t.Fatal("no setting drafts found")
	}
	for _, m := range keys {
		if !strings.Contains(forget, m[1]+": null") {
			t.Errorf("forgetTeam keeps %s", m[1])
		}
	}
}
