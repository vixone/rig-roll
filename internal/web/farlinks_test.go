package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// A link with a server's team works over the real connection (design 8.3):
// the work waits while the tunnel is down, arrives once it is back, and the
// server is told what became of it. The two teams have the same id.
func TestWorkPassesFromAServerOverItsConnection(t *testing.T) {
	laptop, server, tun, key := pair(t)
	pitest.Use(t,
		pitest.Rule{Match: "Work came in from", Reply: "Took it on."},
		pitest.Rule{Match: "Choose where the run goes next", Reply: "Ready.\nNEXT: end"},
		pitest.Rule{Match: `Stage "review"`, Reply: "Looks right. VERDICT ready"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "parser.txt", Text: "parser\n"}},
		pitest.Rule{Match: "Write a short report", Reply: "Report: see `parser.txt`."},
	)
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	laptop.waitServer("ok")
	resp, b := laptop.do("POST", "/api/links", laptop.origin(),
		map[string]any{"from": "lab~team", "to": "team", "prompt": "Write the docs.", "ask": false}, nil)
	if resp.StatusCode != 200 {
		t.Fatal(resp.Status, string(b))
	}

	tun.set(farGone)
	laptop.waitServer("unreachable")
	there, here := server.hub.Factory("team"), laptop.hub.Factory("team")
	if _, err := there.Say("lead", "Build it", ""); err != nil {
		t.Fatal(err)
	}
	done := func(f *factory.Factory) bool { it, ok := f.Item("T-1"); return ok && it.Result != nil }
	wait(t, "the server's task", func() bool {
		for _, w := range there.Summary().Waiting {
			there.Answer(w.Decision, "yes", "")
		}
		return done(there)
	})
	if _, ok := here.Item("T-1"); ok {
		t.Fatal("arrived with the tunnel down")
	}

	tun.set(farOK)
	wait(t, "the note on the server", func() bool {
		it, _ := there.Item("T-1")
		for _, b := range it.Blocks {
			if strings.Contains(b.Text, "Sent to Team's Lead as T-1.") {
				return true
			}
		}
		return false
	})
	it, ok := here.Item("T-1")
	if !ok || it.Origin == nil || it.Origin.Factory != "lab~team" || it.Origin.FactoryName != "Team on Lab" {
		t.Fatalf("the laptop's task: %+v", it)
	}
	copied := filepath.Join(here.Project, ".rig-roll", "passed", "in", it.Origin.Key, "parser.txt")
	if b, err := os.ReadFile(copied); err != nil || string(b) != "parser\n" {
		t.Fatalf("the file: %q %v\n%s", b, err, it.Blocks[0].Text)
	}
	if !tun.got("POST /api/far/team/next") || !tun.got("POST /api/far/team/note") {
		t.Fatal("not over the tunnel:", tun.seen)
	}

	// The Lead's team_links makes the other direction, and the page's
	// disconnect takes both links away.
	lead := &leadEnv{env: laptop, id: "team"}
	laptop.do("PATCH", "/api/f/team/config", laptop.origin(), map[string]any{"leadFree": map[string]bool{factory.ActLinks: true}}, nil)
	lead.lead("team_links", map[string]any{"action": "add", "to": "lab~team", "prompt": "Check it.", "reason": "the owner asked"})
	if ls := hubLinks(t, laptop); len(ls) != 2 || ls[1]["to"] != "lab~team" {
		t.Fatalf("links = %v", ls)
	}
	if ls := hubLinks(t, server); len(ls) != 0 {
		t.Fatalf("the server has links: %v", ls)
	}
	if resp, b := laptop.do("DELETE", "/api/servers/lab", laptop.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatal(resp.Status, string(b))
	}
	if ls := hubLinks(t, laptop); len(ls) != 0 {
		t.Fatalf("links after disconnecting = %v", ls)
	}
	// The server heard of it while it still could: it keeps work for nobody.
	b, err := os.ReadFile(filepath.Join(there.Dir(), "passed", "feed.json"))
	if err != nil || !strings.Contains(strings.ReplaceAll(string(b), " ", ""), `"subs":{}`) {
		t.Fatalf("the server's feed: %s %v", b, err)
	}
}

// The page: a server's team is named with its server, and a line between two
// teams on servers is refused before the question is asked.
func TestThePageLinksAServersTeam(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "serverOf") + fn(t, src, "factoryName") + fn(t, src, "openTag") + `
const said = [], S = {};
const homeAll = () => [{ id: 'a', name: 'A' }, { id: 'lab~a', name: 'A', server: { name: 'Lab' } }];
function toast(m) { said.push(m); }
function dropWire() {}
function focusAfterDraw() {}
openTag('lab~a', 'lab~b');
const refused = !S.tag;
openTag('lab~a', 'a');
console.log(JSON.stringify([factoryName('a'), factoryName('lab~a'), refused, !!S.tag, said]));
`
	want := `["A","A on Lab",true,true,["A link needs one team on this computer: two teams on servers cannot be linked here."]]`
	if got := node(t, js); got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

// A link with a team that is not listed now, its server being away, stays on
// the card of the team here, named by server and team.
func TestThePageKeepsALinkToAServerThatIsAway(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "serverOf") + fn(t, src, "factoryName") + fn(t, src, "liveLinks") + `
const homeAll = () => [{ id: 'a', name: 'A' }, { id: 'b', name: 'B' }];
const S = { hub: { servers: [{ id: 'lab', name: 'Lab' }], links: [
  { id: 'l1', from: 'a', to: 'lab~scout' }, { id: 'l2', from: 'lab~scout', to: 'b' },
  { id: 'l3', from: 'a', to: 'gone' }, { id: 'lab~l4', from: 'lab~x', to: 'lab~y' }] } };
console.log(JSON.stringify([liveLinks().map((l) => l.id), factoryName('lab~scout')]));
`
	if got, want := node(t, js), `[["l1","l2"],"scout on Lab"]`; got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

// A connection cut while the server's teams are read means the server does
// not answer, not that something else than a rig-roll is there.
func TestACutReadOfAServerIsNoAnswer(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"factories":[`))
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}))
	defer ts.Close()
	err := (&Server{}).fetch(context.Background(), newRemote(context.Background(), serverEntry{ID: "lab", Name: "Lab", URL: ts.URL}))
	if err == nil || !strings.Contains(err.Error(), "Nothing answers at") {
		t.Fatal(err)
	}
}
