package web

import (
	"strings"
	"testing"
)

// Chat is the Lead's (T-413): C and the Chat button open it from every view,
// and only what names a member opens another's. Where the right bar is folded,
// a slim strip holds one ring for each seat.

// chatStripJS is a team with a Builder of two copies, one at work on T-1.
const chatStripJS = `
const two = [{ name: 'builder-1', displayName: 'Builder-1', status: 'working', task: 'T-1', running: true }, { name: 'builder-2', displayName: 'Builder-2', status: 'idle' }];
const crew = () => [member('lead'), member('builder', { copies: two }), member('reviewer')];
const task = (n, more) => Object.assign({ id: 'T-' + n, kind: 'conversation', title: 'Task ' + n, member: 'lead', state: 'open', lane: 'running', phase: 'running' }, more);
function start(more, fac) { show(more, Object.assign({ members: crew(), items: [task(1), task(2)] }, fac)); }
boardView = () => h('p'); analyticsView = () => h('p');
const chatButton = () => q('[data-view="chat"]');
`

func TestCAndTheChatButtonOpenTheLeadsChat(t *testing.T) {
	got := wired(t, chatStripJS+`
const ways = [['C', () => press('c')], ['button', () => click(chatButton())]];
for (const [name, go] of ways) {
  for (const from of ['tasks', 'board', 'analytics', 'chat']) {
    start({ mode: from, m: 'builder' }); go(); paint(); say(name, from, S.mode, S.m, location.search.includes('m=lead'));
  }
  // A click on a card, with the Builder at work on it and with nobody.
  for (const id of ['T-1', 'T-2']) {
    start({ mode: 'board', m: 'lead', boardOpen: '' }); openBoardChat({ id }); paint(); const was = S.m;
    go(); paint(); say(name, 'card', id, was, '->', S.mode, S.m, '[' + S.boardOpen + ']');
  }
}
start({ mode: 'chat', m: 'lead' }); document.activeElement.blur(); press('c'); paint(); say('in the Lead’s chat', S.mode, S.m, document.activeElement.id);
`)
	want := `C tasks chat lead true
C board chat lead true
C analytics chat lead true
C chat chat lead true
C card T-1 builder -> chat lead []
C card T-2 lead -> chat lead [T-2]
button tasks chat lead true
button board chat lead true
button analytics chat lead true
button chat chat lead true
button card T-1 builder -> chat lead []
button card T-2 lead -> chat lead [T-2]
in the Lead’s chat chat lead say`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestWhatNamesAMemberStillOpensThatMember(t *testing.T) {
	got := wired(t, chatStripJS+`
start({ mode: 'board' }); openBoardChat({ id: 'T-1' }); paint();
// Full screen, from the Board's panel: the same button, without drawing the panel.
const full = fullButton(); app.appendChild(full); click(full); paint(); say('full screen', S.mode, S.m, S.chatAlone, S.boardOpen);
S.chatAlone = false;
start({ mode: 'tasks', m: 'builder' }); click(button('Builder', q('.hd'))); paint(); say('name', S.mode, S.m);
for (const k of ['2', '3', '1']) { start({ mode: 'board' }); press(k); paint(); say(k, S.mode, S.m); }
location.pathname = '/f/team'; location.search = '?m=builder&view=chat'; S.m = 'lead'; S.mode = 'tasks'; readAddress(); say('reload', S.mode, S.m);
start({ mode: 'chat', m: 'builder' }); location.search = '?m=reviewer&view=chat'; fire('popstate', window); say('back', S.mode, S.m);
`)
	want := `full screen chat builder true T-1
name chat builder
2 chat builder
3 chat reviewer
1 chat lead
reload chat builder
back chat reviewer`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTheFoldedBarIsAStripOfSeats(t *testing.T) {
	got := wired(t, chatStripJS+`
const strip = () => q('.strip');
const seats = () => strip().querySelectorAll('[data-seat]');
const line = (b) => b.getAttribute('data-seat') + (b.getAttribute('aria-pressed') === 'true' ? '*' : '') + ' ' + b.getAttribute('title') + (b.querySelector('.sdot.you') ? ' (warm)' : b.querySelector('.sdot') ? ' (green)' : '') + (b.getAttribute('aria-label') === b.getAttribute('title') ? '' : ' NO LABEL');
innerWidth = 1728; store['rigroll.barShut'] = '1';
start({ mode: 'chat', m: 'builder', copySel: { builder: 'builder-2' } });
say(seats().map(line).join(' | '));
say('lead apart', strip().querySelectorAll('.strip-list [data-seat]').map((b) => b.getAttribute('data-seat')).join());
say('row', !!q('.tm'), q('.fgrid').classList.contains('withstrip'));
start({ mode: 'chat', m: 'builder', copySel: {} });
say('all copies', seats().filter((b) => b.getAttribute('aria-pressed') === 'true').map((b) => b.getAttribute('data-seat')).join());
click(seats()[1]); paint(); say('click', S.mode, S.m, S.copySel.builder, !!q('#rbar'), seats()[1].getAttribute('aria-pressed'), store['rigroll.barShut']);
// Who waits: the one who asked, else the task's member, else the Lead.
const card = (n, more) => Object.assign({ id: 'D-' + n, kind: 'merge', question: 'Q' }, more);
const items = { 'T-1': { id: 'T-1', decisions: [card(1, { kind: 'ask', from: 'builder' })], blocks: [] }, 'S-2': { id: 'S-2', decisions: [], blocks: [] } };
start({ mode: 'chat', items }, { items: [task(1), task(2), { id: 'S-2', member: 'reviewer' }], waiting: [{ item: 'T-1', decision: 'D-1' }, { item: 'S-2', decision: 'D-2' }] });
say('waits', seats().filter((b) => b.querySelector('.sdot.you')).map(line).join(' | '));
start({ mode: 'chat', items: {} }, { waiting: [{ item: 'T-9', decision: 'D-9' }] });
say('nobody named', seats().filter((b) => b.querySelector('.sdot.you')).map((b) => b.getAttribute('data-seat')).join());
// A task's page has no open chat, so no ring is marked there.
start({ mode: 'tasks' }); say('tasks', !!strip(), seats().filter((b) => b.getAttribute('aria-pressed') === 'true').length);
for (const mode of ['board', 'analytics']) { start({ mode }); say(mode, !!strip()); }
start({ mode: 'chat', chatAlone: true }); say('alone', !!strip()); S.chatAlone = false; paint();
click($('bar-toggle')); paint(); say('open', !!strip(), q('.fgrid').classList.contains('withstrip'));
for (const w of [1475, 1000]) {
  innerWidth = w; start({ mode: 'chat', barOver: false }); say(w, !!strip(), !!q('#rbar'));
  click($('bar-toggle')); paint(); say(w, 'over', !!strip(), !!q('#rbar .tm'));
}
`)
	want := `lead Lead, idle | builder-1 Builder-1, T-1, working (green) | builder-2* Builder-2, ready | reviewer Reviewer, when needed
lead apart builder-1,builder-2,reviewer
row false true
all copies builder-1,builder-2
click chat builder builder-1 false true 1
waits builder-1 Builder-1, T-1, waiting on you (warm) | reviewer Reviewer, waiting on you (warm)
nobody named lead
tasks true 0
board false
analytics false
alone false
open false false
1475 true false
1475 over true true
1000 true false
1000 over true true`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTheOpenBarStartsWithTheTeam(t *testing.T) {
	got := wired(t, chatStripJS+`
const parts = () => q('#rbar').children.filter((c) => c.className !== 'rtop').map((c) => c.className).join();
for (const w of [1728, 1000]) {
  innerWidth = w;
  for (const mode of ['chat', 'tasks', 'board']) {
    start({ mode, barOver: true }, { waiting: [{ item: 'T-1', decision: 'D-1', question: 'Q' }] });
    say(w, mode, parts(), !!q('#rbar #open-models'), !!q('#rbar .tm-foot'));
  }
}
`)
	want := `1728 chat tm,rnews,foryou true true
1728 tasks tm,rnews,foryou true true
1728 board rnews,foryou false false
1000 chat tm,rnews,foryou true true
1000 tasks tm,rnews,foryou true true
1000 board rnews,foryou false false`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Where the page flows the strip sticks above the notices: taller, the page's
// end would push the Lead out of sight.
func TestTheStripEndsAboveTheNotices(t *testing.T) {
	want(t, barJS(t, "stripPlace")+`
const strip = { style: {} }; let notices = null, innerWidth = 1000;
const document = { querySelector: (s) => (s === '.strip-in' ? strip : notices) };
stripPlace(); console.log('[' + (strip.style.maxHeight || '') + ']');
notices = { offsetHeight: 114 }; stripPlace(); console.log(strip.style.maxHeight);
strip.style = {}; innerWidth = 1440; stripPlace(); console.log('[' + (strip.style.maxHeight || '') + ']');
`,
		"[]", "calc(100vh / var(--scale) - 114px)", "[]")
}
