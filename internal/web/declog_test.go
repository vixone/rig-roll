package web

import (
	"net/http"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

// The decisions log over the members' tools: the Lead adds with log_add,
// every member searches with log_search, and a member who is not the Lead
// is refused an add in plain words. The page has no route to it.
func TestTheDecisionsLogOverHTTP(t *testing.T) {
	e := &leadEnv{env: start(t)}
	e.id = e.create("Log")
	if c, b := e.call("builder", "log_search", map[string]any{}); c != 200 || !strings.Contains(b, "The log is empty.") {
		t.Fatalf("empty: %d %s", c, b)
	}
	for i, title := range []string{"Tabs, not spaces", "Scaling waits for idle copies"} {
		if out := e.lead("log_add", map[string]any{"kind": "finding", "title": title, "why": "seen on T-43", "task": "T-43"}); !strings.Contains(out, []string{"Added E-1", "Added E-2"}[i]) {
			t.Fatalf("lead add: %s", out)
		}
	}
	if c, b := e.call("builder", "log_add", map[string]any{"kind": "decision", "title": "mine"}); c != http.StatusConflict || b != factory.LogLeadOnlyText {
		t.Fatalf("builder add: %d %s", c, b)
	}
	if c, b := e.call("builder", "log_search", map[string]any{"words": "scaling"}); c != 200 || !strings.Contains(b, "E-2 [finding]") || strings.Contains(b, "E-1 ") {
		t.Fatalf("builder search: %d %s", c, b)
	}
	for _, p := range []string{"/log", "/results"} {
		if resp, _ := e.do("GET", "/api/f/"+e.id+p, e.origin(), nil, nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s is still answered: %d", p, resp.StatusCode)
		}
	}
}
