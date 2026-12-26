package web

// team_new says that a crew and a swarm start on auto mode (teamnew.go).

import (
	"strings"
	"testing"
)

func TestTheNewTeamCardSaysAutoMode(t *testing.T) {
	e := startTeams(t)
	for name, c := range map[string]struct {
		body map[string]any
		says bool
	}{
		"a crew":  {map[string]any{"action": "crew", "name": "Helpers"}, true},
		"a swarm": {map[string]any{"action": "team", "name": "Many", "template": "swarm"}, true},
		"a team":  {map[string]any{"action": "team", "name": "Few"}, false},
	} {
		out := e.teamNew(c.body)
		var facts []string
		for _, it := range e.hub.Factory(e.self).Items() {
			x, ok := e.hub.Factory(e.self).Item(it.ID)
			if !ok {
				continue
			}
			for _, d := range x.Decisions {
				if strings.Contains(out, "card "+d.ID) {
					facts = d.Evidence
				}
			}
		}
		if got := strings.Contains(strings.Join(facts, "\n"), "auto mode"); len(facts) == 0 || got != c.says {
			t.Errorf("%s: %s %q", name, out, facts)
		}
	}
}
