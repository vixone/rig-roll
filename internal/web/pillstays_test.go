package web

import (
	"strings"
	"testing"
)

// The list stays on Open until the owner changes it (T-173). T-4 is finished
// and T-1 is in the Backlog: Open holds neither.

// A first load or reload whose address names such a task has Open pressed, the
// task in the middle, and the list waiting to scroll to it.
func TestAReloadOnAFinishedOrBacklogTaskStaysOnOpen(t *testing.T) {
	js := openListJS(t) + `
(async () => {
for (const id of ['T-4', 'T-1']) {
	Object.assign(S, { fid: '', m: '', filter: '', open: {}, fac: null, reveal: '' });
	location.pathname = '/f/a'; location.search = '?m=lead&open=' + id;
	readAddress(); await loadFactory(); console.log(state(), S.reveal);
}
})();
`
	want := "Open T-4: T-3 T-2 T-4\nOpen T-1: T-3 T-2 T-1"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// No way of opening a task changes the pill, with none pressed or with one:
// also from another member's list, and for a task that loads later.
func TestOpeningATaskLeavesThePill(t *testing.T) {
	js := openListJS(t) + `
const ways = {
	sign: (id) => openItem('lead', id),
	link: (id) => openFactory('a', '', id),
	home: (id) => openFactory('a', 'lead', id),
	address: (id) => { location.pathname = '/f/a'; location.search = '?m=lead&open=' + id; readAddress(); },
	thread: (id) => pickItem(id),
	part: (id) => part(id),
	card: (id) => { S.mode = 'board'; openBoardChat({ id }); closeBoardChat(); S.mode = 'tasks'; },
	board: (id) => { S.mode = 'board'; openItem(lead(), id); },
};
for (const pill of ['', 'waiting', 'done', 'backlog', 'all']) {
	const want = pill || 'open', bad = [];
	for (const [name, open] of Object.entries(ways)) for (const id of ['T-4', 'T-1', 'T-2']) {
		// The thread is in the Lead's own chat; the others may come from Builder's.
		for (const from of name === 'thread' || name === 'card' ? ['lead'] : ['lead', 'builder']) {
			fresh(); S.m = from; S.filter = pill; open(id);
			if (listFilter() !== want || curOpenId() !== id || S.reveal !== id) bad.push([name, from, id, listFilter(), curOpenId(), S.reveal].join(' '));
		}
	}
	fresh(); S.filter = pill; openItem('lead', 'T-9'); draw(); S.fac.items.push(task('T-9', 'lead', 'done', 'done')); draw();
	if (listFilter() !== want) bad.push('late ' + listFilter());
	console.log(want, bad.join(', ') || 'stays');
}
// Another team starts on Open.
for (const open of [() => openFactory('b', '', 'T-4'), () => { location.pathname = '/f/b'; location.search = '?m=lead&open=T-4'; readAddress(); }]) {
	fresh(); S.filter = 'done'; open(); console.log(listFilter());
}
`
	want := "open stays\nwaiting stays\ndone stays\nbacklog stays\nall stays\nopen\nopen"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// After a new task is sent, a pressed pill stays if it holds the task, else
// the list goes to Open.
func TestAfterANewTaskOnlyAPillThatHoldsItStays(t *testing.T) {
	js := openListJS(t) + `
(async () => {
loadFactory = () => {};
sent = { item: 'T-9' };
for (const later of [false, true]) for (const pill of ['', 'all', 'backlog', 'waiting', 'done']) {
	fresh(); Object.assign(S, { filter: pill, later, reveal: '' }); S.drafts['c:lead'] = 'do it';
	await send('reply'); S.fac.items.push(task('T-9', 'lead', 'open', later ? 'backlog' : 'not-started'));
	console.log((later ? 'later ' : 'now ') + (pill || '-'), pressed(draw()), curOpenId(), S.reveal);
}
})();
`
	want := strings.Join([]string{
		"now - Open", "now all All", "now backlog Open", "now waiting Open", "now done Open",
		"later - Open", "later all All", "later backlog Backlog", "later waiting Open", "later done Open",
	}, " T-9 T-9\n") + " T-9 T-9"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// With the open task not in the list, j and k both open the first row.
func TestKeysWithTheOpenTaskNotListed(t *testing.T) {
	js := openListJS(t) + `
for (const k of ['j', 'k']) { fresh(); S.open.lead = 'T-4'; key(k); console.log(k, state()); }
`
	want := "j Open T-3: T-3 T-2\nk Open T-3: T-3 T-2"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
