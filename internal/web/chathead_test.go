package web

import (
	"strings"
	"testing"
)

// chatHeadJS is the top of a member's own chat (T-319) with a seat whose two
// copies have different context sizes, and words for what it shows.
func chatHeadJS(t *testing.T) string {
	t.Helper()
	return chatRowJS(t) + `
let shown = [];
S.fac = { items: [{ id: 'T-5', member: 'lead', title: 'Make the parser <b>fast</b>' }, { id: 'T-6', member: 'lead', title: 'Second' }] };
const ctx = (tokens) => ({ tokens, window: 1000000, percent: tokens / 10000 });
const TWO = Object.assign({}, BUILDER, { context: ctx(19000), copies: [
  Object.assign({}, BUILDER.copies[0], { context: ctx(19000) }),
  Object.assign({}, BUILDER.copies[2], { context: ctx(96000) })] });
const does = (mem) => text(cls(draw(mem), 'chat-does').kids.length ? cls(draw(mem), 'chat-does') : {});
const name = (mem) => text(cls(draw(mem), 'panel-name'));
const figure = (mem) => { const m = cls(draw(mem), 'ctx-meter'); return m ? text(m) : 'none'; };
const ids = (mem) => all(draw(mem).kids[0], (n) => n.tag === 'button').map((b) => b.props.id).join(',');
const menu = (mem) => { S.moreOpen = true; const m = menuOf(draw(mem)); S.moreOpen = false; return m.kids.map((k) => k.props.role === 'separator' ? '-' : text(k.kids[0])).join(' | '); };
`
}

// The row is the copy's name and, under it, the task it is on, which opens on
// a click; the model and thinking follow.
func TestTheChatsRowNamesTheCopyAndItsTask(t *testing.T) {
	js := chatHeadJS(t) + `
for (const sel of ['builder-1', 'builder-3', '']) { S.copySel.builder = sel; console.log(name(TWO) + ' / ' + does(TWO)); }
S.copySel.builder = 'builder-1';
const task = find(draw(TWO), (n) => n.props.id === 'chat-task');
task.props.onclick();
console.log(opened.join(',') + ' ' + task.props.title);
console.log(!!find(draw(TWO), (n) => n.props.class === 'chat-dot on'));
S.copySel.builder = 'builder-3';
console.log(!!find(draw(TWO).kids[0], (n) => n.props.class === 'chat-dot on'));
console.log(name(seat(1)) + ' / ' + does(seat(1, { thinking: 'xhigh' })));
console.log(name(LEAD) + ' / ' + does(LEAD));
console.log(name(NONE) + ' / ' + does(NONE));
console.log(does(Object.assign({}, NONE, { pin: { n: 0, by: 'owner' } })));
`
	want := "Builder-1 / T-5 Make the parser <b>fast</b>· opus-5-5\n" +
		"Builder-3 / Idle, ready for the next task· opus-5-5\n" +
		"All 2 Builders / 1 at work, 1 idle. Everything they do, in one chat.· opus-5-5\n" +
		"lead T-5 Open T-5 Make the parser <b>fast</b>\n" +
		"true\nfalse\n" +
		"Builder / T-5 Make the parser <b>fast</b>· opus-5-5, thinking xhigh\n" +
		"Lead / idle· opus-5-5\n" +
		"Builder / None runs now. One starts when work comes.· opus-5-5\n" +
		"Off: fixed at 0 copies by you. No work goes to this seat.· opus-5-5"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The context, Compact and Fresh start are the picked copy's. With All
// picked, or none running, they are gone from the row and from the menu.
func TestTheChatsContextIsThePickedCopys(t *testing.T) {
	js := chatHeadJS(t) + `
for (const sel of ['builder-1', 'builder-3', '']) {
  S.copySel.builder = sel;
  console.log(figure(TWO) + ' ' + ids(TWO));
}
console.log(menu(TWO));
console.log(figure(NONE) + ' ' + ids(NONE));
S.copySel.builder = 'builder-3';
console.log(menu(TWO));
`
	acts := "ctx-compact,ctx-fresh,more-btn,chat-full\n"
	want := "19k of 1M · fresh at 175k chat-task," + acts +
		"96k of 1M · fresh at 175k " + acts +
		"none more-btn,chat-full\n" +
		"Change model | - | How many copies | Settings for Builder\n" +
		"none more-btn,chat-full\n" +
		"Change model | - | Compact | Fresh start | - | How many copies | Settings for Builder"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Two or more copies have a strip: All and a number each, with a dot, a
// tooltip and a label that name the copy and its task.
func TestTheCopiesStandAsAStripOfNumbers(t *testing.T) {
	js := chatHeadJS(t) + `
const strip = (mem) => cls(draw(mem), 'copies');
const signs = () => all(strip(TWO), (n) => n.tag === 'button');
console.log(!!strip(seat(1)) + ' ' + !!strip(LEAD) + ' ' + !!strip(NONE) + ' ' + strip(TWO).props['aria-label']);
console.log(signs().map((b) => text(b) + ' [' + b.props['aria-label'] + '] ' + b.props['aria-pressed'] + ' ' + (b.props.title === b.props['aria-label']) + ' ' + all(b, (n) => n.props.class === 'chat-dot on').length).join(', '));
signs()[2].props.onclick();
console.log(S.copySel.builder + ' ' + signs().map((b) => b.props['aria-pressed']).join(','));
signs()[0].props.onclick();
console.log(JSON.stringify(S.copySel.builder));
`
	want := "false false false Copies of Builder\n" +
		"All [All copies] true true 0, 1 [Builder-1: T-5 Make the parser <b>fast</b>] false true 1, 3 [Builder-3: idle] false true 0\n" +
		"builder-3 false,false,true\n" +
		`""`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Only a copy that cannot start gets a line, in red. Work that waits for a
// free copy says nothing in the chat.
func TestOnlyACopyThatCannotStartHasALine(t *testing.T) {
	js := chatHeadJS(t) + `
for (const kind of ['failing', 'highest', 'cap', 'money']) {
  const line = cls(draw(seat(2, { hold: { kind, wait: 'Why: ' + kind } })), 'seat-hold');
  console.log(kind + ' ' + (line ? text(line) + ' ' + line.props.role : 'none'));
}
`
	want := "failing Why: failing status\nhighest none\ncap none\nmoney none"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(string(page), ".seat-hold{") || !strings.Contains(string(page), "color:var(--bad);overflow-wrap:anywhere}") {
		t.Error("the line is not red")
	}
}
