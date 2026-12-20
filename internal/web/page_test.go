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
const S = { hub: { waiting: [{ factory: 'a', factoryName: 'A', decision: 'D-1', item: 'C-1', question: 'Merge?' }] } };
` + fn(t, src, "pref") + fn(t, src, "setPref") + `
const seenCards = new Set(); let cardsKnown = false;
` + fn(t, src, "notifyWaiting") + `
notifyWaiting();               // the cards already there when the page opens
S.hub.waiting.push({ factory: 'b', factoryName: 'B', decision: 'D-4', item: 'C-2', question: 'Build it?' });
notifyWaiting(); notifyWaiting(); // a new card, seen twice
setPref('notify', false);
S.hub.waiting.push({ factory: 'b', factoryName: 'B', decision: 'D-5', item: 'C-3', question: 'Again?' });
notifyWaiting();               // turned off
console.log(JSON.stringify(shown));
`
	if got := node(t, js); got != `["B is waiting on you | C-2: Build it?"]` {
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
