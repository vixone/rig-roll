package web

import (
	"strings"
	"testing"
)

// The bar under a team's page (T-399): what is under way, the box, and the
// week's limit.

// barJS is the bar's code cut from the page, with a tree for h().
func barJS(t *testing.T, names ...string) string {
	t.Helper()
	src := pageScript(t)
	js := treeJS
	for _, name := range names {
		js += fn(t, src, name)
	}
	return js
}

func want(t *testing.T, js string, lines ...string) {
	t.Helper()
	if got := node(t, js); got != strings.Join(lines, "\n") {
		t.Errorf("got\n%s\nwant\n%s", got, strings.Join(lines, "\n"))
	}
}

// The first row counts the tasks under way as the Board has them and names
// the first one in line, in plain words also when there is none; while the
// team is paused or held it does not read as if work goes on. A click opens
// the Board.
func TestTheBarSaysWhatIsUnderWayAndNext(t *testing.T) {
	want(t, barJS(t, "underRow")+`
let mode = ''; const setMode = (m) => { mode = m; };
const task = (id, lane, more) => Object.assign({ id, kind: 'conversation', lane, title: 'Title ' + id }, more);
const row = (items, more) => underRow(Object.assign({ items }, more));
const say = (items, more) => { const r = row(items, more); console.log(r.props.class + ': ' + text(r)); };
const off = ['backlog', 'owner', 'done', 'stopped', 'blocked'].map((l, i) => task('T-' + (20 + i), l));
const busy = [task('T-1', 'build'), task('T-2', 'lead'), task('T-3', 'merging'), task('T-4', 'handed'),
  task('T-5', 'blocked', { goal: { pieces: [{ id: 'T-9' }] } }), task('T-9', 'build', { partOf: 'T-5' }), { id: 'B-1', kind: 'part' }];
const line = [task('T-7', 'waiting', { queue: 2 }), task('T-6', 'waiting', { queue: 1 })];
say(busy.concat(line, off));
say(busy);
say(line.concat(off));
say([]);
say(busy.concat(line), { pause: { at: '' } });
say(busy, { teamHeld: true });
say([{ id: 'T-1', kind: 'conversation', state: 'open', title: 'x' }]); // a server with an older rig-roll
const r = row(busy.concat(line));
r.props.onclick(); console.log(r.props.id + ' ' + r.tag + ' ' + mode);
`,
		"under: 5 under way. Next: Title T-6",
		"under: 5 under way. Nothing is next in line.",
		"under still: Nothing under way. Next: Title T-6",
		"under still: Nothing under way, and nothing next in line.",
		"under still: 5 on hold. Next: Title T-6",
		"under still: 5 on hold. Nothing is next in line.",
		"under still: The Board shows what is under way.",
		"under-way button board")
}

// Which rows and which box each view has: in Chat the chat's own box, on the
// other views the box to the Lead; none on the New task page or beside a
// Board panel on the Lead's chat; with the chat alone only the box.
func TestEachViewHasOneBoxForEachMember(t *testing.T) {
	want(t, barJS(t, "footBar", "toEndButton", "chatAlone", "curOpenId")+`
const underRow = () => h('i', { id: 'under' }), weekRow = () => h('i', { id: 'week' }), lead = () => 'lead';
const chatBox = (mem) => h('i', { id: 'say-' + mem.name }), tellBox = () => h('i', { id: 'tell' });
const LEAD = { name: 'lead', lead: true }, B = { name: 'builder' };
let S;
const see = (what, mem, more) => {
  S = Object.assign({ m: mem.name, open: {}, boardOpen: '', chatAlone: false }, more);
  const v = footBar({}, mem);
  console.log(what + ': ' + v.kids.map((k) => k.props.id).join(' ') + ' ' + v.tag + '.' + v.props.class);
};
see('chat', B, { mode: 'chat' });
see('alone', LEAD, { mode: 'chat', chatAlone: true });
see('board', LEAD, { mode: 'board' });
see('board, lead panel', LEAD, { mode: 'board', boardOpen: 'T-1' });
see('board, builder panel', B, { mode: 'board', boardOpen: 'T-1' });
see('analytics', LEAD, { mode: 'analytics', chatAlone: true });
see('new task', LEAD, { mode: 'tasks' });
see('open task', LEAD, { mode: 'tasks', open: { lead: 'T-1' } });
see('member, nothing open', B, { mode: 'tasks' });
`,
		"chat: to-end under say-builder week footer.footbar",
		"alone: to-end say-lead footer.footbar",
		"board: under tell week footer.footbar",
		"board, lead panel: under week footer.footbar",
		"board, builder panel: under tell week footer.footbar",
		"analytics: under tell week footer.footbar",
		"new task: to-end under week footer.footbar",
		"open task: to-end under tell week footer.footbar",
		"member, nothing open: to-end under tell week footer.footbar")
}

// The box to the Lead has Attach and Send and the Lead's own draft, so what
// was typed on the Board is in the Lead's chat. A chat's box keeps Steer and
// Stop while its member works.
func TestTheBarsBoxes(t *testing.T) {
	want(t, barJS(t, "tellBox", "chatBox", "composer", "attachButton", "theLead")+`
const lead = () => 'lead', send = (m) => console.log('send ' + m), stopMember = () => console.log('stop'), attRow = () => null;
const chatCopy = () => null, panelCopy = () => null, addFiles = (f, key) => console.log('add ' + f + ' ' + key);
const S = { m: 'lead', drafts: { lead: 'typed on the Board' }, atts: {}, sending: false, fac: {} };
const area = (v) => all(v, (n) => n.tag === 'textarea')[0];
const buttons = (v) => all(v, (n) => n.tag === 'button');
const file = (v) => all(v, (n) => n.tag === 'input' && n.props.type === 'file')[0];
const tell = tellBox(), t = area(tell);
console.log([t.props.id, t.props.rows, t.props.placeholder, t.props.value, buttons(tell).map(text)].join(' | '));
file(tell).props.onchange({ target: { files: 'a.png' } });
tell.props.ondrop({ preventDefault() {}, dataTransfer: { files: 'b.png' } });
t.props.onkeydown({ key: 'Enter', preventDefault() {} });
buttons(tell)[0].props.onclick();
const mem = { name: 'lead', displayName: 'Lead', status: 'idle' };
const idle = chatBox(mem, true);
console.log([area(idle).props.id, area(idle).props.rows, area(idle).props.value, area(idle).props.title, buttons(idle).map(text)].join(' | '));
const busy = chatBox(Object.assign({}, mem, { status: 'working' }), true);
console.log(area(busy).props.placeholder + ' | ' + buttons(busy).map(text).join() + ' | ' + all(busy, (n) => n.props.class === 'cbox busy').length);
buttons(busy)[0].props.onclick(); buttons(busy)[1].props.onclick();
console.log(area(chatBox(mem, false)).props.rows);
`,
		"tell | 1 | Tell the Lead what you want | typed on the Board | Send",
		"add a.png lead",
		"add b.png lead",
		"send tell",
		"send tell",
		"say | 1 | typed on the Board | Enter sends · Shift+Enter for a new line · paste or drop files | Send",
		"Steer the current run | Stop,Steer | 1",
		"stop",
		"send chat",
		"2")
}

// Send in the box to the Lead posts to the Lead with the files, whoever's tab
// is open, and then opens the Lead's chat. It stays where it is when the
// message is refused or another team is open by then.
func TestSendingFromTheBarOpensTheLeadsChat(t *testing.T) {
	want(t, barJS(t, "send", "boxOf", "facPath", "browserZone")+`
const lead = () => 'lead', cur = () => ({ name: 'builder' }), render = () => {}, toast = (m) => console.log('toast ' + m);
const syncBox = () => {}, loadFactory = () => {}, loadItem = () => {}, syncAddress = () => {};
const pickMember = (m) => console.log('open chat ' + m), focusAfterDraw = (id) => console.log('focus ' + id);
const box = { value: 'x' };
const document = { getElementById: (id) => (id === 'tell' ? box : null) };
let answer = () => ({});
async function api(method, path, b) { console.log(path + ' ' + b.member + ' ' + b.text + ' ' + JSON.stringify(b.files) + ' ' + b.new); return answer(); }
const S = { view: 'factory', fid: 'f', m: 'builder', mode: 'board', drafts: {}, atts: {}, sending: false };
const type = () => { S.drafts.lead = 'Fix it [image-1]'; S.atts.lead = [{ path: '/up/1.png', isImage: true, n: 1 }]; };
(async () => {
  type(); await send('tell');
  console.log('[' + S.drafts.lead + '] ' + S.atts.lead.length + ' [' + box.value + '] ' + S.sending + ' ' + S.toEnd);
  type(); answer = () => { throw new Error('refused'); }; await send('tell');
  console.log(S.drafts.lead + ' ' + S.atts.lead.length);
  type(); answer = () => { S.fid = 'g'; return {}; }; await send('tell');
})();
`,
		"/api/f/f/say lead Fix it [image-1] [\"/up/1.png\"] false",
		"open chat lead",
		"focus say",
		"[] 0 [] false true",
		"/api/f/f/say lead Fix it [image-1] [\"/up/1.png\"] false",
		"toast refused",
		"Fix it [image-1] 1",
		"/api/f/f/say lead Fix it [image-1] [\"/up/1.png\"] false")
}

// The Lead's files and picture marks go to the box that is drawn: the bar's
// on the Board, the chat's elsewhere.
func TestTheLeadsDraftHasOneBox(t *testing.T) {
	want(t, barJS(t, "boxOf")+`
const lead = () => 'lead';
let drawn = ['say', 'tell'];
const document = { getElementById: (id) => (drawn.includes(id) ? id : null) };
console.log([boxOf('lead'), boxOf('builder'), boxOf('c:lead')].join(' '));
drawn = ['say']; console.log(boxOf('lead'));
`,
		"tell say ", "say")
}

// weekJS is the third row's code, with plans to show in it.
func weekJS(t *testing.T) string {
	t.Helper()
	return barJS(t, "weekRow", "weekOf", "fullAgain", "planKnown", "money") + `
let opened = '';
const openSettings = (p) => { opened = p; }, planBox = (b, up) => Object.assign(b, { up });
const at = '2999-01-02T12:00:00Z', past = new Date(Date.now() - 3600e3).toISOString();
const day = new Date(at).toLocaleDateString([], { month: 'short', day: 'numeric' });
const lim = (label, percent, resetAt) => ({ label, percent, resetAt: resetAt === undefined ? at : resetAt });
const claude = (...limits) => ({ name: 'Claude', kind: 'plan', limits });
const gpt = (...limits) => ({ name: 'ChatGPT', kind: 'plan', limits });
const S = { hub: null };
const row = (f, ...providers) => { S.hub = { plan: { warnAt: 80, providers } }; return weekRow(Object.assign({ spend: 178, pauseAtPercent: 90 }, f)); };
const say = (f, ...providers) => {
  const r = row(f, ...providers);
  const fill = all(r, (n) => n.tag === 'i')[0], mark = all(r, (n) => n.tag === 'u')[0];
  console.log(r.kids.filter((k) => typeof k === 'object' && k.props.class !== 'wk-bar').map((k) => text(k) + (k.props.style && /--you/.test(k.props.style) ? '!' : '')).join(' | ').split(day).join('DAY')
    + (fill ? ' [' + fill.props.style + (mark ? ' ' + mark.props.style : '') + ']' : ''));
};
`
}

// The row shows the week's limit with the least left, the pause mark, when it
// is full again and today's spend; a shorter limit past its warning point is
// said too; with no plan limit, and for a team on a server, only the spend.
func TestTheBarSaysWhatIsLeftOfTheWeek(t *testing.T) {
	want(t, weekJS(t)+`
say({}, claude(lim('5-hour', 30), lim('Weekly', 74)));
say({}, gpt(lim('Weekly', 40)), claude(lim('Weekly', 74), lim('5-hour', 30)));
say({}, claude(lim('5-hour', 84.5), lim('Weekly', 56)));
say({}, claude(lim('5-hour', 84), lim('Weekly', 85), lim('Fable', 91)), gpt(lim('Weekly', 82)));
say({ pauseAtPercent: 0 }, claude(lim('Weekly', 100)));
say({}, claude(lim('Weekly', 56, past), lim('5-hour', 90)));
say({ spendLimit: 200 }, { name: 'Claude', kind: 'key', limits: [] });
say({ far: 'srv', spendLimit: 500 }, claude(lim('Weekly', 74)));
say({});
`,
		"This week | 26% left, full again on DAY | $178.00 today [width: 26% left: 10%]",
		"Claude this week | 26% left, full again on DAY | $178.00 today [width: 26% left: 10%]",
		"This week | 44% left, full again on DAY | 5-hour limit: 16% left! | $178.00 today [width: 44% left: 10%]",
		"Claude this week | 15% left, full again on DAY! | Claude Fable limit: 9% left! | $178.00 today [width: 15%; background: var(--you) left: 10%]",
		"This week | 0% left, full again on DAY! | $178.00 today [width: 0%; background: var(--you)]",
		"This week | not known yet | 5-hour limit: 10% left! | $178.00 today",
		"$178.00 of $200.00 today!",
		"$178.00 of $500.00 today",
		"$178.00 today")
}

// The row is the button that opens the panel of all limits upwards; it says
// its words to a screen reader and a click opens Settings, Members, under Spend.
func TestTheWeekRowOpensThePanelAndSettings(t *testing.T) {
	want(t, weekJS(t)+`
const r = row({ spendLimit: 200 }, claude(lim('Weekly', 74)));
console.log([r.props.id, r.tag, r.up, r.props['aria-describedby']].join(' '));
console.log(r.props['aria-label'].split(day).join('DAY'));
r.props.onclick(); console.log(opened);
`,
		"spend-open button true plan-panel",
		"This week: 26% left, full again on DAY. The team pauses with 10% left. $178.00 of $200.00 today. Open Settings, Members, under Spend",
		"spend")
}

// The panel opens above the bar's row, its right edge on the spend line's,
// placed by CSS alone; under the header of All factories it still opens
// downwards.
func TestThePlanPanelOpensUpwardsFromTheBar(t *testing.T) {
	want(t, planJS(t)+`
const pop = (v) => v.kids[1].props.style;
const up = planBox(h('button'), true), down = planBox(h('button'));
console.log(up.props.class + ' ' + /right: 0; bottom: 100%; padding-bottom: 8px/.test(pop(up)) + ' ' + /left:|top: 100%/.test(pop(up)));
console.log(down.props.class + ' ' + /left: 0; top: 100%; padding-top: 8px/.test(pop(down)));
const w = { className: up.props.class, getBoundingClientRect: () => ({ left: 200, right: 900 }), lastChild: { style: {} } };
const document = { documentElement: { clientWidth: 1000 }, querySelector: () => w };
planPlace(); console.log('left' in w.lastChild.style);
`,
		"planwrap up true false", "planwrap true", "false")
}

// Where the page flows the bar sticks to the bottom, above the notices.
func TestTheBarStaysAboveTheNotices(t *testing.T) {
	want(t, barJS(t, "footPlace")+`
const bar = { style: {} }; let strip = null, innerWidth = 1000;
const document = { querySelector: (s) => (s === '.footbar' ? bar : strip) };
footPlace(); console.log('[' + bar.style.bottom + ']');
strip = { offsetHeight: 61 }; footPlace(); console.log(bar.style.bottom);
innerWidth = 1440; footPlace(); console.log('[' + bar.style.bottom + ']');
`,
		"[]", "61px", "[]")
}

// Where the page flows, the chat is its scroll: a chat read at its end stays
// there, and what was just sent is shown wherever the page stood.
func TestWhereThePageFlowsTheChatStaysAtItsEnd(t *testing.T) {
	want(t, barJS(t, "footFollows", "nearEnd", "pageFlows")+`
let innerWidth = 1000; const p = { scrollHeight: 3000, scrollTop: 0, clientHeight: 900 };
const document = { scrollingElement: p }, S = { mode: 'chat' };
console.log(footFollows()); S.toEnd = true; console.log(footFollows() + ' ' + footFollows());
p.scrollTop = 2100; console.log(footFollows());
innerWidth = 1440; console.log(footFollows()); innerWidth = 1000;
S.mode = 'board'; S.toEnd = true; console.log(footFollows() + ' ' + S.toEnd);
// An open menu stands at the top: the page stays on it.
S.mode = 'chat'; S.moreOpen = true; console.log(footFollows()); S.moreOpen = false; console.log(footFollows());
`, "false", "true false", "true", "false", "false false", "false", "true")
}
