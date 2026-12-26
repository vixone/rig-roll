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

// The Tidy section reads the plan, which changes nothing, and Tidy now
// carries it out; the Lead does both with team_settings.
func TestTidyByRouteAndTool(t *testing.T) {
	// The sweep at start has begun when it took the leftover planted before
	// the team opened; TidyNow then waits for it to be over.
	e0 := start(t)
	project := e0.project()
	early := filepath.Join(project, ".rig-roll", "conversations", "T-89")
	os.MkdirAll(early, 0o755)
	resp, b := e0.do("POST", "/api/factories", e0.origin(), map[string]string{"name": "Parity", "project": project, "template": "starter"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	e := &leadEnv{env: e0, id: "parity"}
	f := e.f()
	left := func(id string) string {
		p := filepath.Join(f.Dir(), "conversations", id)
		os.MkdirAll(p, 0o755)
		os.WriteFile(filepath.Join(p, "a.md"), []byte("twelve bytes"), 0o644)
		return p
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	wait(t, "the sweep at start", func() bool { return !exists(early) })
	f.TidyNow()
	path, one := "/api/f/"+e.id+"/tidy", left("T-90")
	resp, b = e.do("GET", path, "", nil, nil)
	var p factory.TidyPlan
	if err := json.Unmarshal(b, &p); err != nil || resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if len(p.Remove) != 1 || p.Remove[0].What != "conversations/T-90" || p.Remove[0].Group != "files" || p.Remove[0].Why != "there is no task T-90" || p.Size != 12 || p.Last == "" {
		t.Fatalf("the plan: %+v", p)
	}
	if said := e.lead("team_settings", map[string]any{"action": "tidy_preview"}); !strings.Contains(said, "The next tidy-up removes 1 (12 bytes):\n- conversations/T-90: there is no task T-90 (12 bytes)") {
		t.Fatalf("the Lead's preview: %q", said)
	}
	if !exists(one) {
		t.Fatal("looking removed it")
	}
	if resp, b := e.do("POST", path, "", nil, nil); resp.StatusCode != 403 {
		t.Fatalf("from another page: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do("POST", path, e.origin(), nil, nil)
	var out struct{ Lines []factory.TidyLine }
	json.Unmarshal(b, &out)
	if resp.StatusCode != 200 || len(out.Lines) != 1 || out.Lines[0].Result != "removed" || exists(one) {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	two := left("T-91")
	if said := e.lead("team_settings", map[string]any{"action": "tidy", "reason": "the owner asked"}); !strings.HasPrefix(said, "Removed 1 (12 bytes).") || exists(two) {
		t.Fatalf("the Lead's tidy: %q", said)
	}
	e.activity("tidied up what ended tasks left behind: the owner asked")
	if said := e.lead("team_settings", map[string]any{"action": "tidy", "reason": "again"}); said != "Nothing was left over." {
		t.Fatalf("a second one: %q", said)
	}
}

func tidyJS(t *testing.T, steps string) string {
	src := pageScript(t)
	groups := regexp.MustCompile(`(?m)^const TIDY_GROUPS = .*$`).FindString(src)
	if groups == "" || !strings.Contains(src, "case 'tidy': return { body: setTidy() };") || !strings.Contains(src, "['tidy', 'Tidy']") {
		t.Fatal("Settings has no Tidy section")
	}
	return node(t, escJS+groups+"\nconst SET_HELP = '';\n"+fn(t, src, "setHead")+fn(t, src, "setRow")+fn(t, src, "sizeWords")+fn(t, src, "tidyRow")+fn(t, src, "tidyList")+
		fn(t, src, "loadTidy")+"async "+fn(t, strings.ReplaceAll(src, "\nasync function tidyNow(", "\nfunction tidyNow("), "tidyNow")+fn(t, src, "setTidy")+`
const calls = [], opened = [];
function toast(m) { calls.push('toast ' + m); } function openFlowTask(id) { opened.push(id + ' ' + S.settings); } function scaleTime(x) { return x; }
const S = { fid: 'f', settings: 'tidy', tidy: null, tidyOpen: {} };
let plan = { remove: [], keep: [] }, fails = false;
async function api(m, p) {
  calls.push(m + ' ' + p);
  if (fails) throw new Error('It could not be read.');
  if (m === 'POST') { plan = { remove: [], keep: plan.keep, last: 'now' }; return { lines: [{ group: 'branches', what: 'rig-roll/T-1-a', why: 'T-1 was merged today', result: 'removed' }, { group: 'folders', what: 'tasks/T-2', why: 'x', result: 'failed: it is locked', failed: true }] }; }
  return plan;
}
const tick = () => new Promise((r) => setTimeout(r, 0));
const has = (...xs) => { const out = String(setTidy()); return xs.map((x) => out.includes(x)).join(' '); };
(async () => {
`+steps+`
})();
`)
}

// The section shows what goes and what stays with its reason, as text; the
// button sweeps, then shows what went and the new plan.
func TestTheTidySection(t *testing.T) {
	got := tidyJS(t, `
plan = { size: 3400000, last: 'yesterday', card: 'D-5', cardItem: 'C-9',
  remove: [{ group: 'branches', what: 'rig-roll/T-1-<b>', why: 'T-1 was merged today' }].concat(Array.from({ length: 10 }, (_, i) => ({ group: 'sessions', what: 'sessions/s' + i, why: 'no task', size: 1000 }))),
  keep: [{ group: 'folders', what: 'tasks/T-87', why: 'Builder-1 still works there', size: 5 }, { group: 'branches', what: 'rig-roll/T-4-x', why: 'not merged', failed: 'git said no' }] };
console.log(setTidy() + '');
await tick();
console.log(has('The next tidy-up removes 11 things, 3.4 MB', 'Last tidied: yesterday.', 'rig-roll/T-1-&lt;b>', '<b>', 'Builder-1 still works there', 'The last try failed: git said no'));
console.log(has('Sessions · 10 · 10 KB', 'sessions/s7', 'sessions/s8', 'Show all 10'));
clicks['tidy-remove-sessions'](); console.log(has('sessions/s9', 'Show fewer'));
clicks['tidy-open-card'](); /* Settings closes first, or it covers the card */ console.log(opened.join());
const p = clicks['tidy-now'](); clicks['tidy-now']();
console.log(has('disabled="true"', 'Tidying…'));
await p; await tick();
console.log(has('Nothing is left over', 'Done just now · 1', 'Could not be done · 1', 'it is locked', 'Removed next'));
console.log(calls.join(' | '));
S.tidy = null; fails = true; setTidy(); await tick(); await tick();
console.log(has('Could not work out what is left over.', 'Try again'));
`)
	want := `<p>Looking for what is left over…</p>
true true true false true true
true true false true
true true
C-9 null
true true
true true true true false
GET /api/f/f/tidy | POST /api/f/f/tidy | GET /api/f/f/tidy
true true`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// The heading of the branches card says that it is the owner's.
func TestTheBranchesCardsHeading(t *testing.T) {
	if got := node(t, fn(t, pageScript(t), "decHead")+`console.log(decHead({ kind: 'branches' }, true, (x) => x));`); got != "Unmerged branches, for you to decide" {
		t.Fatal(got)
	}
}
