package web

import (
	"strings"
	"testing"
)

// GET /api/hub carries each team's card.
func TestTheHubSendsATeamsCard(t *testing.T) {
	e := start(t)
	e.create("Notes")
	_, b := e.do("GET", "/api/hub", "", nil, nil)
	if !strings.Contains(string(b), `"card":{"tasks":[],"under":0,"done":0,"any":false}`) {
		t.Errorf("no card: %s", b)
	}
}
