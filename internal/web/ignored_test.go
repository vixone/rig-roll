package web

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

// ignoredRow draws Settings > Definition for a state the server gave and
// returns its Ignored part, "" when there is none.
func ignoredRow(t *testing.T, state string) string {
	t.Helper()
	src := pageScript(t)
	out := node(t, escJS+fn(t, src, "ignoredList")+fn(t, src, "setHead")+fn(t, src, "setPart")+fn(t, src, "setRow")+fn(t, src, "setDefinition")+`
const Node = Tag, S = { exportDir: '' }, f = `+state+`;
const SET_HELP = '', SET_BTN = '', SET_FIELD = '';
const none = () => null, members = () => f.members, cfgText = none, defCard = none, openRemove = none;
const page = String(setDefinition(f)), at = page.indexOf('>Ignored<');
console.log(at < 0 ? '' : page.slice(at).replace(/\n/g, ' '));
`)
	return strings.TrimSpace(out)
}

// A team made from the folder shows what it asks for in vain and what the
// import left out, at once and after a restart of the hub; one of rig-roll's
// own templates shows no row.
func TestSettingsListsWhatTheFolderAsksForInVain(t *testing.T) {
	pitest.Use(t)
	projects := start(t)
	project, home := projects.project(), t.TempDir()
	h, ts, get := hubOn(t, home)
	made, err := h.Create(hub.CreateRequest{Name: "Warp", Project: project, SpecDir: "testdata/warp-default-blueprint"})
	if err != nil {
		t.Fatal(err)
	}
	starter, err := h.Create(hub.CreateRequest{Name: "Starter", Project: projects.project(), Template: "starter"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Runners (linux-standard)", "Automations (GitHub PR closed or merged,", "Slack app mentions",
		"Scorers (Code Quality,", "Verbosity", "Skills (code-quality,", "ui-verification",
		"The factory alias", "Integrations (linear, slack)", "Left out when the folder was imported:",
		"The model setting (worker defaults, worker foreman, worker researcher, worker task-worker) counts only when the team is made",
		"Repositories (acme/api-service)",
	}
	check := func(when string) {
		t.Helper()
		row := ignoredRow(t, get("/api/f/"+made.ID))
		for _, w := range want {
			if !strings.Contains(row, w) {
				t.Errorf("%s: the row lacks %q:\n%s", when, w, row)
			}
		}
		for _, l := range made.Dropped {
			if !strings.Contains(row, "<li>"+strings.ReplaceAll(l, `"`, "&quot;")+"</li>") {
				t.Errorf("%s: the row lacks the import's line %q", when, l)
			}
		}
		if row := ignoredRow(t, get("/api/f/"+starter.ID)); row != "" {
			t.Errorf("%s: the starter team has the row: %s", when, row)
		}
	}
	check("at once")
	ts.Close()
	h.Close()
	h, _, get = hubOn(t, home)
	h.Start()
	wait(t, "the teams opened again", func() bool { return h.Factory(made.ID) != nil && h.Factory(starter.ID) != nil })
	check("after a restart")

	// The lines come from the kept report.
	h.Close()
	os.WriteFile(filepath.Join(factory.StateDir(project), factory.ImportReportName), []byte(`{"dialect":"v1alpha1","dropped":["Only this <b>line</b>."]}`), 0o644)
	h, _, get = hubOn(t, home)
	h.Start()
	wait(t, "the team opened again", func() bool { return h.Factory(made.ID) != nil })
	if row := ignoredRow(t, get("/api/f/"+made.ID)); !strings.Contains(row, "Only this &lt;b>line") || strings.Contains(row, "The factory alias") {
		t.Errorf("the row does not follow the report: %s", row)
	}

	// A report that cannot be read is said, and the team works.
	h.Close()
	os.WriteFile(filepath.Join(factory.StateDir(project), factory.ImportReportName), []byte("{"), 0o644)
	h, _, get = hubOn(t, home)
	h.Start()
	wait(t, "the team opened with a broken report", func() bool { return h.Factory(made.ID) != nil })
	if row := ignoredRow(t, get("/api/f/"+made.ID)); !strings.Contains(row, "factory-import.json, cannot be read") {
		t.Errorf("a broken report is not said: %s", row)
	}
}

// team_read settings gives the Lead the row's lines, and nothing for a team
// without any.
func TestTeamReadGivesTheIgnoredParts(t *testing.T) {
	e := startLead(t)
	read := func(lead string) []string {
		t.Helper()
		c, out := e.tool(e.id, lead, "team_read", map[string]any{"what": "settings"})
		if c != 200 || len(out) > 6000 {
			t.Fatalf("%d, %d characters: %s", c, len(out), out)
		}
		var v struct{ Settings struct{ Ignored []string } }
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatal(err)
		}
		return v.Settings.Ignored
	}
	if got := read("lead"); got != nil {
		t.Errorf("the starter team: %q", got)
	}
	made, err := e.hub.Create(hub.CreateRequest{Name: "Warp", Project: e.project(), SpecDir: "testdata/warp-default-blueprint"})
	if err != nil {
		t.Fatal(err)
	}
	e.id = made.ID
	sum, got := e.f().Summary(), read("foreman")
	if len(got) != len(sum.Ignored)+len(sum.ImportLeftOut) || got[0] != sum.Ignored[0] {
		t.Errorf("got %q", got)
	}
	for _, w := range []string{"At import: Runners (linux-standard)", "At import: Automations (", "At import: Scorers (", "At import: Skills ("} {
		if !slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(l, w) }) {
			t.Errorf("no line starts with %q: %q", w, got)
		}
	}
}

func TestTheIgnoredListIsCutForTheLead(t *testing.T) {
	sum := factory.Summary{Warnings: []string{"first"}}
	for i := range 20 {
		sum.ImportLeftOut = append(sum.ImportLeftOut, fmt.Sprint(i, strings.Repeat("é", 300)))
	}
	got := shortIgnored(sum)
	if len(got) != 16 || got[0] != "first" || got[15] != "and 6 more, in Settings, Definition" {
		t.Fatalf("%d lines: %q", len(got), got)
	}
	if n := len([]rune(got[1])); n != 200 || !strings.HasSuffix(got[1], "é…") {
		t.Errorf("a long line has %d characters: %s", n, got[1])
	}
	if len([]rune(sum.ImportLeftOut[0])) < 300 {
		t.Error("the team's own list was cut")
	}
}
