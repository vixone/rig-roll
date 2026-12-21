package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

// The decisions log over HTTP: the owner adds and reads on the page, the
// Lead adds with log_add, every member searches with log_search, and a
// member who is not the Lead is refused an add in plain words.
func TestTheDecisionsLogOverHTTP(t *testing.T) {
	e := &leadEnv{env: start(t)}
	e.id = e.create("Log")
	path := "/api/f/" + e.id + "/log"
	if c, b := e.call("builder", "log_search", map[string]any{}); c != 200 || !strings.Contains(b, "The log is empty.") {
		t.Fatalf("empty: %d %s", c, b)
	}
	if resp, b := e.do("POST", path, e.origin(), map[string]any{"kind": "decision", "title": "Owner's rule <b>", "why": "said so"}, nil); resp.StatusCode != 200 || !strings.Contains(string(b), `"id":"E-1"`) || !strings.Contains(string(b), `"by":"owner"`) {
		t.Fatalf("owner add: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("POST", path, e.origin(), map[string]any{"kind": "idea", "title": "x"}, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "decision or finding") {
		t.Fatalf("bad add: %d %s", resp.StatusCode, b)
	}
	if out := e.lead("log_add", map[string]any{"kind": "finding", "title": "Scaling waits for idle copies", "why": "seen on T-43", "task": "T-43"}); !strings.Contains(out, "Added E-2") {
		t.Fatalf("lead add: %s", out)
	}
	if c, b := e.call("builder", "log_add", map[string]any{"kind": "decision", "title": "mine"}); c != http.StatusConflict || b != factory.LogLeadOnlyText {
		t.Fatalf("builder add: %d %s", c, b)
	}
	if c, b := e.call("builder", "log_search", map[string]any{"words": "scaling"}); c != 200 || !strings.Contains(b, "E-2 [finding]") || strings.Contains(b, "E-1 ") {
		t.Fatalf("builder search: %d %s", c, b)
	}
	resp, b := e.do("GET", path+"?limit=1", e.origin(), nil, nil)
	var p factory.LogPage
	json.Unmarshal(b, &p)
	if resp.StatusCode != 200 || p.Total != 2 || p.All != 2 || len(p.Entries) != 1 || p.Entries[0].ID != "E-2" {
		t.Fatalf("page read: %d %s", resp.StatusCode, b)
	}
	_, b = e.do("GET", path+"?q=owner", e.origin(), nil, nil)
	json.Unmarshal(b, &p)
	if p.Total != 1 || p.Entries[0].Title != "Owner's rule <b>" {
		t.Fatalf("page search: %s", b)
	}
	// The page's add needs the page's origin, as every change does.
	if resp, _ := e.do("POST", path, "", map[string]any{"kind": "decision", "title": "x"}, nil); resp.StatusCode == 200 {
		t.Fatalf("an add without the origin went through")
	}
}
