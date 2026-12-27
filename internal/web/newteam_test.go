package web

// Making a team where another works already, and adding and removing a member.

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/members"
	"rigroll/internal/pirun/pitest"
)

func TestASecondTeamOnAProjectGetsACopy(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	pitest.Use(t)
	h, err := hub.New(hub.Options{Home: t.TempDir(), Projects: filepath.Join(t.TempDir(), "projects"), Templates: map[string]fs.FS{"workers": os.DirFS("../../templates/workers")}, Order: []string{"workers"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	e := serve(t, &Server{Hub: h, Token: "secret"})
	project := e.project()
	if resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": "App", "project": project, "template": "workers"}, nil); resp.StatusCode != 200 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	var folder struct{ Team, NoCopy string }
	_, b := e.do("POST", "/api/folders", e.origin(), map[string]any{"path": project}, nil)
	json.Unmarshal(b, &folder)
	if folder.Team != "App" || folder.NoCopy != "" {
		t.Fatalf("the folder: %s", b)
	}
	second := map[string]any{"name": "Second", "project": project, "template": "workers"}
	if resp, b := e.do("POST", "/api/factories", e.origin(), second, nil); resp.StatusCode == 200 {
		t.Fatalf("two teams in one folder: %s", b)
	}
	second["copy"] = true
	if resp, b := e.do("POST", "/api/factories", e.origin(), second, nil); resp.StatusCode != 200 {
		t.Fatalf("copy: %d %s", resp.StatusCode, b)
	}
	f := h.Factory("second")
	if f == nil || f.Project == project || len(h.Links()) != 0 {
		t.Fatalf("the second team: %v, links %v", f, h.Links())
	}
}

func TestAMemberIsAddedAndRemovedOverHTTP(t *testing.T) {
	e := startTemplate(t, "starter", "../../templates/starter")
	if resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": "App", "project": e.project(), "template": "starter"}, nil); resp.StatusCode != 200 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	resp, b := e.do("GET", "/api/f/app/roles/choices", "", nil, nil)
	var got factory.MemberChoices
	json.Unmarshal(b, &got)
	if resp.StatusCode != 200 || len(got.Members) != len(members.All()) || len(got.Spots) != 3 || got.Report {
		t.Fatalf("choices: %d %s", resp.StatusCode, b)
	}
	stages := func() (out []string) {
		var fac struct{ StageList []struct{ Worker string } }
		_, b := e.do("GET", "/api/f/app", "", nil, nil)
		json.Unmarshal(b, &fac)
		for _, s := range fac.StageList {
			out = append(out, s.Worker)
		}
		return out
	}
	before := stages()
	req := map[string]any{"name": "Tester", "template": "tester", "job": "Tries the app", "after": got.Spots[2].After}
	if resp, _ := e.do("POST", "/api/f/app/roles", "http://evil.example", req, nil); resp.StatusCode != 403 {
		t.Fatalf("another origin: %d", resp.StatusCode)
	}
	if resp, b := e.do("POST", "/api/f/app/roles", e.origin(), req, nil); resp.StatusCode != 200 || !strings.Contains(string(b), `"id":"tester"`) {
		t.Fatalf("add: %d %s", resp.StatusCode, b)
	}
	if now := stages(); len(now) != len(before)+1 || now[2] != "tester" {
		t.Fatalf("stages: %v", now)
	}
	if resp, b := e.do("POST", "/api/f/app/roles", e.origin(), req, nil); resp.StatusCode != 409 {
		t.Fatalf("the same name twice: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("DELETE", "/api/f/app/roles/tester", e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("remove: %d %s", resp.StatusCode, b)
	}
	if now := stages(); !slices.Equal(now, before) {
		t.Fatalf("stages after the removal: %v", now)
	}
	if resp, _ := e.do("DELETE", "/api/f/app/roles/lead", e.origin(), nil, nil); resp.StatusCode != 409 {
		t.Fatalf("the Lead was removed: %d", resp.StatusCode)
	}
}

// What an owner would type finds the member meant, first.
func TestPlainWordsFindTheMember(t *testing.T) {
	list, _ := json.Marshal(members.All())
	src := pageScript(t)
	i := strings.Index(src, "const FUZZY_SKIP")
	js := src[i:i+strings.Index(src[i:], "\n")] + "\n" + fn(t, src, "fuzzyHit") + fn(t, src, "fuzzyRank") + `
const list = ` + string(list) + `, out = {};
for (const q of ['', 'try the app like a user', 'write unit tests', 'find security holes', 'secrity', 'is it slow', 'translate to french', 'update the readme', 'look at the design', 'check every fact', 'screen reader', 'sec rev', 'feed my cat zzz']) out[q] = fuzzyRank(list, q, (m) => ({ name: m.name, words: m.words, text: m.job })).slice(0, 1).map((r) => r.x.id).join();
console.log(JSON.stringify(out));
`
	var got map[string]string
	json.Unmarshal([]byte(node(t, js)), &got)
	for q, want := range map[string]string{"": "tester", "try the app like a user": "tester", "write unit tests": "test-writer", "find security holes": "security-reviewer", "secrity": "security-reviewer",
		"is it slow": "performance-checker", "translate to french": "translator", "update the readme": "docs-writer", "look at the design": "design-reviewer", "check every fact": "fact-checker",
		"screen reader": "accessibility-checker", "sec rev": "security-reviewer", "feed my cat zzz": ""} {
		if got[q] != want {
			t.Errorf("%q finds %q, want %q", q, got[q], want)
		}
	}
}

func TestTheAddAMemberWindow(t *testing.T) {
	wantSaid(t, `
answers['GET /api/f/team/roles/choices'] = { members: [{ id: 'tester', name: 'Tester', job: 'Tries the app', words: 'try click use', role: 'verify', after: 'build' }, { id: 'translator', name: 'Translator', job: 'Puts the text into other languages', words: 'french language', role: 'implement', changes: true, after: 'build' }],
  spots: [{ after: '', worker: '' }, { after: 'build', worker: 'builder' }], after: 'build' };
answers['POST /api/f/team/roles'] = { id: 'x' };
const start = async () => { show({ settings: 'members', scale: { roles: [], holds: [], tasks: [] } }, { stageList: [{ name: 'build', worker: 'builder' }] }); click($('member-add')); await settle(); paint(); };
const type = (id, v) => { const el = $(id); el.value = v; fire('input', el); paint(); };
const sent = () => calls.filter((c) => c.startsWith('POST')).join(' ; ');
const flow = () => q('.flow').textContent;
await start(); say(S.am.pick, $('am-name').value, $('am-job').value, '|', flow());
type('am-q', 'french'); say(S.am.pick, $('am-job').value, !!$('am-changes'));
fire('keydown', $('am-q'), { key: 'ArrowDown' }); paint(); say(S.am.pick, !!$('am-changes'));
type('am-q', 'click through every page and try it'); say(S.am.pick, $('am-job').value);
calls.length = 0; click($('am-go')); await settle(); say(sent(), S.modal);
await start(); type('am-q', 'zzz qqq'); click($('am-go')); paint(); say(S.am.pick, S.am.error);
type('am-name', 'Zed'); click($('am-changes')); paint(); calls.length = 0; click($('am-go')); await settle(); say(sent());
await start(); press('Escape'); paint(); say(S.modal, S.settings);
show({ settings: 'members', scale: { roles: [], holds: [], tasks: [] } }); say(!!$('mx-lead'), !!$('mx-builder'));
`, `tester Tester Tries the app | LLead→BBuilder→TTester
translator Puts the text into other languages false
own true
tester click through every page and try it
POST /api/f/team/roles {"name":"Tester","template":"tester","job":"click through every page and try it","after":"build","changes":false} 
own Give the member a name.
POST /api/f/team/roles {"name":"Zed","template":"","job":"zzz qqq","after":"build","changes":true}
 members
false true`)
}

func TestTheNewTeamWindow(t *testing.T) {
	wantSaid(t, `
S.view = 'home'; S.hub = { factories: [], waiting: [], links: [], templates: [{ id: 'starter', name: 'Starter team', blurb: 'You approve the plan.', roles: ['lead', 'builder'] }, { id: 'debug', name: 'Debug and fix', blurb: 'Finds the cause.', roles: ['lead', 'fixer'] }] };
const rows = () => app.querySelectorAll('.duo-row').map((b) => b.textContent + (b.getAttribute('aria-pressed') === 'true' ? '*' : '')).join(' | ');
const type = (v) => { const el = $('nf-find'); el.value = v; fire('input', el); paint(); };
openNewFactory(); paint(); say(rows(), '|', document.activeElement.id);
type('it crashes'); say(rows());
type('dbg'); say(rows());
type('zebra'); say(app.textContent.includes('No template for “zebra”'));
click($('nf-describe')); paint(); say(S.nf.mode, S.bd.draft, !!$('bd-say'));
type(''); say(rows()); fire('keydown', $('nf-find'), { key: 'ArrowDown' }); paint(); say(rows());
fire('keydown', $('nf-find'), { key: 'Enter' }); paint(); say(document.activeElement.id);
Object.assign(S.nf, { name: 'Two', folder: '/p', check: { of: '/p', team: 'App' } }); paint(); say(app.textContent.includes('App works in this folder already, so this team gets its own copy'));
calls.length = 0; click(button('Start the team')); await settle(); say(calls.filter((c) => c.startsWith('POST /api/factories ')).join());
S.nf.busy = false; S.nf.folder = '/q'; paint(); say(app.textContent.includes('gets its own copy'));
click($('nf-import')); paint(); click(button('Start the team')); paint(); say($('nf-error').textContent);
`, `Starter teamLB* | Debug and fixLF | Describe the team you need… | Import a team folder… | nf-find
Debug and fixLF* | Describe the team you need… | Import a team folder…
Debug and fixLF* | Describe the team you need… | Import a team folder…
true
chat zebra true
Starter teamLB* | Debug and fixLF | Describe the team you need… | Import a team folder…
Starter teamLB | Debug and fixLF* | Describe the team you need… | Import a team folder…
nf-folder
true
POST /api/factories {"name":"Two","project":"/p","template":"debug","copy":true}
false
Name the team folder to import.`)
}
