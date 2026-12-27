package web

import (
	"strings"
	"testing"
)

// barTeams is the open team, one of this computer and one of a server, with
// two cards waiting on the second and one on the third.
const barTeams = `
const T = (id, name, more) => Object.assign({ id, name, project: '/Users/o/' + name, status: 'idle', members: [], open: 0, done: 0 }, more);
const hub = { factories: [T('team', 'rig-roll'), T('b', 'Notes'), T('c', 'Road Race', { server: { id: 's', name: 'box' } })], waiting: [{ factory: 'b' }, { factory: 'b' }, { factory: 'c' }], links: [], servers: [] };
`

// No two teams show the same letters, in either case, and the order the cards
// stand in on the hub changes none of them.
func TestNoTwoTeamsShowTheSameLetters(t *testing.T) {
	wantSaid(t, `
const teams = ['rig-roll', 'Rig Room', 'Right', 'ri', 'RI', 'Notes', '', '!', 'Éa bc'].map((name, i) => ({ id: 'f' + i, name }));
const signs = teamLetters(teams);
say(teams.map((t) => signs[t.id]).join(' '));
say(JSON.stringify(teamLetters(teams.slice().reverse())) === JSON.stringify(signs));
say(new Set(Object.values(signs).map((s) => s.toLowerCase())).size === teams.length);
`, `rr Ri Rg r2 R3 No ? ?2 Éb
true
true`)
}

// The page's keys work beside the bar.
func TestEveryKeyWorksBesideTheBar(t *testing.T) {
	wantSaid(t, barTeams+`
const items = ['T-1', 'T-2'].map((id) => ({ id, member: 'lead', kind: 'conversation', title: 'Door ' + id, state: 'open', phase: 'running', decisions: [], blocks: [] }));
const on = (more) => show(Object.assign({ hub, modal: null, settings: null, jump: '', open: { lead: 'T-1' }, items: {} }, more), { items });
const key = (k, target) => { press(k, target); paint(); };
on({ mode: 'board' });
say(['c', 'b', 'a', 't'].map((k) => { key(k); return k + '=' + S.mode; }).join(' '));
key('j'); const down = S.open.lead; key('k'); say('j', down, 'k', S.open.lead);
key('/'); say('/', S.modal, document.activeElement === $('jump'));
key('Escape'); say('Esc', S.modal);
key(','); say(',', S.settings); key('Escape');
key('`+"`"+`'); say('folded', !!q('.side.folded')); key('`+"`"+`'); say('folded', !!q('.side.folded'));
on({ mode: 'chat', chatAlone: false });
key('f'); say('f', q('.shell').classList.contains('alone')); key('f'); say('f', q('.shell').classList.contains('alone'));
key('n'); say('n', S.modal);
`, `c=chat b=board a=analytics t=tasks
j T-2 k T-1
/ jump true
Esc 
, agent
folded true
folded false
f true
f false
n new`)
}

// Jump to a task keeps its words when it closes, for the Board, and the header
// shows them with a cross; Escape empties the box before it closes. The older
// tasks are in the window.
func TestJumpToATaskKeepsItsWordsForTheBoard(t *testing.T) {
	wantSaid(t, `
show({ mode: 'board', jump: '', modal: null }, { older: 3 });
click($('jump-open')); paint(); say(S.modal, $('older-btn').textContent);
const type = (words) => { $('jump').value = words; fire('input', $('jump')); paint(); };
type('door'); click($('jump-close')); paint(); say('closed', S.modal, S.jump, $('jump-open').getAttribute('title'));
click($('jump-reset')); paint(); say('reset', '[' + S.jump + ']', !!$('jump-reset'));
press('/'); paint(); type('door');
press('Escape', $('jump')); paint(); say('esc', S.modal, '[' + S.jump + ']');
press('Escape', $('jump')); paint(); say('esc', String(S.modal));
`, `jump Show older · 3
closed  door Jump to a task, now “door” (/)
reset [] false
esc jump []
esc null`)
}

// On the Board what waits in line stands first, in its order, and says its
// place; a stuck task says so.
func TestTheBoardStandsInLineOrder(t *testing.T) {
	wantSaid(t, `
const card = (id) => ({ id, title: id, lane: 'waiting' });
const item = (id, more) => Object.assign({ id, member: 'lead', title: id, state: 'open', phase: 'not-started' }, more);
show({ mode: 'board', board: { fid: 'team', lanes: [{ id: 'waiting', name: 'Waiting' }], tasks: ['T-4', 'T-3', 'T-2', 'T-1'].map(card) } },
  { items: [item('T-1', { queue: 1 }), item('T-2', { queue: 2 }), item('T-3', { stuck: true }), item('T-4')] });
for (const c of app.querySelectorAll('.bcard')) say(c.getAttribute('data-card'), c.textContent.includes('Next in line'), c.textContent.includes('In line 2'), c.textContent.includes('Stuck'));
`, `T-1 true false false
T-2 false true false
T-4 false false false
T-3 false false true`)
}

// treeOf is three factories of this computer and one of a server, linked, with
// Notes linked to the open one.
const treeOf = `
innerWidth = 1728;
const seat = (name, more) => member(name, more);
const fac_ = (id, name, more) => Object.assign({ id, name, project: '/Users/o/' + name, status: 'idle', members: [seat('lead'), seat('builder')], open: 0, done: 0, spend: 0 }, more);
const LAB = { id: 'lab', name: 'Lab', state: 'ok' };
const tree = (more) => Object.assign({ factories: [fac_('team', 'Shop'), fac_('b', 'Notes'), fac_('c', 'Race', { status: 'working', activity: 'Builder works on T-3.', card: { under: 2, tasks: [{ id: 'T-3', title: 'Laps' }] } }), fac_('lab~x', 'Far', { server: LAB })],
  servers: [Object.assign({ address: 'box', factories: [{}] }, LAB)], waiting: [{ factory: 'b', factoryName: 'Notes', item: 'T-1', decision: 'D-1', kind: 'Merge', question: 'Q?' }], links: [{ id: 'l1', from: 'team', to: 'b', prompt: 'old', ask: true, into: '' }] }, more);
const sent = () => calls.filter((c) => !c.startsWith('GET')).join(' ; ');
const kids = (id) => $('rail-' + id).closest('.side-fac').querySelectorAll('.side-kids button').map((b) => b.textContent + (b.getAttribute('aria-current') === 'page' ? '*' : '')).join(' | ');
const items = () => app.querySelectorAll('[role="menuitem"]').map((b) => b.textContent + (b.hasAttribute('disabled') || b.getAttribute('aria-disabled') === 'true' ? ' (off)' : ''));
const entry = (label) => click(app.querySelectorAll('[role="menuitem"]').find((b) => b.textContent.startsWith(label)));
`

// Every factory is a line; the open one shows its members, Board, Analytics and
// links under it, and the others do when they are unfolded, with the page left
// as it is.
func TestTheBarHoldsEveryFactory(t *testing.T) {
	wantSaid(t, treeOf+`
show({ hub: tree(), mode: 'chat' }, { name: 'Shop', open: 3 });
for (const b of app.querySelectorAll('.side-name')) say(b.textContent, b.getAttribute('aria-current') || '-');
say($('server-lab').textContent, '|', $('for-you').textContent);
say(kids('team'));
click($('fold-b')); paint(); say(kids('b')); say(S.fid, $('fold-b').getAttribute('aria-expanded'));
click($('fold-team')); paint(); say('folded', !!$('rail-team').closest('.side-fac').querySelector('.side-kids'));
click($('rail-team')); paint(); say('its name', !!$('rail-team').closest('.side-fac').querySelector('.side-kids'));
say($('rail-c').getAttribute('title').split('\n').join(' / '));
S.mode = 'tasks'; paint(); say(q('[data-view="board"]').getAttribute('aria-current'));
click(q('[data-key="b/m/builder"]')); say(S.fid, S.mode, S.m);
show({ hub: tree(), unfold: { b: true } }); click(q('[data-key="b/analytics"]')); say(S.fid, S.mode);
show({ hub: tree(), unfold: {} }); click($('rail-c')); say(S.fid);
`, `Shop true
Notes1 -
Race2 under way -
Faridle -
Lab | For you1
LLeadidle* | BBuilderwhen needed | Board3 open | Analytics | Notes
LLeadidle | BBuilderwhen needed | Board | Analytics | Shop
team true
folded false
its name true
~/Race / Builder works on T-3. / T-3 Laps
page
b chat builder
b analytics
c`)
}

// Folded, the bar is a strip: the logo unfolds it, each factory is a square, and
// the open one's members and views stand under its own.
func TestTheBarFoldsToAStrip(t *testing.T) {
	wantSaid(t, treeOf+`
show({ hub: tree(), mode: 'chat', m: 'builder' }, { name: 'Shop' });
$('side-fold').focus(); click($('side-fold')); paint(); say(q('.side').className, store['rigroll.sideShut'], document.activeElement.id);
say(q('.side').querySelectorAll('button').map((b) => (b.id || b.getAttribute('data-view') || b.getAttribute('data-seat')) + (b.getAttribute('aria-current') === 'page' ? '*' : '') + (b.querySelector('.dot') ? '!' : '')).join(' '));
say($('rail-b').getAttribute('aria-label'), '|', $('rail-lab~x').getAttribute('aria-label'));
$('app-logo').focus(); click($('app-logo')); paint(); say(q('.side').className, document.activeElement.id);
// In a narrow window the open bar lies over the page until the page is used.
innerWidth = 1180; paint(); say('narrow', q('.side').className);
click($('app-logo')); paint(); say(q('.side').className, store['rigroll.sideShut']);
press('Escape'); paint(); say(q('.side').className, document.activeElement.id);
click($('app-logo')); paint(); pressOutside(); paint(); say(q('.side').className);
click($('app-logo')); paint(); click(q('[data-view="board"]')); paint(); say(S.mode, q('.side').className);
`, `side folded 1 app-logo
app-logo for-you! rail-team lead builder* board analytics rail-b! rail-c rail-lab~x open-settings
Notes, ~/Notes, 1 card waits on you | Far, on Lab, No card waits on you
side side-fold
narrow side folded
side over 0
side folded app-logo
side folded
board side folded`)
}

// The logo's menu has what belongs to rig-roll itself, a factory's what can be
// done to it.
func TestTheBarsMenus(t *testing.T) {
	wantSaid(t, treeOf+`
const at = (hub, more) => { show(Object.assign({ hub, unfold: {}, moreOpen: false }, more), { name: 'Shop' }); paint(); };
at(tree(), { phone: { set: true, paired: true } }); click($('app-logo')); paint(); say(items().join(' | '), '|', document.activeElement.id);
at(tree(), { phone: { set: true, problem: 'Telegram refused it.' }, moreOpen: 'app' }); say(items()[0], '|', $('app-logo').getAttribute('title'));
for (const id of ['team', 'b', 'c', 'lab~x']) { at(tree(), { moreOpen: 'fac:' + id }); say(id, items().join(' | ')); }
at(tree({ factories: [fac_('team', 'Shop', { pause: { at: 'x' } })], links: [], waiting: [] }), { moreOpen: 'fac:team' }); say('alone', $('rail-team').textContent, items().join(' | '));
calls.length = 0; entry('Resume'); await settle(); say(sent());
at(tree(), { moreOpen: 'fac:c' }); entry('Pause all work'); paint(); say(S.modal, S.pauseFid); S.modal = null;
at(tree()); click($('more-fac-b')); paint(); press('Escape'); paint(); say(S.moreOpen, document.activeElement.id);
`, `Phonepaired | Servers1 | Keys? | Rebuild rig-roll | more-0
Phoneproblem | Phone: Telegram refused it.
team Pause all work | Link to… | Edit members | Move upAlt ↑ (off) | Move downAlt ↓ | Remove
b Pause all work | Link to… | Edit members | Move upAlt ↑ | Move downAlt ↓ | Remove
c Pause all work | Link to… | Edit members | Move upAlt ↑ | Move downAlt ↓ (off) | Remove
lab~x Link to… | Edit members | Remove
alone Shoppaused Resume | Edit members | Remove
POST /api/f/team/resume {}
pause c
false more-fac-b`)
}

// A link is made from the menu; it stands under both factories, and a click
// on its line opens it.
func TestLinksAreMadeAndChangedInTheBar(t *testing.T) {
	wantSaid(t, treeOf+`
show({ hub: tree({ links: [] }), unfold: {} }, { name: 'Shop' });
click($('more-fac-c')); paint(); entry('Link to…'); paint(); say(items().join(' | '));
entry('Notes'); paint();
say(q('label[for="lk-prompt"]').textContent, S.tag.from, S.tag.to);
calls.length = 0; click(button('Link')); paint(); say('[' + sent() + ']', q('#link-tag [role="alert"]').textContent);
$('lk-prompt').value = 'pass it on'; fire('input', $('lk-prompt')); paint(); click(button('Link')); say(sent());
S.tag.busy = false; press('Escape'); paint(); say(!!$('link-tag'), document.activeElement.id);

show({ hub: tree(), unfold: { b: true } }, { name: 'Shop' });
say($('link-team-l1').getAttribute('aria-label'), '|', $('link-b-l1').getAttribute('aria-label'));
click($('link-b-l1')); paint(); say($('lp-title').textContent, document.activeElement.id);
for (const label of ['Ask me first', 'Automatic']) { calls.length = 0; click(button(label)); say(sent()); }
say(!!button('Save'));
$('lp-l1').value = 'new'; fire('input', $('lp-l1')); paint();
calls.length = 0; click(button('Save')); say(sent());
press('Escape'); paint(); say(!!$('link-pop'), document.activeElement.id);
click($('link-team-l1')); paint(); pressOutside(); paint(); say(!!$('link-pop'));
answers['DELETE /api/links/l1'] = {}; answers['GET /api/hub'] = tree({ links: [] });
click($('link-team-l1')); paint(); calls.length = 0; click($('lp-remove')); for (let i = 0; i < 6; i++) await settle(); paint(); say(sent(), !!$('link-team-l1'), document.activeElement.id);
`, `Shop | Notes | Far on Lab
What should happen between these two? c b
[] Say what should happen between these two.
POST /api/links {"from":"c","to":"b","prompt":"pass it on","ask":true,"into":"","when":"done"}
false rail-c
Sends work to Notes | Takes work from Shop
Shop sends work to Notes lp-close
PATCH /api/links/l1 {"ask":true}
PATCH /api/links/l1 {"ask":false}
false
PATCH /api/links/l1 {"prompt":"new"}
false link-b-l1
false
DELETE /api/links/l1 false rail-team`)
}

// Dropped on another line a factory is linked to it, between two lines it moves
// there. Escape lets it go, and a finger only scrolls.
func TestALineIsDragged(t *testing.T) {
	wantSaid(t, treeOf+`
document.body.classList.add = document.body.classList.remove = () => {}; globalThis.getSelection = () => ({ removeAllRanges() {} });
const order = ['team', 'b', 'c', 'lab~x'], top = (id) => 100 + 40 * order.indexOf(id);
document.elementFromPoint = (x, y) => { const id = order[Math.floor((y - 100) / 40)]; const el = id && facLine(id); if (el) el.getBoundingClientRect = () => ({ left: 0, right: 240, top: top(id), bottom: top(id) + 40, width: 240, height: 40 }); return el || null; };
// The page adds its listeners to the window for one drag.
const drag = async (id, to, part, more) => {
  show({ hub: tree({ links: [] }), tag: null, moved: null, orderNote: '' }, { name: 'Shop' }); calls.length = 0;
  const at = (type, y) => fire(type, facLine(id), Object.assign({ button: 0, pointerId: 1, clientX: 50, clientY: y }, more));
  at('pointerdown', top(id) + 20); at('pointermove', top(id) + 23); const small = !!S.drag;
  at('pointermove', top(to) + 40 * part); paint();
  const d = S.drag, ghost = q('.ghost') ? q('.ghost').textContent : '-', mark = facLine(to).className;
  if (more && more.esc) press('Escape');
  at('pointerup', top(to) + 40 * part); listeners.splice(0, listeners.length, ...listeners.filter((l) => l.on !== 'window' || !l.type.startsWith('pointer')));
  paint(); say(id, to, part, small, d ? d.place || 'nothing' : 'no drag', ghost, '|', mark.replace('side-line', '').trim(), '|', S.tag ? S.tag.from + '>' + S.tag.to : sent() || '-', S.orderNote);
  S.moved = null; await settle();
};
await drag('team', 'c', .5);
await drag('team', 'c', .1);
await drag('team', 'c', .9);
await drag('c', 'team', .1);
await drag('team', 'b', .1);
await drag('team', 'lab~x', .1);
await drag('lab~x', 'b', .9);
await drag('team', 'c', .5, { esc: true });
await drag('team', 'c', .5, { pointerType: 'touch' });
`, `team c 0.5 false on ShopRace | drop-on | team>c 
team c 0.1 false before Shop | drop-before | POST /api/factories/move {"id":"team","before":"c"} Shop is now number 2 of 3.
team c 0.9 false after Shop | drop-after | POST /api/factories/move {"id":"team","before":""} Shop is now number 3 of 3.
c team 0.1 false before Race | drop-before | POST /api/factories/move {"id":"c","before":"team"} Race is now number 1 of 3.
team b 0.1 false before Shop | drop-before | - 
team lab~x 0.1 false on ShopFar on Lab | drop-on | team>lab~x 
lab~x b 0.9 false on Far on LabNotes | drop-on | lab~x>b 
team c 0.5 false on ShopRace | drop-on | - 
team c 0.5 false no drag - |  | -`)
}

// Move up and Move down, and Alt with an arrow, move a factory within its
// section; a place that cannot be saved goes back.
func TestAFactoryMovesByMenuAndKeys(t *testing.T) {
	wantSaid(t, treeOf+`
const names = () => app.querySelectorAll('.side-name').map((b) => b.closest('.side-line').getAttribute('data-fac')).join();
const at = (more) => { show(Object.assign({ hub: tree(), moved: null, moreOpen: false }, more), { name: 'Shop' }); paint(); calls.length = 0; };
at({ moreOpen: 'fac:c' }); entry('Move up'); paint(); say(sent(), names());
at(); fire('keydown', $('rail-team'), { key: 'ArrowDown', altKey: true }); paint(); say(sent(), names(), document.activeElement.id);
at(); fire('keydown', $('rail-team'), { key: 'ArrowUp', altKey: true }); fire('keydown', $('rail-team'), { key: 'ArrowDown' }); say('[' + sent() + ']');
at(); fetch = () => Promise.reject(new Error('no net')); fire('keydown', $('rail-b'), { key: 'ArrowUp', altKey: true }); paint(); const was = names(); for (let i = 0; i < 6; i++) await settle(); paint(); say(was, '->', names(), S.toast.includes('could not be saved'));
`, `POST /api/factories/move {"id":"c","before":"b"} team,c,b,lab~x
POST /api/factories/move {"id":"team","before":"c"} b,team,c,lab~x rail-team
[]
b,team,c,lab~x -> team,b,c,lab~x true`)
}

// The page opens on the factory used last. With none it says how to make one.
func TestThePageOpensOnTheFactoryUsedLast(t *testing.T) {
	wantSaid(t, treeOf+`
const open_ = async (hub, last) => { Object.assign(S, { view: 'home', fid: '', lastFid: '', fac: null, hub: null }); if (last) store['rigroll.last'] = last; else delete store['rigroll.last']; answers['GET /api/hub'] = hub; await loadHub(); await settle(); paint(); };
await open_(tree(), 'c'); say(S.view, S.fid, S.mode, location.pathname, store['rigroll.last']);
await open_(tree(), 'gone'); say(S.fid);
await open_(tree({ factories: [fac_('z', 'Bad', { error: 'broken' }), fac_('b', 'Notes')] })); say(S.fid);
await open_(tree({ factories: [], servers: [], waiting: [], links: [] })); say(S.view, q('.start h1').textContent, !!$('open-settings'), !!$('for-you'));
click($('start-new')); say(S.modal);
`, `factory c chat /f/c c
team
b
home Roll your own AI team false true
new`)
}

// While the chat stands alone the bar and For you are away; the sign for what
// waits on the owner stands in the header.
func TestTheChatAloneKeepsWhatWaitsInSight(t *testing.T) {
	wantSaid(t, treeOf+`
const waiting = { status: 'waiting', pill: 'Waiting on you · 1 decision', pillItem: 'T-8' };
boardView = analyticsView = () => h('p');
for (const mode of ['chat', 'tasks', 'board', 'analytics']) { show({ hub: tree(), mode, chatAlone: true, you: true }, waiting); say(mode, q('.shell').className, !!$('owner-sign'), !!$('you-pane')); }
show({ hub: tree(), mode: 'chat', chatAlone: true }, waiting); click($('owner-sign')); say(S.mode, S.open.lead);
`, `chat shell alone true false
tasks shell false true
board shell false true
analytics shell false true
tasks T-8`)
	if !strings.Contains(string(page), ".shell.alone>.side{display:none}") {
		t.Error("the bar is not hidden while the chat stands alone")
	}
}
