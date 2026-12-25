package web

import (
	"net/http"
	"strings"
	"testing"
)

// goal_change takes a list in add, where task_edit takes words: its call
// reaches the factory, which answers in its own words.
func TestGoalChangeReachesTheFactory(t *testing.T) {
	e := startLead(t)
	body := map[string]any{"task": "T-99", "add": []any{map[string]any{"key": "p2", "title": "Two", "what": "It.", "done": "Done.", "files": []string{"two.txt"}, "replaces": "p1"}}}
	if c, b := e.call("lead", "goal_change", body); c != http.StatusConflict || !strings.Contains(b, "T-99") {
		t.Fatalf("lead: %d %s", c, b)
	}
	if c, b := e.call("builder", "goal_change", body); c != http.StatusConflict || !strings.Contains(b, "Only the Lead") {
		t.Fatalf("builder: %d %s", c, b)
	}
}
