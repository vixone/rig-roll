package web

import "testing"

// The thin bar at the left of a team's page, and what moved out of the old
// left side: Jump to a task, the older tasks and the order of what waits in
// line.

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

// Each team has a square, the open one marked and those with a waiting card
// dotted; pointing names it, a click opens it, and under the squares come the
// plus, the views and the foot.
func TestTheThinBarHasASquarePerTeam(t *testing.T) {
	wantSaid(t, barTeams+`
show({ hub });
const squares = () => q('.lbar-teams').querySelectorAll('button');
say(squares().map((b) => b.textContent + (b.getAttribute('aria-current') ? '*' : '') + (b.querySelector('.dot') ? '!' : '')).join(' '));
for (const b of squares()) say(b.getAttribute('title').split('\n').join(' | '));
say(squares()[1].getAttribute('aria-label'));
say(q('.lbar').querySelectorAll('button').map((b) => b.id || b.getAttribute('data-view')).join(' '));
say(!!$('task-list'), !!q('.sb'), $('fac-switch').textContent);
click(squares()[0]); say(S.fid);
click(squares()[1]); say(S.fid, S.view);
click($('rail-new')); say(S.modal);
`, `ri* No! RR!
rig-roll | ~/rig-roll | No card waits on you
Notes | ~/Notes | 2 cards wait on you
Road Race | on box | 1 card waits on you
Notes, ~/Notes, 2 cards wait on you
rail-team rail-b rail-c rail-new chat board analytics go-home open-settings
false false Team/p
team
b factory
new`)
}

// Every key of the old page works with the thin bar in its place.
func TestEveryKeyWorksBesideTheThinBar(t *testing.T) {
	wantSaid(t, barTeams+`
const items = ['T-1', 'T-2'].map((id) => ({ id, member: 'lead', kind: 'conversation', title: 'Door ' + id, state: 'open', phase: 'running', decisions: [], blocks: [] }));
const on = (more) => show(Object.assign({ hub, modal: null, settings: null, switcher: false, jump: '', open: { lead: 'T-1' }, items: {} }, more), { items });
const key = (k, target) => { press(k, target); paint(); };
on({ mode: 'board' });
say(['c', 'b', 'a', 't'].map((k) => { key(k); return k + '=' + S.mode; }).join(' '));
key('j'); const down = S.open.lead; key('k'); say('j', down, 'k', S.open.lead);
key('/'); say('/', S.modal, document.activeElement === $('jump'));
key('Escape'); say('Esc', S.modal);
key(','); say(',', S.settings); key('Escape');
key('` + "`" + `'); say('switcher', S.switcher); key('Escape');
on({ mode: 'chat', chatAlone: false });
key('f'); say('f', q('.shell').classList.contains('alone')); key('f'); say('f', q('.shell').classList.contains('alone'));
key('g'); key('h'); say('g h', S.view);
`, `c=chat b=board a=analytics t=tasks
j T-2 k T-1
/ jump true
Esc 
, agent
switcher true
f true
f false
g h home`)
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

// The bar's styles do not fall on the Board: an unfolded lane shares no class
// with it.
func TestTheThinBarSharesNoClassWithAnOpenLane(t *testing.T) {
	wantSaid(t, `
show({ mode: 'board', boardUnfold: { done: true }, board: { fid: 'team', lanes: [{ id: 'done', name: 'Done', kind: 'end', fold: true }], tasks: [] } });
const bar = app.querySelectorAll('nav').find((n) => n.getAttribute('aria-label') === 'Teams and views').className;
say(app.querySelectorAll('.bcol.rail').length, app.querySelectorAll('.bcol.' + bar).length);
`, `1 0`)
}

// The open team's square is scrolled into sight again after the bar was gone,
// as on All factories, or changed its shape, as at 1125px, and not on each draw.
func TestTheOpenSquareComesBackIntoSight(t *testing.T) {
	wantSaid(t, barTeams+`
show({ hub });
const at = (w, hgt) => { const bar = q('.lbar-teams'); bar.clientWidth = w; bar.clientHeight = hgt; const s = bar.querySelector('[aria-current]'); s.offsetTop = 883; s.offsetLeft = 700; paint(); return bar; };
let bar = at(68, 400); say(bar.scrollTop);
bar.scrollTop = 5; paint(); say(bar.scrollTop);
S.view = 'home'; paint(); S.view = 'factory'; paint();
bar = at(68, 400); say(bar.scrollTop);
bar = at(900, 44); say(bar.scrollLeft);
`, `683
5
683
250`)
}
