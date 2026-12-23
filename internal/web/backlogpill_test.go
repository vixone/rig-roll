package web

import (
	"strings"
	"testing"
)

// listJS draws the task list with its real filter. pills(pane) lists the
// pills, the pressed one in brackets; rows(pane) the tasks, count(pane) the
// number at the top, empty(pane) the line of an empty list.
func listJS(t *testing.T, src string) string {
	js := wrapJS
	for _, f := range []string{"listFilter", "shownItems", "lineOrder", "lineTag", "listPane"} {
		js += fn(t, src, f)
	}
	return js + `
const S = { m: 'lead', filter: 'all', fac: null };
const curOpenId = () => '', newConversation = () => {}, pickItem = () => {}, render = () => {}, lead = () => 'lead';
const slOf = (it) => [it.state === 'waiting' ? 'Waiting on you' : 'Open', '#fff', '#000'];
const lists = {
  lead: [
    { id: 'T-1', state: 'open', phase: 'backlog' }, { id: 'T-2', state: 'open', phase: 'running' }, { id: 'T-3', state: 'waiting', phase: 'owner' },
    { id: 'T-4', state: 'done', phase: 'done' }, { id: 'T-5', state: 'open', phase: 'backlog' }, { id: 'T-6', state: 'open', phase: 'stopped' },
  ],
  builder: [{ id: 'S-1', state: 'open' }, { id: 'S-2', state: 'done' }],
};
const itemsOf = (m) => lists[m];
const draw = () => listPane({ lead: S.m === 'lead', displayName: S.m === 'lead' ? 'Lead' : 'Builder' }, { color: '#fff', list: 'Tasks' });
const all = (n, pred, out = []) => { if (n && typeof n === 'object') { if (pred(n)) out.push(n); n.kids.forEach((k) => all(k, pred, out)); } return out; };
const pillNodes = (p) => all(p, (n) => n.tag === 'button' && /border-radius: 999px/.test(style(n)));
const pills = (p) => pillNodes(p).map((n) => n.attrs['aria-pressed'] === 'true' ? '[' + n.kids[0] + ']' : n.kids[0]).join(' ');
const rows = (p) => all(p, (n) => n.attrs['data-item']).map((n) => n.attrs['data-item']).join(' ');
const count = (p) => find(p, (n) => n.tag === 'aside').kids[0].kids[0].kids[1].kids[0];
const empty = (p) => all(p, (n) => n.tag === 'p').map((n) => n.kids[0]).join('|');
const press = (label) => { pillNodes(draw()).find((n) => n.kids[0] === label).attrs.onclick(); return draw(); };
`
}

// The Lead's list has a Backlog pill (T-163): it shows the Backlog's tasks
// and nothing else, and the number at the top counts them. The other pills
// show what they did before; Open leaves the Backlog out.
func TestTheLeadsListHasABacklogPill(t *testing.T) {
	js := listJS(t, pageScript(t)) + `
for (const l of ['All', 'Open', 'Waiting', 'Backlog', 'Done']) { const p = press(l); console.log(pills(p) + ': ' + rows(p) + ' = ' + count(p)); }
`
	want := strings.Join([]string{
		"[All] Open Waiting Backlog Done: T-3 T-1 T-2 T-4 T-5 T-6 = 6",
		"All [Open] Waiting Backlog Done: T-2 T-6 = 2",
		"All Open [Waiting] Backlog Done: T-3 = 1",
		"All Open Waiting [Backlog] Done: T-1 T-5 = 2",
		"All Open Waiting Backlog [Done]: T-4 = 1",
	}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Only the Lead's list holds Backlog tasks, so no other member has the pill.
// A Backlog filter left on from the Lead's list shows a member's whole list.
func TestAMembersListHasNoBacklogPill(t *testing.T) {
	js := listJS(t, pageScript(t)) + `
press('Backlog'); S.m = 'builder';
const p = draw(); console.log(pills(p) + ': ' + rows(p) + ' = ' + count(p));
`
	if got := node(t, js); got != "[All] Open Waiting Done: S-1 S-2 = 2" {
		t.Errorf("got %q", got)
	}
}

// An empty Backlog says so in its own words; the other pills keep theirs.
func TestAnEmptyBacklogSaysSo(t *testing.T) {
	js := listJS(t, pageScript(t)) + `
lists.lead = [];
console.log(empty(press('Backlog'))); console.log(empty(press('Open')));
`
	want := "Nothing in the Backlog. Tick “Later (Backlog)” on a new task to keep it for later.\n" +
		"Nothing here yet. Ask Lead for something in the box in the middle."
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
