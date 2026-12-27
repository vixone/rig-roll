package web

import "testing"

// paneStubs stand in for what the task pane asks the rest of the page. It goes
// first in a script: a function declared after it wins.
const paneStubs = `
const LEAD = { name: 'lead', lead: true, displayName: 'Lead', copies: [] }, lead = () => 'lead';
const S = { m: 'lead', critOpen: {}, items: {}, otherText: '', fac: { items: [] } };
function curOpenId() { return 'T-1'; } function members() { return [LEAD]; }
function slOf() { return ['Open', '', '']; } function memberLook() { return { color: '', tint: '' }; }
function blockColor() { return ''; } function blockTo() { return ''; } function nameOf(x) { return x; }
function canEditTask() { return false; } function canRenameTask() { return false; } function lineMoves() { return {}; } function stateButton() { return ''; }
function criteriaBox() { return null; } function metWords() { return ''; }
function doneForGood() { return false; } function linkify(x) { return x; } function md(x) { return x; }
`

// paneJS is the task's own page with the parts it is made of: its buttons
// and menu, who worked on it, and the card.
func paneJS(t *testing.T, src string) string {
	t.Helper()
	js := ""
	for _, name := range []string{"centrePane", "blockEntry", "taskActs", "workBox", "decisionCard", "cardQuestion", "cardWords", "atTime", "ageSpan", "ageText", "seatOf", "menuBox", "moreButton", "lineTag", "theLead", "facPath", "browserZone"} {
		js += fn(t, src, name)
	}
	return js
}

// A task the Lead kept in the Backlog shows the reason under its title, as
// text; out of the Backlog, or not judged, it shows none.
func TestAKeptTaskShowsItsReason(t *testing.T) {
	src := pageScript(t)
	js := paneStubs + treeJS + paneJS(t, src) + `
function slOf() { return ['Backlog', '', '']; } function canEditTask() { return true; }
const show = (lane, kept) => {
  S.items['T-1'] = { id: 'T-1', kind: 'conversation', member: 'lead', title: 'x', state: 'open', lane, kept, run: { step: 'start' }, blocks: [] };
  return all(centrePane(LEAD, { color: '' }), (n) => n.props.id === 'kept-why').map(text).join() || '-';
};
const why = { at: '', why: 'no <b>design</b> yet' };
console.log([show('backlog', why), show('waiting', why), show('backlog', undefined)].join('\n'));
`
	want := "Kept in the Backlog: no <b>design</b> yet\n-\n-"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Its board card says the same.
func TestAKeptTasksCardShowsItsReason(t *testing.T) {
	js := boardJS(t) + `
const c = boardCard({ id: 'T-4', title: 'Later', lane: 'backlog', owner: 'You or the Lead', why: 'Kept in the Backlog: no design yet', mayGo: [] }, NOW);
console.log(all(c, (n) => n.props.class === 'bwhy').map(text).join());
`
	if got := node(t, js); got != "Kept in the Backlog: no design yet" {
		t.Fatalf("got %s", got)
	}
}
