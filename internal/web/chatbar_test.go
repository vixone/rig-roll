package web

import "testing"

// chatBarJS is the full-screen chat's context row (T-170) and what it shows:
// the fill of the bar, the mark, the line and the two buttons.
func chatBarJS(t *testing.T) string {
	t.Helper()
	return chatRowJS(t) + fn(t, pageScript(t), "memberAction") + `
function loadFactory() {}
const bar = (pane) => cls(pane, 'ctx-row');
const btns = (pane) => all(bar(pane), (n) => n.tag === 'button');
const shown = (pane) => {
  const [track, line] = bar(pane).kids, [fill, mark] = track.kids, fig = line.kids[0];
  const css = (n, k) => (n.props.style.match(new RegExp('(^|; )' + k + ': ([^;]+)')) || [])[2];
  return 'bar ' + css(fill, 'width') + ' ' + css(fill, 'background') + ', mark ' + (mark ? css(mark, 'left') : '-') +
    ', ' + text(fig) + ' ' + css(fig, 'color') + ', ' + btns(pane).map((b) => b.props.id + '=' + text(b)).join(' ');
};
const with_ = (tokens) => seat(1, { context: { tokens, window: 1000000, percent: Math.round(tokens / 10000) } });
`
}

// Full screen has the context row right under the calm row, which then
// leaves the context out; Tasks and the Board panel have no such row.
func TestOnlyTheFullScreenChatHasAContextRow(t *testing.T) {
	js := chatBarJS(t) + `
const full = draw(with_(144000), true), calm = rows(full)[0];
console.log(rows(full).map((r) => r.props['data-row'] || r.props.class).join(','));
console.log(text(calm) + ' | ' + cls(calm, 'panel-quiet').props.title);
console.log(bar(full).props.style.includes('padding: 6px max(16px, calc(50% - 500px)) 4px;'));
console.log(all(calm, (n) => n.tag === 'button').map((b) => b.props.id).join(','));
const two = draw(seat(2, { runsOn: 'Runs on sonnet.' }), true);
console.log(rows(two).map((r) => r.props['data-row'] || r.props.class).join(','));
const tasks = draw(with_(144000));
console.log(!!bar(tasks) + ' ' + text(rows(tasks)[0]));
S.mode = 'board'; S.boardOpen = 'T-5';
console.log(!!bar(panelOf(BUILDER)) + ' ' + text(byData(panelOf(BUILDER), 'row', 'who')));
`
	want := "who,ctx-row\n" +
		"Builder-1T-5 building · 2 hopus-5-5⋯ | claude-opus-5-5\n" +
		"true\n" +
		"more-btn,chat-full\n" +
		"who,ctx-row,runs-on,copies\n" +
		"false Builder-1T-5 building · 2 hopus-5-5 · 144k of 1M⋯\n" +
		"false Builder-1building · 2 hopus-5-5 · 12k of 1M⋯"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The bar and numbers are green, amber near the fresh start and red past it;
// with no figures the same row stands, with an empty bar.
func TestTheContextRowsBarAndNumbers(t *testing.T) {
	js := chatBarJS(t) + `
for (const n of [100000, 150000, 180000]) console.log(shown(draw(with_(n), true)));
for (const context of [{}, undefined]) console.log(shown(draw(seat(1, { context }), true)));
S.fac.handoverTokens = 0; console.log(shown(draw(with_(180000), true))); S.fac.handoverTokens = 175000;
// Same elements and sizes with and without figures, so the same height.
const sizes = (mem) => { const out = []; all(bar(draw(mem, true)), (n) => { if (!n.props.style.includes('position: absolute')) out.push(n.tag + ' ' + n.props.style.replace(/(width: [\d.]+%|color: #\w+|background: #\w+)/g, '')); return false; }); return out.join('\n'); };
console.log(sizes(with_(180000)) === sizes(seat(1, { context: {} })));
const label = (mem) => find(bar(draw(mem, true)), (n) => n.props.role === 'img').props['aria-label'];
console.log(label(with_(144000)) + ' | ' + label(NONE));
`
	btns := ", ctx-compact=Compact ctx-fresh=Fresh start\n"
	want := "bar 10% #4ADE80, mark 17.5%, 100k / 1M · fresh start at 175k #9AA6BA" + btns +
		"bar 15% #FBBF24, mark 17.5%, 150k / 1M · fresh start at 175k #FBBF24" + btns +
		"bar 18% #F87171, mark 17.5%, 180k / 1M · fresh start at 175k #F87171" + btns +
		"bar 0% #4ADE80, mark -, No context figures yet #9AA6BA" + btns +
		"bar 0% #4ADE80, mark -, No context figures yet #9AA6BA" + btns +
		"bar 18% #4ADE80, mark -, 180k / 1M #9AA6BA" + btns +
		"true\n" +
		"Context 144k of 1M tokens; fresh start at 175k | No context figures yet"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The row's Compact and Fresh start are the More menu's: the same copy,
// greyed at the same times with the same reason, and a greyed one does
// nothing.
func TestTheContextRowsButtonsAreTheMenus(t *testing.T) {
	js := chatBarJS(t) + `
const same = (mem) => {
  S.moreOpen = true;
  const pane = draw(mem, true), menu = itemsOf(pane).filter((b) => /^(Compact|Fresh start)/.test(text(b)));
  const of = (b) => !!b.props['aria-disabled'] + ' ' + b.props.title;
  const row = btns(pane).map(of).join(' / ');
  return row === menu.map(of).join(' / ') ? row : 'DIFFER ' + row;
};
const click = (mem) => { calls = []; btns(draw(mem, true)).forEach((b) => b.props.onclick()); return calls.map((c) => c.replace('POST /api/f/team/members/', '')).join(', ') || 'nothing'; };
const idle = BUILDER.copies.map((c) => Object.assign({}, c, { status: 'idle' }));
const cases = [['working member', seat(1), ''], ['chosen at work', seat(3), 'builder-2'], ['chosen idle', seat(3), 'builder-3'],
  ['none chosen, at work', seat(3), ''], ['none chosen, idle', seat(3, { status: 'idle', copies: idle }), ''],
  ['no figures', NONE, ''], ['lead', LEAD, '']];
for (const [what, mem, sel] of cases) {
  S.copySel.builder = sel;
  console.log(what + ': ' + same(mem) + ' -> ' + click(mem));
}
const grey = btns(draw(seat(1), true))[0];
console.log(grey.props.style.includes('color: #5B6678') + ' ' + grey.props.style.includes('cursor: default'));
`
	off := func(who string) string {
		r := "true Waits until " + who + " is not working"
		return r + " / " + r + " -> nothing\n"
	}
	on := func(who string) string {
		return "false Have Pi summarise older messages now / false Write a handover note, then continue in a new session -> " +
			who + "/compact {}, " + who + "/fresh {}\n"
	}
	want := "working member: " + off("Builder-1") +
		"chosen at work: " + off("Builder-2") +
		"chosen idle: " + on("builder-3") +
		"none chosen, at work: " + off("Builder") +
		"none chosen, idle: " + on("builder") +
		"no figures: " + on("builder") +
		"lead: " + on("lead") +
		"true true"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
