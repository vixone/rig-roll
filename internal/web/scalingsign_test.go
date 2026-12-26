package web

import "testing"

// With Scaling off the top bar has a sign only while tasks wait for it, and
// the New factory card shows such a team's members as one copy, up to their
// highest.
func TestScalingOffOnThePage(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "scaleShown") + fn(t, src, "copiesText") + `
console.log(scaleShown({ state: 'off', waiting: 0 }), scaleShown({ state: 'off', waiting: 2 }), scaleShown({ state: 'on', waiting: 0 }));
for (const [lowest, highest] of [[1, 1], [1, 3], [0, 2], [2, 4]]) console.log(copiesText({ lowest, highest }, true) + ' | ' + copiesText({ lowest, highest }, false));
`
	want := `false true false
1 copy | 1 copy
1 copy, up to 3 | 1 to 3 copies
1 copy, up to 2 | 0 to 2 copies
2 copies, up to 4 | 2 to 4 copies`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The Lead switches Scaling for the owner with team_settings, and the
// activity says so.
func TestTheLeadSwitchesScaling(t *testing.T) {
	e := startLead(t)
	for _, on := range []bool{true, false} {
		e.lead("team_settings", map[string]any{"action": "set", "scaling": on, "reason": "you asked"})
		if got := !e.f().Config().NoScale; got != on {
			t.Fatalf("Scaling on: %v, want %v", got, on)
		}
		word := map[bool]string{true: "on", false: "off"}[on]
		e.activity("The Lead changed the team's settings (Scaling " + word + "): you asked.")
	}
}
