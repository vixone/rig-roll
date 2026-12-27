package web

import (
	"strings"
	"testing"
)

// Every way of opening a task has that task in the middle, whosever chat was
// shown, also one that is finished (T-4) or in the Backlog (T-1).
func TestEveryWayOpensTheTask(t *testing.T) {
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
const bad = [];
for (const [name, open] of Object.entries(ways)) for (const id of ['T-4', 'T-1', 'T-2']) {
	// The Board's panel is the Lead's; the others may come from Builder's chat.
	for (const from of name === 'card' ? ['lead'] : ['lead', 'builder']) {
		fresh(); S.m = from; open(id);
		if (curOpenId() !== id || S.mode !== 'tasks') bad.push([name, from, id, curOpenId(), S.mode].join(' '));
	}
}
console.log(bad.join(', ') || 'opens');
// Another team starts with an empty box.
for (const open of [() => openFactory('b', '', 'T-4'), () => { location.pathname = '/f/b'; location.search = '?m=lead&open=T-4'; readAddress(); }]) {
	fresh(); S.jump = 'x'; S.modal = 'jump'; open(); console.log('[' + S.jump + ']', S.modal);
}
`
	want := strings.Join([]string{"opens", "[] null", "[] null"}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
