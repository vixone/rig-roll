package web

import (
	"strings"
	"testing"
)

// waitsJS is the board's code with helpers that read a card's checklist.
func waitsJS(t *testing.T) string {
	return boardJS(t) + `
const card = (x) => boardCard({ id: 'T-3', title: 'Waits', lane: 'blocked', owner: 'rig-roll', mayGo: [], ...x }, NOW);
const list = (v) => all(v, (n) => n.props.class === 'waits').map((w) => w.kids.map((k) => k.tag === 'ul'
  ? k.kids.map((li) => (li.props.class ? li.props.class + ':' : '') + li.kids.filter((x) => x.tag).map(text).join(' ')).join(', ')
  : text(k)).join(' | ')).join() || '-';
const why = (v) => all(v, (n) => n.props.class === 'bwhy').map(text).join() || '-';
const numbers = (v) => all(all(v, (n) => n.props.class === 'waits')[0], (n) => n.tag === 'button');
`
}

// A card that waits has one checklist in place of the pills: the open tasks
// first with their lane, then the merged ones; a lost one says what to do.
func TestABoardCardHasAChecklistOfWhatItWaitsFor(t *testing.T) {
	js := waitsJS(t) + `
let c = card({ why: 'Blocked: it needs T-2 merged first.', needs: [{ id: 'T-1', place: 'Done', met: true }, { id: 'T-2', place: 'Building' }] });
console.log(list(c) + ' | ' + why(c) + ' | ' + text(c).includes('Needs'));
console.log(list(card({ needs: [{ id: 'T-2', place: 'Stopped', lost: true }] })));
console.log(list(card({ needs: [{ id: 'T-2', place: 'Done, not merged', lost: true }, { id: 'T-4', place: 'gone', lost: true }] })));
c = card({ why: 'Queued.', needs: [{ id: 'T-1', place: 'Done', met: true }] });
console.log(list(c) + ' | ' + why(c));
S.fac = { git: false };
console.log(list(card({ needs: [{ id: 'T-1', place: 'Done', met: true }, { id: 'T-2', place: 'Building' }] })));
`
	const lost = " | It will not merge by itself. Reopen it, or change what this task waits for."
	want := "Waits for 1 of 2 | T-2 in Building, met:T-1 merged | - | false\n" +
		"Waits for 1 of 1 | lost:T-2 stopped" + lost + "\n" +
		"Waits for 2 of 2 | lost:T-2 done, not merged, lost:T-4 gone" + lost + "\n" +
		"- | Queued.\n" +
		"Waits for 1 of 2 | T-2 in Building, met:T-1 done"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The task whose merge goes first is in the same checklist, the heading says
// why, and the grey sentence that said so is gone.
func TestAHeldCardListsTheTaskItsMergeWaitsFor(t *testing.T) {
	js := waitsJS(t) + `
let c = card({ lane: 'merging', why: 'T-5 merges first: it clashed and changes the same files.', needs: [{ id: 'T-1', place: 'Done', met: true }], held: { id: 'T-5', place: 'Building', clash: true } });
console.log(list(c) + ' | ' + why(c));
c = card({ lane: 'merging', why: 'Waiting for the merge of T-5 first.', held: { id: 'T-5', place: 'Merging and check' } });
console.log(list(c) + ' | ' + why(c));
console.log(list(card({ needs: [{ id: 'T-5', place: 'Building' }], held: { id: 'T-5', place: 'Building' } })));
`
	want := "Waits for T-5, as both change the same files | T-5 in Building, met:T-1 merged | -\n" +
		"Waits for T-5 to merge first | T-5 in Merging and check | -\n" +
		"Waits for T-5 to merge first | T-5 in Building"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A click on an open task's number marks its card and opens its folded lane,
// without opening the chat of the card clicked on. The number is a button, so
// Enter does the same.
func TestANumberInTheChecklistFindsItsCard(t *testing.T) {
	js := waitsJS(t) + `
const c = card({ needs: [{ id: 'T-9', place: 'Stopped', lost: true }, { id: 'T-99', place: 'gone', lost: true }, { id: 'T-7', place: 'Done', met: true }] });
console.log(numbers(c).map((b) => b.props.type + ' ' + text(b)).join());
numbers(c)[0].props.onclick();
let v = boardView({ name: 'lead' }, {});
console.log([S.boardOpen || '-', byData(v, 'card', 'T-9').props.class, S.findNext].join(' | '));
console.log(find(v, (n) => n.props.id === 'board').props.style.includes('padding-right'));
openBoardChat({ id: 'T-5' });
v = boardView({ name: 'lead' }, {});
console.log([S.boardFound || '-', byData(v, 'card', 'T-9').props.class].join(' | '));
// An open panel leaves room beside it for the card found.
numbers(c)[0].props.onclick();
console.log(find(boardView({ name: 'lead' }, {}), (n) => n.props.id === 'board').props.style.includes('padding-right: 420px'));
// A card older than the ones Done draws is drawn when it is the one found.
const old = [...Array(40).keys()].map((i) => ({ id: 'T-' + (100 + i), title: 'x', lane: 'done', mayGo: [] }));
S.boardFound = 'T-139'; S.boardUnfold.done = true;
const lane = boardLane(boardColumns({ lanes: BOARD.lanes, tasks: old }).find((x) => x.id === 'done'), NOW);
console.log(all(lane, (n) => n.tag === 'article').length + ' ' + !!byData(lane, 'card', 'T-139') + ' ' + text(lane).includes('and 9 older ones'));
`
	want := "button T-9\n- | bcard found | T-9\nfalse\n- | bcard\ntrue\n31 true true"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The task's own view lists every need, merged ones too; a number there opens
// that task.
func TestTheOpenTaskListsEveryNeed(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "centrePane") + fn(t, src, "waitList") + `
const lead_ = { name: 'lead', lead: true, displayName: 'Lead', copies: [] };
const S = { m: 'lead', critOpen: {}, items: {}, otherText: '', fac: { items: [] } };
let opened = [];
function lead() { return 'lead'; } function openItem(m, id) { opened.push(m + ' ' + id); }
function curOpenId() { return 'T-3'; } function members() { return [lead_]; }
function slOf() { return ['Done', '', '']; } function memberLook() { return { color: '', tint: '' }; }
function blockColor() { return ''; } function blockTo() { return ''; } function nameOf(x) { return x; }
function canEditTask() { return false; } function canRenameTask() { return false; } function lineMoves() { return {}; } function stateButton() { return ''; }
function criteriaBox() { return null; } function metWords() { return ''; }
function doneForGood() { return true; } function linkify(x) { return x; } function md(x) { return x; }
S.items['T-3'] = { id: 'T-3', kind: 'conversation', member: 'lead', title: 'x', state: 'done', run: { step: 'done' }, blocks: [] };
const show = (line) => {
  S.fac.items = [{ id: 'T-3', ...line }];
  const w = all(centrePane(lead_, { color: '' }), (n) => n.props.class === 'waits')[0];
  if (!w) return console.log('-');
  console.log(text(w.kids[0]) + ' | ' + all(w, (n) => n.tag === 'li').map(text).join(', '));
  all(w, (n) => n.tag === 'button').forEach((b) => b.props.onclick());
};
show({ needs: [{ id: 'T-1', place: 'Done', met: true }, { id: 'T-2', place: 'gone', lost: true }] });
show({ held: { id: 'T-5', place: 'Building', clash: true } });
show({});
console.log(opened.join());
`
	want := "Waits for 1 of 2 | T-2gone, T-1merged\nWaits for T-5, as both change the same files | T-5in Building\n-\nlead T-1,lead T-5"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A merged task's number is grey like its row, also where it is a button, and a
// found card keeps room beside it for its focus ring.
func TestTheChecklistStylesMergedNumbersAndTheFoundCard(t *testing.T) {
	for _, rule := range []string{".waits .met button{color:inherit}", "scroll-margin:100px 8px 16px"} {
		if !strings.Contains(string(page), rule) {
			t.Errorf("the page lacks %q", rule)
		}
	}
}

// A clash wait names the files that would clash, or, where no trial merge
// could be made, those both tasks change.
func TestAHeldCardNamesTheClashingFiles(t *testing.T) {
	js := waitsJS(t) + `
console.log(list(card({ held: { id: 'T-5', place: 'Building', clash: true, files: 'a.txt, b.txt' } })));
console.log(list(card({ held: { id: 'T-5', place: 'Building', clash: true, files: 'a.txt', shared: true } })));
`
	want := "Waits for T-5, which would clash in a.txt, b.txt | T-5 in Building\n" +
		"Waits for T-5, as both change a.txt | T-5 in Building"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
