package web

import (
	"regexp"
	"strings"
	"testing"
)

// escJS is tagJS with text and attributes escaped, as the DOM would show
// them: markup in what was passed in stays text.
const escJS = `
const esc = (x) => String(x).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/"/g, '&quot;');
class Tag { constructor(s) { this.s = s; } toString() { return this.s; } }
function h(tag, props, ...kids) {
  const a = props ? Object.keys(props).filter((k) => props[k] != null && props[k] !== false && k !== 'style' && typeof props[k] !== 'function').map((k) => ' ' + k + '="' + esc(props[k]) + '"').join('') : '';
  const flat = (x) => Array.isArray(x) ? x.map(flat).join('') : x == null || x === false ? '' : x instanceof Tag ? x.s : esc(x);
  if (props && props.id && props.onclick) clicks[props.id] = props.onclick;
  return new Tag('<' + tag + a + '>' + flat(kids) + '</' + tag + '>');
}
const clicks = {}; let draws = 0;
function render() { draws++; } function icon() { return ''; } const I = {};
`

func criteriaJS(t *testing.T, src string) string {
	marks := regexp.MustCompile(`(?m)^const MARKS = .*$`).FindString(src)
	if marks == "" {
		t.Fatal("the page has no MARKS")
	}
	return escJS + marks + "\n" + fn(t, src, "metWords") + fn(t, src, "criteriaBox")
}

const judgedThree = `[{ text: 'a.txt exists', mark: 'met', why: 'seen in the diff' }, { text: 'the readme names it', mark: 'not met', why: 'as before' }, { text: 'the tests pass', mark: 'could not verify' }]`

// Each mark has its glyph, hidden from a screen reader, and its words; the
// reason is the hover text, and shows under the line once it is clicked.
func TestTheCriteriaListShowsMarksWordsAndReasons(t *testing.T) {
	js := criteriaJS(t, pageScript(t)) + `
const S = { critOpen: {} };
const cs = ` + judgedThree + `;
const lines = (x) => String(x).replace(/\n/g, ' ');
console.log(lines(criteriaBox('T-1', cs, true)));
clicks['crit-T-1-2']();
console.log(lines(criteriaBox('T-1', cs, true)));
console.log(lines(criteriaBox('D-1', cs, true)));
console.log(lines(criteriaBox('T-1', cs, false)));
console.log([draws, criteriaBox('T-1', [], true), criteriaBox('T-1', undefined, true), metWords(cs), metWords([{ text: 'a' }]) === '', metWords(undefined) === ''].join('|'));
`
	out := strings.Split(node(t, js), "\n")
	if len(out) != 5 {
		t.Fatalf("got %d lines: %q", len(out), out)
	}
	for _, want := range []string{
		`<span aria-hidden="true">●</span><span class="sr">Met: </span>`,
		`<span aria-hidden="true">○</span><span class="sr">Not met: </span>`,
		`<span aria-hidden="true">?</span><span class="sr">Could not verify: </span>`,
		`title="seen in the diff" aria-expanded="false"`, `title="as before" aria-expanded="false"`,
		"a.txt exists", "the readme names it", "the tests pass",
	} {
		if !strings.Contains(out[0], want) {
			t.Errorf("the list lacks %s:\n%s", want, out[0])
		}
	}
	if strings.Contains(out[0], "<p>") || strings.Count(out[0], "<button") != 2 {
		t.Errorf("a reason shows unopened, or a line without one has a button:\n%s", out[0])
	}
	if !strings.Contains(out[1], `aria-expanded="true"`) || !strings.Contains(out[1], "<p>as before</p>") || strings.Contains(out[1], "<p>seen") {
		t.Errorf("the opened line does not show its reason:\n%s", out[1])
	}
	if strings.Contains(out[2], "<p>") {
		t.Errorf("a line opened in the task opened on the card too:\n%s", out[2])
	}
	for _, not := range []string{"●", "○", "?", "Met", "Not met", "verify", "title=", "<button"} {
		if strings.Contains(out[3], not) {
			t.Errorf("a running task shows %q:\n%s", not, out[3])
		}
	}
	if !strings.Contains(out[3], "the tests pass") {
		t.Errorf("a running task lacks its criteria:\n%s", out[3])
	}
	if out[4] != "1|||Met 1 of 3|true|true" {
		t.Errorf("no criteria, or the count: %q", out[4])
	}
}

func TestCriteriaTextIsNeverHTML(t *testing.T) {
	src := pageScript(t)
	js := criteriaJS(t, src) + `
const S = { critOpen: { 'crit-T-1-1': true } };
console.log(String(criteriaBox('T-1', [{ text: '<img src=x onerror=alert(1)>', mark: 'met', why: '"><script>x</script>' }], true)));
`
	out := node(t, js)
	if !strings.Contains(out, "&lt;img src=x onerror=alert(1)>") || !strings.Contains(out, "<p>&quot;>&lt;script>x&lt;/script></p>") || !strings.Contains(out, `title="&quot;>&lt;script>`) {
		t.Errorf("the text did not come through as text:\n%s", out)
	}
	if strings.Contains(out, "<img") || strings.Contains(out, "<script") {
		t.Errorf("markup got through:\n%s", out)
	}
	if body := fn(t, src, "criteriaBox"); strings.Contains(body, "innerHTML") || strings.Contains(body, "md(") {
		t.Error("criteria do not go in as plain text")
	}
}

// The list stands under the request, without marks until the run is judged;
// the merge card repeats it and says the count in its headline.
func TestTheTaskAndItsMergeCardShowTheCriteria(t *testing.T) {
	src := pageScript(t)
	js := criteriaJS(t, src) + fn(t, src, "centrePane") + fn(t, src, "decHead") + `
const lead = { name: 'lead', lead: true, displayName: 'Lead', copies: [] };
const S = { m: 'lead', critOpen: {}, items: {}, otherText: '', fac: { items: [] } };
function curOpenId() { return 'T-1'; } function members() { return [lead]; }
function slOf() { return ['Building', '', '']; } function memberLook() { return { color: '', tint: '' }; }
function blockColor() { return ''; } function blockTo() { return ''; } function nameOf(x) { return x; } function originText() { return ''; }
function canEditTask() { return false; } function canRenameTask() { return false; } function lineMoves() { return {}; } function stateButton() { return ''; }
function doneForGood() { return false; } function editForm() { return ''; } function checkBox() { return null; } function filesBox() { return null; }
function linkify(x) { return x; } function md(x) { return x; } function fileRow() { return ''; }
const cs = ` + judgedThree + `;
const show = (step, criteria, decisions) => {
  S.items['T-1'] = { id: 'T-1', kind: 'conversation', member: 'lead', title: 'x', state: 'open', run: { step, criteria }, blocks: [{ who: 'you', text: 'THE REQUEST' }, { who: 'builder', text: 'THE BUILD' }], decisions };
  return String(centrePane(lead, { color: '' })).replace(/\n/g, ' ');
};
const card = (kind, criteria) => [{ id: 'D-1', kind, question: 'Merge it?', evidence: [], criteria }];
console.log([show('work', cs), show('merge', cs, card('merge', cs)), show('work', undefined, card('merge')), show('done', cs), show('work', cs, card('ask', cs))].join('\n'));
`
	out := strings.Split(node(t, js), "\n")
	if len(out) != 5 {
		t.Fatalf("got %d lines", len(out))
	}
	running, merging, none, done, ask := out[0], out[1], out[2], out[3], out[4]
	req, list, build := strings.Index(running, "THE REQUEST"), strings.Index(running, `aria-label="Criteria"`), strings.Index(running, "THE BUILD")
	if req < 0 || list < req || build < list {
		t.Errorf("the list is not under the request: %d %d %d", req, list, build)
	}
	if strings.Contains(running, "●") || strings.Contains(running, "Met") {
		t.Errorf("a running task shows marks:\n%s", running)
	}
	if n := strings.Count(merging, `aria-label="Criteria"`); n != 2 || !strings.Contains(merging, "Merge it? Met 1 of 3</h2>") || !strings.Contains(merging, `id="crit-T-1-1"`) || !strings.Contains(merging, `id="crit-D-1-1"`) {
		t.Errorf("the card lacks the list or the count (%d lists):\n%s", n, merging)
	}
	if strings.Contains(none, "Criteria") || !strings.Contains(none, "Merge it?</h2>") {
		t.Errorf("a task with no criteria shows some:\n%s", none)
	}
	if !strings.Contains(done, "●") || !strings.Contains(done, "○") || !strings.Contains(done, "Could not verify") {
		t.Errorf("a finished task lacks its marks:\n%s", done)
	}
	if strings.Contains(ask, "Met 1") || strings.Count(ask, `aria-label="Criteria"`) != 1 {
		t.Errorf("a card that is no merge card shows the criteria:\n%s", ask)
	}
}

// Results has a column for each; a task from before T-140 has empty cells,
// a new one without criteria only its count.
func TestResultsShowCriteriaAndSendBacks(t *testing.T) {
	src := pageScript(t)
	js := escJS + fn(t, src, "shortModel") + fn(t, src, "money") + fn(t, src, "dur") + fn(t, src, "stat") + fn(t, src, "moreLabel") + fn(t, src, "resCols") + fn(t, src, "setResults") + `
let width = 1440;
const matchMedia = (q) => ({ matches: width <= +/max-width: (\d+)px/.exec(q)[1] });
const res = (more) => Object.assign({ seconds: 5, cost: 0, check: 'none', merged: true }, more);
const S = { fid: 'f', resOpen: { 'T-1': true, 'T-3': true }, results: { fid: 'f', total: 3, totals: { tasks: 3 }, rows: [
  { id: 'T-3', title: 'new', result: res({ criteria: '2/3', sentBack: 1 }) }, { id: 'T-2', title: 'none set', result: res({ sentBack: 0 }) }, { id: 'T-1', title: 'old', result: res() }] } };
console.log(String(setResults()));
console.log([1440, 1040, 760].map((w) => { width = w; return /colspan="(\d)"/.exec(String(setResults()))[1]; }).join(' '));
`
	out, spans, _ := strings.Cut(node(t, js), "\n")
	if spans != "8 6 4" {
		t.Errorf("an opened row spans %s columns, want 8 6 4", spans)
	}
	if !strings.Contains(out, `<th class="rs-crit">Criteria met</th><th class="rs-crit">Sent back</th>`) || strings.Count(out, `colspan="8"`) != 2 {
		t.Errorf("the columns are not there:\n%s", out)
	}
	cells := regexp.MustCompile(`none</span></td><td class="mono ellip rs-crit">([^<]*)</td><td class="mono ellip rs-crit">([^<]*)</td>`).FindAllStringSubmatch(out, -1)
	var got []string
	for _, c := range cells {
		got = append(got, c[1]+","+c[2])
	}
	if strings.Join(got, "|") != "2/3,1|,0|," {
		t.Errorf("cells %q", got)
	}
	if strings.Count(out, "Criteria met 2/3 · Sent back 1") != 1 || strings.Count(out, "Sent back ") != 1 {
		t.Errorf("the opened rows:\n%s", out)
	}
}
