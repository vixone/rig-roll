package web

import (
	"strings"
	"testing"
)

// A group stays as the owner left it (T-173): no way of opening a task folds
// or unfolds one, and the open task is always in the list. T-4 is finished
// and T-1 is in the Backlog: both groups are folded at first.

// A reload whose address names such a task has it in the middle and in the
// list, under its folded group, and the list waits to scroll to it.
func TestAReloadShowsTheOpenTaskUnderItsFoldedGroup(t *testing.T) {
	js := openListJS(t) + `
(async () => {
for (const id of ['T-4', 'T-1']) {
	Object.assign(S, { fid: '', m: '', unfold: {}, open: {}, fac: null, reveal: '' });
	location.pathname = '/f/a'; location.search = '?m=lead&open=' + id;
	readAddress(); await loadFactory(); console.log(state(), S.reveal);
}
})();
`
	want := "T-4 in " + openGroups + "+Backlog1:  | +Done1: T-4 T-4\n" +
		"T-1 in " + openGroups + "+Backlog1: T-1 | +Done1:  T-1"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestOpeningATaskLeavesTheGroups(t *testing.T) {
	js := openListJS(t) + `
const ways = {
	sign: (id) => openItem('lead', id),
	header: (id) => showItem(id),
	link: (id) => openFactory('a', '', id),
	home: (id) => openFactory('a', 'lead', id),
	address: (id) => { location.pathname = '/f/a'; location.search = '?m=lead&open=' + id; readAddress(); },
	part: (id) => part(id),
	card: (id) => { S.mode = 'board'; openBoardChat({ id }); closeBoardChat(); S.mode = 'tasks'; },
	board: (id) => { S.mode = 'board'; openItem(lead(), id); },
};
for (const unfold of [{}, { done: true }, { backlog: true }, { done: true, backlog: true }]) {
	const bad = [];
	for (const [name, open] of Object.entries(ways)) for (const id of ['T-4', 'T-1', 'T-2']) {
		// The Board's panel is the Lead's; the others may come from Builder's chat.
		for (const from of name === 'card' ? ['lead'] : ['lead', 'builder']) {
			fresh(); S.m = from; S.unfold = Object.assign({}, unfold); open(id);
			const listed = rowsOf(draw()).split(' ').includes(id);
			if (JSON.stringify(S.unfold) !== JSON.stringify(unfold) || curOpenId() !== id || S.reveal !== id || !listed) bad.push([name, from, id, JSON.stringify(S.unfold), curOpenId(), S.reveal, listed].join(' '));
		}
	}
	console.log(Object.keys(unfold).join('+') || 'folded', bad.join(', ') || 'stays');
}
// Another team starts folded.
for (const open of [() => openFactory('b', '', 'T-4'), () => { location.pathname = '/f/b'; location.search = '?m=lead&open=T-4'; readAddress(); }]) {
	fresh(); S.unfold = { done: true }; S.jump = 'x'; open(); console.log(JSON.stringify(S.unfold) + '[' + S.jump + ']');
}
`
	want := strings.Join([]string{"folded stays", "done stays", "backlog stays", "done+backlog stays", "{}[]", "{}[]"}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
