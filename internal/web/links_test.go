package web

import (
	"encoding/json"
	"testing"
)

func addLink(t *testing.T, e *env, from, to string) string {
	t.Helper()
	resp, b := e.do("POST", "/api/links", e.origin(), map[string]any{"from": from, "to": to, "when": "done", "why": "check it"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("add: %d %s", resp.StatusCode, b)
	}
	var l struct {
		ID  string
		Ask bool
	}
	json.Unmarshal(b, &l)
	if l.ID == "" || !l.Ask {
		t.Fatalf("link = %s", b)
	}
	return l.ID
}

func hubLinks(t *testing.T, e *env) []map[string]any {
	t.Helper()
	_, b := e.do("GET", "/api/hub", "", nil, nil)
	var o struct{ Links []map[string]any }
	if err := json.Unmarshal(b, &o); err != nil {
		t.Fatal(err)
	}
	return o.Links
}

func TestLinkRoutes(t *testing.T) {
	e := start(t)
	a, b := e.create("A"), e.create("B")
	if ls := hubLinks(t, e); ls == nil || len(ls) != 0 {
		t.Fatalf("links = %v", ls)
	}
	id := addLink(t, e, a, b)
	if ls := hubLinks(t, e); len(ls) != 1 || ls[0]["id"] != id || ls[0]["from"] != a || ls[0]["to"] != b {
		t.Fatalf("links = %v", ls)
	}
	if resp, _ := e.do("POST", "/api/links", e.origin(), map[string]any{"from": a, "to": b}, nil); resp.StatusCode != 409 {
		t.Fatalf("duplicate: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", "/api/links", e.origin(), map[string]any{"from": a, "to": a}, nil); resp.StatusCode != 400 {
		t.Fatalf("self: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", "/api/links", e.origin(), map[string]any{"from": a, "to": "zzz"}, nil); resp.StatusCode != 400 {
		t.Fatalf("unknown: %d", resp.StatusCode)
	}
	if resp, _ := e.do("PATCH", "/api/links/"+id, e.origin(), map[string]any{"ask": false}, nil); resp.StatusCode != 200 {
		t.Fatalf("patch: %d", resp.StatusCode)
	}
	if ls := hubLinks(t, e); ls[0]["ask"] != false {
		t.Fatalf("links = %v", ls)
	}
	if resp, _ := e.do("PATCH", "/api/links/nope", e.origin(), map[string]any{"ask": true}, nil); resp.StatusCode != 404 {
		t.Fatalf("patch unknown: %d", resp.StatusCode)
	}
	if resp, _ := e.do("PATCH", "/api/links/"+id, e.origin(), map[string]any{}, nil); resp.StatusCode != 400 {
		t.Fatalf("patch empty: %d", resp.StatusCode)
	}
	if resp, _ := e.do("DELETE", "/api/links/nope", e.origin(), nil, nil); resp.StatusCode != 404 {
		t.Fatalf("delete unknown: %d", resp.StatusCode)
	}
	if resp, _ := e.do("DELETE", "/api/links/"+id, e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if ls := hubLinks(t, e); len(ls) != 0 {
		t.Fatalf("links = %v", ls)
	}
}

func TestLinkChangesNeedTheOrigin(t *testing.T) {
	e := start(t)
	a, b := e.create("A"), e.create("B")
	id := addLink(t, e, a, b)
	for _, origin := range []string{"", "http://evil.example"} {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{"POST", "/api/links", map[string]any{"from": b, "to": a}},
			{"PATCH", "/api/links/" + id, map[string]any{"ask": false}},
			{"DELETE", "/api/links/" + id, nil},
		} {
			if resp, _ := e.do(c.method, c.path, origin, c.body, nil); resp.StatusCode != 403 {
				t.Fatalf("%s %s origin %q: %d", c.method, c.path, origin, resp.StatusCode)
			}
		}
	}
	if ls := hubLinks(t, e); len(ls) != 1 || ls[0]["ask"] != true {
		t.Fatalf("links changed: %v", ls)
	}
}

func TestRemovingAFactoryRemovesItsLinksOverHTTP(t *testing.T) {
	e := start(t)
	a, b := e.create("A"), e.create("B")
	addLink(t, e, a, b)
	if resp, _ := e.do("DELETE", "/api/f/"+a, e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("remove: %d", resp.StatusCode)
	}
	if ls := hubLinks(t, e); len(ls) != 0 {
		t.Fatalf("links = %v", ls)
	}
}
