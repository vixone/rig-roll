package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func (e *env) stateDir(id string) string {
	e.t.Helper()
	f := e.hub.Factory(id)
	if f == nil {
		e.t.Fatalf("no factory %s", id)
	}
	return f.Dir()
}

func gone(p string) bool { _, err := os.Lstat(p); return os.IsNotExist(err) }

func TestRemovingAFactoryOverHTTP(t *testing.T) {
	e := start(t)
	keep, del := e.create("Keep"), e.create("Del")
	keepDir, delDir := e.stateDir(keep), e.stateDir(del)
	var p struct{ Name, Folder string }
	resp, b := e.do("GET", "/api/f/"+del+"/removal", "", nil, nil)
	json.Unmarshal(b, &p)
	if resp.StatusCode != 200 || p.Name != "Del" || p.Folder != delDir {
		t.Fatalf("preview: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do("DELETE", "/api/f/"+del+"?files=delete", "http://evil.example", nil, nil); resp.StatusCode != 403 {
		t.Fatalf("another origin: %d", resp.StatusCode)
	}
	if resp, _ := e.do("DELETE", "/api/f/"+del+"?files=all", e.origin(), nil, nil); resp.StatusCode != 400 {
		t.Fatalf("files=all: %d", resp.StatusCode)
	}
	// The folder comes from the registry: a path in the request does nothing.
	resp, b = e.do("DELETE", "/api/f/"+del+"?files=delete&folder="+keepDir, e.origin(), map[string]string{"folder": keepDir, "project": filepath.Dir(keepDir)}, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"deleted":true`) || !gone(delDir) || gone(keepDir) {
		t.Fatalf("delete: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do("DELETE", "/api/f/"+keep, e.origin(), nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"deleted":false`) || gone(keepDir) {
		t.Fatalf("remove: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do("DELETE", "/api/f/"+keep, e.origin(), nil, nil); resp.StatusCode != 404 {
		t.Fatalf("again: %d", resp.StatusCode)
	}
	if resp, _ := e.do("GET", "/api/f/"+keep+"/removal", "", nil, nil); resp.StatusCode != 404 {
		t.Fatalf("preview of none: %d", resp.StatusCode)
	}
}

func TestARemovalThatIsRefusedOrLeavesFilesSaysSo(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root deletes it all the same")
	}
	e := start(t)
	a, b := e.create("A"), e.create("B")
	real, dir := filepath.Join(t.TempDir(), "team"), e.stateDir(a)
	os.Rename(dir, real)
	os.Symlink(real, dir)
	resp, body := e.do("DELETE", "/api/f/"+a+"?files=delete", e.origin(), nil, nil)
	if resp.StatusCode != 409 || strings.Contains(string(body), "removed\":") || gone(filepath.Join(real, "factory")) || e.hub.Factory(a) == nil {
		t.Fatalf("symlink: %d %s", resp.StatusCode, body)
	}
	dir = e.stateDir(b)
	os.Chmod(filepath.Dir(dir), 0o555)
	t.Cleanup(func() { os.Chmod(filepath.Dir(dir), 0o755) })
	resp, body = e.do("DELETE", "/api/f/"+b+"?files=delete", e.origin(), nil, nil)
	if resp.StatusCode != 500 || !strings.Contains(string(body), `"removed":true`) || !strings.Contains(string(body), dir) {
		t.Fatalf("partial: %d %s", resp.StatusCode, body)
	}
}

func TestTheLeadsDeleteTeamKeepsTheFiles(t *testing.T) {
	e := start(t)
	pitest.Use(t)
	id := e.create("Team")
	dir := e.stateDir(id)
	if resp, b := e.do("PATCH", "/api/f/"+id+"/config", e.origin(), map[string]any{"leadFree": map[string]bool{"team.delete": true}}, nil); resp.StatusCode != 200 {
		t.Fatalf("config: %s", b)
	}
	code, said := e.tool(id, "lead", "team_settings", map[string]any{"action": "delete_team", "reason": "the owner said so"})
	if code != 200 || !strings.Contains(said, "Its files stay") {
		t.Fatalf("%d %s", code, said)
	}
	wait(t, "the removal", func() bool { return len(e.hub.Entries()) == 0 })
	e.hub.Close() // waits until the removal is through
	if gone(filepath.Join(dir, "factory", "factory.yaml")) {
		t.Fatal("delete_team deleted the files")
	}
}

// removeJS is the page's removal code with a small page around it.
func removeJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	js := tagJS + `
const S = { view: 'home', fid: '', modal: null, rm: null, settings: null, hub: null, items: {}, open: {} };
const calls = [], toasts = []; let answer = async () => ({});
async function api(m, p) { calls.push(m + ' ' + p); return answer(m, p); }
function toast(m, ok) { toasts.push((ok ? 'ok ' : 'bad ') + m); }
function render() {} function syncAddress() {} function enter() { calls.push('enter ' + S.view); }
function focusAfterDraw(id) { S.focusNext = id; }
function notifyWaiting() {} function pruneClosed() {} function loadSetup() {} function loadApp() {} function loadPhone() {}
const tick = () => new Promise((r) => setTimeout(r, 0));
const info = { folder: '/p/one/.rig-roll', running: [], links: [], unsaved: [] };
const busyInfo = { folder: '/p/one/.rig-roll', running: [{ id: 'T-3', title: 'Build the parser' }], links: [{ from: 'One', to: 'Two' }], unsaved: [{ id: 'T-3', title: 'Build the parser', files: 2 }] };
const one = { id: 'one', name: 'One', project: '/p/one' };
`
	for _, n := range []string{"goneFrom", "factoryGone", "leaveFactory", "forgetTeam", "serverOf", "serverName", "openRemove", "closeRemove", "doRemove", "removeWords", "para", "viewRemove", "loadHub", "facPath"} {
		js += fn(t, src, n)
	}
	return js
}

func TestTheRemoveWindowsWords(t *testing.T) {
	out := node(t, removeJS(t)+`
(async () => {
  answer = async () => busyInfo;
  await openRemove(one, 'more-card-one');
  console.log('OFF ' + viewRemove());
  console.log('FOCUS ' + S.focusNext);
  S.rm.files = true;
  console.log('ON ' + viewRemove());
  closeRemove();
  console.log('CANCEL ' + S.modal + ' ' + S.rm + ' ' + S.focusNext + ' ' + calls.join(','));
  answer = async () => info;
  await openRemove(one, 'cfg-remove');
  console.log('AGAIN ' + S.rm.files + ' ' + viewRemove());
  answer = async () => Object.assign({}, info, { refused: '/p/one/.rig-roll is a link to another folder.' });
  await openRemove(one, 'cfg-remove');
  console.log('LINK ' + viewRemove());
})();`)
	line := map[string]string{}
	for l := range strings.SplitSeq(out, "\n") {
		k, v, _ := strings.Cut(l, " ")
		line[k] = v
	}
	want := func(k string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(line[k], p) {
				t.Errorf("%s lacks %q:\n%s", k, p, line[k])
			}
		}
	}
	never := func(k string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if strings.Contains(line[k], p) {
				t.Errorf("%s has %q:\n%s", k, p, line[k])
			}
		}
	}
	want("OFF", "Remove One?", "/p/one<", "This task is running and will be stopped:", "T-3 Build the parser", "One → Two", "Also delete the team's files (tasks, chats, notes)",
		"stay in /p/one/.rig-roll", "make a new factory on the same project folder", ">Remove factory<", ">Cancel<", "Uncommitted changes stay in the worktree of:")
	never("OFF", "cannot be undone", "checked", "Remove and delete files")
	want("FOCUS", "rm-cancel")
	want("ON", "This deletes /p/one/.rig-roll", "cannot be undone", "cannot come back", "git branches stay", ">Remove and delete files<", "Uncommitted changes will be lost in:", `checked="true"`)
	never("ON", ">Remove factory<", "make a new factory")
	want("CANCEL", "null null more-card-one GET /api/f/one/removal")
	never("CANCEL", "DELETE")
	want("AGAIN", "false ", "No task is running now.")
	never("AGAIN", "checked", "Uncommitted")
	want("LINK", "The files cannot be deleted here. /p/one/.rig-roll is a link", `id="rm-files" disabled="true"`)
}

func TestTheRemoveWindowRemovesAndShowsErrors(t *testing.T) {
	out := node(t, removeJS(t)+`
const fail = (msg, data) => { const e = new Error(msg); e.data = data; throw e; };
(async () => {
  answer = async () => info; S.hub = { factories: [one] };
  await openRemove(one, 'x');
  answer = async (m) => m === 'DELETE' ? fail('It did not work.') : { factories: [one] };
  await doRemove();
  console.log('1 ' + S.modal + ' ' + S.rm.busy + ' ' + viewRemove().includes('role="alert">It did not work.') + ' ' + viewRemove().includes('>Remove factory<'));
  S.rm.files = true;
  answer = async (m) => m === 'DELETE' ? fail('What is left is in /p/one/.rig-roll.', { removed: true }) : { factories: [] };
  await doRemove(); await tick();
  console.log('2 ' + S.modal + ' ' + viewRemove().includes('One was removed') + ' ' + viewRemove().includes('What is left is in /p/one/.rig-roll.') + ' ' + viewRemove().includes('>Close<') + ' ' + viewRemove().includes('rm-go'));
  closeRemove();
  console.log('3 ' + S.modal + ' ' + toasts.length);
  // From Definition, with the files.
  S.view = 'factory'; S.fid = 'one'; S.settings = 'definition'; S.hub = { factories: [one] };
  answer = async () => info;
  await openRemove(one, 'cfg-remove'); S.rm.files = true; calls.length = 0;
  answer = async (m) => m === 'DELETE' ? { deleted: true } : { factories: [] };
  await doRemove();
  console.log('4 ' + S.modal + ' ' + S.settings + ' ' + S.view + ' ' + calls.join(',') + ' ' + toasts.join('|'));
})();`)
	want := `1 remove false true true
2 remove true true true false
3 null 0
4 null null home DELETE /api/f/one?files=delete,enter home ok One was removed and its files were deleted.`
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

// Another tab hears of the removal on the hub's stream and loads the hub:
// the card goes, and a page on that factory goes to the hub and says so.
func TestAnotherTabLosesItsFactory(t *testing.T) {
	out := node(t, removeJS(t)+`
const two = { id: 'two', name: 'Two', project: '/p/two' };
(async () => {
  S.hub = { factories: [one, two] }; S.view = 'factory'; S.fid = 'one'; S.settings = 'agent';
  answer = async () => ({ factories: [two] });
  await loadHub();
  console.log(S.view + ' ' + S.settings + ' [' + S.fid + '] ' + S.hub.factories.length + ' ' + calls.join(',') + ' ' + toasts.join('|'));
  // A page on another factory stays; the hub page says nothing.
  toasts.length = 0; S.hub = { factories: [one, two] }; S.view = 'factory'; S.fid = 'two';
  await loadHub();
  console.log(S.view + ' ' + S.fid + ' ' + toasts.length);
  // The confirm window of the same factory in another tab closes.
  S.view = 'home'; S.fid = ''; S.hub = { factories: [one, two] }; S.modal = 'remove'; S.rm = { fid: 'one' };
  await loadHub();
  console.log(S.modal + ' ' + S.rm + ' ' + toasts.join('|'));
  // The first load of a page knows of no factory before.
  toasts.length = 0; S.hub = null; await loadHub(); console.log(toasts.length);
})();`)
	want := `home null [] 1 GET /api/hub,enter home ok One was removed.
factory two 0
null null ok One was removed.
0`
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

// Remove is in every card's ⋯ menu, one that cannot start too, and neither the
// ⋯ nor the entry opens the factory: not by the mouse, whose click goes to the
// nearest handler, nor by the keyboard, whose keys the card takes only for
// itself.
func TestRemoveIsOnTheCardAndInDefinition(t *testing.T) {
	src := pageScript(t)
	js := `
const document = {}; const I = {}; let opened = '', removing = '';
const S = {};
function icon() { return null; } function connector() { return null; } function linkMarks() { return []; }
function linkable() { return false; } function cardQuiet() { return null; } function money() { return ''; }
function memberLook() { return { color: '', tint: '' }; } function statusOf() { return 'Idle'; }
function seatRing() { return null; } function glyph() { return null; } function homePath(p) { return p; }
function openFactory(id) { opened += id; } function openRemove(f, from) { removing += f.id + ' ' + from + ';'; }
function render() {} function focusAfterDraw() {} function moreKey() {} function openCrew() {} function keyPick() {}
function h(tag, props, ...kids) {
  const n = { tag, props: props || {}, __on: {}, kids: [], parentNode: null, getAttribute(k) { return this.props[k]; } };
  for (const k in n.props) if (k.startsWith('on')) n.__on[k.slice(2)] = n.props[k];
  const add = (x) => { if (Array.isArray(x)) x.forEach(add); else if (x && x.tag) { x.parentNode = n; n.kids.push(x); } else if (x != null) n.kids.push(x); };
  add(kids); return n;
}
function find(n, ok) { if (!n || !n.tag) return null; if (ok(n)) return n; for (const k of n.kids) { const f = find(k, ok); if (f) return f; } return null; }
const handlers = {};
` + fn(t, src, "onEvent") + fn(t, src, "statusSign") + fn(t, src, "factoryCard") + fn(t, src, "cardMore") + fn(t, src, "menuBox") + fn(t, src, "morePick") + `
const use = (b) => { let stopped = false; onEvent('click')({ target: b }); for (const key of ['Enter', ' ']) onEvent('keydown')({ target: b, key, preventDefault() { stopped = true; } }); return stopped; };
for (const f of [{ id: 'ok', name: 'Ok', open: 0, done: 0 }, { id: 'bad', name: 'Bad', open: 0, done: 0, error: 'broken' }]) {
  S.moreOpen = false;
  const dots = (card) => find(card, (n) => n.props.id === 'more-card-' + f.id);
  let stopped = use(dots(factoryCard(f)));
  S.moreOpen = f.id;
  const card = factoryCard(f), b = find(card, (n) => n.props.role === 'menuitem' && find(n, (s) => s.kids.includes('Remove')));
  stopped = use(b) || stopped;
  console.log(b.tag + ' [' + opened + '] ' + removing + ' ' + stopped);
  removing = '';
  onEvent('click')({ target: card }); console.log(opened); opened = '';
}`
	want := "button [] ok more-card-ok; false\nok\nbutton [] bad more-card-bad; false\nbad"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// In Definition, Remove comes last; its window holds Settings still, and
	// Escape closes only that window.
	got := wired(t, `
const held = () => { let n = $('cfg-remove'); while (n && !(n.hasAttribute && n.hasAttribute('inert'))) n = n.parentNode; return !!n; };
show({ settings: 'definition' });
const all = $('set-body').querySelectorAll('button');
say('last', all[all.length - 1].getAttribute('id'));
click($('cfg-remove')); paint();
say('open', S.modal, held());
press('Escape'); paint();
say('closed', !S.modal, S.settings, held());
`)
	want = "last cfg-remove\nopen remove true\nclosed true definition false"
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
