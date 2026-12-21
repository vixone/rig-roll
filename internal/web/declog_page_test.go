package web

import (
	"strings"
	"testing"
)

// logPageJS runs the Decisions log page against a fake server holding 200
// entries: E-1 oldest, E-200 newest, every tenth about scaling, E-5
// replaced by E-6, and E-200's text an attempt at HTML.
func logPageJS(t *testing.T, steps string) string {
	t.Helper()
	src := pageScript(t)
	js := tagJS + fn(t, src, "card") + fn(t, src, "moreLabel") + fn(t, src, "loadLog") + fn(t, src, "logSearch") + fn(t, src, "logDay") + fn(t, src, "logEntry") + fn(t, src, "addLog") + fn(t, src, "logForm") + fn(t, src, "setLog") + `
const calls = [];
const all = [];
for (let i = 1; i <= 200; i++) all.push({ id: 'E-' + i, kind: i % 2 ? 'decision' : 'finding', at: '2026-12-' + String(1 + Math.floor(i / 10)).padStart(2, '0') + 'T10:00:00Z', title: i === 200 ? '<img src=x onerror=alert(1)>' : 'Entry ' + i + (i % 10 === 0 ? ' about scaling' : ''), why: 'why ' + i, by: 'lead' });
all[4].replacedBy = 'E-6'; all[5].replaces = 'E-5';
function api(m, p) {
  calls.push(p);
  const u = new URL('http://x' + p), q = (u.searchParams.get('q') || '').toLowerCase(), limit = +u.searchParams.get('limit');
  const hits = all.filter((e) => !q || (e.title + ' ' + e.why).toLowerCase().includes(q)).reverse();
  return Promise.resolve({ entries: hits.slice(0, limit), total: hits.length, all: all.length });
}
function render() {} function toast() {} function soon(k, f) { f(); }
const S = { fid: 'f', log: null, logQ: '' };
const count = (out) => (out.match(/<span>E-\d+<\/span>/g) || []).length;
const ids = (out) => (out.match(/<span>E-\d+<\/span>/g) || []).map((x) => x.replace(/<\/?span>/g, '')).join(' ');
const tick = () => new Promise((r) => setTimeout(r, 0));
(async () => {
` + steps + `
})();
`
	return node(t, js)
}

func TestTheDecisionsLogPage(t *testing.T) {
	got := logPageJS(t, `
console.log(setLog());          // asks for the first 20
await tick();
let out = setLog();
console.log(count(out) + ' | ' + ids(out).split(' ').slice(0, 3).join(' '));
console.log(out.includes('Show 20 more (180 left)') + ' ' + out.includes('200 entries'));
await loadLog(40); out = setLog();
console.log(count(out) + ' | ' + out.includes('Show 20 more (160 left)'));
await logSearch('scaling'); out = setLog();
console.log(count(out) + ' | ' + ids(out).split(' ').slice(0, 2).join(' ') + ' | ' + out.includes('19 of 200 entries match') + ' ' + out.includes('Show the last'));
await logSearch('nothing like it'); out = setLog();
console.log(count(out) + ' | ' + out.includes('No entry matches “nothing like it”.'));
await logSearch(''); await loadLog(200); out = setLog();
console.log(out.includes('Replaced by E-6') + ' ' + out.includes('Replaces E-5') + ' ' + count(out));
console.log(out.includes('<img') + ' ' + out.includes('&lt;img') + ' ' + out.includes('<div><img src=x onerror=alert(1)></div>'));
console.log(calls.join(' '));
`)
	lines := strings.Split(got, "\n")
	if len(lines) < 9 {
		t.Fatalf("got:\n%s", got)
	}
	if lines[0] != "<p>Loading…</p>" {
		t.Errorf("first draw: %s", lines[0])
	}
	if lines[1] != "20 | E-200 E-199 E-198" {
		t.Errorf("the first 20, newest first: %s", lines[1])
	}
	if lines[2] != "true true" {
		t.Errorf("show more and count: %s", lines[2])
	}
	if lines[3] != "40 | true" {
		t.Errorf("after show more: %s", lines[3])
	}
	if lines[4] != "19 | E-190 E-180 | true false" {
		t.Errorf("a search narrows the list: %s", lines[4])
	}
	if lines[5] != "0 | true" {
		t.Errorf("no match: %s", lines[5])
	}
	if lines[6] != "true true 200" {
		t.Errorf("a replaced entry is marked: %s", lines[6])
	}
	if lines[8] != "/api/f/f/log?limit=20&q= /api/f/f/log?limit=40&q= /api/f/f/log?limit=20&q=scaling /api/f/f/log?limit=20&q=nothing%20like%20it /api/f/f/log?limit=20&q= /api/f/f/log?limit=200&q=" {
		t.Errorf("calls: %s", lines[8])
	}
	// The h() stub prints text as given; the page's real h() makes text
	// nodes, so the check is that the title goes in as a child, not as HTML.
	src := pageScript(t)
	for _, want := range []string{"}, e.title),", "}, e.why)", "overflow-wrap: anywhere", "['log', 'Decisions log']", "case 'log': return { body: setLog() };"} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

func TestAnEmptyDecisionsLogSaysSo(t *testing.T) {
	got := logPageJS(t, `
all.length = 0;
setLog(); await tick();
const out = setLog();
console.log(out.includes('Nothing is in the log yet.') + ' ' + out.includes('Add an entry') + ' ' + out.includes('Show'));
S.logAdd = { kind: 'finding' };
const form = setLog();
console.log(form.includes('id="log-title"') + ' ' + form.includes('id="log-why"') + ' ' + form.includes('value="finding" selected="true"') + ' ' + form.includes('>Add an entry<'));
`)
	if got != "true true false\ntrue true true false" {
		t.Fatalf("got:\n%s", got)
	}
}
