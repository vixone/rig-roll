package web

import "testing"

// chatBarJS is what the chat's row says of the context (T-170): the fill of
// the bar, the mark, the figures and the two buttons.
func chatBarJS(t *testing.T) string {
	t.Helper()
	return chatRowJS(t) + fn(t, pageScript(t), "memberAction") + `
function loadFactory() {}
const bar = (pane) => cls(pane, 'ctx-meter');
const btns = (pane) => all(pane, (n) => n.tag === 'button' && /^ctx-/.test(n.props.id || ''));
const shown = (pane) => {
  const [track, fig] = bar(pane).kids, [fill, mark] = track.kids;
  const css = (n, k) => (n.props.style.match(new RegExp('(^|; )' + k + ': ([^;]+)')) || [])[2];
  return 'bar ' + css(fill, 'width') + ' ' + css(fill, 'background') + ', mark ' + (mark ? css(mark, 'left') : '-') +
    ', ' + text(fig) + ' ' + css(fig, 'color') + ', ' + btns(pane).map((b) => b.props.id + '=' + text(b)).join(' ');
};
const with_ = (tokens) => seat(1, { context: { tokens, window: 1000000, percent: Math.round(tokens / 10000) } });
`
}

// The Chat view has the context in the member's one row, as a bar with
// figures, Compact and Fresh start beside it; the Board's panel, which is
// narrow, has the figures alone.
func TestTheChatsRowHoldsTheContext(t *testing.T) {
	js := chatBarJS(t) + `
const full = draw(with_(144000));
console.log(rows(full).map((r) => r.props['data-row'] || r.props.class).join(','));
console.log(all(rows(full)[0], (n) => n.tag === 'button').map((b) => b.props.id).join(','));
const two = draw(seat(2, { runsOn: 'Runs on sonnet.' }));
console.log(rows(two).map((r) => r.props['data-row'] || r.props.class).join(','));
S.mode = 'board'; S.boardOpen = 'T-5';
console.log(!!bar(panelOf(BUILDER)) + ' ' + text(byData(panelOf(BUILDER), 'row', 'who')));
`
	want := "who\n" +
		"chat-task,ctx-compact,ctx-fresh,more-btn,chat-full\n" +
		"who,runs-on,copies\n" +
		"false Builder-1building · 2 hopus-5-5 · 12k of 1M"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The bar and figures are quiet, amber near the fresh start and red past
// it, with a mark where the fresh start is; with no figures the same row
// stands, with an empty bar.
func TestTheContextMetersBarAndNumbers(t *testing.T) {
	js := chatBarJS(t) + `
for (const n of [100000, 150000, 180000]) console.log(shown(draw(with_(n))));
for (const context of [{}, undefined]) console.log(shown(draw(seat(1, { context }))));
console.log(shown(draw(Object.assign(with_(180000), { handoverTokens: 0 }))));
const label = (mem) => find(bar(draw(mem)), (n) => n.props.role === 'img').props['aria-label'];
console.log(label(with_(144000)) + ' | ' + label(seat(1, { context: {} })));
`
	btns := ", ctx-compact=Compact ctx-fresh=Fresh start\n"
	want := "bar 10% var(--soft), mark 17.5%, 100k of 1M · fresh at 175k var(--mute)" + btns +
		"bar 15% var(--you), mark 17.5%, 150k of 1M · fresh at 175k var(--you)" + btns +
		"bar 18% var(--bad), mark 17.5%, 180k of 1M · fresh at 175k var(--bad)" + btns +
		"bar 0% var(--mute), mark -, No context figures yet var(--mute)" + btns +
		"bar 0% var(--mute), mark -, No context figures yet var(--mute)" + btns +
		"bar 18% var(--soft), mark -, 180k of 1M var(--mute)" + btns +
		"Context 144k of 1M tokens; fresh start at 175k | No context figures yet"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The row's Compact and Fresh start are the More menu's: the same copy,
// also while it works (T-284), greyed at the same times with the same
// reason, and a greyed one does nothing.
func TestTheContextButtonsAreTheMenus(t *testing.T) {
	js := chatBarJS(t) + `
const same = (mem) => {
  S.moreOpen = true;
  const pane = draw(mem), menu = itemsOf(pane).filter((b) => /^(Compact|Fresh start)/.test(text(b)));
  const of = (b) => !!b.props['aria-disabled'] + ' ' + b.props.title;
  const row = btns(pane).map(of).join(' / ');
  return row === menu.map(of).join(' / ') ? row : 'DIFFER ' + row;
};
const click = (mem) => { calls = []; btns(draw(mem)).forEach((b) => b.props.onclick()); return calls.map((c) => c.replace('POST /api/f/team/members/', '')).join(', ') || 'nothing'; };
const idle = BUILDER.copies.map((c) => Object.assign({}, c, { status: 'idle' }));
const cases = [['working member', seat(1), ''], ['chosen at work', seat(3), 'builder-2'], ['chosen idle', seat(3), 'builder-3'],
  ['none chosen, at work', seat(3), ''], ['none chosen, idle', seat(3, { status: 'idle', copies: idle }), ''],
  ['no figures', NONE, ''], ['lead', LEAD, ''], ['fresh asked', seat(1, { copies: [Object.assign({}, BUILDER.copies[0], { asked: 'fresh' })] }), '']];
for (const [what, mem, sel] of cases) {
  S.copySel.builder = sel;
  console.log(what + ': ' + same(mem) + ' -> ' + click(mem));
}
console.log(btns(draw(seat(1, { copies: [Object.assign({}, BUILDER.copies[0], { asked: 'fresh' })] })))[0].props.style);
`
	on := func(who string) string {
		return "false Have Pi summarise older messages; a working member goes on after it / false Write a handover note, then continue in a new session -> " +
			who + "/compact {}, " + who + "/fresh {}\n"
	}
	want := "working member: " + on("builder-1") +
		"chosen at work: " + on("builder-2") +
		"chosen idle: " + on("builder-3") +
		"none chosen, at work:  -> nothing\n" +
		"none chosen, idle:  -> nothing\n" +
		"no figures:  -> nothing\n" +
		"lead: " + on("lead") +
		"fresh asked: true A fresh start is asked for, which makes it needless / true Comes after the step under way; the work then goes on -> nothing\n" +
		"color: var(--off); cursor: default"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
