package web

import (
	"strings"
	"testing"
)

// A chat says who speaks once, folds finished steps in a row into one line
// with their number and names, and leaves a step that failed or still runs
// in sight.
func TestAChatFoldsItsFinishedSteps(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "feedRows") + fn(t, src, "stepsBox") + `
const feedEntry = (e) => h('div', { class: 'entry' }, e.k + ':' + (e.tool || e.text));
const mem = { name: 'builder', displayName: 'Builder', copies: [{ name: 'builder-2', displayName: 'Builder-2' }] }, lk = { color: 'c' };
const step = (tool, o) => Object.assign({ k: 'tool', tool, done: true }, o);
const see = (list) => feedRows(list, mem, lk).map((n) => { const d = all(n, (x) => x.tag === 'details')[0], by = all(n, (x) => x.props.class === 'by')[0];
  return (by ? '[' + text(by) + '] ' : '') + (d ? text(d.kids[0]) + ' {' + d.kids[1].kids.length + '}' : text(all(n, (x) => x.props.class === 'entry')[0])); }).join(' / ');
console.log(see([{ k: 'you', text: 'go' }, step('read'), step('bash'), step('bash'), { k: 'said', text: 'done' }]));
console.log(see([step('read'), step('bash', { bad: true }), step('bash', { done: false })]));
console.log(see([step('read'), step('read', { copy: 'builder-2' }), step('edit', { copy: 'builder-2' })]));
`
	want := strings.Join([]string{
		"you:go / [Builder] 3 stepsbash 2, read {3} / said:done",
		"[Builder] tool:read / tool:bash / tool:bash",
		"[Builder] tool:read / [Builder-2] 2 stepsread, edit {2}",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The open task says who worked on it and for how long: one line for each
// member, its stages and time added up, the copy's name when it was one
// copy, and a button that opens what the member wrote.
func TestATaskSaysWhoWorkedOnIt(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "workBox") + `
const opened = [];
const openItem = (m, id) => opened.push(m + ' ' + id), nameOf = (n) => n;
const members = () => [{ name: 'builder', displayName: 'Builder', copies: [{ name: 'builder-1', displayName: 'Builder-1' }] }, { name: 'reviewer', displayName: 'Reviewer', copies: [] }];
const S = { fac: { items: [{ id: 'R-2', parent: 'T-1', member: 'reviewer', state: 'open', title: 'Look' }, { id: 'S-1', parent: 'T-1', member: 'builder', state: 'done', title: 'Build' }, { id: 'S-9', parent: 'T-9', member: 'builder', state: 'done' }] } };
const it = { id: 'T-1', run: { log: [{ stage: 'build', member: 'builder', copy: 'builder-1', seconds: 200 }, { stage: 'fix', member: 'builder', copy: 'builder-1', seconds: 100 }, { stage: 'lead check', member: 'lead', seconds: 7300 }] } };
const box = workBox(it);
console.log(box.kids.map((r) => r.kids.map(text).filter(Boolean).join('|')).join('\n'));
all(box, (n) => n.tag === 'button').forEach((b) => b.props.onclick()); console.log(opened.join(', '));
console.log(workBox({ id: 'T-5' }));
`
	want := strings.Join([]string{
		"Builder-1|build, fix|5 min|Open S-1",
		"lead|lead check|2.0 h",
		"reviewer|at work|Open R-2",
		"builder S-1, reviewer R-2",
		"null",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Live shows the last steps of the copy on the open task; with no such
// copy, of one that works, but not of the member whose chat is open. A
// member's words and a tool's go in as text.
func TestLiveShowsTheCopyOnTheOpenTask(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "liveSeat") + fn(t, src, "liveBox") + `
let open = 'T-2'; const picked = [];
const curOpenId = () => open, memberLook = () => ({ color: 'c' }), tokensText = (n) => n / 1000 + 'k', pickMember = (m, c) => picked.push(m + ':' + c);
const copy = (n, task) => ({ name: n, displayName: n.toUpperCase(), status: 'working', statusText: 'Working on ' + task, task });
const members = () => [
  { name: 'builder', context: { tokens: 1000, window: 200000 }, copies: [copy('b-1', 'T-1'), copy('b-2', 'T-2')] },
  { name: 'reviewer', context: { tokens: 4000, window: 200000 }, copies: [copy('r-1', 'T-3')] }];
const S = { mode: 'tasks', m: 'lead', feeds: { builder: [{ k: 'tool', tool: 'read', text: 'a.go', copy: 'b-1', done: true }, { k: 'tool', tool: 'bash', text: 'go test', copy: 'b-2' }, { k: 'you', text: 'hi' }] } };
const see = () => { const b = liveBox(); return b ? text(b) : 'none'; };
console.log(see());
all(liveBox(), (n) => n.tag === 'button')[0].props.onclick(); console.log(picked.join());
open = 'T-9'; console.log(see());
S.mode = 'chat'; S.m = 'builder'; console.log(see());
members()[1].copies = []; S.m = 'reviewer'; console.log(liveSeat().copy.name);
`
	want := strings.Join([]string{
		"Live · B-2● bash go testOpen B-2's chat",
		"builder:b-2",
		"Live · B-1read a.goOpen B-1's chat",
		"Live · R-14k / 200kWorking on T-3Open R-1's chat",
		"b-1",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The bar beside today's spend fills with the day's limit and turns to the
// colour of what waits on the owner from 80 percent; with no limit the
// header says "today" in its place.
func TestTheSpendBarFillsWithTheDaysLimit(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "spendBar") + `
const w = (a, b) => { const n = spendBar(a, b); return n.kids[0].props ? n.kids[0].props.style : text(n); };
console.log([w(5, 20), w(16, 20), w(40, 20), w(0, 20), w(3, 0)].join(' | '));
`
	want := "width: 25% | width: 80%; background: var(--you) | width: 100%; background: var(--you) | width: 0% | today"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// "Show on the Board" opens the Board with the task's lane unfolded and its
// card marked; a search that would hide the card is cleared.
func TestShowOnTheBoardFindsTheCard(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "showOnBoard") + fn(t, src, "jumpKeeps") + fn(t, src, "jumpHit") + fn(t, src, "jumpClear") + `
const document = { getElementById: () => null };
const S = { boardUnfold: {}, jump: 'plum' }; let mode = '';
function setMode(m) { mode = m; }
showOnBoard({ id: 'T-4', lane: 'backlog' });
console.log(mode, S.boardFound, S.findNext, JSON.stringify(S.boardUnfold), '[' + S.jump + ']');
`
	if got := node(t, js); got != `board T-4 T-4 {"backlog":true} []` {
		t.Fatalf("got %s", got)
	}
}

// The team column ends with what was merged today; a team without git merges
// nothing, so it counts what was done.
func TestTheTeamColumnCountsTheDaysTasks(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "teamPane") + fn(t, src, "doneToday") + `
const now = new Date().toISOString(), old = '2020-01-01T10:00:00Z';
const S = { mode: 'tasks', fac: {} }, members = () => [], lead = () => 'lead', liveBox = () => null, seatParts = () => null, seatRow = () => null, openSettings = () => {};
let items = [];
const itemsOf = () => items;
const foot = (git, list) => { S.fac.git = git; items = list; return text(all(teamPane({ lead: true }), (n) => n.props.class === 'tm-foot')[0]); };
console.log(foot(true, [{ state: 'done', ended: 'merged', updated: now }, { state: 'done', ended: 'merged', updated: old }, { state: 'done', ended: 'closed', updated: now }]),
  foot(false, [{ state: 'done', updated: now }, { state: 'done', updated: now }, { state: 'done', ended: 'closed', updated: now }, { state: 'open', updated: now }]));
`
	if got, want := node(t, js), "Merged today1 Done today2"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
