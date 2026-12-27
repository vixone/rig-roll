package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/ofs"
)

// The page's switches and the Lead's settings tools write the folder; the
// Lead switching auto mode still asks the owner first.
func TestTheSwitchesWriteTheFolder(t *testing.T) {
	e := startLead(t)
	is := func(when string, route, auto bool) {
		t.Helper()
		def, err := ofs.Load(factory.DefDir(e.f().Project))
		if err != nil {
			t.Fatal(err)
		}
		if def.SmallRoute != route || def.Auto != auto {
			t.Fatalf("%s: small route %v, auto %v in the folder", when, def.SmallRoute, def.Auto)
		}
		if s := e.f().Summary(); s.Route != route || s.Auto != auto {
			t.Fatalf("%s: small route %v, auto %v on the page", when, s.Route, s.Auto)
		}
		b, _ := os.ReadFile(filepath.Join(e.f().Dir(), "state.json"))
		if strings.Contains(string(b), `"noRoute"`) || strings.Contains(string(b), `"auto"`) {
			t.Fatalf("%s: state.json has a switch:\n%s", when, b)
		}
	}
	is("at the start", true, false)
	for _, step := range []struct {
		body        map[string]any
		route, auto bool
	}{{map[string]any{"route": false}, false, false}, {map[string]any{"auto": true}, false, true}} {
		if resp, b := e.do("PATCH", "/api/f/"+e.id+"/config", e.origin(), step.body, nil); resp.StatusCode != 200 {
			t.Fatalf("%d %s", resp.StatusCode, b)
		}
		is("the page", step.route, step.auto)
	}
	e.lead("team_settings", map[string]any{"action": "set", "route": true, "reason": "small fixes"})
	is("the Lead's set", true, true)
	out := e.lead("team_settings", map[string]any{"action": "auto", "auto": false, "reason": "check each step"})
	card := regexp.MustCompile(`card (D-\d+)`).FindStringSubmatch(out)
	if card == nil {
		t.Fatalf("no card: %s", out)
	}
	is("before the owner's Yes", true, true)
	if resp, b := e.do("POST", "/api/f/"+e.id+"/decisions/"+card[1], e.origin(), map[string]string{"answer": "yes"}, nil); resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	wait(t, "auto mode off", func() bool { return !e.f().Summary().Auto })
	is("after the Yes", true, false)
}
