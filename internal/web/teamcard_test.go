package web

import (
	"strings"
	"testing"
)

// teamCardJS draws a team's card on All factories (T-426) with the page's own
// functions; show prints its parts, one line each.
func teamCardJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	code := treeJS
	for _, name := range []string{"factoryCard", "cardTask", "cardQuiet", "cardMore", "linkMarks", "linkable", "linkFrom",
		"statusSign", "teamLine", "checkMin", "tickChecks", "ageSpan", "money", "morePick", "moreEscape", "onEvent"} {
		code += fn(t, src, name)
	}
	return code + `
function seatRing(m, copy, size, dim) { return h('ring', { dim: !!dim }, copy || m.name); }
let NOW = new Date(2026, 11, 27, 12).getTime(), did = [], drawn = 0, LINKS = [], TEAMS = [];
Date.now = () => NOW;
const ago = (min) => new Date(NOW - min * 60000).toISOString();
const S = { view: 'home', switcher: false, hub: { factories: [] }, mode: 'board', boardOpen: '' };
const document = {};
const openFactory = (...a) => did.push('open ' + a.join(',')), render = () => drawn++, focusAfterDraw = (id) => did.push('focus ' + id);
const openCrew = (...a) => did.push('crew ' + a.join(',')), openRemove = (f, from) => did.push('remove ' + f.id + ',' + from), keyPick = (id) => did.push('move ' + id);
const armWire = (...a) => did.push('wire ' + a.join(',')), connEl = () => ({ focus() { did.push('connector'); } });
const liveLinks = () => LINKS, factoryName = (id) => id.toUpperCase(), homeAll = () => TEAMS, serverOf = (id) => id.startsWith('s:') ? 's' : '';
const homePath = (p) => p, serverState = () => 'Not reached', statusOf = () => 'Idle', pauseLine = () => h('div', { class: 'paused' }, 'Paused by you. ', h('button', {}, 'Resume'));
const menuBox = (label, entries) => h('menu', { entries });
const members = [{ name: 'lead', displayName: 'Lead', lead: true, status: 'idle' }, { name: 'builder', displayName: 'Builder', status: 'working' }];
const team = (more) => Object.assign({ id: 'a', name: 'A', project: '/p', open: 2, done: 3, status: 'working', members, activity: 'Builder works on T-2.', spend: 2.5 }, more);
const card = (more) => Object.assign({ tasks: [], under: 0, done: 0, any: true }, more);
const cls = (n, name) => all(n, (x) => String(x.props.class || '').split(' ').includes(name));
const say = (nodes) => nodes.map((n) => n.kids.map(text).filter(Boolean).join(' ; ')).join(' | ');
function show(f) {
  const c = factoryCard(f);
  console.log([say(cls(c, 'fstate')), say(cls(c, 'fact2')), say(cls(c, 't')), say(cls(c, 'fquiet')), say(cls(c, 'num'))].join(' / '));
  return c;
}
`
}

// The card lists the tasks as the hub sends them, a waiting one with what it
// asks, and says how many more there are. A click on a task opens that task, a
// click elsewhere the team.
func TestATeamCardListsItsTasksAndOpensThem(t *testing.T) {
	js := teamCardJS(t) + `
const c = show(team({ status: 'waiting', card: card({ tasks: [
  { id: 'T-9', title: 'Nine', ask: 'Merge', since: ago(130) },
  { id: 'T-7', title: 'Seven', ask: 'Merge failed', since: ago(5) },
  { id: 'T-2', title: 'Two', member: 'builder', copy: 'builder-2', since: ago(6) },
], more: 2, under: 3, done: 1 }) }));
console.log(c.props.class, '|', say(cls(c, 'ask')), '|', cls(c, 'ffoot')[0].kids[0].kids.map((s) => text(s) + (s.kids[0].props.dim ? ' dim' : '')).join(', '));
cls(c, 't')[2].props.onclick(); c.props.onclick();
console.log(did.join(' ; '));
// The times go up on the open page.
S.hub.factories = TEAMS = [team({ card: card({ tasks: [{ id: 'T-2', title: 'Two', since: ago(6) }] }) })];
tickChecks(); NOW += 60000; show(TEAMS[0]); console.log('drawn', drawn);
S.hub.factories = TEAMS = [team({ card: card() })]; tickChecks(); console.log('drawn', drawn);
`
	want := strings.Join([]string{
		"Waits on you /  / T-9 ; Nine ; Merge? ; 2 h | T-7 ; Seven ; The merge failed ; 5 min | T-2 ; Two ; builder-2 ; 6 min / and 2 more / 3 under way · 1 done today · $2.50",
		"fcard card you | Merge? | The merge failed | lead dim, builder",
		"open a,lead,T-2 ; open a,,",
		"At work /  / T-2 ; Two ; 7 min /  / 0 under way · 0 done today · $2.50",
		"drawn 1",
		"drawn 1",
	}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// With nothing under way the card says so; a server that sends no tasks, or is
// not reached, shows no figures or times it does not have.
func TestATeamCardWithNothingToList(t *testing.T) {
	js := teamCardJS(t) + `
const idle = (more) => team({ status: 'idle', card: card(more) });
show(idle({ any: false }));
show(idle({}));
show(idle({ last: { title: 'This morning', at: ago(180) } }));
show(idle({ last: { title: 'Fix it', at: ago(24 * 60) }, done: 0 }));
show(idle({ last: { title: 'Old one', at: ago(7 * 24 * 60) } }));
// An older rig-roll: the line it showed before, and its counts.
show(team({ status: 'idle' }));
show(team({ status: 'idle', open: 0, done: 0, activity: 'Waits for work.' }));
show(team({ status: 'idle', error: 'The folder is gone.', activity: 'The folder is gone.', open: 0, done: 0 }));
// Paused and held teams count "on hold".
const paused = show(team({ status: 'idle', pause: { by: 'you' }, card: card({ under: 2 }) }));
console.log(say(cls(paused, 'paused')));
show(team({ status: 'idle', teamHeld: true, activity: 'You stopped the team.', card: card({ under: 1 }) }));
// Not reached: what was last heard, without times.
show(team({ id: 's:a', server: { id: 's', name: 'mini', state: 'down' }, card: card({ under: 1, tasks: [{ id: 'T-2', title: 'Two', since: ago(6) }] }) }));
`
	want := strings.Join([]string{
		"Idle /  /  / No task yet. / 0 under way · 0 done today · $2.50",
		"Idle /  /  / Nothing under way. / 0 under way · 0 done today · $2.50",
		"Idle /  /  / Nothing under way. Last done today: ; This morning / 0 under way · 0 done today · $2.50",
		"Idle /  /  / Nothing under way. Last done yesterday: ; Fix it / 0 under way · 0 done today · $2.50",
		"Idle /  /  / Nothing under way. Last done on Dec 20: ; Old one / 0 under way · 0 done today · $2.50",
		"Idle / Builder works on T-2. /  /  / 2 open · 3 done",
		"Idle / Waits for work. /  /  / No task yet",
		"Cannot start / The folder is gone. /  /  / ",
		"Paused /  /  / Nothing under way. / 2 on hold · 0 done today · $2.50",
		"Paused by you.  ; Resume",
		"Idle / You stopped the team. /  / Nothing under way. / 1 on hold · 0 done today · $2.50",
		"Not reached / Not reached. This is what was last heard. / T-2 ; Two /  / 1 under way · 0 done today · $2.50",
	}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A link is said in words, warm when it has trouble; a team without links says
// nothing.
func TestATeamCardSaysItsLinks(t *testing.T) {
	js := teamCardJS(t) + `
const show2 = (f) => console.log(cls(factoryCard(f), 'flink').map((n) => n.props.class + ': ' + text(n) + (n.props.title ? ' (' + n.props.title + ')' : '')).join(' | ') || '-');
show2(team({ card: card() }));
LINKS = [{ from: 'a', to: 'b' }, { from: 'c', to: 'a', trouble: 'C is not running.' }];
show2(team({ card: card() }));
`
	want := "-\nflink: Sends work to B | flink warm: Takes work from C (C is not running.)"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The ⋯ menu holds what can be done with a team. Its presses never reach the
// card, and Escape closes it, giving the focus back to the ⋯.
func TestATeamCardsMenu(t *testing.T) {
	js := teamCardJS(t) + `
const menu = (f) => { const m = all(factoryCard(f), (n) => n.tag === 'menu')[0]; return m ? m.props.entries : []; };
const more = (f) => all(factoryCard(f), (n) => n.props.id === 'more-card-' + f.id)[0];
const one = team({ card: card() }), far = team({ id: 's:b', server: { id: 's', name: 'mini', state: 'ok' } });
TEAMS = [one, far];
console.log(menu(one).length, more(one).props['aria-expanded']);
more(one).props.onclick();
console.log(S.moreOpen, did.splice(0).join(), more(one).props['aria-expanded']);
console.log(menu(one).map((e) => e === '-' ? '-' : e.label).join(', '));
for (const e of menu(one)) if (e !== '-') { S.moreOpen = 'a'; morePick(e); console.log(String(S.moreOpen), did.splice(0).join(' ; ')); }
// A server's team has no crew to make; with no other end there is no link.
S.moreOpen = 's:b'; console.log(menu(far).map((e) => e.label || e).join(', '));
TEAMS = [far]; console.log(menu(far).map((e) => e.label || e).join(', '));
// The board of the last team seen does not keep Escape from the card's menu.
S.moreOpen = 'a'; console.log(moreEscape(), S.moreOpen, did.splice(0).join());
// A press on the ⋯, on an entry or between them neither opens the team nor
// starts a drag: the nearest handler takes it.
S.moreOpen = 'a';
const c = factoryCard(one), span = cls(c, 'fmore')[0];
c.__on = { click: c.props.onclick, pointerdown: () => did.push('drag') }; c.parentNode = document;
span.__on = { click: span.props.onclick, pointerdown: span.props.onpointerdown }; span.parentNode = c;
for (const type of ['click', 'pointerdown']) onEvent(type)({ target: { parentNode: span } });
console.log('did', did.length);
`
	want := strings.Join([]string{
		"0 false",
		"a focus more-0 true",
		"Make a crew, Link to another team, Move, -, Remove",
		"false crew a,more-card-a",
		"false wire a,click ; connector",
		"false move a",
		"false remove a,more-card-a",
		"Link to another team, Move, -, Remove",
		"Move, -, Remove",
		"true false focus more-card-a",
		"did 0",
	}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// GET /api/hub carries each team's card.
func TestTheHubSendsATeamsCard(t *testing.T) {
	e := start(t)
	e.create("Notes")
	_, b := e.do("GET", "/api/hub", "", nil, nil)
	if !strings.Contains(string(b), `"card":{"tasks":[],"under":0,"done":0,"any":false}`) {
		t.Errorf("no card: %s", b)
	}
}

// The page redraws while a card is used: a task's row keeps the focus on its
// own task, so Enter never opens another one. An opened ⋯ menu is brought into
// sight, and the strip of notices does not lie over it.
func TestATeamCardKeepsTheFocusOnItsTaskAndShowsItsMenu(t *testing.T) {
	got := wired(t, `
const row = (id) => ({ id, title: id, since: new Date().toISOString() });
const card = { tasks: [row('T-1'), row('T-2')], under: 2, done: 0, any: true };
Object.assign(S, { view: 'home', app: { state: 'idle', newer: 0 }, hub: { factories: [team({ card })], waiting: [], links: [] }, models: [] });
paint();
const at = () => document.activeElement.getAttribute('data-task');
q('[data-task="T-1"]').focus(); card.tasks.unshift(row('T-9')); paint(); say('added', at());
q('[data-task="T-2"]').focus(); card.tasks.splice(0, 2); paint(); say('gone', at());
click($('more-card-team')); paint(); say('menu', $('more-menu').scrolled);
paint(); say('later', $('more-menu').scrolled);
`)
	want := "added T-1\ngone T-2\nmenu 1\nlater 1"
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if rule := ".root:has(.fmore #more-menu) .notices{position:static}"; !strings.Contains(string(page), rule) {
		t.Errorf("no rule %s", rule)
	}
}
