package web

import (
	"regexp"
	"testing"
)

// boardKeysJS is the board's page with the page's key listener (T-237) and a
// document read from the board as drawn: cards 60px apart down their lane.
func boardKeysJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	keys := regexp.MustCompile(`(?s)\ndocument\.addEventListener\('keydown', \(ev\) => \{.*?\n\}\);\n`).FindString(src)
	if keys == "" {
		t.Fatal("the page lacks the keys")
	}
	js := boardJS(t)
	for _, name := range []string{"boardEl", "boardNext", "boardKey", "boardChoose", "keepChosen", "keyRows", "onEvent"} {
		js += fn(t, src, name)
	}
	return js + `
let keydown;
const CSS = { escape: (s) => s };
const wrap = (n, i) => {
  const el = {
    node: n,
    get id() { return el.node.props['data-stop']; },
    getAttribute: (k) => el.node.props[k],
    getBoundingClientRect: () => ({ top: i * 60 }),
    classList: { contains: (c) => (el.node.props.class || '').split(' ').includes(c) },
    click: () => el.node.props.onclick({ detail: 0 }),
    focus: () => { document.activeElement = el; el.node.props.onfocusin(); },
    blur: () => { document.activeElement = document.body; },
  };
  return el;
};
const is = (n, c) => (n.props.class || '').split(' ').includes(c);
const columns = () => find(boardView({ name: S.m }, {}), (n) => n.props.id === 'board').kids.filter((n) => is(n, 'bcol') || is(n, 'bfold'));
const stops = (c) => all(c, (n) => n.props['data-stop']).map(wrap);
const drawn = () => columns().map(stops);
document.body = {};
document.activeElement = document.body;
document.addEventListener = (_, f) => { keydown = f; };
document.querySelectorAll = () => columns().map((c) => Object.assign(wrap(c, 0), { querySelectorAll: () => stops(c), querySelector: () => wrap(find(c, (n) => is(n, 'blane')), 0) }));
document.querySelector = (q) => drawn().flat().find((e) => q.includes('"' + e.id + '"')) || null;
let swKeys = [];
const sideRows = () => [{ member: 'lead', id: 'T-1' }, { member: 'lead', id: 'T-2' }], curOpenId = () => 'T-1';
const planEscape = () => false, pickEscape = () => false, memberEscape = () => false, navKey = () => false, swKey = (k) => { swKeys.push(k); return true; };
` + keys + `
S.view = 'factory'; S.boardSel = '';
const press = (key, more) => {
  let hit = false;
  keydown(Object.assign({ key, target: document.activeElement, preventDefault: () => { hit = true; } }, more));
  // The page draws: the card a key reached takes the focus.
  if (S.findNext) { const el = document.querySelector('[data-stop="' + S.findNext + '"]'); if (el) el.focus(); S.findNext = ''; }
  return hit;
};
const card = (id, lane, more) => Object.assign({ id, title: id, lane, owner: 'x', since: '', mayGo: [] }, more);
const LANES = [{ id: 'backlog', name: 'Backlog', kind: 'park', fold: true }, { id: 'waiting', name: 'Waiting' }, { id: 'planning', name: 'Planning' }, { id: 'building', name: 'Building' }, { id: 'done', name: 'Done', kind: 'end', fold: true }];
const board = (...tasks) => { S.board = { lanes: LANES, tasks }; };
board(card('T-9', 'backlog'), card('T-1', 'waiting'), card('T-2', 'waiting'), card('T-3', 'waiting'), card('T-4', 'building'), card('T-5', 'building', { forYou: true }), card('T-7', 'done'), card('T-8', 'done'));
`
}

// The arrows, and J and K, move up and down a lane and to the lane beside,
// to the card nearest in height; an empty open lane is passed over and a
// folded lane is one stop. The first press picks the card waiting on you.
func TestArrowKeysChooseACardOnTheBoard(t *testing.T) {
	js := boardKeysJS(t) + `
const walk = (keys) => keys.split(' ').map((k) => { press(k); return S.boardSel; }).join(' ');
console.log('first', walk('ArrowDown'), opened.length);
console.log(walk('ArrowUp ArrowUp ArrowDown ArrowDown ArrowDown'));
console.log(walk('ArrowLeft ArrowDown ArrowRight k K j J'));
S.boardSel = 'T-3'; console.log('nearest', walk('ArrowRight ArrowRight ArrowRight ArrowLeft'));
S.boardSel = 'T-1'; console.log('folded', walk('ArrowLeft ArrowDown ArrowLeft ArrowRight'));
const cls = (id) => byData(boardView({ name: S.m }, {}), 'card', id).props.class;
console.log(cls('T-1') + ' | ' + cls('T-2'));
S.boardSel = 'lane:done';
console.log(find(boardView({ name: S.m }, {}), (n) => n.props['data-stop'] === 'lane:done').props.class);
// With nothing waiting: the first card of the first open lane, else the first folded one.
board(card('T-1', 'planning'), card('T-2', 'building'), card('T-9', 'backlog'));
S.boardSel = ''; console.log('plain', walk('j'));
board(card('T-9', 'backlog')); S.boardSel = ''; console.log('empty', walk('ArrowRight'));
`
	want := "first T-5 0\n" +
		"T-4 T-4 T-5 T-5 T-5\n" +
		"T-2 T-3 T-5 T-4 T-4 T-5 T-5\n" +
		"nearest T-5 lane:done lane:done T-4\n" +
		"folded lane:backlog lane:backlog lane:backlog T-1\n" +
		"bcard sel | bcard\n" +
		"bfold sel\n" +
		"plain T-1\n" +
		"empty lane:backlog"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Enter opens the chosen card's chat or unfolds the chosen lane, Esc returns
// to the card, and the keys keep their use elsewhere. No key moves a card.
func TestEnterAndEscOnAChosenCard(t *testing.T) {
	js := boardKeysJS(t) + `
S.boardSel = 'T-2';
console.log('enter', press('Enter'), S.boardOpen, S.boardSel);
// In the chat, on the text behind the panel: nothing acts.
document.activeElement = document.body;
console.log('chat', press('ArrowDown'), press('j'), press('Enter'), S.boardSel, opened.length);
console.log('esc', press('Escape'), S.boardOpen || '-', document.activeElement.id);
// From a card beside the open chat the arrows still choose.
S.boardOpen = 'T-2'; console.log('beside', press('ArrowDown'), S.boardSel, S.boardOpen);
S.boardOpen = '';
const was = S.boardSel, took = [];
const tryAll = (what, more) => { for (const k of ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'j', 'k', 'Enter']) if (press(k, more) || S.boardSel !== was || S.boardOpen) took.push(what + ' ' + k); };
for (const tagName of ['INPUT', 'TEXTAREA', 'SELECT']) tryAll(tagName, { target: { tagName } });
for (const [n, v] of [['boardAsk', {}], ['appOpen', true], ['linkPop', {}], ['modal', 'keys'], ['settings', 'agent']]) { S[n] = v; tryAll(n); S[n] = null; }
for (const k of ['ArrowUp', 'ArrowDown']) if (press(k, { shiftKey: true }) || S.boardSel !== was) took.push('shift ' + k);
console.log(took.join(', ') || 'none');
// Enter on a focused button is the button's own.
console.log('button', press('Enter', { target: { tagName: 'BUTTON' } }), S.boardOpen || '-');
S.switcher = true; press('ArrowDown'); console.log('switcher', swKeys.join(), S.boardSel === was); S.switcher = false;
S.mode = 'tasks'; press('j'); console.log('tasks', opened.join(), press('ArrowDown')); S.mode = 'board';

// A folded lane opened by key has one of its cards chosen; by mouse, not.
S.boardSel = 'lane:done'; document.activeElement = document.body;
console.log('unfold', press('Enter'), !!S.boardUnfold.done, S.boardSel);
S.boardUnfold = {}; S.boardSel = 'T-8';
const fold = () => find(boardView({ name: S.m }, {}), (n) => n.props['data-stop'] === 'lane:done');
fold().props.onfocusin(); console.log('holds', S.boardSel);
fold().props.onclick({ detail: 0 }); console.log('again', S.boardSel);
S.boardUnfold = {}; S.boardSel = 'T-2'; fold().props.onclick({ detail: 1 }); console.log('mouse', S.boardSel);
console.log(calls.length);
`
	want := "enter true T-2 T-2\n" +
		"chat false false false T-2 0\n" +
		"esc true - T-2\n" +
		"beside true T-3 T-2\n" +
		"none\n" +
		"button false -\n" +
		"switcher ArrowDown true\n" +
		"tasks lead T-2 false\n" +
		"unfold true true T-7\n" +
		"holds T-8\n" +
		"again T-8\n" +
		"mouse T-2\n" +
		"0"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Enter on a focused card opens its chat. The page hears every key at the
// document, so the card's own handler cannot ask for currentTarget.
func TestEnterOnAFocusedCardOpensItsChat(t *testing.T) {
	js := boardKeysJS(t) + `
const shownCard = byData(boardView({ name: S.m }, {}), 'card', 'T-2');
shownCard.__on = { keydown: shownCard.props.onkeydown };
onEvent('keydown')({ target: shownCard, currentTarget: document, key: 'Enter', preventDefault() {} });
console.log(S.boardOpen, S.boardSel);
`
	if got := node(t, js); got != "T-2 T-2" {
		t.Errorf("got %q", got)
	}
}

// A redraw keeps the chosen card, also after it moved to another lane or into
// a folded one; once it is gone the next press still picks a card.
func TestARedrawKeepsTheChosenCard(t *testing.T) {
	js := boardKeysJS(t) + `
const focus = () => document.activeElement === document.body ? '-' : document.activeElement.id;
press('j'); console.log('chosen', S.boardSel, focus());
// The page's nodes are reused by place: the focused one comes to show another card.
const redraw = (...tasks) => { const a = document.activeElement; keepChosen(() => { board(...tasks); a.node = drawn().flat().find((e) => e.id !== S.boardSel && !e.id.startsWith('lane:')).node; }); };
redraw(card('T-1', 'building'), card('T-5', 'planning'));
console.log('moved', S.boardSel, focus(), byData(boardView({ name: S.m }, {}), 'card', 'T-5').props.class);
redraw(card('T-1', 'building'), card('T-5', 'done'));
console.log('folded', S.boardSel, focus());
redraw(card('T-1', 'building'));
console.log('gone', focus(), press('ArrowDown'), S.boardSel);
// A card older than the ones Done draws is drawn while it is the chosen one.
board(...[...Array(40).keys()].map((i) => card('T-' + (100 + i), 'done'))); S.boardSel = 'T-139'; S.boardUnfold.done = true;
console.log('old', !!byData(boardView({ name: S.m }, {}), 'card', 'T-139'));
`
	want := "chosen T-5 T-5\n" +
		"moved T-5 T-5 bcard sel\n" +
		"folded T-5 lane:done\n" +
		"gone - true T-1\n" +
		"old true"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// With a chat open, a press focuses a card before it clicks it, so focus alone
// must not move the lanes; an arrow makes room beside the panel.
func TestOnlyAKeyMakesRoomBesideTheOpenChat(t *testing.T) {
	js := boardKeysJS(t) + `
const view = () => boardView({ name: S.m }, {});
const style = () => find(view(), (n) => n.props.id === 'board').props.style;
const room = () => style().includes('padding-right: 440px');
S.boardOpen = S.boardSel = 'T-2';
byData(view(), 'card', 'T-5').props.onfocusin(); console.log('card', S.boardSel, room());
find(view(), (n) => n.props['data-stop'] === 'lane:done').props.onfocusin(); console.log('lane', S.boardSel, room());
document.querySelector('[data-stop="T-2"]').focus(); press('ArrowDown'); console.log('arrow', S.boardSel, room());
openBoardChat(boardTask('T-4')); console.log('opened', S.boardOpen, room());
// A lane unfolded by key chooses a card, which must show beside the panel.
find(view(), (n) => n.props['data-stop'] === 'lane:done').props.onclick({ detail: 0 }); console.log('unfolded', S.boardSel, room());
`
	want := "card T-5 false\n" +
		"lane lane:done false\n" +
		"arrow T-3 true\n" +
		"opened T-4 false\n" +
		"unfolded T-7 true"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A lane that unfolds with no card chosen in it is still where the next arrow
// starts from: left and right go to the lane beside, down to its first card.
func TestAnArrowStartsFromAnUnfoldedLane(t *testing.T) {
	js := boardKeysJS(t) + `
board(card('T-1', 'waiting'), card('T-4', 'building'));
S.boardSel = 'lane:backlog'; press('Enter');
console.log(!!S.boardUnfold.backlog, ['ArrowDown', 'ArrowUp', 'ArrowLeft', 'ArrowRight'].map((k) => { press(k); return S.boardSel; }).join(' '));
board(card('T-9', 'backlog'), card('T-10', 'backlog'), card('T-4', 'building'));
S.boardSel = 'lane:backlog'; press('ArrowDown'); console.log(S.boardSel);
`
	want := "true lane:backlog lane:backlog lane:backlog T-1\n" +
		"T-9"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A column that stacks two lanes is one line for up and down, and left and
// right go to the column beside it.
func TestArrowKeysWalkAStackedColumn(t *testing.T) {
	js := boardKeysJS(t) + `
S.board = { lanes: [{ id: 'waiting', name: 'Waiting' }, { id: 'blocked', name: 'Blocked' }, { id: 'building', name: 'Building' }],
  tasks: [card('T-1', 'waiting'), card('T-2', 'blocked'), card('T-4', 'building')] };
S.boardSel = 'T-1';
console.log(['ArrowDown', 'ArrowDown', 'ArrowUp', 'ArrowRight', 'ArrowLeft'].map((k) => { press(k); return S.boardSel; }).join(' '));
`
	if got := node(t, js); got != "T-2 T-2 T-1 T-4 T-1" {
		t.Errorf("got %q", got)
	}
}

// The list of keys, in Settings and the ? window, names the Board's.
func TestTheListOfKeysNamesTheBoards(t *testing.T) {
	js := boardKeysJS(t) + `
for (const r of keyRows().kids) console.log(r.kids.map(text).join(': '));
`
	got := node(t, js)
	for _, line := range []string{
		"↑ ↓ ← →: On the Board: choose a card; Enter opens it, or a folded lane",
		"J / K: Open the next or previous item in the list (on the Board: the card below or above)",
	} {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(line) + `$`).MatchString(got) {
			t.Errorf("missing %q in\n%s", line, got)
		}
	}
	if draw := fn(t, pageScript(t), "draw"); !regexp.MustCompile(`keepChosen\(\(\) => keepFocus`).MatchString(draw) {
		t.Error("a redraw does not keep the chosen card")
	}
}
