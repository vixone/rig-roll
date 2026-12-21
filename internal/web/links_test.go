package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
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

// hubWaiting is the hub's list of cards waiting for the owner.
func hubWaiting(t *testing.T, e *env) []hub.WaitingCard {
	t.Helper()
	_, b := e.do("GET", "/api/hub", "", nil, nil)
	var o struct{ Waiting []hub.WaitingCard }
	if err := json.Unmarshal(b, &o); err != nil {
		t.Fatal(err)
	}
	return o.Waiting
}

// runToLinkCard starts a task in the factory and says Yes over HTTP to each
// of its cards (plan, merge) until the link card shows on the hub.
func runToLinkCard(t *testing.T, e *env, fid string) hub.WaitingCard {
	t.Helper()
	resp, b := e.do("POST", "/api/f/"+fid+"/say", e.origin(), map[string]any{"member": "lead", "text": "Build the parser", "new": true}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	var said struct{ Item string }
	json.Unmarshal(b, &said)
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		for _, w := range hubWaiting(t, e) {
			if w.Factory != fid || w.Item != said.Item {
				continue
			}
			if w.Kind == "Pass work on" {
				return w
			}
			e.do("POST", "/api/f/"+fid+"/decisions/"+w.Decision, e.origin(), map[string]any{"answer": "yes"}, nil)
		}
		time.Sleep(50 * time.Millisecond)
	}
	_, it := itemOver(t, e, fid, said.Item)
	t.Fatalf("no link card came: %+v\n%s", hubWaiting(t, e), it)
	return hub.WaitingCard{}
}

func itemOver(t *testing.T, e *env, fid, item string) (int, string) {
	t.Helper()
	resp, b := e.do("GET", "/api/f/"+fid+"/items/"+item, "", nil, nil)
	return resp.StatusCode, string(b)
}

// A link made on the page passes finished work on through the same routes
// the page uses: Ask me first raises the card, No sends nothing, Yes opens a
// task for the other Lead, and a removed link passes nothing.
func TestALinkPassesWorkOnOverHTTP(t *testing.T) {
	e := start(t)
	pitest.Use(t,
		pitest.Rule{Match: "Work came in from", Reply: "Took it on."},
		pitest.Rule{Match: "Choose where the run goes next", Reply: "Ready.\nNEXT: end"},
		pitest.Rule{Match: `Stage "review"`, Reply: "Looks right. VERDICT ready"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "parser.txt", Text: "parser\n"}},
		pitest.Rule{Match: "Write a short report", Reply: "Report: the parser is done."},
	)
	a, b := e.create("A"), e.create("B")
	id := addLink(t, e, a, b) // Ask me first

	// No sends nothing.
	w := runToLinkCard(t, e, a)
	if w.Item != "T-1" || !strings.Contains(w.Question, "Send T-1's result to B's Lead?") {
		t.Fatalf("card = %+v", w)
	}
	if resp, body := e.do("POST", "/api/f/"+a+"/decisions/"+w.Decision, e.origin(), map[string]any{"answer": "no"}, nil); resp.StatusCode != 200 {
		t.Fatalf("no: %d %s", resp.StatusCode, body)
	}
	waitUntil(t, "the note", func() bool { _, s := itemOver(t, e, a, "T-1"); return strings.Contains(s, "Not sent to B.") })
	if code, _ := itemOver(t, e, b, "T-1"); code == 200 {
		t.Fatal("B got work after No")
	}

	// Yes opens a task for B's Lead.
	w = runToLinkCard(t, e, a)
	if resp, body := e.do("POST", "/api/f/"+a+"/decisions/"+w.Decision, e.origin(), map[string]any{"answer": "yes"}, nil); resp.StatusCode != 200 {
		t.Fatalf("yes: %d %s", resp.StatusCode, body)
	}
	waitUntil(t, "B's task", func() bool { code, _ := itemOver(t, e, b, "T-1"); return code == 200 })
	if _, s := itemOver(t, e, b, "T-1"); !strings.Contains(s, "From A T-2") || !strings.Contains(s, "check it") {
		t.Fatalf("B's task:\n%s", s)
	}

	// A removed link passes nothing, even on a card raised before.
	w = runToLinkCard(t, e, a)
	if resp, _ := e.do("DELETE", "/api/links/"+id, e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	e.do("POST", "/api/f/"+a+"/decisions/"+w.Decision, e.origin(), map[string]any{"answer": "yes"}, nil)
	waitUntil(t, "the note", func() bool {
		_, s := itemOver(t, e, a, w.Item)
		return strings.Contains(s, "Not sent to B: the link was removed.")
	})
	if code, _ := itemOver(t, e, b, "T-2"); code == 200 {
		t.Fatal("a removed link passed work on")
	}
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
