package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const leadOnly = "blueprint:\n  worker: lead\n  start:\n    to: work\n  stages:\n    work:\n      worker: lead\n      prompt: Do it.\n      to: end\n"

// teamFolder writes a folder to import with one worker, the Lead.
func teamFolder(t *testing.T, top, front string) string {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "workers", "lead"), 0o755)
	for name, text := range map[string]string{
		"factory.yaml":           "schemaVersion: \"0.2.0\"\nname: Spec\nrepositories: []\n" + top + leadOnly,
		"workers/lead/worker.md": "---\nworkerRole: foreman\n" + front + "---\n## Role\n\nYou lead.\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type createAnswer struct {
	ID, Error      string
	Hooks, Dropped []string
}

func (e *env) importTeam(spec, project string, confirmed bool) (int, createAnswer) {
	e.t.Helper()
	req := map[string]any{"name": "Guarded", "project": project, "specDir": spec}
	if confirmed {
		req["withoutHooks"] = true
	}
	resp, b := e.do("POST", "/api/factories", e.origin(), req, nil)
	var got createAnswer
	json.Unmarshal(b, &got)
	return resp.StatusCode, got
}

func (e *env) nothingMade(project string) {
	e.t.Helper()
	if _, err := os.Stat(filepath.Join(project, ".rig-roll")); !os.IsNotExist(err) {
		e.t.Error("a team folder was left")
	}
	if n := len(e.hub.Entries()); n != 0 {
		e.t.Errorf("%d teams registered", n)
	}
}

// Hooks stop the import with a list of them, which is what the page offers
// its button for; the same request with the owner's word goes through.
func TestAnImportWithHooksStopsUntilConfirmed(t *testing.T) {
	const hook = "hooks: [{format: cursor, path: /etc/guard, strict: true}]\n"
	for name, spec := range map[string][2]string{
		"factory":  {"workerDefaults: {}\n" + hook, ""},
		"defaults": {"workerDefaults:\n  " + hook, ""},
		"worker":   {"workerDefaults: {}\n", hook},
	} {
		t.Run(name, func(t *testing.T) {
			e := start(t)
			project, src := e.project(), teamFolder(t, spec[0], spec[1])
			code, got := e.importTeam(src, project, false)
			if code != 400 || len(got.Hooks) != 1 || !strings.Contains(got.Hooks[0], `The strict hook "/etc/guard"`) || !strings.Contains(got.Error, got.Hooks[0]) {
				t.Fatalf("%d %+v", code, got)
			}
			e.nothingMade(project)
			code, got = e.importTeam(src, project, true)
			if code != 200 || !strings.Contains(strings.Join(got.Dropped, "\n"), `The strict hook "/etc/guard"`) {
				t.Fatalf("confirmed: %d %+v", code, got)
			}
			if len(e.hub.Entries()) != 1 || e.hub.Factory(got.ID) == nil {
				t.Fatal("the team did not open")
			}
		})
	}
}

// Shared parts stop the import with nothing to confirm, hooks or not, and a
// request that confirms anyway is refused too.
func TestAnImportWithSharedPartsCannotBeConfirmed(t *testing.T) {
	e := start(t)
	project := e.project()
	for _, top := range []string{"extends: acme/base\n", "extends: acme/base\nhooks: [{format: cursor, path: /h}]\n"} {
		src := teamFolder(t, "workerDefaults: {}\n"+top, "")
		for _, confirmed := range []bool{false, true} {
			code, got := e.importTeam(src, project, confirmed)
			if code != 400 || got.Hooks != nil || !strings.Contains(got.Error, `"acme/base"`) || !strings.Contains(got.Error, "write each shared part out") {
				t.Errorf("confirmed %v: %d %+v", confirmed, code, got)
			}
			if strings.Contains(top, "hooks") && !strings.Contains(got.Error, `The hook "/h"`) {
				t.Errorf("the hook is not named: %s", got.Error)
			}
			e.nothingMade(project)
		}
	}
}

func TestAnImportWithNeitherGoesThrough(t *testing.T) {
	e := start(t)
	code, got := e.importTeam(teamFolder(t, "workerDefaults: {}\n", ""), e.project(), false)
	if code != 200 || got.Dropped != nil || e.hub.Factory(got.ID) == nil {
		t.Fatalf("%d %+v", code, got)
	}
}

// The page sends the owner's word only from the button, keeps the offer only
// for the folders it was made for, and sends no template with a folder.
func TestThePageOffersTheImportWithoutHooksOnce(t *testing.T) {
	src := pageScript(t)
	js := escJS + fn(t, src, "launch") + fn(t, src, "nfProvider") + fn(t, src, "seatPreview") + fn(t, src, "titleCase") + fn(t, src, "nfClear") + fn(t, src, "nfFolder") + fn(t, src, "folderLine") + fn(t, src, "anSeg") + fn(t, src, "nfGit") + fn(t, src, "gitKind") + fn(t, src, "nfForgetGit") + fn(t, src, "nfFrom") + fn(t, src, "slug") + fn(t, src, "viewNewFactory") +
		fn(t, src, "nfPath") + fn(t, src, "nfTemplates") + fn(t, src, "templateRow") + fn(t, src, "nfForm") + fn(t, src, "nfHead") + fn(t, src, "nfBusy") + fn(t, src, "nfCopies") + fn(t, src, "tplRank") + fn(t, src, "fuzzyRank") + fn(t, src, "duoFind") + fn(t, src, "roleSeats") + fn(t, src, "flowLine") + fn(t, src, "marked") + fn(t, src, "nfError") + fn(t, src, "nfWhereRow") +
		fn(t, src, "closeButton") + fn(t, src, "teamID") + fn(t, src, "nfOpen") + fn(t, src, "nfNoSend") + fn(t, src, "nfGitRefusal") + `
const S = { hub: { templates: [{ id: 'starter', name: 'Starter', roles: ['lead'] }] }, nf: { name: 'A', folder: '/p', tpl: 'starter', specDir: '', hooks: null, mode: 'form', error: '' } };
const location = { host: 'x' }, sent = [];
function nfCheck() {} function soon() {} const TPL_WORDS = {}, look = () => ({ color: '' });
let answer = null;
async function api(m, p, body) { sent.push(JSON.stringify(body)); if (answer.fail) { const e = new Error(answer.fail); e.data = answer; throw e; } return answer; }
async function loadHub() {} function openFactory() {} let said = ''; function toast(x) { said = x; }
const offered = () => String(viewNewFactory()).includes('Import without these hooks');
(async () => {
  const out = [];
  nfFolder('specDir', '/s'); out.push(offered());
  answer = { fail: 'hooks', hooks: ['h'] }; await launch(); out.push(offered());
  nfFolder('specDir', '/s2'); out.push(offered(), S.nf.error === '');
  await launch(); out.push(offered()); nfFolder('folder', '/q'); out.push(offered());
  answer = { fail: 'shared' }; await launch(); out.push(offered(), String(viewNewFactory()).includes('shared'));
  answer = { fail: 'hooks', hooks: ['h'] }; await launch();
  answer = { id: 'a', dropped: ['The hook'] }; clicks['nf-nohooks'](); await new Promise((r) => setTimeout(r, 5));
  out.push(said.includes('The hook'), S.nf.specDir === '');
  S.nf.name = 'B'; await launch();
  console.log(out.join(' ')); sent.forEach((s) => console.log(s));
})();
`
	lines := strings.Split(strings.TrimSpace(node(t, js)), "\n")
	if lines[0] != "false true false true true false false true true true" {
		t.Errorf("offers: %s", lines[0])
	}
	if len(lines) != 7 {
		t.Fatalf("%d requests: %q", len(lines)-1, lines)
	}
	for i, l := range lines[1:] {
		if strings.Contains(l, "withoutHooks") != (i == 4) || strings.Contains(l, "template") != (i == 5) {
			t.Errorf("request %d: %s", i, l)
		}
	}
}
