package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

// withSource writes factory/ in the team's project: its live definition
// with extras for the builder.
func withSource(t *testing.T, f *factory.Factory) {
	t.Helper()
	src := filepath.Join(f.Project, "factory")
	if err := os.CopyFS(src, os.DirFS(factory.DefDir(f.Project))); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(src, "workers", "builder", "worker.md")
	b, _ := os.ReadFile(p)
	s := regexp.MustCompile(`(?m)^  extras: \[.*\]\n`).ReplaceAllString(string(b), "")
	os.WriteFile(p, []byte(strings.Replace(s, "x-rig-roll:\n", "x-rig-roll:\n  extras: [browser, checks, git]\n", 1)), 0o644)
}

func builderFile(f *factory.Factory) string {
	b, _ := os.ReadFile(filepath.Join(factory.DefDir(f.Project), "workers", "builder", "worker.md"))
	return string(b)
}

// The Lead looks at once, asks the owner before it updates, and undoes
// without asking.
func TestTheLeadUpdatesTheDefinitionOnTheOwnersYes(t *testing.T) {
	e := startLead(t)
	withSource(t, e.f())
	pre := e.lead("team_settings", map[string]any{"action": "definition_preview"})
	if !strings.Contains(pre, "+   extras: [browser, checks, git]") {
		t.Fatalf("preview: %s", pre)
	}
	e.refused("team_settings", map[string]any{"action": "definition_update"}, "Say why")
	out := e.lead("team_settings", map[string]any{"action": "definition_update", "reason": "give the team its browser"})
	card := regexp.MustCompile(`card (D-\d+)`).FindStringSubmatch(out)
	if card == nil || strings.Contains(builderFile(e.f()), "browser") {
		t.Fatalf("not asked first: %s", out)
	}
	if resp, b := e.do("POST", "/api/f/"+e.id+"/decisions/"+card[1], e.origin(), map[string]string{"answer": "yes"}, nil); resp.StatusCode != 200 {
		t.Fatalf("yes: %d %s", resp.StatusCode, b)
	}
	e.activity("On your Yes, the Lead updated the team's definition from factory/: give the team its browser.")
	wait(t, "the updated Builder", func() bool { return strings.Contains(builderFile(e.f()), "extras: [browser, checks, git]") })
	undo := e.lead("team_settings", map[string]any{"action": "definition_undo", "reason": "try it later"})
	if !strings.Contains(undo, "Put back workers/builder/worker.md") || strings.Contains(builderFile(e.f()), "browser") {
		t.Fatalf("undo: %s", undo)
	}
	e.activity("The Lead undid the last update of the team's definition: try it later.")
}

// The owner's page routes: preview, update, undo, and a broken folder.
func TestTheOwnerUpdatesTheDefinition(t *testing.T) {
	e := startLead(t)
	f := e.f()
	withSource(t, f)
	post := func(what string, body any) (int, string) {
		resp, b := e.do("POST", "/api/f/"+e.id+"/definition/"+what, e.origin(), body, nil)
		var out struct{ Text, Error string }
		json.Unmarshal(b, &out)
		return resp.StatusCode, out.Text + out.Error
	}
	if c, s := post("preview", map[string]any{}); c != 200 || !strings.Contains(s, "Builder (workers/builder/worker.md)") {
		t.Fatalf("preview: %d %s", c, s)
	}
	if c, s := post("update", map[string]any{"dir": "nowhere"}); c != 400 || !strings.Contains(s, "Nothing was changed.") {
		t.Fatalf("bad folder: %d %s", c, s)
	}
	if c, s := post("update", map[string]any{}); c != 200 || !strings.Contains(s, "Updated Builder") || !strings.Contains(builderFile(f), "browser") {
		t.Fatalf("update: %d %s", c, s)
	}
	if c, s := post("undo", map[string]any{}); c != 200 || strings.Contains(builderFile(f), "browser") {
		t.Fatalf("undo: %d %s", c, s)
	}
	if c, s := post("undo", map[string]any{}); c != 400 || !strings.Contains(s, "no update to undo") {
		t.Fatalf("second undo: %d %s", c, s)
	}
}

// The page's card: the folder is filled in, Update waits for a preview of
// that folder, and the server's text shows as text.
func TestThePageCardForTheDefinitionUpdate(t *testing.T) {
	src := pageScript(t)
	js := tagJS + "const SET_HELP = '', SET_BTN = '', SET_FIELD = '';\n" + fn(t, src, "setHead") + fn(t, src, "setRow") + fn(t, src, "setSwitch") + fn(t, src, "setPart") + fn(t, src, "defCard") + fn(t, src, "facPath") + "async " + fn(t, strings.ReplaceAll(src, "\nasync function defDo(", "\nfunction defDo("), "defDo") + `
const S = { fid: 'f1', def: null };
const calls = [];
function render() {}
let current; // a server older than the page sends none
async function api(m, p, b) { calls.push(m + ' ' + p + ' ' + JSON.stringify(b)); if (p.endsWith('/undo')) throw new Error('There is no update to undo.'); return { text: '<b>From x</b>\n  + extras: [browser]', current }; }
(async () => {
  const f = { project: '/p' };
  console.log(defCard(f).includes('value="/p/factory"'), /id="def-update" disabled/.test(defCard(f)));
  await defDo('preview');
  const shown = defCard(f);
  console.log(/id="def-update" disabled/.test(shown), shown.includes('<pre id="def-text"'), shown.includes('<b>From x</b>'));
  await defDo('undo');
  console.log(/id="def-update" disabled/.test(defCard(f)), S.def.text);
  console.log(calls.join(' | '));
  // Already up to date: there is nothing to update.
  current = true; await defDo('preview');
  console.log(/id="def-update" disabled/.test(defCard(f)));
})();
`
	want := `true true
false true true
true There is no update to undo.
POST /api/f/f1/definition/preview {"dir":"/p/factory","prompts":false} | POST /api/f/f1/definition/undo {"dir":"/p/factory","prompts":false}
true`
	if got := node(t, js); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}
