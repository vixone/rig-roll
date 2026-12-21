package web

import (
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

func TestTeamModelsWarnsWhenReviewAndBuildShareAProvider(t *testing.T) {
	src := pageScript(t)
	if !strings.Contains(src, "reviews on the same provider") {
		t.Fatal("the warning is gone from Team models")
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
` + fn(t, src, "mdInline") + fn(t, src, "mdLines") + fn(t, src, "mdList") + fn(t, src, "mdHeading") + fn(t, src, "md") + `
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
	js := fn(t, src, "attRow") + `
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
const S = { fid: '', open: {}, items: {}, m: '', chatFull: true, showList: false, showChat: false };
` + fn(t, src, "showColumns") + fn(t, src, "openFactory") + `
openFactory('a', '', '');
const kept = [S.chatFull, S.showList, S.showChat].join();
openFactory('a', '', 'T-7');
console.log(kept + ' | ' + [S.chatFull, S.showList, S.showChat].join() + ' | ' + S.open.lead + ' ' + S.reveal);
`
	if got := node(t, js); got != "true,false,false | false,true,true | T-7 T-7" {
		t.Fatalf("layout after opening: %s", got)
	}
	if !strings.Contains(src, "S.reveal = ''") {
		t.Error("draw must scroll the opened item into view in the list, then forget it")
	}
}

func TestLinkFormChecksAndPlainWords(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "linkProblem") + fn(t, src, "linkErrorText") + fn(t, src, "linkWhenText") + `
const dup = new Error('That link already exists.'); dup.status = 409;
const bad = new Error('Pick two factories that exist.'); bad.status = 400;
console.log(JSON.stringify([
  linkProblem({ from: 'a', to: 'a' }), linkProblem({ from: '', to: 'b' }), linkProblem({ from: 'a', to: 'b' }),
  linkErrorText(dup), linkErrorText(bad), linkErrorText(new Error('gone')),
  linkWhenText('done'), linkWhenText('merged'), linkWhenText(''),
]));
`
	want := `["Pick two different factories.","Pick a factory on each side.","","These two factories are already linked.","Pick two factories that exist.","gone","When a task is done.","When merged.",""]`
	if got := node(t, js); got != want {
		t.Fatalf("link form:\n got %s\nwant %s", got, want)
	}
}

func TestLinksPaneOffersLinkTwo(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{
		"'Link two'",
		"No links yet. A link passes finished work from one factory to the Lead of another.",
		"api('POST', '/api/links'",
		"S.modal === 'link' ? viewLinkForm() : null",
		"'Ask me first'",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("the page lacks %q", want)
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

// The status pill opens the member's item in the three columns.
func TestPillOpensTheItem(t *testing.T) {
	src := pageScript(t)
	js := `
let picked = '';
function pickMember(name) { picked = name; }
const S = { open: {}, chatFull: true, showList: false, showChat: false };
` + fn(t, src, "showColumns") + fn(t, src, "openItem") + `
openItem('reviewer', 'R-17');
console.log([S.chatFull, S.showList, S.showChat].join() + ' | ' + picked + ' ' + S.open.reviewer + ' ' + S.reveal);
`
	if got := node(t, js); got != "false,true,true | reviewer R-17 R-17" {
		t.Fatalf("after a click on the pill: %s", got)
	}
	if !strings.Contains(src, ": () => openItem(f.pillMember, f.pillItem)") {
		t.Error("the pill does not open its item")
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
	js := fn(t, src, "lineOrder") + fn(t, src, "lineMoves") + fn(t, src, "lineTag") + `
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

// A task that ended with nothing merged does not look like a merged one;
// a card on the Lead reads so only when no card waits on the owner.
func TestTheStatePillSaysHowATaskEnded(t *testing.T) {
	src := pageScript(t)
	js := "const SL = { open: ['Open'], waiting: ['Waiting on you'], done: ['Done'] };\n" + fn(t, src, "slOf") + `
const cases = [
  { state: 'done', ended: 'merged' }, { state: 'done', ended: 'refused' }, { state: 'done', ended: 'not-merged' },
  { state: 'done', ended: 'nothing-built' }, { state: 'done', ended: 'stopped' }, { state: 'done', ended: 'closed' }, { state: 'done' },
  { state: 'open', stuck: true }, { state: 'open' },
  { state: 'waiting', decisions: [{ to: 'lead' }] }, { state: 'waiting', decisions: [{ to: 'lead' }, {}] }, { state: 'waiting', wait: 'lead' },
];
console.log(cases.map((c) => slOf(c)[0] + (slOf(c)[1] === '#FBBF24' ? '!' : '')).join(', '));
`
	if !strings.Contains(src, "const ENDED = ") {
		t.Fatal("the page has no ENDED words")
	}
	js = "const ENDED = " + strings.SplitN(strings.SplitN(src, "const ENDED = ", 2)[1], "\n", 2)[0] + "\n" + js
	want := "Merged, Not merged!, Not merged!, Nothing built!, Stopped!, Closed!, Done, Not in line!, Open, Waiting on the Lead, Waiting on you, Waiting on the Lead"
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
console.log([c({}), c({ active: 'running' }), c({ state: 'done' }), c({ branch: 'b' }), c({ run: { step: 'work' } }), c({ run: { step: 'start', paused: 'stopped' } }), c({ run: { step: 'start', log: [{}] } }), c({ id: 'T-3' }), c({ kind: 'work' })].join(' '));
console.log(editForm());
`
	out := node(t, js)
	if !strings.HasPrefix(out, "true false false false false false false false false\n") {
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
	js := tagJS + fn(t, src, "shortModel") + fn(t, src, "money") + fn(t, src, "dur") + fn(t, src, "loadResults") + fn(t, src, "moreLabel") + fn(t, src, "setResults") + `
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
	for _, want := range []string{"id: 'set-body'", "height: min(760px, 90vh)", "S.settingsTop = true", "document.documentElement.style.overflow"} {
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
	js := tagJS + fn(t, src, "shortModel") + fn(t, src, "money") + fn(t, src, "dur") + fn(t, src, "loadResults") + fn(t, src, "moreLabel") + fn(t, src, "setResults") + `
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
	js := fn(t, src, "fuzzyStart") + fn(t, src, "fuzzyScore") + fn(t, src, "rankModels") + `
const models = [
  { provider: 'anthropic', id: 'claude-haiku-4-5', name: 'Claude Haiku 4.5' },
  { provider: 'anthropic', id: 'claude-sonnet-4-5', name: 'Claude Sonnet 4.5' },
  { provider: 'anthropic', id: 'claude-sonnet-5-5', name: 'Claude Sonnet 5.5' },
  { provider: 'anthropic', id: 'claude-opus-4-5', name: 'Claude Opus 4.5' },
  { provider: 'anthropic', id: 'claude-opus-5', name: 'Claude Opus 5' },
  { provider: 'anthropic', id: 'claude-fable-5-2', name: 'Claude Fable 5.2' },
  { provider: 'openai', id: 'gpt-5.6', name: 'GPT-5.6' },
  { provider: 'zai', id: 'glm-5.2-fast', name: 'GLM 5.2 Fast' },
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
	want := "anthropic/claude-fable-5-2 | anthropic/claude-opus-5 | anthropic/claude-sonnet-5-5 | anthropic/claude-sonnet-5-5 | zai/glm-5.2-fast | none | 0,1,2,3,4,5,6,7 | null | [0,7] | true | [17,18,19,23,25]"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestModelPickerKeepsTheChosenModelOnTop(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "fuzzyStart") + fn(t, src, "fuzzyScore") + fn(t, src, "rankModels") + fn(t, src, "markMatch") + fn(t, src, "modelPicker") + `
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
	js := tagJS + fn(t, src, "card") + fn(t, src, "shortModel") + fn(t, src, "setAgent") + `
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
// the Lead in the top bar and on the hub card, and each task's own wait in
// its line in the list.
func TestPageShowsWhatWaitsOnTheLead(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{"id: 'lead-line'", "}, f.leadLine) : null", "class: 'lead-wait'", "}, it.leadWait) : null"} {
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
console.log([roleTab(one), roleStatus(one), roleTab(two), roleStatus(two), copyChip(two.copies[0]), copyChip(two.copies[1])].join(' | '));
`
	want := "Reviewer | Working on R-1 for T-2 | Builder ×2 | 1 working | Builder-1 · T-31 | Builder-2 · idle"
	if got := node(t, js); got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
	if !strings.Contains(src, "copyChips(mem, pad),") {
		t.Fatal("the chips are not above the live pane")
	}
}

// A role's tab, its copies and its scale control in words: pinned, at 0
// copies, failing, a copy's task with its stage, who pinned it, and the
// button on a waiting message.
func TestARolesScaleInWords(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "roleTab") + fn(t, src, "isOff") + fn(t, src, "offText") + fn(t, src, "roleStatus") + fn(t, src, "copyChip") + fn(t, src, "pinText") + fn(t, src, "scaleCount") + fn(t, src, "sendNowLabel") + fn(t, src, "quiet") + `
const pinned = { displayName: 'Builder', status: 'working', working: 1, pin: { n: 3, by: 'owner' }, copies: [
  { name: 'builder-1', displayName: 'Builder-1', task: 'T-31', stage: 'build', status: 'working', running: true },
  { name: 'builder-2', displayName: 'Builder-2', status: 'idle', running: true }] };
const none = { displayName: 'Reviewer', statusText: 'Idle', status: 'idle', copies: [] };
const failing = { displayName: 'Analyst', statusText: 'Idle', status: 'idle', hold: { kind: 'failing' }, copies: [] };
const byLead = { displayName: 'Builder', pin: { n: 2, by: 'lead', why: 'three tasks need building' }, copies: [] };
const lead = { displayName: 'Lead', lead: true, statusText: 'Idle', copies: [{ name: 'lead' }] };
console.log([roleTab(pinned), roleStatus(pinned), copyChip(pinned.copies[0]), pinText(pinned), scaleCount(pinned),
  roleTab(none), roleStatus(none), quiet(none), roleStatus(failing), pinText(byLead), scaleCount(none),
  roleStatus(lead), quiet(lead), sendNowLabel(pinned, 'builder-1')].join(' | '));
`
	want := "Builder ×2 · fixed | 1 working | Builder-1 · T-31 build | Fixed number: 3, set by you. Choose “rig-roll decides” to give it back to rig-roll. | 3 | " +
		"Reviewer | starts when needed | true | cannot start | Fixed number: 2, set by the Lead: three tasks need building. Choose “rig-roll decides” to give it back to rig-roll. | 0 | " +
		"Idle | false | Send to Builder-1 now"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// A role's tab says who decides its count, in step with the top bar's
// sign: fixed by hand, rig-roll decides, no room, or switched off.
func TestARoleSaysWhoDecides(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "pinText") + `
const free = { lowest: 1, highest: 3 }, same = { lowest: 1, highest: 1 }, fixedSame = { lowest: 1, highest: 1, pin: { n: 2, by: 'owner' } };
console.log([pinText(free), pinText(same), pinText(fixedSame), pinText(free, true), pinText(fixedSame, true)].join(' | '));
`
	want := "rig-roll decides: 1 to 3 copies, by the work waiting. | " +
		"rig-roll decides, but Lowest and Highest are both 1, so it stays at 1. Raise Highest to let it scale. | " +
		"Fixed number: 2, set by you. Choose “rig-roll decides” to give it back to rig-roll. Then Highest must be above Lowest for it to scale. | " +
		"Scaling is switched off for the team, so this role stays at its lowest. | " +
		"Fixed number: 2, set by you. Choose “rig-roll decides” to give it back to rig-roll. Then Highest must be above Lowest for it to scale."
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// The top bar's scaling sign opens Team size, the Factory config page has
// the switch, and the sign's words go in as text.
func TestThePageShowsTheScalingSign(t *testing.T) {
	src := pageScript(t)
	for _, want := range []string{
		"id: 'scale-sign'", "onclick: () => openSettings('scale')", "f.scaling.text)", "title: f.scaling.hint",
		"id: 'cfg-scaling'", "patchConfig({ scaling: ev.target.checked })", "id: 'scale-state'", "btn('rig-roll decides',",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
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
		"scaleControl(mem, pad),", "if (mem.lead) return null;", "id: 'held-line'", "openItem(heldWho, f.heldItem)",
		"['scale', 'Team size']", "case 'scale': return { body: setScale() };", "if (page === 'scale') loadScale();",
		"id: 'runs-list'", "openItem(r.member, r.item)", "'/waiting/' + encodeURIComponent(wait) + '/now'",
		"e.data && e.data.confirm", "setPin(ask.role, ask.n, true)",
		"input('cfg-cap'", "input('cfg-idle'", "input('cfg-slow'", "cfgCap: { teamCap:", "cfgIdle: { idleMinutes:", "cfgSlow: { slowAtPercent:",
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
		"Remove Builder2? Its copies stop and its tab goes away. Its notes are added to Builder's notes. Its files move to .rig-roll/retired/builder2/; you can put it back from there by hand. | " +
		"Remove Helper? Its copies stop and its tab goes away. Its notes are kept in the retired folder. Its files move to .rig-roll/retired/helper/; you can put it back from there by hand."
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, want := range []string{
		"isOff(mem) ? offText(mem) + '. No work goes to this seat.'",
		"mem.removable ? h('button', { class: 'hv', onclick: () => removeSeat(mem)",
		"seatRemoveCell(r.name)",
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
	js := tagJS + fn(t, src, "setTools") + `
function memberLook() { return { color: 'c' }; } function patchMember() {}
const TOOLS = [];
const S = { toolView: 'desc', fac: { name: 'F' } };
const tool = (name, source) => ({ name, source, active: true, description: 'd', parameters: '{"properties":{}}' });
const out = setTools({ name: 'reviewer', displayName: 'Reviewer', toolsOff: ['browser'], tools: [tool('read', 'builtin'), tool('message_member', 'builtin'), tool('testhub', 'extension'), tool('browser', 'extension'), tool('git_view', 'extension'), tool('web_search', 'extension')] });
const i = out.indexOf('>Test tools<'), j = out.indexOf('>From Pi extensions<');
const part = out.slice(i, j);
console.log([i > 0, j > i, /testhub/.test(part), /git_view/.test(part), !/web_search/.test(part), /fake Pi/.test(part), /aria-label="browser" aria-checked="false"|aria-checked="false" aria-label="browser"/.test(part)].join('|'));
`
	if got := node(t, js); got != "true|true|true|true|true|true|true" {
		t.Fatalf("got %s", got)
	}
}
