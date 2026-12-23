package web

import (
	"strings"
	"testing"
)

// A task's tag says who works on it now (T-174): the page draws what the
// server says.

// atTagJS is slOf with its words, at a fixed time.
func atTagJS(t *testing.T, src string) string {
	line := func(start string) string {
		return start + strings.SplitN(strings.SplitN(src, "\n"+start, 2)[1], "\n", 2)[0] + "\n"
	}
	return line("const SL = ") + line("const ENDED = ") + fn(t, src, "slOf") + fn(t, src, "workTag") + fn(t, src, "checkMin") + fn(t, src, "checkBeside") + `
let NOW = Date.parse('2026-12-23T12:00:00Z');
Date.now = () => NOW;
const ago = (sec) => new Date(NOW - sec * 1000).toISOString();
const check = (sec, more) => Object.assign({ kind: 'check', since: ago(sec) }, more);
const copy = { kind: 'member', name: 'Builder-2', stage: 'build' };
`
}

func TestATasksTagSaysWhoIsAtWork(t *testing.T) {
	src := pageScript(t)
	js := atTagJS(t, src) + `
const open = (atWork) => ({ id: 'T-1', state: 'open', atWork });
const cases = [
  { kind: 'check' }, check(0), check(59), check(60), check(150),
  { kind: 'member', name: 'Builder', stage: 'build' }, copy, { kind: 'member', name: 'Builder' },
  { kind: 'lead', name: 'Lead' }, { kind: 'merge' }, null,
];
console.log(cases.map((a) => slOf(open(a))[0]).join(', '));
console.log(cases.every((a) => slOf(open(a))[1] === SL.open[1] && slOf(open(a))[2] === SL.open[2]));
// The same check, later.
const it = open(check(0));
console.log([0, 61, 125].map((s) => { NOW = Date.parse('2026-12-23T12:00:00Z') + s * 1000; return slOf(it)[0]; }).join(', '));
`
	want := "Checking, Checking, Checking, Checking · 1 min, Checking · 2 min, Builder · build, Builder-2 · build, Builder, Lead, Merging, Open\n" +
		"true\n" +
		"Checking, Checking · 1 min, Checking · 2 min"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// What waits on the owner or the Lead, what nothing runs and what ended
// say so first; only a check run again by hand goes before the waiting tag,
// and it moves no task in the list.
func TestWhatATaskWaitsForComesBeforeWhoWorks(t *testing.T) {
	src := pageScript(t)
	js := atTagJS(t, src) + fn(t, src, "lineOrder") + `
const cases = [
  { state: 'waiting', atWork: copy }, { state: 'waiting', wait: 'lead', atWork: copy },
  { state: 'open', stuck: true, atWork: copy }, { state: 'open', phase: 'backlog', atWork: copy },
  { state: 'done', ended: 'merged', atWork: copy }, { state: 'done', ended: 'closed', atWork: copy }, { state: 'done', atWork: copy },
  { state: 'waiting', atWork: check(120, { over: true }) }, { state: 'waiting', wait: 'lead', atWork: check(0, { over: true }) },
];
console.log(cases.map((c) => slOf(c)[0]).join(', '));
const items = [{ id: 'T-3', state: 'open', atWork: copy }, { id: 'T-2', state: 'waiting', atWork: check(120, { over: true }) }, { id: 'T-1', state: 'open' }];
console.log(lineOrder(items).map((i) => i.id + ' ' + slOf(i)[0]).join(', '));
`
	want := "Waiting on you, Waiting on the Lead, Not in line, Backlog, Merged, Closed, Done, Checking · 2 min, Checking\n" +
		"T-2 Checking · 2 min, T-3 Builder-2 · build, T-1 Open"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The list and the open task draw the list's line, so they name the same
// one; the pills hold the same tasks; a long tag is cut and the id stays.
func TestTheListAndTheOpenTaskShowWhoIsAtWork(t *testing.T) {
	src := pageScript(t)
	js := listJS(t, src) + `
slOf = (it) => [it.atWork ? workTag(it.atWork) : 'Open', '#fff', '#000'];
` + fn(t, src, "workTag") + `
lists.lead = [{ id: 'T-2', state: 'open', atWork: { kind: 'member', name: 'Builder-2', stage: 'build' } }, { id: 'T-1', state: 'open' }];
const pane = press('Open');
console.log(pills(pane) + ': ' + rows(pane));
const row = all(pane, (n) => n.attrs['data-item'] === 'T-2')[0].kids[0];
console.log(row.kids.map((k) => k.kids[0] + (/flex: none/.test(style(k)) ? ' stays' : '') +
  (/min-width: 0/.test(style(k)) && /\bellip\b/.test(k.attrs.class || '') ? ' cut, title ' + k.attrs.title : '')).join(' | '));
`
	js = strings.Replace(js, "const slOf = ", "let slOf = ", 1)
	want := "[Open] All Waiting Backlog Done: T-2 T-1\n" +
		"T-2 stays | Builder-2 · build cut, title Builder-2 · build"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// On a narrow window the pane itself must not grow to the long tag.
	if !strings.Contains(fn(t, src, "listPane"), "max-width: 320px; min-width: 0;") {
		t.Error("the list pane can grow past the window")
	}
	centre := fn(t, src, "centrePane")
	for _, s := range []string{"sl = slOf(line || it)", "class: 'work-tag ellip', title: sl[0]"} {
		if !strings.Contains(centre, s) {
			t.Errorf("the open task lacks %q", s)
		}
	}
}

// A check's minutes go up on the open page: it draws again while a listed
// task's check runs, and only then.
func TestAChecksMinutesGoUpWithoutAReload(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "tickChecks") + `
let drawn = 0;
const render = () => drawn++, S = { view: 'factory', fac: { items: [{ atWork: { kind: 'member' } }, {}] } };
tickChecks(); const idle = drawn;
S.fac.items.push({ atWork: { kind: 'check', since: '2026-12-23T12:00:00Z' } });
tickChecks(); const running = drawn;
S.view = 'home'; tickChecks();
console.log(idle, running, drawn);
`
	if got := node(t, js); got != "0 1 1" {
		t.Errorf("got %q", got)
	}
	if !strings.Contains(src, "setInterval(tickChecks, ") {
		t.Error("nothing ticks")
	}
}
