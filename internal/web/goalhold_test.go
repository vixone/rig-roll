package web

import "testing"

// A goal's page says why fewer workers are at work than it may have (T-326).

func TestAGoalsPageSaysWhatItsWorkersWaitFor(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "goalBox") + fn(t, src, "goalHolds") + fn(t, src, "goalLine") + fn(t, src, "money") + `
const PIECE_STATES = ` + pieceStates(t, src) + `;
const lead = () => 'lead', opened = [];
function openItem(m, id) { opened.push(m + ' ' + id); } function linkify(x) { return x; }
const piece = (id, state) => ({ key: id, id, title: 'Junk', state });
const box = (hold, pieces) => goalBox({ done: 11, total: 84, spent: 1, cap: 0, pieces: pieces || [], hold }, '');
const line = (hold) => all(box(hold), (n) => n.props.id === 'goal-holds')[0];

// The line stands under "n of m done", in the usual colour.
const v = box({ at: 1, of: 6, waiting: 51, id: 'T-13', title: 'The catalogue of <junk> types.', state: 'checking' });
console.log(v.kids[1].props.id + ' ' + v.kids[1].props.class);
console.log(text(v.kids[1]));
all(v.kids[1], (n) => n.tag === 'button')[0].props.onclick();
console.log(opened.join());
for (const state of ['working', 'checkwait', 'merging', 'trouble', 'asking', 'waiting']) console.log(text(line({ at: 0, of: 1, waiting: 1, id: 'T-2', title: 'Docs', state })));
console.log(text(line({ at: 2, of: 3 })));
console.log(all(box(), (n) => n.props.id === 'goal-holds').length);
for (const li of all(box(null, ['checkwait', 'checking', 'merging'].map((s, i) => piece('T-' + (i + 2), s))), (n) => n.tag === 'li')) console.log(text(all(li, (n) => n.props.class === 'facts')[0]));
`
	want := `goal-holds undefined
1 of 6 workers at work. 51 pieces wait for T-13, The catalogue of <junk> types, which is being checked.
lead T-13
0 of 1 worker at work. 1 piece waits for T-2, Docs, which is being worked on.
0 of 1 worker at work. 1 piece waits for T-2, Docs, which is waiting for its check.
0 of 1 worker at work. 1 piece waits for T-2, Docs, which is waiting to be merged.
0 of 1 worker at work. 1 piece waits for T-2, Docs, which is in trouble.
0 of 1 worker at work. 1 piece waits for T-2, Docs, which waits for an answer.
0 of 1 worker at work. 1 piece waits for T-2, Docs, which waits for a worker.
2 of 3 workers at work.
0
Waiting for its check · $0.00
Being checked · $0.00
Waiting to be merged · $0.00`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
