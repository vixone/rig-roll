package web

// message_member with another team's name (T-338).

import (
	"strings"
	"testing"
)

func TestMessageMemberTakesAnotherTeamsName(t *testing.T) {
	e := startTeams(t)
	call := func(member, to string) (int, string) {
		return e.tool(e.self, member, "message_member", map[string]any{"to": to, "text": "Hello."})
	}
	if c, b := call("lead", "other"); c != 409 || !strings.Contains(b, "No work is handed between this team and Other") {
		t.Fatalf("lead: %d %s", c, b)
	}
	if c, b := call("builder", "Other"); c != 409 || !strings.Contains(b, "Only the Lead writes to another team") {
		t.Fatalf("builder: %d %s", c, b)
	}
	// A member's name is this team's, and no team at all is message_member's.
	if c, b := call("lead", "builder"); c != 200 || strings.Contains(b, "handed") {
		t.Fatalf("to a member: %d %s", c, b)
	}
	if c, b := call("lead", "nobody"); strings.Contains(b, "handed") {
		t.Fatalf("to nobody: %d %s", c, b)
	}
}
