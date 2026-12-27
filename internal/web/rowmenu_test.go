package web

import (
	"strings"
	"testing"
)

// rowMenuJS is a chat's two rows with the More menu open (T-412): the Chat
// view's, also in full screen, and the Board's panel.
func rowMenuJS(t *testing.T) string {
	t.Helper()
	return chatRowJS(t) + `
S.moreOpen = true;
const asking = (asked) => seat(1, { copies: [Object.assign({}, BUILDER.copies[0], { asked })] });
const views = (mem) => {
  S.chatAlone = false; const chat = draw(mem);
  S.chatAlone = true; const full = draw(mem); S.chatAlone = false;
  S.mode = 'board'; S.m = mem.name; S.boardOpen = 'T-5'; const board = panelOf(mem); S.boardOpen = '';
  return { chat, full, board };
};
const label = (b) => text(b.kids[0]);
`
}

// An action is on a row or in its menu, never both: no menu entry has, or
// begins with, the words of a button in the same view.
func TestNoActionIsOnARowAndInItsMenu(t *testing.T) {
	js := rowMenuJS(t) + `
const words = (b) => [text(b), b.props['aria-label']].filter(Boolean);
for (const mem of [asking(''), asking('compact'), asking('fresh'), LEAD]) {
  const seen = views(mem);
  for (const [view, root] of Object.entries(seen)) {
    const buttons = all(root, (n) => n.tag === 'button' && n.props.role !== 'menuitem').flatMap(words);
    const entries = itemsOf(root).map(label);
    const twice = entries.filter((e) => buttons.some((w) => e === w || e.startsWith(w + ' ')));
    if (twice.length || !entries.length || !buttons.length) console.log(mem.name + ' ' + view + ': twice ' + twice.join(', ') + ' of ' + entries.join(', '));
  }
}
console.log('seen');
`
	if got := node(t, js); got != "seen" {
		t.Fatalf("got\n%s", got)
	}
}

// The same rule on the task page: the buttons beside the title and its menu
// share no action, whatever the task's state.
func TestNoActionOfATaskIsOnItsPageTwice(t *testing.T) {
	src := pageScript(t)
	code := treeJS
	for _, name := range []string{"taskActs", "lineMoves", "canEditTask", "canRenameTask", "doneForGood", "stateButton"} {
		code += fn(t, src, name)
	}
	js := code + `
const task = (more) => Object.assign({ id: 'T-2', kind: 'conversation', state: 'open' }, more);
const S = { fac: {} };
const cases = {
  waiting: [task({ queue: 2, lane: 'waiting', run: { step: 'start' } })],
  backlog: [task({ lane: 'backlog' })],
  stuck: [task({ stuck: true, lane: 'owner', active: 'waiting' })],
  'stopped goal': [task({}), { goal: { stopped: true } }],
  'done': [task({ state: 'done', lane: 'stopped', ended: 'stopped' })],
  running: [task({ active: 'running', lane: 'building', run: { step: 'work' } })],
};
for (const [what, [it, sum]] of Object.entries(cases)) {
  S.fac.items = [{ id: 'T-1', queue: 1 }, Object.assign({ id: 'T-2', queue: it.queue }, sum), { id: 'T-3', queue: 3 }];
  const acts = taskActs(it), names = (list) => list.filter((a) => a !== '-').map((a) => a.label);
  const now = names(acts.now), menu = names(acts.menu);
  console.log(what + ': ' + now.join(', ') + ' / ' + menu.join(', ') + ' / ' + menu.filter((m) => now.includes(m)).length);
}
`
	want := "waiting:  / Edit, Run next, Move down, Not for merging, Close / 0\n" +
		"backlog: Move to Waiting / Edit, Not for merging, Close / 0\n" +
		"stuck: Run it / Rename, Not for merging, Stop / 0\n" +
		"stopped goal: Continue / Rename, Not for merging / 0\n" +
		"done: Reopen / Not for merging / 0\n" +
		"running:  / Rename, Not for merging, Stop / 0"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A Compact or Fresh start that is asked for and has not begun is said on the
// row, on both rows, and by its menu entry, which is off.
func TestAnAskedForActionIsSaidOnTheRowAndInTheMenu(t *testing.T) {
	js := rowMenuJS(t) + `
for (const asked of ['', 'compact', 'fresh']) {
  for (const [view, root] of Object.entries(views(asking(asked)))) {
    const row = byData(root, 'row', 'who') || root.kids[0], note = cls(row, 'ctx-asked');
    const entry = itemsOf(root).filter((b) => /asked$/.test(label(b))).map((b) => label(b) + (b.props['aria-disabled'] ? ' off' : ''));
    console.log((asked || 'none') + ' ' + view + ': ' + (note ? text(note) + ' ' + note.props.role : '-') + ' | ' + entry.join(', '));
  }
}
// A board with no context figures says it too.
S.mode = 'board'; S.boardOpen = 'T-5';
console.log(text(cls(panelOf(seat(1, { context: {}, copies: asking('fresh').copies })), 'ctx-asked')));
`
	line := func(asked, says string) string {
		out := ""
		for _, view := range []string{"chat", "full", "board"} {
			out += asked + " " + view + ": " + says + "\n"
		}
		return out
	}
	want := line("none", "- | ") +
		line("compact", "Compact asked status | Compact asked off") +
		line("fresh", "Fresh start asked status | Fresh start asked off") +
		"Fresh start asked"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The menu does not repeat the context figures; the number at which a fresh
// start comes by itself stands under Fresh start.
func TestTheFreshStartNumberStandsUnderFreshStart(t *testing.T) {
	js := rowMenuJS(t) + `
for (const at of [175000, 0]) {
  for (const [view, root] of Object.entries(views(seat(1, { handoverTokens: at })))) {
    console.log(view + ': ' + itemsOf(root).map((b) => b.kids[1] ? label(b) + ' [' + text(b.kids[1]) + ']' : label(b)).join(' | '));
  }
}
`
	line := func(under string) string {
		out := ""
		for _, view := range []string{"chat", "full", "board"} {
			model, copies := "", " | How many copies [rig-roll decides, 2 to 4]"
			if view == "board" {
				model, copies = "Change model [claude-opus-5-5] | ", ""
			}
			out += view + ": " + model + "Compact | Fresh start" + under + copies + " | Settings for Builder\n"
		}
		return out
	}
	want := line(" [by itself at 175k]") + line("")
	if got := node(t, js) + "\n"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Beside the Board the note stands under the figures. In their mono font it is
// wide enough to cut the copy's name and state.
func TestTheBoardsAskedNoteIsInThePagesFont(t *testing.T) {
	want := ".panel-quiet .ctx-asked{font-family:Geist,system-ui,sans-serif;font-size:11px}"
	if !strings.Contains(string(page), want) {
		t.Fatalf("no %s", want)
	}
}
