package web

import (
	"strings"
	"testing"
)

// Chat is the Lead's (T-413): C and the Lead's line in the bar open it from
// every view, and only what names a member opens another's.

// chatStripJS is a team with a Builder of two copies, one at work on T-1.
const chatStripJS = `
const two = [{ name: 'builder-1', displayName: 'Builder-1', status: 'working', task: 'T-1', running: true }, { name: 'builder-2', displayName: 'Builder-2', status: 'idle' }];
const crew = () => [member('lead'), member('builder', { copies: two }), member('reviewer')];
const task = (n, more) => Object.assign({ id: 'T-' + n, kind: 'conversation', title: 'Task ' + n, member: 'lead', state: 'open', lane: 'running', phase: 'running' }, more);
function start(more, fac) { show(more, Object.assign({ members: crew(), items: [task(1), task(2)] }, fac)); }
boardView = () => h('p'); analyticsView = () => h('p');
const leadLine = () => q('[data-member="lead"]');
`

func TestCAndTheLeadsLineOpenItsChat(t *testing.T) {
	got := wired(t, chatStripJS+`
const ways = [['C', () => press('c')], ['line', () => click(leadLine())]];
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
line tasks chat lead true
line board chat lead true
line analytics chat lead true
line chat chat lead true
line card T-1 builder -> chat lead []
line card T-2 lead -> chat lead []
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
