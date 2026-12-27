package web

import (
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

// offeredRow is the row a member's Tools and skills page has for an extra.
func offeredRow(f *factory.Factory, member, extra string) factory.OfferedRow {
	for _, m := range f.Members() {
		if m.Name == member {
			for _, r := range m.Offered {
				if r.Extra == extra {
					return r
				}
			}
		}
	}
	return factory.OfferedRow{}
}

// The page's two routes: Install returns at once and the row follows; Remove
// takes the package away; a failed install says Pi's last line.
func TestThePageInstallsAndRemovesAPackage(t *testing.T) {
	e := startLead(t)
	state := func() string { return offeredRow(e.f(), "builder", "web").State }
	install := func() int {
		resp, _ := e.do("POST", "/api/offered/web/install", e.origin(), nil, nil)
		return resp.StatusCode
	}
	if state() != "none" {
		t.Fatalf("before: %q", state())
	}
	if resp, _ := e.do("POST", "/api/offered/web/install", "http://evil.example", nil, nil); resp.StatusCode != 403 {
		t.Fatalf("another origin installs: %d", resp.StatusCode)
	}
	t.Setenv("FAKEPI_INSTALL_FAIL", "Error: no network")
	if c := install(); c != 200 {
		t.Fatalf("install: %d", c)
	}
	wait(t, "the install to fail", func() bool { return state() == "failed" })
	if r := offeredRow(e.f(), "builder", "web"); !strings.Contains(r.Text, "The install failed: Error: no network.") {
		t.Fatalf("the row: %+v", r)
	}
	t.Setenv("FAKEPI_INSTALL_FAIL", "")
	if c := install(); c != 200 {
		t.Fatalf("try again: %d", c)
	}
	wait(t, "the install", func() bool { return state() == "installed" })
	if resp, b := e.do("DELETE", "/api/offered/web", e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("remove: %d %s", resp.StatusCode, b)
	}
	if state() != "none" {
		t.Fatalf("after Remove: %q", state())
	}
	if resp, _ := e.do("POST", "/api/offered/nothing/install", e.origin(), nil, nil); resp.StatusCode != 400 {
		t.Fatalf("an unknown extra: %d", resp.StatusCode)
	}
}

// The Lead asks with extra_install: a card even in auto mode, nothing before
// the owner's Yes, nothing on No.
func TestTheLeadAsksForAnInstall(t *testing.T) {
	e := startLead(t)
	e.do("PATCH", "/api/f/"+e.id+"/config", e.origin(), map[string]any{"auto": true}, nil)
	state := func(extra string) string { return offeredRow(e.f(), "builder", extra).State }
	ask := func(extra string) (string, string) {
		t.Helper()
		m := regexp.MustCompile(`card (D-\d+) \((C-\d+)\)`).FindStringSubmatch(e.lead("extra_install", map[string]any{"extra": extra, "reason": "a question needs the web"}))
		if m == nil {
			t.Fatal("no card")
		}
		return m[1], m[2]
	}
	answer := func(card, a string) {
		t.Helper()
		if resp, b := e.do("POST", "/api/f/"+e.id+"/decisions/"+card, e.origin(), map[string]string{"answer": a}, nil); resp.StatusCode != 200 {
			t.Fatalf("answer: %d %s", resp.StatusCode, b)
		}
	}
	e.refused("extra_install", map[string]any{"extra": "shell", "reason": "x"}, `no package for "shell"`)
	e.refused("extra_install", map[string]any{"extra": "web"}, "Say why")

	card, _ := ask("web")
	if again, _ := ask("web"); again != card {
		t.Fatalf("a second card %s", again)
	}
	e.refused("card_answer", map[string]any{"card": card, "answer": "yes"}, "Only the owner answers it")
	if state("web") != "none" {
		t.Fatalf("installed before the Yes: %q", state("web"))
	}
	answer(card, "yes")
	wait(t, "the install on Yes", func() bool { return state("web") == "installed" })
	e.activity("On your Yes, the Lead installed Web search (pi-web-access 0.49.0)")
	e.refused("extra_install", map[string]any{"extra": "web", "reason": "x"}, "installed already")

	// The Starter team has no member with design, so look at the store.
	card, item := ask("design")
	answer(card, "no")
	wait(t, "the No on the card", func() bool {
		it, ok := e.f().Item(item)
		return ok && strings.Contains(it.Decisions[0].Result, "said No")
	})
	if p, _ := e.hub.Offered().Find("design"); p != "" {
		t.Fatalf("installed on a No: %s", p)
	}
}
