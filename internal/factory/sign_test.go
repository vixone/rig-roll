package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// The sign says, for each state, whether scaling is on and what to change.
func TestTheScalingSignInEachState(t *testing.T) {
	b := func(lo, hi int) signRole { return signRole{Label: "Builder", Lowest: lo, Highest: hi} }
	r := func(lo, hi int) signRole { return signRole{Label: "Reviewer", Lowest: lo, Highest: hi} }
	fix := func(s signRole, n int, by string) signRole { s.Pin = &Pin{N: n, By: by}; return s }
	capHold := ScaleHold{Role: "builder", Kind: "cap", Short: "the team cap of 6", Wait: "Waiting for Builder: the team is at its cap of 6 copies. Raise it in Settings, Scaling, or it goes on when a copy is free."}
	limitHold := ScaleHold{Role: "builder", Kind: "limit", Short: "the daily spend limit", Wait: "Waiting for Builder: today's spend limit is reached, so no extra copies start. Raise it in Settings, Spend."}
	slowHold := ScaleHold{Role: "builder", Kind: "slow", Short: "the daily limit is near", Wait: "Waiting for Builder: today's spend is 8.10 of 10.00 USD, so no extra copies start. Raise the limit in Settings, Spend."}
	failHold := ScaleHold{Role: "builder", Kind: "failing", Short: "it cannot start", Wait: "Waiting for Builder: it cannot start."}
	tests := []struct {
		name        string
		enabled     bool
		roles       []signRole
		holds       []ScaleHold
		copies, cap int
		state, text string
		hint        string
	}{
		{"on", true, []signRole{b(1, 3), r(1, 1)}, nil, 3, 6, "on",
			"Scaling: on · 3 of 6 copies",
			"rig-roll starts and stops copies of Builder by the work waiting, within each role's lowest and highest."},
		{"on without a cap", true, []signRole{b(1, 3), r(0, 2)}, nil, 3, 0, "on",
			"Scaling: on · 3 copies",
			"rig-roll starts and stops copies of Builder and Reviewer by the work waiting, within each role's lowest and highest."},
		{"on while another role is fixed", true, []signRole{fix(b(1, 3), 2, "owner"), r(0, 2)}, nil, 3, 6, "on",
			"Scaling: on · 3 of 6 copies · Builder is fixed at 2 by you",
			"rig-roll starts and stops copies of Reviewer by the work waiting, within each role's lowest and highest."},
		{"held by the cap", true, []signRole{b(1, 6)}, []ScaleHold{capHold}, 6, 6, "held",
			"Scaling: on, held by the team cap of 6 · 6 of 6 copies", capHold.Wait},
		{"held by the limit", true, []signRole{b(1, 3)}, []ScaleHold{limitHold}, 2, 6, "held",
			"Scaling: on, held by the daily spend limit · 2 of 6 copies", limitHold.Wait},
		{"held by the slow-down point", true, []signRole{b(1, 3)}, []ScaleHold{slowHold}, 2, 6, "held",
			"Scaling: on, held by the slow-down point · 2 of 6 copies", slowHold.Wait},
		{"a role that cannot start is not held scaling", true, []signRole{b(1, 3)}, []ScaleHold{failHold}, 2, 6, "on",
			"Scaling: on · 2 of 6 copies",
			"rig-roll starts and stops copies of Builder by the work waiting, within each role's lowest and highest."},
		{"all fixed", true, []signRole{fix(b(1, 3), 2, "owner"), fix(r(0, 2), 1, "lead"), signRole{Label: "Analyst", Lowest: 1, Highest: 1}}, nil, 4, 6, "fixed",
			"Scaling: on · Builder is fixed at 2 by you, Reviewer is fixed at 1 by the Lead · no other role has room to grow",
			"Open Settings, Members and choose “rig-roll decides” instead of “Fixed number” for Builder and Reviewer."},
		// The starter team with Builder fixed: the switch is on, so the
		// sign does not say off (T-60).
		{"one role fixed, the others at 1 to 1", true, []signRole{signRole{Label: "Analyst", Lowest: 1, Highest: 1}, fix(b(1, 3), 4, "owner"), r(1, 1)}, nil, 5, 6, "fixed",
			"Scaling: on · Builder is fixed at 4 by you · no other role has room to grow",
			"Open Settings, Members and choose “rig-roll decides” instead of “Fixed number” for Builder."},
		{"no room", true, []signRole{b(1, 1), r(1, 1)}, nil, 3, 6, "noroom",
			"Scaling: on · no role has room to grow: each has the same lowest and highest",
			"Raise Highest for a role in Settings, Members."},
		{"no room, and a role fixed by hand (the rig-roll team)", true, []signRole{fix(b(1, 1), 2, "owner"), r(1, 1)}, nil, 4, 6, "noroom",
			"Scaling: on · no role has room to grow: each has the same lowest and highest",
			"Raise Highest for a role in Settings, Members, and choose “rig-roll decides” for Builder (fixed at 2 by you)."},
		{"switched off", false, []signRole{b(1, 3)}, []ScaleHold{capHold}, 3, 6, "off",
			"Scaling: off · switched off in Settings · 3 of 6 copies",
			"Every role stays at its lowest; a copy that ends is still replaced. Switch Scaling on in Settings, Scaling to let rig-roll add copies when work waits."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := scalingState(tc.enabled, tc.roles, tc.holds, tc.copies, tc.cap)
			if s.State != tc.state || s.Text != tc.text || s.Hint != tc.hint || s.Enabled != tc.enabled || s.Copies != tc.copies || s.TeamCap != tc.cap {
				t.Fatalf("got %+v\nwant %s | %s | %s", s, tc.state, tc.text, tc.hint)
			}
		})
	}
}

// The summary carries the sign, worked out from the factory's real state:
// bounds, pins and the switch.
func TestTheSummaryCarriesTheScalingSign(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:3", "reviewer:review")
	pitest.Use(t)
	f := open(t, dir)
	sign := func() ScalingSign { return f.Summary().Scaling }
	if s := sign(); s.State != "on" || s.Text != "Scaling: on · 3 of 6 copies" || !s.Enabled {
		t.Fatalf("on: %+v", s)
	}
	if _, err := f.SetPin("builder", ptr(2), "owner", "", false); err != nil {
		t.Fatal(err)
	}
	if s := sign(); s.State != "fixed" || s.Text != "Scaling: on · Builder is fixed at 2 by you · no other role has room to grow" {
		t.Fatalf("fixed: %+v", s)
	}
	if err := f.PatchConfig(ConfigPatch{Scaling: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if s := sign(); s.State != "off" || s.Enabled {
		t.Fatalf("off: %+v", s)
	}
	if !hasLine(f, "Scaling was switched off, by you: every role stays at its lowest.") {
		t.Fatalf("%v", sizeLog(f))
	}
	if err := f.PatchConfig(ConfigPatch{Scaling: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if err := f.SetBounds("builder", 1, 1); err != nil {
		t.Fatal(err)
	}
	if s := sign(); s.State != "noroom" || s.Hint != "Raise Highest for a role in Settings, Members, and choose “rig-roll decides” for Builder (fixed at 2 by you)." {
		t.Fatalf("no room: %+v", s)
	}
}

// The sign says held, in the hold's own words, when the team cap holds a
// stage back.
func TestTheSignSaysHeldByTheCap(t *testing.T) {
	dir := project(t, buildOnly, "analyst:spec", "builder:implement:1:2")
	slowBuild(t, 1500)
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{TeamCap: ptr(3)}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.Say("lead", "Make beta", "")
	waitFor(t, "held", func() bool { return f.Summary().Scaling.State == "held" })
	s := f.Summary().Scaling
	if s.Text != "Scaling: on, held by the team cap of 3 · 3 of 3 copies" ||
		s.Hint != "Waiting for Builder: the team is at its cap of 3 copies. Raise it in Settings, Scaling, or it goes on when a copy is free." {
		t.Fatalf("held: %+v", s)
	}
}

// Switched off, waiting work gets no new copy; switched on again, it does.
func TestSwitchingScalingOffAndOn(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:2")
	slowBuild(t, 1500)
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{Scaling: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	f.Say("lead", "Make beta", "")
	waitFor(t, "T-2 waits in line", func() bool { return f.Scale().Roles[1].Waiting > 0 })
	time.Sleep(300 * time.Millisecond)
	if c := copiesOf(f, "builder"); c != "builder-1" {
		t.Fatalf("a copy started while scaling was off: %q", c)
	}
	if err := f.PatchConfig(ConfigPatch{Scaling: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	waitLine(t, f, "Started Builder-2: 1 stage waiting for Builder.")
}

// The sign names the two choices with the same words as the buttons of
// the scale control on the page.
func TestTheSignUsesTheControlsWords(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "web", "page.html"))
	if err != nil {
		t.Fatal(err)
	}
	want := "const SCALE_DECIDES = '" + wordDecides + "', SCALE_FIXED = '" + wordFixed + "';"
	if !strings.Contains(string(b), want) {
		t.Fatalf("the page lacks %q", want)
	}
	if wordDecides != "rig-roll decides" || wordFixed != "Fixed number" {
		t.Fatalf("%q, %q", wordDecides, wordFixed)
	}
}
