package web

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/gittest"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

type teamsEnv struct {
	*env
	self, other      string // the two teams' ids
	selfDir          string
	projects         string
	remotes, httpsAt string
}

// startTeams runs a hub that knows rig-roll's checkout, with the team Self
// on it and the team Other on another folder. A Lead's turn on the owner's
// words "make me" stays running until the test ends.
func startTeams(t *testing.T) *teamsEnv {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	e := &teamsEnv{env: &env{t: t}, projects: filepath.Join(t.TempDir(), "projects"), remotes: t.TempDir()}
	gittest.Bare(t, e.remotes, "o/app.git")
	e.log = pitest.Use(t, pitest.Rule{Match: "make me", Until: pitest.NewGate(t).File})
	e.httpsAt = gittest.HTTPS(t, e.remotes, "s3cret")
	gittest.SSH(t, e.remotes)
	e.selfDir = e.project()
	h, err := hub.New(hub.Options{Home: t.TempDir(), Projects: e.projects, SelfSource: e.selfDir,
		Templates: map[string]fs.FS{"starter": os.DirFS("../../templates/starter"), "solo": os.DirFS("../../templates/solo"), "research": os.DirFS("../../templates/research")},
		Order:     []string{"starter", "solo", "research"}, URL: "http://127.0.0.1:1", AgentKey: []byte("test key")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	served := serve(t, &Server{Hub: h, Token: "secret"})
	served.log, e.env = e.log, served
	for _, c := range []struct {
		id        *string
		name, dir string
	}{{&e.self, "Self", e.selfDir}, {&e.other, "Other", e.project()}} {
		out, err := h.Create(hub.CreateRequest{Name: c.name, Project: c.dir, Template: "starter"})
		if err != nil {
			t.Fatal(err)
		}
		*c.id = out.ID
	}
	return e
}

// ownerTurn has the owner write to Self's Lead, whose turn then stays.
func (e *teamsEnv) ownerTurn() {
	e.t.Helper()
	if resp, b := e.do("POST", "/api/f/"+e.self+"/say", e.origin(), map[string]any{"member": "lead", "text": "make me a team"}, nil); resp.StatusCode != 200 {
		e.t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	wait(e.t, "the owner's turn", e.hub.Factory(e.self).OwnerTurn)
}

func (e *teamsEnv) teamNew(body map[string]any) string {
	e.t.Helper()
	if body["reason"] == nil {
		body["reason"] = "you asked"
	}
	c, b := e.tool(e.self, "lead", "team_new", body)
	if c != 200 {
		e.t.Fatalf("%v: %d %s", body, c, b)
	}
	return b
}

// state is what a refused call must leave as it was.
func (e *teamsEnv) state() string {
	var out []string
	for _, x := range e.hub.Entries() {
		out = append(out, x.ID)
	}
	for _, l := range e.hub.Links() {
		out = append(out, "link "+l.ID)
	}
	dirs, _ := os.ReadDir(e.projects)
	for _, d := range dirs {
		out = append(out, "folder "+d.Name())
	}
	return strings.Join(out, ",")
}

func (e *teamsEnv) cards() int {
	n := 0
	for _, w := range e.hub.Factory(e.self).Summary().Waiting {
		if w.Kind == "approve" {
			n++
		}
	}
	return n
}

// made checks the answer and the team it names.
func (e *teamsEnv) made(out, name, id, dir string) {
	e.t.Helper()
	for _, want := range []string{name, dir, "http://" + e.host + "/f/" + id} {
		if !strings.Contains(out, want) {
			e.t.Errorf("the answer lacks %q: %s", want, out)
		}
	}
	f := e.hub.Factory(id)
	if f == nil || f.Summary().Project != dir || f.Summary().Name != name {
		e.t.Fatalf("no team %s on %s: %s", id, dir, out)
	}
}

func TestTheLeadMakesATeamAtOnceInTheOwnersTurn(t *testing.T) {
	e := startTeams(t)
	e.ownerTurn()

	named := filepath.Join(t.TempDir(), "notes")
	e.made(e.teamNew(map[string]any{"action": "team", "name": "Notes", "template": "solo", "folder": named}), "Notes", "notes", named)

	clone := filepath.Join(e.projects, "app")
	e.made(e.teamNew(map[string]any{"action": "team", "name": "App", "git": "git@host:o/app.git", "branch": "dev"}), "App", "app", clone)
	if _, err := os.Stat(filepath.Join(clone, "dev.txt")); err != nil {
		t.Fatal(err)
	}

	own := filepath.Join(e.projects, "fresh-one")
	e.made(e.teamNew(map[string]any{"action": "team", "name": "Fresh one"}), "Fresh one", "fresh-one", own)

	crew := filepath.Join(e.projects, "helpers")
	e.made(e.teamNew(map[string]any{"action": "crew", "name": "Helpers"}), "Helpers", "helpers", crew)
	links := e.hub.Links()
	if len(links) != 1 || links[0].From != e.self || links[0].To != "helpers" || links[0].When != "hand" {
		t.Fatalf("links: %+v", links)
	}
	if e.cards() != 0 {
		t.Fatal("an approve card in the owner's own turn")
	}
}

func TestANewTeamOutsideTheOwnersTurnWaitsForHisYes(t *testing.T) {
	e := startTeams(t)
	card := func(body map[string]any) string {
		t.Helper()
		before := e.state()
		out := e.teamNew(body)
		m := regexp.MustCompile(`card (D-\d+)`).FindStringSubmatch(out)
		if m == nil || e.state() != before {
			t.Fatalf("no card, or something was made: %s (%s)", out, e.state())
		}
		return m[1]
	}
	answer := func(card, a string) {
		t.Helper()
		if resp, b := e.do("POST", "/api/f/"+e.self+"/decisions/"+card, e.origin(), map[string]string{"answer": a}, nil); resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", a, resp.StatusCode, b)
		}
		wait(t, "the card to be answered", func() bool { return e.cards() == 0 })
	}
	before := e.state()
	answer(card(map[string]any{"action": "team", "name": "No thanks"}), "no")
	answer(card(map[string]any{"action": "crew", "name": "No crew"}), "no")
	if e.state() != before {
		t.Fatalf("made on a No: %s", e.state())
	}

	// The card keeps the fields the tool has, and nothing else.
	id := card(map[string]any{"action": "team", "name": "Yes please", "token": "s3cret"})
	var kept string
	for _, it := range e.hub.Factory(e.self).Items() {
		if x, ok := e.hub.Factory(e.self).Item(it.ID); ok {
			for _, d := range x.Decisions {
				if d.ID == id {
					kept = d.Args
				}
			}
		}
	}
	if !strings.Contains(kept, "Yes please") || strings.Contains(kept, "s3cret") {
		t.Fatalf("the card keeps %q", kept)
	}
	answer(id, "yes")
	wait(t, "the new team", func() bool { return e.hub.Factory("yes-please") != nil })
	answer(card(map[string]any{"action": "crew", "name": "Helpers"}), "yes")
	wait(t, "the crew and its link", func() bool { return e.hub.Factory("helpers") != nil && len(e.hub.Links()) == 1 })
}

func TestARefusedNewTeamLeavesNothing(t *testing.T) {
	e := startTeams(t)
	e.ownerTurn()
	before := e.state()
	const window = "New factory window"
	refused := func(body map[string]any, want ...string) {
		t.Helper()
		body["reason"] = "you asked"
		code, out := e.tool(e.self, "lead", "team_new", body)
		if code != http.StatusConflict || strings.Contains(out, "pa55") {
			t.Fatalf("%v: %d %s", body, code, out)
		}
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("%v: %s, want %q", body, out, w)
			}
		}
		if e.state() != before {
			t.Fatalf("%v left something: %s", body, e.state())
		}
	}
	for _, c := range []struct {
		body map[string]any
		want []string
	}{
		{map[string]any{"action": "team", "name": "Twice", "folder": e.selfDir}, []string{"already works in"}},
		{map[string]any{"action": "team", "name": "Odd", "template": "nosuch"}, []string{`There is no template "nosuch".`}},
		{map[string]any{"action": "crew", "name": "Readers", "template": "research"}, []string{"A research team takes no handed work"}},
		{map[string]any{"action": "crew", "name": "Other"}, []string{"There is already a team called Other"}},
		{map[string]any{"action": "team", "name": "Shut", "git": e.httpsAt + "/o/app.git"}, []string{"No access to", window}},
		{map[string]any{"action": "team", "name": "Pass", "git": "http" + "s://me:pa55@host/o/app.git"}, []string{window}},
		{map[string]any{"action": "team", "name": "Gone", "git": "git@host:o/none.git"}, []string{"There is no repository", window}},
		{map[string]any{"action": "team"}, []string{"Give the factory a name."}},
	} {
		refused(c.body, c.want...)
	}
	// The project itself cannot have a crew.
	if out, err := exec.Command("git", "-C", e.selfDir, "checkout", "-q", "--detach").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	refused(map[string]any{"action": "crew", "name": "Helpers"}, "Self cannot have a crew: ", "is on no branch")
}

// An address with a password in it is refused before any card keeps it.
func TestNoCardKeepsAPassword(t *testing.T) {
	e := startTeams(t)
	code, out := e.tool(e.self, "lead", "team_new", map[string]any{"action": "team", "name": "Pass", "git": "http" + "s://me:pa55@host/o/app.git", "reason": "x"})
	if code != http.StatusConflict || !strings.Contains(out, "New factory window") || e.cards() != 0 {
		t.Fatalf("%d %s, %d cards", code, out, e.cards())
	}
}

func TestOnlyTheTeamOnRigRollMakesTeams(t *testing.T) {
	e := startTeams(t)
	// Its own crew is on a clone, not on rig-roll's checkout.
	if _, err := e.hub.MakeCrew(e.self, hub.CrewRequest{Name: "Helpers", Template: "starter", Prompt: "Build it."}); err != nil {
		t.Fatal(err)
	}
	before := e.state()
	for _, id := range []string{e.other, "helpers"} {
		for _, verb := range []string{"team", "crew"} {
			code, out := e.tool(id, "lead", "team_new", map[string]any{"action": verb, "name": "Mine", "reason": "x"})
			if code != http.StatusConflict || !strings.Contains(out, "Only the team that works on rig-roll itself") {
				t.Fatalf("%s %s: %d %s", id, verb, code, out)
			}
		}
	}
	if code, out := e.tool(e.self, "builder", "team_new", map[string]any{"action": "team", "name": "Mine", "reason": "x"}); code != http.StatusConflict || out != "Only the Lead can use team_new." {
		t.Fatalf("builder: %d %s", code, out)
	}
	if e.state() != before {
		t.Fatalf("something was made: %s", e.state())
	}
	for _, c := range []struct {
		id    string
		shows bool
	}{{e.self, true}, {e.other, false}} {
		_, actions := e.tool(c.id, "lead", "team_read", map[string]any{"what": "actions"})
		_, team := e.do("GET", "/api/f/"+c.id, "", nil, nil)
		var v struct{ LeadAsk json.RawMessage }
		json.Unmarshal(team, &v)
		settings := v.LeadAsk
		if strings.Contains(actions, "team_new") != c.shows || strings.Contains(string(settings), "hub.teams") != c.shows {
			t.Errorf("%s shows it %v: %s\n%s", c.id, c.shows, actions, settings)
		}
	}
}
