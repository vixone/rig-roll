package web

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// pageScript is the page's inline script.
func pageScript(t *testing.T) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<script>(.*)</script>`).FindStringSubmatch(string(page))
	if m == nil {
		t.Fatal("the page has no script")
	}
	return m[1]
}

func node(t *testing.T, js string) string {
	t.Helper()
	bin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	p := filepath.Join(t.TempDir(), "t.js")
	os.WriteFile(p, []byte(js), 0o644)
	out, err := exec.Command(bin, p).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestPageScriptParses(t *testing.T) {
	src := pageScript(t)
	node(t, "new Function("+jsString(src)+"); console.log('ok')")
}

// fn cuts one top-level function out of the page script.
func fn(t *testing.T, src, name string) string {
	t.Helper()
	i := strings.Index(src, "\nfunction "+name+"(")
	if i < 0 {
		i = strings.Index(src, "\nasync function "+name+"(")
	}
	if i < 0 {
		t.Fatalf("no function %s", name)
	}
	first := src[i+1 : i+1+strings.Index(src[i+1:], "\n")]
	if strings.HasSuffix(strings.TrimSpace(first), "}") {
		return first + "\n" // a one-line function
	}
	j := strings.Index(src[i+1:], "\n}\n")
	return src[i+1 : i+1+j+2]
}

func TestNewWaitingCardsNotifyOnce(t *testing.T) {
	src := pageScript(t)
	js := `
const shown = [];
let store = {};
const localStorage = { getItem: (k) => (k in store ? store[k] : null), setItem: (k, v) => { store[k] = v; } };
function render() {}
function openFactory() {}
const window = { focus() {}, Notification: true };
class Notification { constructor(title, o) { shown.push(title + ' | ' + o.body); } static get permission() { return 'granted'; } }
window.Notification = Notification;
const S = { hub: { waiting: [{ factory: 'a', factoryName: 'A', decision: 'D-1', item: 'T-1', question: 'Merge?' }] } };
` + fn(t, src, "pref") + fn(t, src, "setPref") + `
const seenCards = new Set(); let cardsKnown = false;
` + fn(t, src, "notifyWaiting") + `
notifyWaiting();               // the cards already there when the page opens
S.hub.waiting.push({ factory: 'b', factoryName: 'B', decision: 'D-4', item: 'T-2', question: 'Build it?' });
notifyWaiting(); notifyWaiting(); // a new card, seen twice
setPref('notify', false);
S.hub.waiting.push({ factory: 'b', factoryName: 'B', decision: 'D-5', item: 'T-3', question: 'Again?' });
notifyWaiting();               // turned off
console.log(JSON.stringify(shown));
`
	if got := node(t, js); got != `["B is waiting on you | T-2: Build it?"]` {
		t.Fatalf("notifications: %s", got)
	}
}

func jsString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, "`", "\\`", "${", "\\${")
	return "`" + r.Replace(s) + "`"
}

func TestMembersWarnsWhenReviewAndBuildShareAProvider(t *testing.T) {
	src := pageScript(t)
	if !strings.Contains(src, "reviews on the same provider") {
		t.Fatal("the warning is gone from Members")
	}
}

func TestAutoToggleIsInTheHeaderAndConfig(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{
		"id: 'auto-toggle'",
		"patchConfig({ auto: !f.auto })",
		"'aria-pressed': String(!!f.auto)",
		"Auto mode: the team goes on without asking, except when really blocked",
		"id: 'cfg-auto'",
		"patchConfig({ auto: ev.target.checked })",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("the page lacks %q", want)
		}
	}
}

// mdJS loads the page's Markdown renderer with an h() that prints tags.
func mdJS(t *testing.T) string {
	src := pageScript(t)
	return `
function h(tag, props, ...kids) {
  const a = props ? Object.keys(props).filter((k) => props[k] != null && k !== 'style' && k !== 'class').map((k) => ' ' + k + '="' + props[k] + '"').join('') : '';
  const flat = (x) => Array.isArray(x) ? x.map(flat).join('') : x == null || x === false ? '' : String(x);
  return '<' + tag + a + '>' + flat(kids) + '</' + tag + '>';
}
` + fn(t, src, "linkAt") + fn(t, src, "linkOf") + fn(t, src, "linkify") + fn(t, src, "mdInline") + fn(t, src, "mdLines") + fn(t, src, "mdList") + fn(t, src, "mdHeading") + fn(t, src, "md") + `
const flat = (x) => Array.isArray(x) ? x.map(flat).join('') : String(x);
`
}

func TestMarkdownHeadingsAndNumberedSteps(t *testing.T) {
	js := mdJS(t) + `
const cases = [
  '# Learn C#',
  '## Done ##',
  '1. First\n\n2. Second\n\n3. Third',
  '3. three\n4. four',
];
console.log(JSON.stringify(cases.map((c) => flat(md(c)))));
`
	got := node(t, js)
	for _, want := range []string{`Learn C#<`, `>Done<`, `<ol><li>First</li><li>Second</li><li>Third</li></ol>`, `<ol start=\"3\"><li>three</li><li>four</li></ol>`} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s in\n%s", want, got)
		}
	}
}

// A heading followed by thousands of spaces froze the tab: the renderer
// must stay linear on it.
func TestMarkdownHeadingDoesNotBacktrack(t *testing.T) {
	js := mdJS(t) + `
const t0 = Date.now();
md('# x' + ' '.repeat(20000) + 'y');
md('# x' + '\t'.repeat(20000) + 'y');
console.log(Date.now() - t0 < 500 ? 'fast' : 'slow ' + (Date.now() - t0));
`
	if got := node(t, js); got != "fast" {
		t.Fatal(got)
	}
}

func TestMiddlePaneForgottenWhenHiddenSoItReopensAtBottom(t *testing.T) {
	src := pageScript(t)
	if !strings.Contains(src, "if (!ce) S.centreShown = '';") {
		t.Error("draw must forget the shown item when the middle pane is not on screen")
	}
}

// Pasting an image adds the attachment row above the message box. The row is
// always there (hidden when empty), so the box is not swapped for a new one
// and keeps the focus.
func TestAttachmentRowIsAlwaysThere(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "attRow") + fn(t, src, "attChip") + fn(t, src, "markerOf") + `
const h = (tag, attrs, ...kids) => ({ tag, attrs, kids });
const icon = () => null, uploadURL = (p) => p, render = () => {}, I = {};
const empty = attRow([], () => {});
const full = attRow([{ name: 'a.png', isImage: true, path: 'a.png' }], () => {});
console.log(!!empty, /display: none/.test(empty.attrs.style), /display: none/.test(full.attrs.style));
`
	if got := node(t, js); got != "true true false" {
		t.Errorf("got %q", got)
	}
	for _, id := range []string{"reply", "say"} {
		i := strings.Index(src, "h('textarea', { id: '"+id+"'")
		if i < 0 || !strings.Contains(src[i-400:i], "attRow(") {
			t.Errorf("the %s box must have attRow above it", id)
		}
	}
}

// Each waiting file is one chip. A picture's chip holds its thumbnail, its
// marker as a caption and the remove button, all inside one element; any
// other file's chip holds its name and the button; an upload shows "…".
func TestEachWaitingFileIsOneChip(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "attRow") + fn(t, src, "attChip") + fn(t, src, "markerOf") + `
const h = (tag, attrs, ...kids) => ({ tag, attrs, kids: kids.flat().filter((k) => k !== null && k !== undefined && k !== false) });
const icon = () => ({ tag: 'svg', attrs: {}, kids: [] }), uploadURL = (p) => '/u/' + p, I = {};
const all = (n, f, out = []) => { if (n && typeof n === 'object') { if (f(n)) out.push(n); (n.kids || []).forEach((k) => all(k, f, out)); } return out; };
const text = (n) => typeof n === 'string' ? n : (n.kids || []).map(text).join('');
const removed = [];
const row = attRow([
  { name: 'a.png', isImage: true, n: 1, path: 'a.png' },
  { name: 'b.png', isImage: true, n: 2, path: '' },
  { name: 'notes.txt', isImage: false, path: 'notes.txt' },
], (i) => removed.push(i));
console.log(row.kids.length, /flex-wrap: wrap/.test(row.attrs.style), /flex: 0 0 auto/.test(row.attrs.style));
const [img, up, file] = row.kids;
const pic = all(img, (n) => n.tag === 'img')[0];
const cap = all(img, (n) => /att-mark/.test(n.attrs.class || ''))[0];
const btn = all(img, (n) => n.tag === 'button')[0];
console.log(pic.attrs.src, /object-fit: cover/.test(pic.attrs.style), /height: 56px/.test(img.attrs.style), /max-width: 96px/.test(img.attrs.style), /border-radius: 8px/.test(img.attrs.style), /#334056/.test(img.attrs.style));
console.log(text(cap), /font-size: 11px/.test(cap.attrs.style), /mono/.test(cap.attrs.class), /bottom: 0/.test(cap.attrs.style));
console.log(btn.attrs['aria-label'], /width: 20px; height: 20px/.test(btn.attrs.style), /border-radius: 50%/.test(btn.attrs.style), /top: 3px; right: 3px/.test(btn.attrs.style));
console.log(all(up, (n) => n.tag === 'img').length, text(up));
const fb = all(file, (n) => n.tag === 'button');
console.log(text(file), fb.length, file.kids[file.kids.length - 1] === fb[0]);
btn.attrs.onclick(); fb[0].attrs.onclick(); all(up, (n) => n.tag === 'button')[0].attrs.onclick();
console.log(JSON.stringify(removed));
`
	want := `3 true true
/u/a.png true true true true true
[image-1] true false true
Remove attachment true true true
0 …[image-2]
notes.txt 1 true
[0,2,1]`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	// Both boxes remove through syncBox, which takes the marker out of the
	// text (TestMarkersAndImagesStayInStep).
	for _, s := range []string{"attRow(atts, (i) => { syncBox(key, S.atts[key][i]);", "attRow(S.atts[S.m] || [], (i) => { syncBox(S.m, S.atts[S.m][i]);"} {
		if !strings.Contains(src, s) {
			t.Errorf("the page lacks %q", s)
		}
	}
}

// keepFocus gives the focus back when a draw swaps the focused field for a
// new one with the same id.
func TestKeepFocusRestoresAReplacedField(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "keepFocus") + `
const old = { id: 'say', isConnected: true, selectionStart: 3, selectionEnd: 3 };
const nu = { id: 'say', isConnected: true, focus() { document.activeElement = nu; }, setSelectionRange(a, b) { nu.sel = [a, b]; } };
const document = { activeElement: old, body: {}, getElementById: (id) => id === 'say' ? nu : null };
keepFocus(() => { old.isConnected = false; document.activeElement = document.body; });
console.log(document.activeElement === nu, JSON.stringify(nu.sel));
`
	if got := node(t, js); got != "true [3,3]" {
		t.Errorf("got %q", got)
	}
}

// Opening one item that waits on the owner (the waiting list on home, a
// notification) shows the three columns, so its card can be answered. Opening
// a factory without an item keeps the owner's layout.
func TestOpeningAWaitingItemLeavesChatFullScreen(t *testing.T) {
	src := pageScript(t)
	js := `
function syncAddress() {}
function enter() {}
function hubLead(id) { return id === 'a' ? 'lead' : ''; }
const S = { fid: '', open: {}, items: {}, m: '', mode: 'chat' };
` + fn(t, src, "showColumns") + fn(t, src, "openFactory") + `
openFactory('a', '', '');
const kept = S.mode;
openFactory('a', '', 'T-7');
console.log(kept + ' | ' + S.mode + ' | ' + S.open.lead + ' ' + S.reveal);
`
	if got := node(t, js); got != "chat | tasks | T-7 T-7" {
		t.Fatalf("layout after opening: %s", got)
	}
	if !strings.Contains(src, "S.reveal = ''") {
		t.Error("draw must scroll the opened item into view in the list, then forget it")
	}
}

func TestLinkGroupsShareOneColour(t *testing.T) {
	src := pageScript(t)
	js := "const LINK_COLOURS = ['c1', 'c2'];\n" + fn(t, src, "linkGroups") + fn(t, src, "linkErrorText") + `
const g = linkGroups(['a', 'b', 'c', 'd', 'e', 'f'], [{ from: 'a', to: 'b' }, { from: 'c', to: 'b' }, { from: 'e', to: 'd' }, { from: 'f', to: 'gone' }]);
const dup = new Error('That link already exists.'); dup.status = 409;
console.log(JSON.stringify([g, linkErrorText(dup), linkErrorText(new Error('Say what should happen between these two.'))]));
`
	want := `[{"a":"c1","b":"c1","c":"c1","d":"c2","e":"c2"},"These two factories are already linked.","Say what should happen between these two."]`
	if got := node(t, js); got != want {
		t.Fatalf("groups:\n got %s\nwant %s", got, want)
	}
}

func TestTheWireAndPopoverPlaces(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "wirePath") + fn(t, src, "popAt") + `
console.log(JSON.stringify([wirePath(0, 0, 100, 50), wirePath(100, 0, 90, 10), popAt(100, 100, 300, 200, 1200, 800), popAt(1100, 700, 300, 200, 1200, 800)]));
`
	want := `["M0 0 C50 0, 50 50, 100 50","M100 0 C140 0, 50 10, 90 10",{"left":116,"top":76},{"left":784,"top":592}]`
	if got := node(t, js); got != want {
		t.Fatalf("places:\n got %s\nwant %s", got, want)
	}
}

func TestTheConnectorSaysWhatItDoes(t *testing.T) {
	src := pageScript(t)
	js := tagJS + "const CONN_ON = 'y';\n" + fn(t, src, "connector") + `
function factoryName(id) { return id.toUpperCase(); }
let links = [];
function linksOf() { return links; }
const S = { wire: null, tag: null, linkPop: null };
const a = { id: 'a', name: 'A' };
const out = [connector(a, '')];
links = [{ id: 'l', from: 'a', to: 'b' }];
out.push(connector(a, 'c1'));
S.wire = { from: 'b', over: '' };
out.push(connector(a, 'c1'));
console.log(out.join('\n'));
`
	got := strings.Split(node(t, js), "\n")
	for i, want := range []string{`aria-label="Link from A"`, `aria-label="Links of A"`, `aria-label="Link B to A"`} {
		if !strings.Contains(got[i], want) || !strings.Contains(got[i], `data-conn="a"`) {
			t.Fatalf("connector %d lacks %s: %s", i, want, got[i])
		}
	}
	if !strings.Contains(got[1], `aria-haspopup="dialog"`) || strings.Contains(got[0], "aria-haspopup") {
		t.Fatalf("only a linked connector opens a popover: %s", got)
	}
}

// The Links panel and its form are gone: links are made on the cards'
// connectors, with one question, and changed in the connector's popover.
func TestLinkingIsOnTheCards(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{
		"'What should happen between these two?'",
		"api('POST', '/api/links', { from: tg.from, to: tg.to, prompt, ask: true, into: tg.into })",
		"{ prompt: text }",
		"'Ask me first'", "'Automatic'", "'Remove'",
		"connector(f, colour)",
		"viewLinking()",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	for _, gone := range []string{"'Link two'", "viewLinkForm", "linksPane", "S.lk", "'Why'", "lk-why", "lk-when"} {
		if strings.Contains(src, gone) {
			t.Errorf("the page still has %q", gone)
		}
	}
}

// A select's value names one of its options, so the options get their
// values before the select does.
func TestApplyValueSetsOptionsBeforeTheSelect(t *testing.T) {
	src := pageScript(t)
	js := `
function el(name, value, kids) {
  const n = { nodeType: 1, nodeName: name, __value: value, children: kids || [], _v: '' };
  Object.defineProperty(n, 'value', { get() { return n._v; }, set(v) {
    if (name === 'SELECT') n._v = n.children.some((c) => c._v === v) ? v : ''; else n._v = v;
  } });
  return n;
}
const sel = el('SELECT', 'b', [el('OPTION', 'a'), el('OPTION', 'b')]);
` + fn(t, src, "applyValue") + `
applyValue(sel);
console.log(sel.value);
`
	if got := node(t, js); got != "b" {
		t.Fatalf("select value after applyValue: %q", got)
	}
}

// openItem (the held line, a card) opens the member's item in the three columns.
func TestOpenItemShowsTheColumns(t *testing.T) {
	src := pageScript(t)
	js := `
let picked = '';
function pickMember(name) { picked = name; }
const S = { open: {}, mode: 'chat' };
` + fn(t, src, "showColumns") + fn(t, src, "openItem") + `
openItem('reviewer', 'R-17');
console.log(S.mode + ' | ' + picked + ' ' + S.open.reviewer + ' ' + S.reveal);
`
	if got := node(t, js); got != "tasks | reviewer R-17 R-17" {
		t.Fatalf("after openItem: %s", got)
	}
}

func TestTaskShowsWhereItCameFrom(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "originText") + `
console.log(JSON.stringify([originText({ factory: 'notes', factoryName: 'notes-research', task: 'T-4' }), originText({ factory: 'notes', task: 'T-4' }), originText(null)]));
`
	if got, want := node(t, js), `["From notes-research T-4","From notes T-4",""]`; got != want {
		t.Fatalf("origin: got %s want %s", got, want)
	}
	if !strings.Contains(src, "originText(it.origin)") || !strings.Contains(src, "dec.kind === 'link' ? 'Pass work on'") {
		t.Fatal("the task header does not show its origin, or the link card has no label")
	}
}

func TestTasksInLineComeFirstWithTheirMoves(t *testing.T) {
	src := pageScript(t)
	js := "const SL = { open: ['Open'] };\nconst ENDED = {};\n" + fn(t, src, "slOf") + fn(t, src, "lineOrder") + fn(t, src, "lineMoves") + fn(t, src, "lineTag") + `
const items = [{ id: 'T-6' }, { id: 'T-5', queue: 2 }, { id: 'T-4' }, { id: 'T-3', queue: 1 }, { id: 'T-2', queue: 3 }, { id: 'T-1' }];
const order = lineOrder(items).map((it) => it.id).join(' ');
const m = (id) => JSON.stringify(lineMoves(items, id));
console.log(order + ' | ' + m('T-3') + ' ' + m('T-5') + ' ' + m('T-2') + ' ' + m('T-6') + ' | ' + lineTag({ queue: 1 }) + ', ' + lineTag({ queue: 3 }) + ', ' + lineTag({}));
`
	want := `T-3 T-5 T-2 T-6 T-4 T-1 | {"down":"T-5"} {"first":true,"down":"T-2"} {"first":true,"up":"T-5"} {} | Next in line, In line 3,`
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, s := range []string{"'Run next'", "'Move up'", "'Move down'", "/move'"} {
		if !strings.Contains(src, s) {
			t.Errorf("the page has no %s", s)
		}
	}
}

// A started task shows what it waits for, never a place in line; the
// rebuild in the top bar says how many stages it waits for (T-71).
func TestAStartedTaskShowsWhatItWaitsFor(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "lineTag") + fn(t, src, "rebuildWaits") + `
console.log(JSON.stringify([
  lineTag({ phase: 'waits-role', place: 'Waits for Reviewer' }),
  lineTag({ phase: 'waits-owner', place: 'Waits for your merge' }),
  lineTag({ phase: 'running', place: 'Running: build' }),
  lineTag({ phase: 'not-started', queue: 2, place: 'In line 2' }),
  rebuildWaits({ waitingStages: 3 }), rebuildWaits({ waitingStages: 1 }), rebuildWaits({})]));
`
	want := `["Waits for Reviewer","Waits for your merge","","In line 2","Rebuild waits for 3 stages","Rebuild waits for 1 stage","Rebuild starts soon"]`
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, s := range []string{"'Tasks now'", "v.tasks.map", "id: 'app-waits'", "No new stage starts until rig-roll has restarted"} {
		if !strings.Contains(src, s) {
			t.Errorf("the page has no %s", s)
		}
	}
}

// A task that ended with nothing merged does not look like a merged one;
// a card on the Lead reads so only when no card waits on the owner.
func TestTheStatePillSaysHowATaskEnded(t *testing.T) {
	src := pageScript(t)
	js := "const SL = { open: ['Open'], waiting: ['Waiting on you'], done: ['Done'] };\n" + fn(t, src, "slOf") + `
const cases = [
  { state: 'done', ended: 'merged' }, { state: 'done', ended: 'refused' }, { state: 'done', ended: 'not-merged' },
  { state: 'done', ended: 'nothing-built' }, { state: 'done', ended: 'stopped' }, { state: 'done', ended: 'closed' }, { state: 'done' },
  { state: 'open', stuck: true }, { state: 'open' }, { state: 'open', phase: 'backlog' }, { state: 'open', lane: 'backlog' },
  { state: 'waiting', decisions: [{ to: 'lead' }] }, { state: 'waiting', decisions: [{ to: 'lead' }, {}] }, { state: 'waiting', wait: 'lead' },
];
console.log(cases.map((c) => slOf(c)[0] + (slOf(c)[1] === '#FBBF24' ? '!' : '')).join(', '));
`
	if !strings.Contains(src, "const ENDED = ") {
		t.Fatal("the page has no ENDED words")
	}
	js = "const ENDED = " + strings.SplitN(strings.SplitN(src, "const ENDED = ", 2)[1], "\n", 2)[0] + "\n" + js
	want := "Merged, Not merged!, Not merged!, Nothing built!, Stopped!, Closed!, Done, Not in line!, Open, Backlog, Backlog, Waiting on the Lead, Waiting on you, Waiting on the Lead"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if !strings.Contains(src, "'Run it'") {
		t.Fatal("the page has no Run it button")
	}
}

// Edit shows only on a task that waits in line and has not started, and
// its form puts the words in as values, never as HTML.
func TestEditShowsOnlyOnAWaitingTask(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "canEditTask") + tagJS + `
function saveEdit() {}
const S = { edit: { id: 'T-2', title: '<b>x</b>', text: '<img src=x onerror=alert(1)>' } };
` + fn(t, src, "editForm") + `
const sums = [{ id: 'T-2', queue: 1 }, { id: 'T-3' }];
const run = { step: 'start' };
const c = (it) => canEditTask(Object.assign({ id: 'T-2', kind: 'conversation', state: 'open', run }, it), sums);
console.log([c({}), c({ active: 'running' }), c({ state: 'done' }), c({ branch: 'b' }), c({ run: { step: 'work' } }), c({ run: { step: 'start', paused: 'stopped' } }), c({ run: { step: 'start', log: [{}] } }), c({ id: 'T-3' }), c({ kind: 'work' }), c({ id: 'T-3', lane: 'backlog', run: { step: 'start', paused: 'backlog' } }), c({ branch: 'b', lane: 'backlog', run: { step: 'work', paused: 'backlog' } }), c({ active: 'queued' })].join(' '));
console.log(editForm());
`
	out := node(t, js)
	if !strings.HasPrefix(out, "true false false false false false false false false true true true\n") {
		t.Fatalf("canEditTask: %s", out)
	}
	if !strings.Contains(out, `value="<b>x</b>"`) || !strings.Contains(out, ">Save<") || !strings.Contains(out, ">Cancel<") {
		t.Fatalf("form: %s", out)
	}
	for _, s := range []string{"'Edit')", "/edit'", "editing ? editForm()"} {
		if !strings.Contains(src, s) {
			t.Errorf("the page has no %s", s)
		}
	}
}

// tagJS is an h() that prints tags and leaves out styles and handlers.
const tagJS = `
function h(tag, props, ...kids) {
  const a = props ? Object.keys(props).filter((k) => props[k] != null && props[k] !== false && k !== 'style' && k !== 'class' && typeof props[k] !== 'function').map((k) => ' ' + k + '="' + props[k] + '"').join('') : '';
  const flat = (x) => Array.isArray(x) ? x.map(flat).join('') : x == null || x === false ? '' : String(x);
  return '<' + tag + a + '>' + flat(kids) + '</' + tag + '>';
}
`

func TestResultsShowOneLinePerTaskAndOpenOnClick(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "shortModel") + fn(t, src, "money") + fn(t, src, "dur") + fn(t, src, "stat") + fn(t, src, "loadResults") + fn(t, src, "moreLabel") + fn(t, src, "resCols") + fn(t, src, "setResults") + `
const matchMedia = () => ({ matches: false });
const calls = [];
function api(m, p) { calls.push(p); return new Promise(() => {}); }
function render() {} function toast() {} function icon() { return ""; } const I = {};
const S = { fid: 'f', results: null, resOpen: {} };
setResults();
const st = [{ stage: 'build', member: 'builder', model: 'anthropic/opus', seconds: 60 }];
S.results = { fid: 'f', limit: 20, total: 25, totals: { tasks: 25, merged: 10, checked: 4, passed: 3, seconds: 2500, cost: 5 }, rows: [
  { id: 'T-9', title: 'A very long title', result: { route: 'full', seconds: 60, cost: 1, check: 'passed', merged: true, stages: st } },
  { id: 'T-8', title: 'Second', result: { seconds: 5, cost: 0, check: 'none', merged: false, stages: [{ stage: 'review', member: 'reviewer', model: '', seconds: 3 }] } },
  { id: 'T-7', title: 'No stages', result: { seconds: 5, cost: 0, check: 'none', merged: false } }] };
S.resOpen = { 'T-9': true, 'T-7': true }; S.resultsLoading = false;
const out = setResults();
console.log(calls.join(',') + '\n' + out + '\n' + moreLabel(3));
`
	got := node(t, js)
	lines := strings.SplitN(got, "\n", 3)
	if lines[0] != "/api/f/f/results?limit=20" {
		t.Fatalf("asked for %q", lines[0])
	}
	out := lines[1]
	for _, want := range []string{
		"<th>Task</th>", "10 of 25", "3 of 4", "$0.20", // tiles over every task
		`aria-expanded="true"`, `aria-expanded="false"`, "build · builder · opus · 1m 0s",
		"No stages were recorded.", "Show 20 more (22 left)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("results lack %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"Stages, member and model", "review · reviewer"} {
		if strings.Contains(out, not) {
			t.Errorf("results show %q", not)
		}
	}
	if lines[2] != "Show the last 3" {
		t.Errorf("more label: %q", lines[2])
	}
}

func TestNotesAreNewestFirst(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "notesNewestFirst") + `
const list = [{ id: 'N-1', at: '2026-01-01T00:00:00Z' }, { id: 'N-2', at: '2026-01-02T00:00:00Z' }, { id: 'N-3', at: '2026-01-02T00:00:00Z' }];
console.log(notesNewestFirst(list).map((n) => n.id).join(' ') + ' | ' + list.map((n) => n.id).join(' '));
`
	if got := node(t, js); got != "N-3 N-2 N-1 | N-1 N-2 N-3" {
		t.Fatalf("notes: %s", got)
	}
}

func TestSettingsWindowScrollsInside(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{"id: 'set-body'", "width: min(1120px, 100%); height: min(820px, 100%)", "S.settingsTop = true", "document.documentElement.style.overflow"} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(src, "min-height: 520px") {
		t.Error("the settings window still grows with its content")
	}
}

func TestFailedResultsAreNotAskedForAgainOnEachDraw(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "shortModel") + fn(t, src, "money") + fn(t, src, "dur") + fn(t, src, "stat") + fn(t, src, "loadResults") + fn(t, src, "moreLabel") + fn(t, src, "resCols") + fn(t, src, "setResults") + `
const matchMedia = () => ({ matches: false });
const calls = [], toasts = [];
let draws = 0;
function api(m, p) { calls.push(p); return Promise.reject(new Error('The hub is not answering.')); }
function render() { if (++draws < 5) setResults(); }
function toast(m) { toasts.push(m); } function icon() { return ''; } const I = {};
const S = { fid: 'f', results: null, resOpen: {} };
setResults();
setTimeout(() => console.log(calls.length + ' ' + toasts.length + ' ' + setResults()), 50);
`
	got := node(t, js)
	if !strings.HasPrefix(got, "1 1 ") || !strings.Contains(got, "Could not load results.") {
		t.Fatalf("got %s", got)
	}
}

func TestFuzzyModelSearch(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "fuzzyStart") + fn(t, src, "fuzzyScore") + fn(t, src, "oneSlip") + fn(t, src, "slipMatch") + fn(t, src, "spansOf") + fn(t, src, "rankModels") + `
const models = [
  { provider: 'anthropic', id: 'claude-haiku-4-5', name: 'Claude Haiku 4.5' },
  { provider: 'anthropic', id: 'claude-sonnet-4-5', name: 'Claude Sonnet 4.5' },
  { provider: 'anthropic', id: 'claude-sonnet-5-5', name: 'Claude Sonnet 5.5' },
  { provider: 'anthropic', id: 'claude-opus-4-5', name: 'Claude Opus 4.5' },
  { provider: 'anthropic', id: 'claude-opus-5', name: 'Claude Opus 5' },
  { provider: 'anthropic', id: 'claude-fable-5-2', name: 'Claude Fable 5.2' },
  { provider: 'openai', id: 'gpt-5.6', name: 'GPT-5.6' },
  { provider: 'zai', id: 'glm-5.2-fast', name: 'GLM 5.2 Fast' },
  { provider: 'mistral', id: 'mistral-large', name: 'Mistral Large' },
  { provider: 'deepseek', id: 'deepseek-r1', name: 'DeepSeek R1' },
];
const first = (q) => { const r = rankModels(models, q); return r.length ? r[0].id : 'none'; };
const out = [];
out.push(first('fab52'), first('opus 5'), first('son55'), first('SON55'), first('fast'), first('xyzzy'));
out.push(rankModels(models, '').map((r) => r.i).join(','));
out.push(String(fuzzyScore('abc', 'acb')));
out.push(JSON.stringify(fuzzyScore('cs', 'claude-sonnet').idx));
out.push(String(fuzzyScore('son', 'claude-sonnet').score > fuzzyScore('son', 'xsxoxn').score));
out.push(JSON.stringify(fuzzyScore('fab52', 'anthropic/claude-fable-5-2').idx));
console.log(out.join(' | '));
`
	want := "anthropic/claude-fable-5-2 | anthropic/claude-opus-5 | anthropic/claude-sonnet-5-5 | anthropic/claude-sonnet-5-5 | zai/glm-5.2-fast | none | 0,1,2,3,4,5,6,7,8,9 | null | [0,7] | true | [17,18,19,23,25]"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// T-75: "opus" listed sonnet, mistral-large and deepseek-r1 too, from
	// letters scattered inside their words. Now only the opus models, the
	// whole word first; a slip ("opsu") still finds them; strict fuzzy
	// needs each run to start a word.
	js2 := js[:strings.LastIndex(js, "const first")] + `
const ids = (q) => rankModels(models, q).map((r) => r.id.split('/')[1]).join(',');
console.log([ids('opus'), ids('opsu'), ids('Opus 4.5'), ids('sonet'), ids('cs45'), ids('large'), ids('r1'),
  String(fuzzyScore('opus', 'claude-sonnet-4-5', true)), String(fuzzyScore('cs', 'claude-sonnet', true) !== null),
  JSON.stringify(rankModels(models, 'opus')[0].idIdx)].join(' | '));
`
	want2 := "claude-opus-4-5,claude-opus-5 | claude-opus-4-5,claude-opus-5 | claude-opus-4-5 | claude-sonnet-4-5,claude-sonnet-5-5 | claude-sonnet-4-5 | mistral-large | deepseek-r1 | null | true | [17,18,19,20]"
	if got := node(t, js2); got != want2 {
		t.Fatalf("T-75 search:\ngot  %s\nwant %s", got, want2)
	}
}

// T-75: a model's details have a dot only between the parts there are, the
// context reads 1M or 1.5M rather than 1000k.
func TestModelDetailsSizesAndLabels(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "shortModel") + fn(t, src, "tokensText") + fn(t, src, "modelDetails") + `
const d = (name, mo) => modelDetails(name, mo).flat().join('');
console.log([
  d('', { contextWindow: 200000, input: ['text', 'image'] }),
  d('', {}),
  d('Claude Opus 5', { contextWindow: 1000000 }),
  d(['Claude ', 'Opus'], { input: ['image'] }),
  tokensText(1000000), tokensText(1500000), tokensText(200000), tokensText(999999), tokensText(0),
].join(' | '));
`
	want := "200k · images |  | Claude Opus 5 · 1M | Claude Opus · images | 1M | 1.5M | 200k | 1M | 0k"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, want := range []string{"modelDetails(markMatch(r.mo.name || '', r.nameIdx), r.mo)"} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

func TestModelPickerKeepsTheChosenModelOnTop(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "fuzzyStart") + fn(t, src, "fuzzyScore") + fn(t, src, "oneSlip") + fn(t, src, "slipMatch") + fn(t, src, "spansOf") + fn(t, src, "rankModels") + fn(t, src, "markMatch") + fn(t, src, "tokensText") + fn(t, src, "modelDetails") + fn(t, src, "modelPicker") + `
const document = { getElementById: () => null };
function icon() { return ''; } const I = {}; function render() {}
const S = { models: [
  { provider: 'anthropic', id: 'claude-haiku-4-5', name: 'Claude Haiku 4.5', contextWindow: 200000 },
  { provider: 'anthropic', id: 'claude-opus-5', name: 'Claude Opus 5' },
  { provider: 'anthropic', id: 'claude-fable-5-2', name: 'Claude Fable 5.2' }] };
const o = { key: 'agent:a', current: 'anthropic/claude-haiku-4-5', color: 'c', tint: 't', label: 'Search models', onPick() {} };
const a = modelPicker(o);
S.modelQ = 'fab52';
const b = modelPicker(o);
S.modelQ = 'zz<b>';
const c = modelPicker(o);
console.log([S.focusNext, a, b, c].join('\n'));
`
	got := strings.Split(node(t, js), "\n")
	if got[0] != "model-q" {
		t.Fatalf("search not focused: %q", got[0])
	}
	if !strings.Contains(got[1], "Current · ") || !strings.Contains(got[1], "3 models") || strings.Index(got[1], "claude-haiku") > strings.Index(got[1], "claude-opus") {
		t.Fatalf("no search: %s", got[1])
	}
	if !strings.Contains(got[2], "Current, not in this search") || !strings.Contains(got[2], "<b>fab</b>le-<b>5</b>-<b>2</b>") || !strings.Contains(got[2], "Claude <b>Fab</b>le <b>5</b>.<b>2</b>") || !strings.Contains(got[2], `data-mrow="sel"`) || !strings.Contains(got[2], "1 of 3") {
		t.Fatalf("search fab52: %s", got[2])
	}
	if !strings.Contains(got[3], "No model matches <span>zz<b></span>") {
		t.Fatalf("no match: %s", got[3])
	}
}

func TestThinkingShowsTheModelsLevels(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "card") + fn(t, src, "shortModel") + fn(t, src, "tokensText") + fn(t, src, "setAgent") + `
function memberLook() { return { color: 'c', tint: 't' }; }
function modelPicker() { return ''; } function patchMember() {}
const S = { models: [] };
const base = { name: 'a', displayName: 'A', model: 'x/y', context: {} };
const levels = (s) => (s.match(/aria-pressed="(true|false)">[a-z]+</g) || []).map((x) => x.replace(/.*>|</g, '')).join(',');
const a = setAgent(Object.assign({ thinking: 'low', thinkingLevels: [] }, base));
const b = setAgent(Object.assign({ thinking: 'xhigh', thinkingLevels: ['off', 'minimal', 'low', 'medium', 'high'] }, base));
const c = setAgent(Object.assign({ thinking: 'high', thinkingLevels: ['off', 'low', 'high', 'xhigh', 'max'] }, base));
console.log([levels(a), levels(b), levels(c), /Pi tells which/.test(a), /nearest lower level to xhigh/.test(b), /nearest lower/.test(c)].join('|'));
`
	want := "off,minimal,low,medium,high,xhigh,max|off,minimal,low,medium,high|off,low,high,xhigh,max|true|true|false"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// The Lead's queue shows on the page as text: the line of what waits on
// the Lead on the hub card, and each task's own wait in its line in the
// list. The top bar no longer shows it (T-69).
func TestPageShowsWhatWaitsOnTheLead(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{"}, f.leadLine) : null", "class: 'lead-wait'", "}, it.leadWait) : null"} {
		if !strings.Contains(src, want) {
			t.Fatalf("the page script has no %q", want)
		}
	}
	if regexp.MustCompile(`innerHTML[^;\n]*(leadLine|leadWait)`).MatchString(src) {
		t.Fatal("the Lead's queue is put in as HTML")
	}
}

func TestARoleWithCopiesShowsItsCountAndChips(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "roleTab") + fn(t, src, "isOff") + fn(t, src, "offText") + fn(t, src, "roleStatus") + fn(t, src, "copyChip") + `
const one = { displayName: 'Reviewer', statusText: 'Working on R-1 for T-2', status: 'working', working: 1, copies: [{ name: 'reviewer-1' }] };
const two = { displayName: 'Builder', statusText: 'Working on S-1 for T-1', status: 'working', working: 1, copies: [
  { name: 'builder-1', displayName: 'Builder-1', task: 'T-31', status: 'working', running: true },
  { name: 'builder-2', displayName: 'Builder-2', task: '', status: 'idle', running: true }] };
console.log([roleTab(one), roleStatus(one), roleTab(two), roleStatus(two), copyChip(two.copies[0]), copyChip(two.copies[1]),
  copyChip({ name: 'builder-3', displayName: 'Builder-3', status: 'idle', running: false })].join(' | '));
`
	// A copy rig-roll started whose Pi has not run yet is ready, never
	// "not started" beside the log's "Started Builder-3" (T-60).
	want := "Reviewer | Working on R-1 for T-2 | Builder ×2 | 1 working | Builder-1 · T-31 | Builder-2 · idle | Builder-3 · ready, no task yet"
	if got := node(t, js); got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
	if !strings.Contains(src, "copyChips(mem, pad),") {
		t.Fatal("the chips are not above the live pane")
	}
}

// A role's tab, its copies and the button on a waiting message: fixed,
// at 0 copies, failing, a copy's task with its stage.
func TestARolesScaleInWords(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "roleTab") + fn(t, src, "isOff") + fn(t, src, "offText") + fn(t, src, "roleStatus") + fn(t, src, "copyChip") + fn(t, src, "scaleChoice") + fn(t, src, "sendNowLabel") + fn(t, src, "quiet") + `
const SCALE_DECIDES = 'rig-roll decides';
const fixed = { displayName: 'Builder', status: 'working', working: 1, pin: { n: 3, by: 'owner' }, copies: [
  { name: 'builder-1', displayName: 'Builder-1', task: 'T-31', stage: 'build', status: 'working', running: true },
  { name: 'builder-2', displayName: 'Builder-2', status: 'idle', running: true }] };
const none = { displayName: 'Reviewer', statusText: 'Idle', status: 'idle', lowest: 1, highest: 3, copies: [] };
const failing = { displayName: 'Analyst', statusText: 'Idle', status: 'idle', hold: { kind: 'failing' }, copies: [] };
const byLead = { displayName: 'Builder', pin: { n: 2, by: 'lead', why: 'three tasks need building' }, copies: [] };
const lead = { displayName: 'Lead', lead: true, statusText: 'Idle', copies: [{ name: 'lead' }] };
console.log([roleTab(fixed), roleStatus(fixed), copyChip(fixed.copies[0]), scaleChoice(fixed),
  roleTab(none), roleStatus(none), quiet(none), roleStatus(failing), scaleChoice(byLead), scaleChoice(none),
  roleStatus(lead), quiet(lead), scaleChoice(lead), sendNowLabel(fixed, 'builder-1')].join(' | '));
`
	want := "Builder ×2 · fixed | 1 working | Builder-1 · T-31 build | Fixed at 3 by you | " +
		"Reviewer | starts when needed | true | cannot start | Fixed at 2 by the Lead | rig-roll decides, 1 to 3 | " +
		"Idle | false | Always one | Send to Builder-1 now"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// The status line under a seat's scale control says what runs now and
// who decides, in plain words, in step with the top bar's sign.
func TestTheScaleStatusLine(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "isOff") + fn(t, src, "offText") + fn(t, src, "copyNow") + fn(t, src, "scaleStatus") + `
const cs = [
  { displayName: 'Builder-1', task: 'T-45', stage: 'build', running: true },
  { displayName: 'Builder-2', running: true },
  { displayName: 'Builder-3', running: false }];
const cases = [
  { lowest: 1, highest: 3, copies: cs.slice(0, 2) },
  { lowest: 0, highest: 3, copies: [] },
  { lowest: 1, highest: 3, copies: cs },
  { lowest: 1, highest: 3, pin: { n: 2, by: 'owner' }, copies: cs.slice(0, 1) },
  { lowest: 1, highest: 3, pin: { n: 1, by: 'owner' }, copies: cs },
  { lowest: 1, highest: 3, pin: { n: 2, by: 'lead', why: 'two tasks need building.' }, copies: [] },
  { lowest: 1, highest: 1, pin: { n: 2, by: 'owner' }, copies: [] },
  { lowest: 1, highest: 3, pin: { n: 0, by: 'owner' }, copies: [] },
  { lowest: 1, highest: 3, hold: { kind: 'cap', wait: 'Held by the team cap: 6 of 6 copies run.' }, copies: [] },
  { lowest: 1, highest: 1, copies: [] },
  { lead: true, copies: [] }];
console.log(cases.map((m) => scaleStatus(m)).concat([scaleStatus(cases[1], true)]).join('\n'));
`
	want := strings.Join([]string{
		"2 copies: Builder-1 on T-45 build, Builder-2 has no task yet. rig-roll is deciding.",
		"No copy is running. One starts when work comes. rig-roll is deciding.",
		"3 copies: Builder-1 on T-45 build, Builder-2 has no task yet, Builder-3 is ready, no task yet. rig-roll is deciding.",
		"1 copy: Builder-1 on T-45 build. Fixed at 2 by you.",
		"3 copies: Builder-1 on T-45 build, Builder-2 has no task yet, Builder-3 is ready, no task yet. Fixed at 1 by you. 3 run, fixed at 1: an idle copy stops at once; a working one finishes its stage first, then stops.",
		"No copy is running. One starts when work comes. Fixed at 2 by the Lead: two tasks need building.",
		"No copy is running. One starts when work comes. Fixed at 2 by you, which is above Highest (1). A number you fix can go past the range; the Lead's cannot.",
		"Off: fixed at 0 copies by you. No work goes to this seat.",
		"No copy is running. One starts when work comes. rig-roll is deciding. Held by the team cap: 6 of 6 copies run.",
		"No copy is running. One starts when work comes. rig-roll is deciding, but Lowest and Highest are both 1, so it stays at 1. Raise Highest to let it scale.",
		"The Lead always runs as one.",
		"No copy is running. One starts when work comes. Scaling is switched off for the team, so it stays at Lowest (0). The Scaling switch is at the top of Settings, Scaling.",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The draft of the scale control: wrong input is answered beside its
// field, it follows the server while untouched, keeps typing across a
// refresh, Undo drops it, and Save sends the range and the choice at once.
func TestTheScaleDraft(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "scaleBase") + fn(t, src, "draftChanged") + fn(t, src, "scaleDraftOf") + fn(t, src, "scaleChecks") + fn(t, src, "scaleBody") + `
const S = { scaleDraft: {} };
const out = [];
const check = (d) => JSON.stringify(scaleChecks(Object.assign({ mode: 'auto', lo: '1', hi: '3', n: '2' }, d), 6));
out.push(check({}), check({ lo: '' }), check({ lo: '-1' }), check({ hi: '0' }), check({ lo: '3', hi: '2' }), check({ hi: '1.5' }),
  check({ mode: 'fixed', n: '6' }), check({ mode: 'fixed', n: '-1' }), check({ mode: 'fixed', n: 'x' }), check({ hi: '9' }), check({ mode: 'fixed', n: '5', hi: '9' }));
let mem = { name: 'builder', lowest: 1, highest: 3, copies: [{}, {}] };
let d = scaleDraftOf(mem);
out.push(d.mode + ' ' + d.lo + ' ' + d.hi + ' ' + d.n + ' ' + draftChanged(d));
mem = Object.assign({}, mem, { highest: 4 });           // the server changed, the draft is untouched
d = scaleDraftOf(mem); out.push(d.hi + ' ' + draftChanged(d));
d.mode = 'fixed'; d.n = '3';                             // the owner types
mem = Object.assign({}, mem, { copies: [{}] });          // a refresh
d = scaleDraftOf(mem); out.push(d.mode + ' ' + d.n + ' ' + draftChanged(d));
out.push(JSON.stringify(scaleBody(d)));
d.mode = 'auto'; out.push(JSON.stringify(scaleBody(d)));
d.n = '2'; d.mode = 'auto'; out.push(String(draftChanged(d)));  // the fixed number does not count while rig-roll decides
delete S.scaleDraft.builder; d = scaleDraftOf(mem); out.push(d.mode + ' ' + draftChanged(d));
const other = scaleDraftOf({ name: 'reviewer', lowest: 0, highest: 2, copies: [] });
other.lo = '1'; out.push(String(draftChanged(scaleDraftOf(mem))) + ' ' + String(draftChanged(other)));
console.log(out.join('\n'));
`
	want := strings.Join([]string{
		`{}`,
		`{"lo":"Type a whole number."}`,
		`{"lo":"Lowest must be 0 or more."}`,
		`{"hi":"Highest must be at least 1."}`,
		`{"hi":"Highest must be at least Lowest."}`,
		`{"hi":"Type a whole number."}`,
		`{"n":"The team cap is 6 copies, the Lead included, so at most 5 here. Raise the team cap in Settings, Scaling."}`,
		`{"n":"A fixed number is 0 or more."}`,
		`{"n":"Type a whole number."}`,
		`{"note":"The team cap allows at most 5 here, so Highest 9 is never reached."}`,
		`{}`,
		"auto 1 3 2 false",
		"4 false",
		"fixed 3 true",
		`{"lowest":1,"highest":4,"pin":3}`,
		`{"lowest":1,"highest":4,"pin":null}`,
		"false",
		"auto false",
		"false true",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The scale control's markup and words: two choices in a radio group, no
// Save button (a change is sent a moment after the last one), the Lead's
// one line, and Scaling with the switch, the team cap, the idle stop and
// How this works. Its text goes in as text.
func TestTheScaleControlsMarkupAndWords(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{
		"const SCALE_DECIDES = 'rig-roll decides', SCALE_FIXED = 'Fixed number';",
		"role: 'radiogroup'", "role: 'radio', 'aria-checked': String(on)",
		"'Runs between'),", "field('lo', 'Lowest', '0', auto), h('span', { style: 'line-height: 28px' }, 'and')),",
		"field('hi', 'Highest', '1', auto), h('span', { style: 'line-height: 28px' }, 'copies,'))),",
		"h('span', null, 'depending on how much work waits.')",
		"'Lowest copies stay up even when idle. Highest is the most rig-roll will start.'",
		"'Always run',", "'copies until you switch back to ' + SCALE_DECIDES + '.'",
		"soon('scale-' + mem.name, () => {", "&& !scaleBad(now, scaleChecks(now, (S.fac || {}).teamCap || 0))) saveScale(mem); }, 600);",
		"'Not saved: it is sent once the field above is right.'", "btn('Take it back', 'Take the change back', () => undoScale(mem))",
		"btn('No', 'No, keep it as it is', () => undoScale(mem))", "'Last change: ' + mem.scaleWhy",
		"if (e.data && e.data.confirm) S.scaleAsk", "btn('Yes', 'Yes, fix it past Highest', () => saveScale(mem, true))",
		"'The Lead always runs as one.'", "if (mem.lead) return h('span', { class: 'scale-status'",
		"board ? null : copyChips(mem, pad),", "openSeatCopies(mem.name)", "scaleEditor(m, 'size')",
		"setSwitch({ id: 'scale-switch', on: !!sg.enabled, label: 'Scaling', onSet: (on) => patchConfig({ scaling: on }) })",
		"'How this works'", "h('details', { id: 'scale-help'", "limitFields(f).map(",
		"cfgStep({ id: 'cfg-cap'", "cfgStep({ id: 'cfg-idle'", "cfgInput('cfg-slow'", "cfgInput('cfg-limit'",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	for _, gone := range []string{"btn('Save', 'Save how many copies", "'Undo changes'", "'Not saved yet.'"} {
		if strings.Contains(src, gone) {
			t.Errorf("the scale control still has %q", gone)
		}
	}
	if regexp.MustCompile(`innerHTML[^;\n]*(scaleStatus|scaleChoice|scaleWhy|hold\.wait|ask\.text|d\.err|chk\[)`).MatchString(src) {
		t.Error("scale control text is put in as HTML")
	}
	js := fn(t, src, "scaleHelp") + `console.log(scaleHelp({ idleMinutes: 10, slowAtPercent: 80 }).join('\n'));`
	want := strings.Join([]string{
		"rig-roll counts the stages waiting for each seat and starts one copy for each, up to Highest and the team cap.",
		"A copy with nothing to do stops after 10 minutes. It never stops in the middle of a stage, and a seat never drops below Lowest.",
		"A fixed number switches rig-roll's choice off for that seat. It runs exactly that many: below the copies running, an idle copy stops at once and a working one finishes its stage first, then stops.",
		"Money: past 80% of the daily limit no extra copies start; at the limit the factory pauses and asks you.",
		"You can change anything, even past Highest after a confirm. The Lead can only fix a number inside the range, and cannot change what you fixed.",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The words the owner reads never say pin: inside string literals of the
// page, "pin", "pinned" and "pinning" do not appear (names in the code and
// the JSON field pin are not strings the owner reads).
func TestThePageNeverSaysPin(t *testing.T) {
	src := pageScript(t)
	lit := regexp.MustCompile(`'(?:[^'\\\n]|\\.)*'|"(?:[^"\\\n]|\\.)*"`)
	word := regexp.MustCompile(`(?i)\bpin(ned|ning|s)?\b`)
	for _, s := range lit.FindAllString(src, -1) {
		if word.MatchString(s) {
			t.Errorf("the page says %s", s)
		}
	}
	html := regexp.MustCompile(`(?s)<script>.*</script>`).ReplaceAllString(string(page), "")
	if word.MatchString(html) {
		t.Error("the page's markup says pin")
	}
}

// The top bar's scaling sign opens Scaling, which has the one switch, and
// the sign's words go in as text.
func TestThePageShowsTheScalingSign(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{
		"id: 'scale-sign'", "onclick: () => openSettings('scale')", "f.scaling.text)", "title: f.scaling.hint",
		"patchConfig({ scaling: on })", "id: 'scale-state'", "id: 'scale-switch'",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(src, "cfg-scaling") || strings.Count(src, "patchConfig({ scaling:") != 1 {
		t.Error("the Scaling switch is on more than one page")
	}
	if regexp.MustCompile(`innerHTML[^;\n]*(scaling\.text|scaling\.hint|sg\.text|sg\.hint)`).MatchString(src) {
		t.Error("the scaling sign is put in as HTML")
	}
}

// The page has the pieces of the scaling slice, and puts their text in as
// text.
func TestThePageShowsScaling(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{
		"board ? null : copyChips(mem, pad),", "id: 'held-line'", "openItem(heldWho, f.heldItem)",
		"['scale', 'Scaling']", "['members', 'Members']", "case 'scale': return { body: setScale() };", "case 'members': return { body: setMembers() };", "if (S.settings === 'scale' || S.settings === 'members') loadScale();",
		"'/waiting/' + encodeURIComponent(wait) + '/now'",
		"patch: (n) => ({ teamCap: n })", "patch: (n) => ({ idleMinutes: n })", "cfgSlow: { slowAtPercent:",
		"wait: e.id, to: e.raw", "(v.notes || []).map((x) => h('span', { class: 'scale-note'",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if regexp.MustCompile(`innerHTML[^;\n]*(heldLine|scaleWhy|hold\.wait|e\.text|notes)`).MatchString(src) {
		t.Error("scaling text is put in as HTML")
	}
}

// Factory config lists what the Lead asks first, with a tick each to let
// it do that without asking; the words go in as text.
func TestThePageListsWhatTheLeadMayDoWithoutAsking(t *testing.T) {
	src := pageScript(t)
	body := fn(t, src, "leadFreeCard")
	for _, want := range []string{"'The Lead may do without asking'", "patchConfig({ leadFree: { [a.key]: ev.target.checked } })", "checked: !!a.free", "a.say", "a.ask"} {
		if !strings.Contains(body, want) {
			t.Errorf("leadFreeCard lacks %q", want)
		}
	}
	if strings.Contains(body, "innerHTML") {
		t.Error("the list is put in as HTML")
	}
	if !strings.Contains(src, "    leadFreeCard(f),\n") {
		t.Error("Factory config does not show the list")
	}
}

// A seat fixed at 0 says it is off, not that a copy starts when needed;
// Remove this seat says in its confirm what happens to the seat's notes and
// files, and its words go in as text.
func TestRemoveThisSeatAndOffInWords(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "isOff") + fn(t, src, "offText") + fn(t, src, "roleStatus") + fn(t, src, "removeSeatText") + `
const off = { name: 'builder2', displayName: 'Builder2', statusText: 'Idle', pin: { n: 0, by: 'owner' }, copies: [], nearOf: 'Builder' };
const other = { name: 'helper', displayName: 'Helper', statusText: 'Idle', copies: [] };
console.log([roleStatus(off), roleStatus(other), removeSeatText(off), removeSeatText(other)].join(' | '));
`
	want := "Off: fixed at 0 copies by you | starts when needed | " +
		"Remove Builder2? Its copies stop and its tab goes away. Its notes are added to Builder's notes. Its files move to .rig-roll/retired/builder2/; you can put it back under Removed seats, here in Members. | " +
		"Remove Helper? Its copies stop and its tab goes away. Its notes are kept in the retired folder. Its files move to .rig-roll/retired/helper/; you can put it back under Removed seats, here in Members."
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, want := range []string{
		"isOff(mem) ? offText(mem) + '. No work goes to this seat.'",
		"m.removable ? h('button', { class: 'hv', onclick: () => removeSeat(m), 'aria-label': 'Remove ' + m.displayName + ' from the team'",
		"api('DELETE', '/api/f/' + encodeURIComponent(S.fid) + '/roles/' + encodeURIComponent(mem.name))",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

// The extra tools show in a group of their own on the Tools and skills page,
// with plain words for each, and can be switched off like any tool.
func TestTheToolsPageShowsTheTestTools(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "setTools") + fn(t, src, "skillsGroup") + fn(t, src, "offeredRow") + `
function memberLook() { return { color: 'c' }; } function patchMember() {}
function icon() { return ''; } const I = {}, SET_HELP = '';
const TOOLS = [];
const S = { toolView: 'desc', fac: { name: 'F' } };
const tool = (name, source) => ({ name, source, active: true, description: 'd', parameters: '{"properties":{}}' });
const out = setTools({ name: 'reviewer', displayName: 'Reviewer', toolsOff: ['browser'], tools: [tool('read', 'builtin'), tool('message_member', 'builtin'), tool('testhub', 'extension'), tool('browser', 'extension'), tool('git_view', 'extension'), tool('web_search', 'extension'), tool('other_tool', 'extension')], offered: [{ extra: 'web', title: 'Web search', state: 'none', head: 'Web search — not installed.', text: 'Text.' }] });
const i = out.indexOf('>Extras<'), j = out.indexOf('>From Pi extensions<');
const part = out.slice(i, j);
console.log([i > 0, j > i, /testhub/.test(part), /git_view/.test(part) && /web_search/.test(part) && !/other_tool/.test(part) && /other_tool/.test(out.slice(j)) && part.indexOf('Web search — not installed.') >= 0 && />Install<\/button>/.test(part), /fake Pi/.test(part), /aria-label="browser" aria-checked="false"|aria-checked="false" aria-label="browser"/.test(part)].join('|'));
`
	if got := node(t, js); got != "true|true|true|true|true|true" {
		t.Fatalf("got %s", got)
	}
}

// The message boxes start at two lines, grow with the text up to ten lines
// or 40% of the window, whichever is smaller, and then scroll inside.
func TestTheMessageBoxGrowsAsYouType(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "growTo") + `
const r = [];
r.push(JSON.stringify(growTo(10, 20, 22, 1000)));   // empty: the start height
r.push(JSON.stringify(growTo(62, 20, 22, 1000)));   // two lines
r.push(JSON.stringify(growTo(142, 20, 22, 1000)));  // six lines
r.push(JSON.stringify(growTo(500, 20, 22, 1000)));  // past ten lines
r.push(JSON.stringify(growTo(500, 20, 22, 400)));   // a short window: 40%
r.push(JSON.stringify(growTo(500, 20, 22, 100)));   // never below the start height
console.log(r.join(' '));
`
	want := `{"height":62,"scroll":false} {"height":62,"scroll":false} {"height":142,"scroll":false} {"height":222,"scroll":true} {"height":160,"scroll":true} {"height":62,"scroll":true}`
	if got := node(t, js); got != want {
		t.Fatalf("grow:\n got %s\nwant %s", got, want)
	}
	// Every chat box of this kind grows: the member chat, the reply box
	// under a task or the Lead's new task, and the builder's chat.
	for _, id := range []string{"say", "reply", "bd-say"} {
		re := regexp.MustCompile(`h\('textarea', \{ id: '` + id + `'[^\n]*oninput: \(ev\) => \{[^}]*fitBox\(ev\.target\)`)
		if !re.MatchString(src) {
			t.Errorf("the %s box does not grow as you type", id)
		}
		if !strings.Contains(src, "'"+id+"'") || !regexp.MustCompile(`GROW_BOXES = \{[^}]*'?`+id+`'?:`).MatchString(src) {
			t.Errorf("the %s box is not fitted after a draw", id)
		}
	}
	// Full-screen chat is a 1000px column, wider than the 760px it was.
	if !strings.Contains(src, "max(16px, calc(50% - 500px))") {
		t.Error("full-screen chat is not 1000px wide")
	}
}

// No number field shows the browser's grey spinner: the page hides it in
// its style, and every number field is made by numField, which puts the
// page's own minus and plus beside it.
func TestNumberFieldsHaveNoBrowserSpinner(t *testing.T) {
	css := regexp.MustCompile(`(?s)<style>(.*)</style>`).FindStringSubmatch(string(page))[1]
	for _, want := range []string{
		"input[type=number]{-moz-appearance:textfield;appearance:textfield}",
		"input[type=number]::-webkit-inner-spin-button,input[type=number]::-webkit-outer-spin-button{-webkit-appearance:none;appearance:none;margin:0}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("the style lacks %q", want)
		}
	}
	src := pageScript(t)
	if n := strings.Count(src, "type: 'number'"); n != 1 || !strings.Contains(fn(t, src, "numField"), "type: 'number'") {
		t.Errorf("number fields made outside numField: %d", n)
	}
	if regexp.MustCompile(`type="number"|'type', 'number'`).MatchString(string(page)) {
		t.Error("a number field is made by hand")
	}
	for _, want := range []string{
		"const num = (k, label, min, on, max) => numField(",
		"num('n', 'Fixed number of copies of ' + mem.displayName, '0', fixed, cap > 0 ? String(cap - 1) : null)",
		"cfgStep({ id: 'cfg-cap', key: 'cfgCap', saved: f.teamCap || 6, label: 'Team cap', unit: 'copies', min: 1,",
		"cfgStep({ id: 'cfg-idle', key: 'cfgIdle', saved: idle, label: 'Stop idle copies after', unit: 'minutes', min: 0, any: true,",
		"'cfgSlow', '80', { label: 'Slow down at (% of the daily limit)', min: '1', max: '100' })",
		"'cfgLimit', '10', { label: 'Spend limit (USD per day)', min: '0', step: 'any' })",
		"'cfgHandover', '175000', { label: 'Fresh start at (tokens)', min: '0', buttons: false })",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(src, "One copy fewer") {
		t.Error("the fixed number still has its own minus and plus")
	}
}

// numField's markup: minus, field, plus; the buttons have words a screen
// reader reads, grey out at the field's limits and go off with the field.
func TestTheNumberFieldHelper(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "stepTo") + fn(t, src, "stepEnds") + fn(t, src, "numField") + `
const set = [];
const f = (o) => numField(Object.assign({ id: 'x', label: 'Lowest for Builder', min: '0', max: '3', onSet: (v) => set.push(v) }, o));
const out = [];
out.push(f({ value: '1' }), f({ value: '0' }), f({ value: '3' }), f({ value: '1', on: false }), f({ value: '1', buttons: false }), f({ value: '', bad: true }));
out.push([stepTo('1', 1, '0', '3'), stepTo('3', 1, '0', '3'), stepTo('0', -1, '0', null), stepTo('', 1, '1', null), stepTo('x', 1, null, null), stepTo('2.5', 1, '0', null), stepTo('9', -1, '0', '5'), stepTo('0.1', 1, null, null)].join(' '));
console.log(out.join('\n'));
`
	got := strings.Split(node(t, js), "\n")
	want := []string{
		`<span><button type="button" aria-label="One fewer: Lowest for Builder" title="One fewer">−</button><input id="x" type="number" inputmode="numeric" min="0" max="3" step="1" value="1" aria-label="Lowest for Builder"></input><button type="button" aria-label="One more: Lowest for Builder" title="One more">+</button></span>`,
		`<span><button type="button" disabled="true" aria-label="One fewer: Lowest for Builder" title="One fewer">−</button><input id="x" type="number" inputmode="numeric" min="0" max="3" step="1" value="0" aria-label="Lowest for Builder"></input><button type="button" aria-label="One more: Lowest for Builder" title="One more">+</button></span>`,
		`<span><button type="button" aria-label="One fewer: Lowest for Builder" title="One fewer">−</button><input id="x" type="number" inputmode="numeric" min="0" max="3" step="1" value="3" aria-label="Lowest for Builder"></input><button type="button" disabled="true" aria-label="One more: Lowest for Builder" title="One more">+</button></span>`,
		`<span><button type="button" disabled="true" aria-label="One fewer: Lowest for Builder" title="One fewer">−</button><input id="x" type="number" inputmode="numeric" min="0" max="3" step="1" value="1" disabled="true" aria-label="Lowest for Builder"></input><button type="button" disabled="true" aria-label="One more: Lowest for Builder" title="One more">+</button></span>`,
		`<input id="x" type="number" inputmode="numeric" min="0" max="3" step="1" value="1" aria-label="Lowest for Builder"></input>`,
		`<span><button type="button" disabled="true" aria-label="One fewer: Lowest for Builder" title="One fewer">−</button><input id="x" type="number" inputmode="numeric" min="0" max="3" step="1" value="" aria-label="Lowest for Builder" aria-invalid="true"></input><button type="button" aria-label="One more: Lowest for Builder" title="One more">+</button></span>`,
		"2 3 0 1 0 3.5 5 1.1",
	}
	if len(got) != len(want) {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d\n got %s\nwant %s", i, got[i], want[i])
		}
	}
}

// Save counts only the chosen side's errors: a bad range typed before
// switching to Fixed number does not keep Save off, and is not sent. The
// line at the top says what is saved and what is not saved yet.
func TestTheScaleSaveRuleAndHeadline(t *testing.T) {
	src := pageScript(t)
	js := "const SCALE_DECIDES = 'rig-roll decides';\n" + fn(t, src, "scaleBase") + fn(t, src, "draftChanged") + fn(t, src, "scaleDraftOf") + fn(t, src, "scaleChecks") + fn(t, src, "scaleBody") + fn(t, src, "scaleBad") + fn(t, src, "scaleChoice") + fn(t, src, "scaleHeadline") + `
const S = { scaleDraft: {} };
const out = [];
const mem = { name: 'builder', displayName: 'Builder', lowest: 1, highest: 3, pin: { n: 2, by: 'owner' }, copies: [{}, {}] };
const d = scaleDraftOf(mem);
out.push(scaleHeadline(mem, d), scaleHeadline(mem, undefined));
d.mode = 'auto';
out.push(scaleHeadline(mem, d));
d.lo = '4';                                                        // a bad range while rig-roll decides
out.push(String(scaleBad(d, scaleChecks(d, 6))));
d.mode = 'fixed'; d.n = '3';                                       // then Fixed number
out.push(String(scaleBad(d, scaleChecks(d, 6))), JSON.stringify(scaleBody(d)), scaleHeadline(mem, d));
d.n = 'x'; out.push(String(scaleBad(d, scaleChecks(d, 6))));
d.mode = 'auto'; d.lo = '0'; out.push(String(scaleBad(d, scaleChecks(d, 6))), JSON.stringify(scaleBody(d)));
const free = { name: 'reviewer', lowest: 1, highest: 3, copies: [] };
const e = scaleDraftOf(free); e.mode = 'fixed'; e.n = '2';
out.push(scaleHeadline(free, e), scaleHeadline({ lead: true }, e));
console.log(out.join('\n'));
`
	want := strings.Join([]string{
		"Fixed at 2 by you",
		"Fixed at 2 by you",
		"Now: fixed at 2 by you. Not saved yet: rig-roll decides, 1 to 3.",
		"true",
		"false",
		`{"lowest":1,"highest":3,"pin":3}`,
		"Now: fixed at 2 by you. Not saved yet: fixed at 3.",
		"true",
		"false",
		`{"lowest":0,"highest":3,"pin":null}`,
		"Now: rig-roll decides, 1 to 3. Not saved yet: fixed at 2.",
		"Always one",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, want := range []string{"const bad = scaleBad(d, chk)", "scaleHeadline(m, S.scaleDraft[m.name])", "auto ? errs('lo', 'hi') : null"} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

// The owner took the Lead's Mailbox panel off its tab (T-117): the queue
// stays behind it, but the tab draws no panel, empty or full, and the task
// list is the last thing in the list pane.
func TestTheLeadsTabHasNoMailbox(t *testing.T) {
	src := pageScript(t)
	for _, gone := range []string{"lead-mail", "mailRows", "mailbox", "Mailbox", "waitedFor"} {
		if strings.Contains(src, gone) {
			t.Errorf("the page still has %q", gone)
		}
	}
	js := wrapJS + fn(t, src, "listPane") + fn(t, src, "lineTag") + `
const item = { id: 'T-9', title: 'A task', summary: 'short', state: 'open' };
const shownItems = () => [item], listFilter = () => 'all', curOpenId = () => '', slOf = () => ['Open', '#fff', '#000'];
const newConversation = () => {}, pickItem = () => {};
const S = { filter: 'all', fac: { leadQueue: [] } };
const queues = [[], [
  { turn: 'L-1', task: 'T-1', kind: 'size', words: 'size check', running: true, at: '2026-12-21T17:59:40Z' },
  { turn: 'L-2', kind: 'owner', words: 'your message', owner: true, at: '2026-12-21T17:56:00Z' },
  { turn: 'L-3', task: 'T-2', kind: 'report', words: 'report', at: '2026-12-21T15:55:00Z' },
]];
for (const q of queues) {
  S.fac.leadQueue = q;
  const pane = listPane({ lead: true, displayName: 'Lead' }, { color: '#fff', list: 'Tasks' });
  const mail = find(pane, (n) => n.attrs && n.attrs.id === 'lead-mail');
  const last = pane.kids[pane.kids.length - 1];
  console.log(q.length, mail === null, last.attrs.id);
}
`
	if got := node(t, js); got != "0 true task-list\n3 true task-list" {
		t.Errorf("got %q", got)
	}
}

// The owner took the working sign and the "waiting on Lead" sign out of the
// top bar (T-60, T-69): no status pill, no list of running tasks, no Lead
// line; the scaling sign, Auto, the money and the held line stay.
func TestTheTopBarHasNoWorkingOrLeadSign(t *testing.T) {
	src := pageScript(t)
	for _, gone := range []string{"status-pill", "runs-list", "runsOpen", "pillGo", "f.pill)", "lead-line"} {
		if strings.Contains(src, gone) {
			t.Errorf("the page still has %q", gone)
		}
	}
	for _, want := range []string{"id: 'scale-sign'", "id: 'auto-toggle'", "id: 'held-line'", "money(f.spend) + ' today'", "appButton(),", "ownerSign(f),"} {
		if !strings.Contains(src, want) {
			t.Errorf("the top bar lacks %q", want)
		}
	}
	// The one sign drawn from the pill shows only the waiting state: never
	// "Working", "N working: ..." or "Idle".
	js := signJS + fn(t, src, "ownerSign") + `
const out = [];
for (const f of [
  { status: 'working', pill: 'Working', pillMember: 'builder', pillItem: 'T-2' },
  { status: 'working', pill: '2 working: T-2 build, T-3 review' },
  { status: 'idle', pill: 'Idle' },
]) out.push(String(ownerSign(f)));
console.log(out.join(' '));
`
	if got := node(t, js); got != "null null null" {
		t.Errorf("the top bar shows a working or idle sign: %s", got)
	}
}

// signJS is an h() that keeps a button's id, text and click, and stubs
// openItem and lead().
const signJS = `
const opened = [];
function h(tag, props, ...kids) { return { tag, id: props && props.id, onclick: props && props.onclick, text: kids.join('') }; }
function openItem(member, item) { opened.push(member + '/' + item); }
function lead() { return 'lead'; }
`

// While a card waits on the owner, the team's top bar shows one yellow
// sign, "Waiting on you · N decision(s)", and a click opens the first
// waiting item on its member's tab. With no card waiting on the owner, or
// only a card the Lead holds, there is no sign.
func TestTheTopBarSaysWhenACardWaitsOnYou(t *testing.T) {
	src := pageScript(t)
	js := signJS + fn(t, src, "ownerSign") + `
const one = ownerSign({ status: 'waiting', pill: 'Waiting on you · 1 decision', pillMember: 'builder', pillItem: 'T-4' });
const two = ownerSign({ status: 'waiting', pill: 'Waiting on you · 2 decisions', pillMember: 'reviewer', pillItem: 'T-7' });
const none = ownerSign({ status: 'idle', pill: 'Idle' });
// A card the Lead holds in auto mode does not make the status "waiting".
const leadHeld = ownerSign({ status: 'working', pill: 'Working · T-5 Fix it', pillMember: 'builder', pillItem: 'T-5' });
one.onclick();
two.onclick();
console.log([one.tag, one.id, one.text, two.text, String(none), String(leadHeld), opened.join(',')].join('|'));
`
	want := "button|owner-sign|Waiting on you · 1 decision|Waiting on you · 2 decisions|null|null|builder/T-4,reviewer/T-7"
	if got := node(t, js); got != want {
		t.Fatalf("ownerSign:\n got %s\nwant %s", got, want)
	}
	if !strings.Contains(src, "color: #FBBF24; background: rgba(251,191,36,.12)") {
		t.Error("the sign is not yellow")
	}
}

// The owner's tab kept the page from before a rebuild: the server came back
// on a new build, but the page stayed the old one (no growing box, the old
// 760px column). /api/app names the page the server serves now, and the
// page reloads itself when that is not the one it is, or asks first when
// something is typed.
func TestAnOldPageReloadsAfterARebuild(t *testing.T) {
	e := start(t)
	_, b := e.do("GET", "/api/app", "", nil, nil)
	var a struct {
		Page string `json:"page"`
	}
	json.Unmarshal(b, &a)
	if a.Page == "" || a.Page != pageVersion {
		t.Fatalf("/api/app names page %q, want %q", a.Page, pageVersion)
	}
	src := pageScript(t)
	js := fn(t, src, "pageNext") + `
console.log([pageNext('', 'a', false), pageNext('a', 'a', false), pageNext('a', '', false), pageNext('a', 'b', false), pageNext('a', 'b', true)].join(' '));
`
	if got, want := node(t, js), "keep keep keep reload ask"; got != want {
		t.Fatalf("pageNext: got %q, want %q", got, want)
	}
	// The page checks after the server comes back, not only once a minute.
	for _, want := range []string{"hubES.onopen = loadApp", "facES.onopen = () => { loadApp();", "id: 'stale-page'"} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

// fitBox in a stand-in for the browser: each box grows with its text from
// two lines to ten (or 40% of the window), then scrolls inside; it shrinks
// when text goes; a redraw that wipes its style gets the height back; the
// thread above stays at its bottom.
func TestEachMessageBoxFitsItsText(t *testing.T) {
	src := pageScript(t)
	for _, id := range []string{"say", "reply", "bd-say"} {
		js := fn(t, src, "growTo") + "const GROW_BOXES = " + regexp.MustCompile(`const GROW_BOXES = (\{[^}]*\});`).FindStringSubmatch(src)[1] + ";\n" + fn(t, src, "fitBox") + `
const window = { innerHeight: 1000 };
const thread = { scrollHeight: 2000, scrollTop: 1600, clientHeight: 400 };
const box = { id: '` + id + `', value: '', clientWidth: 600, style: {},
  get scrollHeight() { return this.style.height === 'auto' ? 20 + 20 * Math.max(1, this.value.split('\n').length) : parseFloat(this.style.height); } };
const document = { getElementById: (x) => x === GROW_BOXES[box.id] ? thread : null };
function getComputedStyle() { return { lineHeight: '20px', paddingTop: '10px', paddingBottom: '10px', borderTopWidth: '1px', borderBottomWidth: '1px' }; }
const lines = (n) => Array.from({ length: n }, (_, i) => 'line ' + i).join('\n');
const r = [];
for (const n of [1, 5, 30, 0]) { box.value = n ? lines(n) : ''; fitBox(box); r.push(box.style.height + '/' + box.style.overflowY); }
box.value = lines(5); fitBox(box); box.style = {}; fitBox(box); r.push('redraw ' + box.style.height);
thread.scrollHeight = 2100; fitBox(box); r.push('bottom ' + (thread.scrollTop === 2100));
console.log(r.join(' '));
`
		want := "62px/hidden 122px/hidden 222px/auto 62px/hidden redraw 122px bottom true"
		if got := node(t, js); got != want {
			t.Errorf("%s:\n got %s\nwant %s", id, got, want)
		}
	}
}

// An open task is a read view (T-134, over T-74's box): under every tab no
// textarea, Attach, tick box or Send shows below it, while its card keeps
// Yes / No / Other and the Other field. The Lead with nothing open keeps the
// new-task box, and send() posts no toLead.
func TestAnOpenTaskHasNoReplyBox(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "centrePane") + fn(t, src, "decHead") + fn(t, src, "noReason") + fn(t, src, "replyBox") + fn(t, src, "send") + `
const I = {};
const lead = { name: 'lead', lead: true, displayName: 'Lead', copies: [] };
const builder = { name: 'builder', displayName: 'Builder', highest: 2, copies: [{ name: 'builder-1', displayName: 'Builder-1', status: 'working', task: 'T-62' }] };
const S = { m: 'lead', atts: {}, drafts: {}, items: {}, sending: false, otherOpen: true, otherText: '', fac: { items: [] } };
let openId = '';
function curOpenId() { return openId; } function members() { return [lead, builder]; }
function slOf() { return ['Building', '', '']; } function memberLook() { return { color: '', tint: '' }; }
function blockColor() { return ''; } function blockTo() { return ''; } function nameOf(x) { return x; } function originText() { return ''; }
function canEditTask() { return false; } function canRenameTask() { return false; } function lineMoves() { return {}; } function stateButton() { return ''; }
function doneForGood() { return false; } function editForm() { return ''; } function checkBox() { return null; } function filesBox() { return '<files>'; }
function linkify(x) { return x; } function md(x) { return x; } function icon() { return ''; } function attRow() { return ""; } function fileRow() { return ""; }
const box = (x) => /<textarea|Attach|type="checkbox"|>Send</.test(x);
const out = [];
out.push('nothing open: ' + box(centrePane(lead, { color: '' })));
S.items['T-62'] = { id: 'T-62', kind: 'conversation', member: 'lead', title: 'Fix it', state: 'open',
  blocks: [{ who: 'you', text: 'Fix the page' }, { who: 'builder-1', text: 'On it' }],
  decisions: [{ id: 'D-1', kind: 'approve', question: 'Merge?', files: [{ path: 'a.go', added: 1, removed: 0 }] }] };
openId = 'T-62';
for (const m of [lead, builder]) {
  const v = centrePane(m, { color: '' });
  out.push(m.name + ' open: ' + box(v) + ' other=' + v.includes('id="other-answer"') + ' yes=' + />Yes</.test(v));
}
openId = '';
const r = replyBox();
out.push('new box: ' + /placeholder="Say what you want done."/.test(r) + ' ' + r.includes('<textarea') + ' ' + r.includes('Attach') + ' ' + />Send</.test(r) + ' ' + r.includes('To the Lead ' + 'instead'));
const posts = [];
function cur() { return lead; } function syncBox() {} function render() {} function toast() {} function loadFactory() {} function loadItem() {} function syncAddress() {}
const document = { getElementById: () => null };
async function api(m, p, b) { posts.push(JSON.stringify(b)); return { item: 'T-63' }; }
S.fid = 'f'; S.open = {}; S.drafts['c:lead'] = 'Build the printer';
send('reply').then(() => { out.push('posted: ' + posts.join(',')); console.log(out.join('\n')); });
`
	want := strings.Join([]string{
		"nothing open: true",
		"lead open: false other=true yes=true",
		"builder open: false other=true yes=true",
		"new box: true true true true false",
		`posted: {"member":"lead","text":"Build the printer","about":"","new":true,"files":[],"marks":[]}`,
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, gone := range []string{"replyTarget", "replyHint", "toLead", "reply-lead", "To the Lead " + "instead", "' · goes to '"} {
		if strings.Contains(src, gone) {
			t.Errorf("the page still has %s", gone)
		}
	}
	if n := strings.Count(src, "replyBox("); n != 2 || !strings.Contains(src, "!openId && lead ? replyBox() : null") {
		t.Errorf("replyBox( shows %d times; want its definition and the Lead's call with nothing open", n)
	}
}

// The Lead's answer to a reply in a task is drawn once, in the task: its
// own chat gets one short line, and nothing goes in as HTML.
func TestTheLeadsAnswerInATaskIsNotDrawnTwice(t *testing.T) {
	src := pageScript(t)
	js := `
class Node {}
class El extends Node { constructor(t) { super(); this.tag = t; this.attrs = {}; this.kids = []; } setAttribute(k, v) { this.attrs[k] = v; } appendChild(c) { this.kids.push(c); } }
class Text extends Node { constructor(s) { super(); this.text = s; } }
const document = { createElement: (t) => new El(t), createTextNode: (s) => new Text(s) };
const dump = (n) => n instanceof Text ? n.text : '<' + n.tag + '>' + n.kids.map(dump).join('') + '</' + n.tag + '>';
` + fn(t, src, "h") + fn(t, src, "add") + fn(t, src, "feed") + fn(t, src, "feedText") + fn(t, src, "onFactoryEvent") + `
const S = { feeds: {}, partial: {} };
function render() {} function soon() {} function toast() {} function loadItem() {} function loadFactory() {} function pickItem() {}
onFactoryEvent({ kind: 'delta', member: 'lead', copy: 'lead', text: 'Zeb', about: 'T-62' });
onFactoryEvent({ kind: 'text', member: 'lead', copy: 'lead', text: 'Zebra <b>answer</b>', about: 'T-62' });
onFactoryEvent({ kind: 'text', member: 'lead', copy: 'lead', text: 'More on it', about: 'T-62' });
onFactoryEvent({ kind: 'text', member: 'lead', copy: 'lead', text: 'Plain words' });
const f = S.feeds.lead;
console.log(JSON.stringify(S.partial), f.length, f[0].k, f[0].about, f[0].text === undefined, f[1].k);
` + fn(t, src, "feedEntry") + `
const md = (s) => s; function fileRow() { return null; } function blockColor() { return ''; } function nameOf(x) { return x; } function cur() { return {}; } function sendNowLabel() { return ''; }
console.log(dump(feedEntry({ k: 'answered', about: 'T-<i>62' }, {})));
`
	want := "{} 2 answered T-62 true said\n<p>Answered in <button>T-<i>62</button></p>"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// Unsaved text in the Prompt box is not dropped at the first Escape, Close
// or change of page: a note asks first, the same step again goes ahead,
// and typing clears the note (T-60).
func TestUnsavedPromptTextIsKeptOnce(t *testing.T) {
	src := pageScript(t)
	js := "let drawn = 0; function render() { drawn++; }\n" + fn(t, src, "promptKeep") + `
const S = { settings: 'prompt', prompt: { dirty: true } };
const out = [];
out.push(promptKeep(), S.promptLeave, drawn);   // the first try is refused and shows the note
out.push(promptKeep(), S.promptLeave);          // the second goes ahead
S.prompt.dirty = false; out.push(promptKeep()); // nothing unsaved: no question
S.prompt.dirty = true; S.settings = 'agent'; out.push(promptKeep()); // another page: no question
console.log(out.join(' '));
`
	if got := node(t, js); got != "true true 1 false false false false" {
		t.Fatalf("got %s", got)
	}
	for _, want := range []string{
		"else if (S.settings && promptKeep()) ev.preventDefault();",
		"onclick: () => { if (promptKeep()) return; S.settings = null; render(); }, 'aria-label': 'Close'",
		"function openSettings(page) { if (S.settings && page !== S.settings && promptKeep()) return;",
		"function pickMember(name) { if (name !== S.m && promptKeep()) return;",
		"S.promptLeave && S.prompt.dirty ? h('span', { id: 'prompt-leave', role: 'alert'",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if i, j := strings.Index(src, "else if (S.settings && promptKeep())"), strings.Index(src, "S.settings = null; S.switcher = false; S.modal = null;"); i < 0 || j < i {
		t.Error("Escape closes the settings before it asks about the prompt")
	}
}

// A model picked from the search empties the search box itself, not only
// the page's copy of it (T-60).
func TestPickingAModelEmptiesTheSearchBox(t *testing.T) {
	body := fn(t, pageScript(t), "modelPicker")
	if !strings.Contains(body, "const box = document.getElementById(qid); if (box) box.value = '';") {
		t.Fatal("pick does not empty the search box")
	}
}

// Factory config's fields have real labels: clicking one puts the cursor
// in its field, and the field is named by it (T-60).
func TestFactoryConfigFieldsHaveLabels(t *testing.T) {
	src := pageScript(t)
	body := fn(t, src, "setFactory")
	if !strings.Contains(body, "h(forId ? 'label' : 'span', { for: forId || null,") {
		t.Fatal("the rows have no labels")
	}
	for _, want := range []string{"'cfg-name'),", "'cfg-check'),", "row(x[1], x[2], x[0])", "'cfg-handover'),"} {
		if !strings.Contains(body, want) {
			t.Errorf("setFactory lacks %q", want)
		}
	}
	for _, id := range []string{"cfg-slow", "cfg-limit"} {
		if !strings.Contains(fn(t, src, "limitFields"), "['"+id+"',") {
			t.Errorf("limitFields lacks %s", id)
		}
	}
	// The team cap and the idle stop are on Scaling, each named by its row's label.
	for _, id := range []string{"cfg-cap", "cfg-idle"} {
		if !strings.Contains(fn(t, src, "setScale"), "forId: '"+id+"'") {
			t.Errorf("setScale has no labelled row for %s", id)
		}
	}
}

// On a computer with no desktop the server sends an empty revealLabel, and
// a file's row shows only its path, with no button that cannot work. The
// path goes in as text.
func TestThePageHidesShowInFolderWithNoOpener(t *testing.T) {
	src := pageScript(t)
	js := `
class Node {}
class El extends Node { constructor(t) { super(); this.tag = t; this.attrs = {}; this.kids = []; } setAttribute(k, v) { this.attrs[k] = v; } appendChild(c) { this.kids.push(c); } }
class Text extends Node { constructor(s) { super(); this.text = s; } }
const document = { createElement: (t) => new El(t), createTextNode: (s) => new Text(s) };
const dump = (n) => n instanceof Text ? n.text : '<' + n.tag + '>' + n.kids.map(dump).join('') + '</' + n.tag + '>';
` + fn(t, src, "h") + fn(t, src, "add") + fn(t, src, "fileRow") + `
const I = { file: 'f' }; function icon() { return null; } function api() {} function render() {} function toast() {}
const S = { revealed: {}, fac: { revealLabel: '' } };
const none = fileRow('/p/<b>a</b>.txt');
S.fac.revealLabel = 'Show in Finder';
const mac = fileRow('/p/a.txt');
S.revealed['/p/a.txt'] = true;
const shown = fileRow('/p/a.txt');
S.fac = null;
const noFac = fileRow('/p/a.txt');
const asText = none.kids.filter((k) => k.tag === 'span')[0].kids[0] instanceof Text;
console.log([dump(none), dump(mac), dump(shown), dump(noFac), asText].join(' | '));
`
	want := "<div><span>/p/<b>a</b>.txt</span></div> | <div><span>/p/a.txt</span><button>Show in Finder</button></div> | <div><span>/p/a.txt</span><button>Shown in Finder</button></div> | <div><span>/p/a.txt</span></div> | true"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// T-80: while it rebuilds, the window names the step it is on and how long
// it has taken, so a slow step shows.
func TestTheRebuildNamesItsStep(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "rebuildStep") + fn(t, src, "rebuildPhase") + `
const at = (step, state, secs) => rebuildStep({ state: state, step: step }, secs);
console.log([
  at('Building', 'building', 0),
  at('Building', 'building', 14),
  at('', 'building', 3),
  at('Stopping 3 members', 'restarting', 5),
  at('', 'restarting', 1),
  at('Starting', 'restarting', 2),
  rebuildPhase('Building'), rebuildPhase('Stopping 1 member and 1 check'), rebuildPhase('Stopping'), rebuildPhase('Starting'),
].join(' | '));`
	got := node(t, js)
	want := "Building… | Building… 14 s | Building… 3 s | Stopping 3 members… 5 s | Restarting… | Starting… 2 s | 0 | 1 | 1 | 2"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	for _, s := range []string{"rebuildStep(a, stepSecs(", "'Starting'", "app-steps"} {
		if !strings.Contains(src, s) {
			t.Errorf("the page lacks %q", s)
		}
	}
}

// T-83: a merge card whose recheck a restart cut short says so.
func TestTheMergeCardSaysARestartStoppedTheCheck(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "checkBox") + `
const S = { fac: { check: 'go test ./...' }, fid: 'f' };
console.log(checkBox({}, { id: 'T-1', checkStopped: true }, true));
console.log('|' + checkBox({ check: { ok: true, command: 'true', seconds: 1, commit: 'abc' } }, { id: 'T-1' }, true));
console.log('|' + checkBox({}, { id: 'T-1', checking: true, checkStopped: true }, true));
`
	out := node(t, js)
	parts := strings.SplitN(out, "|", 3)
	want := "The check was stopped by a restart. Press Run the check again to run it again."
	if !strings.Contains(parts[0], want) {
		t.Fatalf("the stopped card lacks the line: %s", parts[0])
	}
	if strings.Contains(parts[1], "stopped by a restart") {
		t.Fatalf("a finished check shows the line: %s", parts[1])
	}
	// T-123: while the second run after a restart runs, the card says so.
	if !strings.Contains(parts[2], "Running the check again after the restart.") || strings.Contains(parts[2], "stopped by a restart") {
		t.Fatalf("the second run's card: %s", parts[2])
	}
}

// imageBoxJS sets up the page's message-box code with a fake box (#say)
// whose text and cursor a test sets, and uploads that never finish.
func imageBoxJS(t *testing.T) string {
	src := pageScript(t)
	return `
const el = { id: 'say', value: '', selectionStart: 0, selectionEnd: 0, focus() { document.activeElement = el; }, setSelectionRange(a, b) { el.selectionStart = a; el.selectionEnd = b; } };
const document = { activeElement: el, getElementById: (id) => (id === 'say' ? el : null) };
const S = { m: 'builder', fid: 'f', drafts: {}, atts: {} };
function render() {} function fitBox() {} function toast(m) { console.log('toast ' + m); }
function fetch() { return new Promise(() => {}); }
const png = (name) => ({ name, size: 10, type: 'image/png' });
function type(text, pos) { el.value = text; S.drafts.builder = text; el.selectionStart = el.selectionEnd = pos === undefined ? text.length : pos; syncBox('builder'); }
function paste(files, start, end) { el.selectionStart = start; el.selectionEnd = end === undefined ? start : end; pasteFiles({ clipboardData: { files }, target: el, preventDefault() {} }, 'builder'); }
const show = () => console.log(JSON.stringify(S.drafts.builder) + ' | ' + S.atts.builder.map((a) => a.name + '=' + (a.n || 0)).join(',') + ' | cursor ' + el.selectionStart);
` + fn(t, src, "markerOf") + fn(t, src, "putMarkers") + fn(t, src, "syncMarks") + fn(t, src, "boxOf") + fn(t, src, "syncBox") + fn(t, src, "addFiles") + fn(t, src, "pasteFiles")
}

func TestAPastedImagePutsItsMarkerAtTheCursor(t *testing.T) {
	js := imageBoxJS(t) + `
type('fix this and this');
paste([png('a.png')], 4, 8); show();
paste([png('b.png')], 18, 22); show();
paste([{ name: 'notes.txt', size: 3, type: 'text/plain' }], 0); show();
`
	want := `"fix [image-1] and this" | a.png=1 | cursor 13
"fix [image-1] and [image-2]" | a.png=1,b.png=2 | cursor 27
"fix [image-1] and [image-2]" | a.png=1,b.png=2,notes.txt=0 | cursor 0`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestAnImageFromTheFileButtonPutsItsMarkerAtTheEnd(t *testing.T) {
	js := imageBoxJS(t) + `
type('look', 1);
addFiles([png('a.png'), png('b.png')], 'builder'); show();
type('');
S.atts.builder = [];
addFiles([png('c.png')]); show();
`
	want := `"look [image-1] [image-2]" | a.png=1,b.png=2 | cursor 1
"[image-1]" | c.png=1 | cursor 0`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestMarkersAndImagesStayInStep(t *testing.T) {
	js := imageBoxJS(t) + `
type('fix ');
paste([png('a.png')], 4); type(el.value + ' and ');
paste([png('b.png')], el.value.length); type(el.value + ' then ');
paste([png('c.png')], el.value.length); show();
// Deleting the first marker by hand removes its image; the rest renumber.
type('fix  and [image-2] then [image-3]', 4); show();
// ✕ on an image removes its marker and renumbers the rest.
syncBox('builder', S.atts.builder[0]); show();
// A marker copied twice points at one file: the copy goes.
type('then [image-1] and [image-1]'); show();
// Half a marker deleted counts as deleting it.
type('then [image-1'); show();
`
	want := `"fix [image-1] and [image-2] then [image-3]" | a.png=1,b.png=2,c.png=3 | cursor 42
"fix  and [image-1] then [image-2]" | b.png=1,c.png=2 | cursor 4
"fix  and then [image-1]" | c.png=1 | cursor 4
"then [image-1] and " | c.png=1 | cursor 19
"then [image-1" |  | cursor 13`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestASentMessageMakesItsMarkersOpenTheirImages(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "markedParts") + `
const text = 'Fix [image-1] and [image-2], not [image-9].\n\nThe owner attached:\n- [image-1] /p/up/1-a.png (shown to you as an image)\n- [image-2] /p/up/2-b.png\n- /p/up/notes.txt';
console.log(JSON.stringify(markedParts(text).slice(0, 4)));
console.log(JSON.stringify(markedParts('plain words')));
`
	want := `["Fix ",{"mark":"[image-1]","path":"/p/up/1-a.png"}," and ",{"mark":"[image-2]","path":"/p/up/2-b.png"}]
["plain words"]`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, s := range []string{"markedParts(e.text)", "href: uploadURL(p.path), target: '_blank'", "marks: atts.map(", "pasteFiles(ev, key)", "pasteFiles(ev, S.m)"} {
		if !strings.Contains(src, s) {
			t.Errorf("the page lacks %q", s)
		}
	}
}

// Items waiting on the owner come first in the list, above the line and
// above newer open and done items; one waiting on the Lead is not lifted.
func TestItemsWaitingOnYouComeFirst(t *testing.T) {
	src := pageScript(t)
	js := "const SL = { open: ['Open'], waiting: ['Waiting on you'], done: ['Done'] };\nconst ENDED = {};\n" +
		fn(t, src, "slOf") + fn(t, src, "lineOrder") + `
const items = [
  { id: 'T-9', state: 'open' },
  { id: 'T-8', state: 'done' },
  { id: 'C-7', state: 'waiting', decisions: [{ to: 'lead' }] },
  { id: 'T-6', state: 'open', queue: 1 },
  { id: 'C-5', state: 'waiting', decisions: [{ to: 'you' }] },
  { id: 'T-4', state: 'waiting' },
];
console.log(lineOrder(items).map((it) => it.id + ':' + slOf(it)[0]).join(', '));
`
	want := "C-5:Waiting on you, T-4:Waiting on you, T-6:Open, T-9:Open, T-8:Done, C-7:Waiting on the Lead"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// TestAddressesBecomeLinks: one rule turns web addresses into links, in a
// member's Markdown and in every plain chat line, and only http(s) ones.
func TestAddressesBecomeLinks(t *testing.T) {
	js := mdJS(t) + `
const cases = {
  mid: 'see https://github.com/warpdotdev/open-factory-spec for it',
  stop: 'Open https://x.y/z.',
  brackets: 'the spec (https://x.y/spec) says',
  query: 'go to https://x.y/p?a=1&b=2#x now',
  local: 'open 127.0.0.1:4600/f/x?m=lead please',
  host: 'at localhost:4600, then',
  js: 'javascript:alert(1)',
  file: 'file:///etc/passwd',
  data: 'data:text/html,x',
  glued: 'x127.0.0.1:1 and 127.0.0.1.evil.com',
  tick: 'run \x60https://x.y/z\x60 now',
  tickText: 'run \x60a b https://x.y\x60 now',
};
const out = {};
for (const k in cases) out[k] = { plain: flat(linkify(cases[k])), md: flat(mdInline(cases[k])) };
console.log(JSON.stringify(out));
`
	var got map[string]struct{ Plain, Md string }
	if err := json.Unmarshal([]byte(node(t, js)), &got); err != nil {
		t.Fatal(err)
	}
	a := func(href, text string) string {
		return `<a href="` + href + `" target="_blank" rel="noopener noreferrer">` + text + `</a>`
	}
	want := map[string]string{
		"mid":      "see " + a("https://github.com/warpdotdev/open-factory-spec", "https://github.com/warpdotdev/open-factory-spec") + " for it",
		"stop":     "Open " + a("https://x.y/z", "https://x.y/z") + ".",
		"brackets": "the spec (" + a("https://x.y/spec", "https://x.y/spec") + ") says",
		"query":    "go to " + a("https://x.y/p?a=1&b=2#x", "https://x.y/p?a=1&b=2#x") + " now",
		"local":    "open " + a("http://127.0.0.1:4600/f/x?m=lead", "127.0.0.1:4600/f/x?m=lead") + " please",
		"host":     "at " + a("http://localhost:4600", "localhost:4600") + ", then",
		"js":       "javascript:alert(1)",
		"file":     "file:///etc/passwd",
		"data":     "data:text/html,x",
		"glued":    "x127.0.0.1:1 and 127.0.0.1.evil.com",
	}
	for k, w := range want {
		if got[k].Plain != w {
			t.Errorf("linkify %s:\n got %s\nwant %s", k, got[k].Plain, w)
		}
		if got[k].Md != w {
			t.Errorf("mdInline %s:\n got %s\nwant %s", k, got[k].Md, w)
		}
	}
	if w := "run <code>" + a("https://x.y/z", "https://x.y/z") + "</code> now"; got["tick"].Md != w {
		t.Errorf("a backticked address:\n got %s\nwant %s", got["tick"].Md, w)
	}
	if w := "run <code>a b https://x.y</code> now"; got["tickText"].Md != w {
		t.Errorf("code with more than an address:\n got %s\nwant %s", got["tickText"].Md, w)
	}
}

// TestChatTextLinksItsAddresses: the owner's bubble, notes, errors and a
// card's question and evidence all go through linkify; tool output does not.
func TestChatTextLinksItsAddresses(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{
		"typeof p === 'string' ? linkify(p) :",
		"color: #9AA6BA' }, linkify(e.text))",
		"border-radius: 8px' }, linkify(e.text)));",
		"font-weight: 600' }, linkify(dec.question)",
		"'overflow-wrap: anywhere' }, linkify(t))",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if !strings.Contains(string(page), ".md a,a.lk{color:#93C5FD;overflow-wrap:anywhere}") {
		t.Error("a link outside Markdown must wrap and keep the link colour")
	}
	if strings.Contains(src, "linkify(e.raw") || strings.Contains(src, "linkify(e.out") {
		t.Error("tool output must stay plain text")
	}
}
