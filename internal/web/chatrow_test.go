package web

import (
	"strings"
	"testing"
)

// chatRowJS is a member's own chat, as the Chat view draws it (T-169), with
// a seat at each number of copies.
func chatRowJS(t *testing.T) string {
	t.Helper()
	return panelJS(t) + `
S.mode = 'chat';
const seat = (n, more) => Object.assign({}, BUILDER, { copies: BUILDER.copies.slice(0, n) }, more);
const LEAD = { name: 'lead', lead: true, displayName: 'Lead', handoverTokens: 175000, status: 'idle', model: 'anthropic/claude-opus-5-5', running: true, context: { tokens: 12000, window: 1000000 },
  copies: [{ name: 'lead', displayName: 'Lead', task: '', status: 'idle', running: true }] };
const NONE = seat(0, { status: 'idle', context: {} });
const draw = (mem) => { S.m = mem.name; S.mode = 'chat'; return chatPane(mem, LK, true); };
const cls = (n, c) => find(n, (x) => (x.props.class || '').split(' ').includes(c));
const rows = (pane) => { const at = pane.kids.findIndex((k) => k.props.id === 'feed'); return pane.kids.slice(0, at); };
const menuOf = (pane) => find(pane, (n) => n.props.id === 'more-menu');
const itemsOf = (pane) => all(menuOf(pane), (n) => n.props.role === 'menuitem');
`
}

// One row stands above the messages: the copy (one runs, or one is chosen)
// or the member, its task, stage and time or its state, the model, the
// context, Compact, Fresh start and More (chatbar_test.go has the last
// ones). Another row shows only for several copies, none, a hold or another
// model.
func TestAMembersChatHasOneCalmRow(t *testing.T) {
	js := chatRowJS(t) + `
const hold = { wait: 'Held: 1 is the highest.', kind: 'highest' };
const line = (what, mem) => {
  console.log(what + ': ' + rows(draw(mem)).map((r) => r.kids.map(text).filter(Boolean).join('|')).join(' / '));
};
line('lead', LEAD);
line('lead at work', Object.assign({}, LEAD, { status: 'working', working: 1, copies: [{ name: 'lead', displayName: 'Lead', status: 'working' }] }));
line('none', NONE);
line('off', Object.assign({}, NONE, { pin: { n: 0, by: 'owner' } }));
line('one', seat(1));
line('one idle', seat(1, { status: 'idle', copies: [BUILDER.copies[2]] }));
line('one ended', seat(1, { status: 'ended', copies: [{ name: 'builder-1', displayName: 'Builder-1', status: 'ended' }] }));
line('held', seat(1, { hold }));
line('other model', seat(1, { runsOn: 'Runs on sonnet until 14:00.' }));
line('two', seat(2, { working: 2 }));
S.copySel.builder = 'builder-2';
line('two, one chosen', seat(2, { working: 2, hold }));
S.copySel.builder = 'builder-9';
line('chosen copy gone', seat(2, { working: 2 }));
S.feeds.builder = [{ copy: 'builder-1', text: 'a' }, { copy: 'builder-2', text: 'b' }];
console.log(all(draw(seat(2)), (n) => n.props.class === 'entry').map(text).join(','));
// The line under the messages is about the same copy as the row.
const live = (mem) => { const l = cls(draw(mem), 'live'); return l ? text(l) : 'none'; };
const more3 = [live(seat(1)), live(seat(3))];
S.copySel.builder = 'builder-3'; more3.push(live(seat(3)));
console.log(more3.join(', '));
S.copySel.builder = '';
const pane = draw(seat(1)), row = pane.kids[0];
console.log(row.props['data-row'] + ' ' + all(row, (n) => n.tag === 'button').map((b) => b.props.id + '=' + (b.props['aria-label'] || text(b))).join(',')
  + ' ' + all(pane, (n) => n.tag === 'button' && text(n) === 'Settings').length);
// The same code draws the Board's row.
S.mode = 'board'; S.boardOpen = 'T-5';
console.log(text(panelWho(BUILDER, LK, NOW)));
S.boardOpen = '';
// The context keeps its colours there, and only the model gives way to it.
S.boardOpen = 'T-5';
const ctx = (tokens) => cls(panelWho(seat(1, { context: { tokens, window: 1000000 } }), LK, NOW), 'panel-ctx').props.style;
console.log(ctx(12000) + ', ' + ctx(150000) + ', ' + ctx(175000));
const q = cls(panelWho(seat(1), LK, NOW), 'panel-quiet');
console.log(q.kids.map((k) => text(k) + ' [' + (k.props.class || '') + '] ' + k.props.style.split(';')[0]).join(' | '));
`
	const quiet = "|opus-5-5|12k of 1M|CompactFresh start"
	want := "lead: Lead|idle" + quiet + "\n" +
		"lead at work: Lead|working" + quiet + "\n" +
		"none: Builder|idle|opus-5-5|No context figures yet|CompactFresh start / No copy runs now. One starts when work comes for Builder.\n" +
		"off: Builder|idle|opus-5-5|No context figures yet|CompactFresh start / Off: fixed at 0 copies by you. No work goes to this seat.\n" +
		"one: Builder-1|T-5 building · 2 h" + quiet + "\n" +
		"one idle: Builder-3|idle" + quiet + "\n" +
		"one ended: Builder-1|ended" + quiet + "\n" +
		"held: Builder-1|T-5 building · 2 h" + quiet + " / Held: 1 is the highest.\n" +
		"other model: Builder-1|T-5 building · 2 h" + quiet + " / Runs on sonnet until 14:00.\n" +
		"two: Builder|2 working" + quiet + " / All copiesBuilder-1 · T-5 buildBuilder-2 · T-6 build\n" +
		"two, one chosen: Builder-2|T-6 waiting on you · 5 min" + quiet + " / All copiesBuilder-1 · T-5 buildBuilder-2 · T-6 build|Held: 1 is the highest.\n" +
		"chosen copy gone: Builder|2 working" + quiet + " / All copiesBuilder-1 · T-5 buildBuilder-2 · T-6 build\n" +
		"a,b\n" +
		"Builder-1 is working, Builder is working, none\n" +
		"who ctx-compact=Compact,ctx-fresh=Fresh start,more-btn=More,chat-full=Full screen 0\n" +
		"Builder-1building · 2 hopus-5-5 · 12k of 1M\n" +
		"null, color: var(--you), color: var(--bad)\n" +
		"opus-5-5 ·  [panel-model] flex: 1 1 0 | 12k of 1M [] flex: none"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The More menu of a member's own chat: its entries and what each does,
// Escape (only the menu), a press outside, and the ways out that must not
// leave it open. Typed text stays through all.
func TestTheMoreMenuOfAMembersChat(t *testing.T) {
	src := pageScript(t)
	js := chatRowJS(t) + `
S.drafts.builder = 'half a sentence';
const say = (pane) => find(pane, (n) => n.props.id === 'say').props.value;
const names = (pane) => itemsOf(pane).map((b) => text(b) + (b.props['aria-disabled'] ? ' (off)' : '')).join(' | ');
{
  const busy = seat(1), idle = seat(1, { status: 'idle', copies: [BUILDER.copies[2]] });
  console.log(!!menuOf(draw(busy)));
  find(draw(busy), (n) => n.props.id === 'more-btn').props.onclick();
  console.log(S.moreOpen + ' ' + focused + ' ' + menuOf(draw(busy)).props.style.includes('right: 16px;') + ' ' + (menuOf(draw(busy)).props.onkeydown === moreKey));
  console.log(names(draw(busy)));
  itemsOf(draw(busy))[1].props.onclick(); S.moreOpen = true; itemsOf(draw(busy))[2].props.onclick();
  console.log(actions.join(',') + ' ' + S.moreOpen);
  actions.length = 0; S.moreOpen = true;
  console.log(names(draw(LEAD)));
  const pick = (i) => { S.settings = null; S.revealNext = ''; S.sizeFor = ''; S.moreOpen = true; const b = itemsOf(draw(idle))[i]; b.props.onclick(); return text(b.kids[0]) + ' ' + S.moreOpen + ' ' + [S.settings, S.revealNext, S.sizeFor].filter(Boolean).join(','); };
  console.log([0, 1, 2, 3, 4].map(pick).join(' | ') + ' ' + actions.join(','));
  // Escape under Settings is not the menu's.
  S.moreOpen = true; console.log(moreEscape());
  S.settings = null; focused = '';
  console.log(moreEscape() + ' ' + S.moreOpen + ' ' + focused + ' ' + moreEscape() + ' ' + S.mode);
  S.moreOpen = true; moreOutside({ target: { closest: () => true } }); const inside = S.moreOpen;
  moreOutside({ target: { closest: () => null } });
  console.log(inside + ' ' + S.moreOpen);
  S.moreOpen = true; setMode('board'); setMode('chat');
  console.log(S.mode + ' ' + S.moreOpen + ' ' + say(draw(idle)));
}
`
	want := "false\n" +
		"true more-0 true true\n" +
		"Change modelclaude-opus-5-5 | Compact12k of 1M used · fresh start at 175k | Fresh start | How many copiesrig-roll decides, 2 to 4 | Settings for Builder\n" +
		"compact,fresh false\n" +
		"Change modelclaude-opus-5-5 | Compact12k of 1M used · fresh start at 175k | Fresh start | Settings for Lead\n" +
		"Change model false agent,model-q | Compact false  | Fresh start false  | How many copies false members,builder | Settings for Builder false agent compact,fresh\n" +
		"false\n" +
		"true false more-btn false chat\n" +
		"true false\n" +
		"chat false half a sentence"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	// Keys can leave the chat with the menu open; it must not come back.
	for _, name := range []string{"pickMember", "setMode", "openSettings", "readAddress", "goHome", "openFactory"} {
		if !strings.Contains(fn(t, src, name), "S.moreOpen = false;") {
			t.Errorf("%s leaves the More menu open", name)
		}
	}
	if strings.Contains(src, "contextMeter") || strings.Contains(src, "'live session'") {
		t.Error("the old header or context bar is still in the page")
	}
}

// Compact and Fresh start act on the copy the row names, working or not
// (T-284): never on the seat's first copy while another one is chosen.
func TestCompactAndFreshStartActOnTheCopyTheRowNames(t *testing.T) {
	js := chatRowJS(t) + fn(t, pageScript(t), "memberAction") + `
function loadFactory() {}
const act = (pane) => {
  calls = [];
  const two = itemsOf(pane).filter((b) => /^(Compact|Fresh start)/.test(text(b)));
  two.forEach((b) => { S.moreOpen = true; b.props.onclick(); });
  S.moreOpen = true;
  return menuOf(pane).props['aria-label'] + ': ' + (calls.map((c) => c.replace('POST /api/f/team/members/', '')).join(', ') || 'nothing');
};
S.moreOpen = true;
const idle = BUILDER.copies.map((c) => Object.assign({}, c, { status: 'idle' }));
for (const name of ['builder-2', 'builder-3', '']) {
  S.copySel.builder = name;
  console.log(act(draw(seat(3))));
}
console.log(act(draw(seat(3, { status: 'idle', copies: idle }))));
console.log(act(draw(seat(1, { status: 'idle', copies: [idle[2]] }))));
console.log(act(draw(LEAD)));
// The Board's panel names the copy on its task, chosen chip or not.
S.mode = 'board'; S.m = 'builder'; S.boardOpen = 'T-6'; S.copySel.builder = 'builder-1';
console.log(act(panelWho(seat(3, { status: 'idle', copies: idle }), LK, NOW)));
`
	own := "More for Builder-2: builder-2/compact {}, builder-2/fresh {}\n" +
		"More for Builder-3: builder-3/compact {}, builder-3/fresh {}\n" +
		"More for Builder: builder/compact {}, builder/fresh {}\n" +
		"More for Builder: builder/compact {}, builder/fresh {}\n" +
		"More for Builder-3: builder-3/compact {}, builder-3/fresh {}\n" +
		"More for Lead: lead/compact {}, lead/fresh {}\n"
	want := own + "More for Builder-2: builder-2/compact {}, builder-2/fresh {}"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
