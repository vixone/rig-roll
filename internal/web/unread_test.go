package web

// T-358: data nobody reads is gone, and what the Lead reads stays.

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestTeamReadStillGivesATasksPlace(t *testing.T) {
	e := startLead(t)
	e.lead("task_create", map[string]any{"text": "Fix the typo", "lane": "waiting"})
	if out := e.lead("team_read", map[string]any{"what": "tasks"}); !strings.Contains(out, `"place":"`) {
		t.Fatalf("team_read has no place: %s", out)
	}
}

func TestTeamSeatCompactStillTakesInstructions(t *testing.T) {
	e := startLead(t)
	promptLog := pitest.Use(t) // after start, which sets its own
	if resp, b := e.do("POST", "/api/f/"+e.id+"/say", e.origin(), map[string]string{"member": "builder", "text": "Look around"}, nil); resp.StatusCode != 200 {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	wait(t, "the compact to be taken", func() bool { // once its Pi runs
		c, _ := e.call("lead", "team_seat", map[string]any{"action": "compact", "member": "builder", "instructions": "keep the plan", "reason": "long session"})
		return c == 200
	})
	wait(t, "the compact to reach Pi", func() bool { // it reaches Pi after the answer
		b, _ := os.ReadFile(promptLog)
		return strings.Contains(string(b), `"customInstructions":"keep the plan"`)
	})
}
