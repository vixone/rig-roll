package web

import (
	"encoding/json"
	"strings"
	"testing"
)

type homeNews struct{ Factory, FactoryName, ID, Title, Lane, EndedAt string }

// The hub gives All factories the ended tasks of every team, a server's too
// (T-425).
func TestTheHubTellsTheEndedTasksOfEveryTeamAndServer(t *testing.T) {
	laptop, server, tun, key := pair(t)
	for _, e := range []struct {
		env   *env
		title string
	}{{laptop, "Here"}, {server, "There"}} {
		f := e.env.srv.Hub.Factory("team")
		if _, err := f.CreateTaskIn("lead", e.title, "Do it.", "", "backlog"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.StopTask("lead", "T-1", ""); err != nil {
			t.Fatal(err)
		}
	}
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	var h struct {
		News    []homeNews
		Servers []struct{ News []homeNews }
	}
	_, b := laptop.do("GET", "/api/hub", "", nil, nil)
	if err := json.Unmarshal(b, &h); err != nil {
		t.Fatal(err)
	}
	for _, n := range []struct {
		got   []homeNews
		title string
	}{{h.News, "Here"}, {h.Servers[0].News, "There"}} {
		if len(n.got) != 1 {
			t.Fatalf("%s: news %+v", n.title, n.got)
		}
		if a := n.got[0]; a.Factory != "team" || a.FactoryName != "Team" || a.ID != "T-1" || a.Title != n.title || a.Lane != "done" || a.EndedAt == "" {
			t.Errorf("%s: %+v", n.title, a)
		}
	}
}

// homeJS is All factories with two teams of this computer and one of a server:
// each has a task T-1 whose card is D-1.
const homeJS = `
innerWidth = 1728;
const team_ = (id, name, more) => Object.assign({ id, name, project: '/p/' + id, status: 'idle', spend: 1, pauseAtPercent: 90, members: [{ name: 'lead', lead: true, role: 'foreman' }] }, more);
const waits_ = (id, name, q) => ({ factory: id, factoryName: name, item: 'T-1', decision: 'D-1', kind: 'Question', question: q });
const news_ = (id, name, n, at, title) => ({ factory: id, factoryName: name, id: 'T-' + n, member: 'lead', title, lane: 'done', endedAt: at });
const task_ = (q, more) => ({ id: 'T-1', kind: 'conversation', title: 'Task', member: 'lead', state: 'open', blocks: [], decisions: [Object.assign({ id: 'D-1', kind: 'ask', question: q, yes: 'Do it, see http://localhost:1/x', no: 'Leave it' }, more)] });
const HUB = () => ({ factories: [team_('a', 'Alpha', { status: 'waiting' }), team_('b', 'Beta', { status: 'waiting' }), team_('c', 'Gamma', { status: 'working' })], links: [],
  waiting: [waits_('a', 'Alpha', 'Alpha asks?'), waits_('b', 'Beta', 'Beta asks?')],
  news: [news_('a', 'Alpha', 2, '2026-12-01T10:00:00Z', 'Older'), news_('b', 'Beta', 2, '2026-12-03T10:00:00Z', 'Newest')],
  servers: [{ id: 'lab', name: 'Lab', state: 'ok', address: 'x', factories: [team_('a', 'Delta', { status: 'waiting' })], links: [],
    waiting: [waits_('a', 'Delta', 'Delta asks?')], news: [news_('a', 'Delta', 2, '2026-12-02T10:00:00Z', 'Middle')] }] });
answers['GET /api/chat'] = { set: false };
answers['GET /api/f/a/items/T-1'] = task_('Alpha asks?');
answers['GET /api/f/b/items/T-1'] = task_('Beta asks?');
const home = async (hub) => { answers['GET /api/hub'] = hub || HUB(); Object.assign(S, { view: 'home', fid: '', app: { state: 'idle', newer: 0 } }); await loadHub(); await settle(); await settle(); paint(); };
const ask = (fid) => q('[data-ask="' + fid + '/D-1"]');
const sent = () => calls.filter((c) => c.startsWith('POST') && c.includes('decisions')).map((c) => c.replace(/ \{.*"answer":"(\w+)".*/, ' $1'));
`

func TestAllFactoriesHasTheBarsOfATeamsPage(t *testing.T) {
	got := wired(t, homeJS+`
await home();
say($('phone-button').textContent, '|', $('connect-server').textContent);
S.hub.servers[0].state = 'down'; paint(); say($('connect-server').textContent); S.hub.servers[0].state = 'ok'; paint();
say(!!q('.lbar'), !!q('.sb'), !!q('.fnew'), !!q('#spend-all'), q('.lbar').querySelectorAll('[aria-current="page"]').map((e) => e.id).join());
say(q('.hd').querySelector('h1').textContent, '|', q('.hd-count').textContent);
// The filters and the find box come with more than six teams; / opens the box before.
say(!!q('.hshow'), !!$('home-find')); press('/'); paint(); say(!!q('.hshow'), document.activeElement.id); S.homeFind = false; document.body.focus();
const few = S.hub.factories; S.hub.factories = few.concat(['d', 'e', 'f'].map((id) => team_(id, 'Team ' + id))); paint();
say(q('.hshow').querySelectorAll('button').map((b) => b.textContent).join(' '));
const names = () => app.querySelectorAll('[data-wall] h3').map((c) => c.textContent).join();
click($('show-waiting')); paint(); say(names());
S.homeQuery = 'bet'; paint(); say(names(), '|', $('show-waiting').textContent);
S.homeQuery = 'gam'; paint(); say(q('.home').textContent.includes('No team matches.'));
S.homeQuery = ''; click($('show-all')); S.hub.factories = few; paint();
say($('spend-open').textContent, '|', !!q('.footbar .cbox'), S.settings);
click($('spend-open')); say(S.view, S.settings);
// The bar folds, and its button says how many wait; a chat left alone does not hide it.
say(q('.fgrid').className, !!q('#rbar'));
click($('bar-toggle')); paint(); say(!!q('#rbar'), $('bar-toggle').textContent);
click($('bar-toggle')); S.mode = 'chat'; S.chatAlone = true; paint(); say(!!q('#rbar'), !!$('bar-toggle'));
innerWidth = 1000; paint(); say(!!q('#rbar'));
click($('bar-toggle')); paint(); say(q('#rbar').className);
press('Escape'); paint(); say(!!q('#rbar'));
// Settings asks which team, then opens it there.
click($('open-settings')); paint(); say(S.modal, q('[role="dialog"]').querySelectorAll('button').map((b) => b.textContent).filter(Boolean).join());
answers['GET /api/f/b'] = team({ id: 'b', name: 'Beta' });
click($('so-b')); for (let i = 0; i < 5; i++) await settle(); say(S.view, S.fid, S.settings, S.modal);
`)
	want := `Phonenot set up | Servers1
Servers1 not reached
true false false false go-home
All factories | 4 teams, 1 at work
false false
false home-find
All7 For you3 At work1 Idle3
Alpha,Beta,Delta
Beta | For you3
true
$4.00 today | false 
home 
fgrid withbar true
false 3
true true
false
rbar over
false
settings-of Alpha,Beta,Gamma,Deltaon Lab
factory b agent `
	if strings.TrimSpace(got) != strings.TrimSpace(want) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestAnAnswerFromAllFactoriesReachesOnlyTheTeamThatAsked(t *testing.T) {
	got := wired(t, homeJS+`
await home();
// A team visited before has a T-1 with a D-1 of its own: none of it shows here.
S.items = { 'T-1': task_('Of another team?') }; S.teamItems = {}; paint();
say(q('#rbar').textContent.includes('Of another team?'), !!button('Yes', ask('b')));
await home();
say(q('.foryou .rh').textContent, q('#rbar').querySelectorAll('[data-ask]').map((c) => c.querySelector('.askq').textContent).join(' / '));
click(button('Yes', ask('b'))); say(sent().join()); calls.length = 0;
click(button('No', ask('a'))); say(sent().join()); calls.length = 0;
// The server's team sends no card details: its question shows and opens it.
say(ask('lab~a').querySelectorAll('button').length);
click($('ask-lab~a-D-1-q')); say(S.view, S.fid, S.open.lead);
// With details it is answered at the server, and its links are no links here.
answers['GET /api/s/lab/f/a/items/T-1'] = task_('Delta asks?');
S.teamItems = {}; await home();
say(!!ask('a').querySelector('a'), !!ask('lab~a').querySelector('a'));
calls.length = 0; click(button('Yes', ask('lab~a'))); say(sent().join());
// Two cards of one number keep their own numbers and second question.
answers['GET /api/f/a/items/T-1'] = task_('Plan?', { kind: 'plan', plan: { workers: 2, cap: 5 } });
answers['GET /api/f/b/items/T-1'] = task_('Merge?', { kind: 'merge', check: { ok: false } });
S.teamItems = {}; await home();
calls.length = 0; click(button('Merge into main', ask('b'))); paint(); say(sent().length, !!ask('b').querySelector('[role="alert"]'), !!ask('a').querySelector('[role="alert"]'));
$('ask-a-D-1-cap'); planDraft(S.teamItems['a/T-1'].decisions[0], 'a').cap = '12'; paint(); click(button('Yes', ask('a')));
say(calls.filter((c) => c.startsWith('POST')).join());
`)
	want := `false false
For you (3) Alpha · T-1Alpha asks? / Beta · T-1Beta asks? / Delta (Lab) · T-1Delta asks?
POST /api/f/b/decisions/D-1 yes
POST /api/f/a/decisions/D-1 no
1
factory lab~a T-1
true false
POST /api/s/lab/f/a/decisions/D-1 yes
0 true false
POST /api/f/a/decisions/D-1 {"answer":"yes","text":"","confirm":false,"workers":2,"cap":12}`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestAllFactoriesTellsWhatEndedInEveryTeam(t *testing.T) {
	got := wired(t, homeJS+`
await home();
const rows = () => q('.rnews').querySelectorAll('[data-news]').map((r) => r.querySelector('button').querySelector('span').textContent);
say(rows().join(' / '), '|', !!$('news-all'), q('.rbar').children.map((c) => c.className).join());
answers['GET /api/f/b/items/T-2'] = { id: 'T-2', member: 'lead', decisions: [], blocks: [], end: { sentence: 'Beta is done.' } };
click($('news-b/T-2')); await settle(); await settle(); paint();
say(q('[data-news="b/T-2"] .nmore').textContent, !!q('[data-news="a/T-2"] .nmore'));
click($('news-open-b/T-2')); say(S.view, S.fid, S.open.lead);
`)
	want := `NewestBeta / MiddleDelta (Lab) / OlderAlpha | false foryou,rnews
Beta is done.Open T-2 false
factory b T-2`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// What is paused is said once in the header, with the reason and Resume in its
// panel; a card says only Paused, and its menu has Resume too.
func TestAPauseIsAChipWithItsReasonInAPanel(t *testing.T) {
	got := wired(t, homeJS+`
const hub = HUB(), pause = { at: '2026-12-27T15:29:18Z', by: 'rig-roll', until: '2999-01-02T12:00:00Z', why: 'The limit is at 90%.' };
hub.factories.slice(1).forEach((f) => Object.assign(f, { status: 'idle', pause }));
await home(hub);
say($('pause-line').textContent.replace(new Date(pause.until).toLocaleDateString([], { month: 'short', day: 'numeric' }), 'Jan 2'), '|', !!q('.note'), q('.home').textContent.includes('90%'));
click($('pause-line')); paint();
say(q('.note').textContent.split('The limit is at 90%.').length - 1, q('.note').querySelectorAll('li').map((l) => l.textContent).join());
press('Escape'); paint(); say(!!q('.note'), document.activeElement.id);
click($('pause-line')); paint(); calls.length = 0; click($('resume-c')); await settle(); paint(); say(calls.filter((c) => c.startsWith('POST')).join(), !!q('.note'));
click($('more-card-b')); paint(); calls.length = 0; click(button('Resume', q('.fmore').parentNode.parentNode.parentNode)); await settle(); say(calls.filter((c) => c.startsWith('POST')).join());
// Different ends are not given one date.
hub.factories[2].pause = { at: pause.at, by: 'you' }; await home(hub); say($('pause-line').textContent);
// A held team's page keeps its command in the panel.
show({ view: 'factory' }, { teamHeld: true, heldLine: 'Type: rig-roll release' });
say($('held-line').textContent, q('.hd').textContent.includes('Type:')); click($('held-line')); paint(); say(q('.note').textContent);
`)
	want := `2 paused until Jan 2 | false false
1 BetaResume,GammaResume
false pause-line
POST /api/f/c/resume {} false
POST /api/f/b/resume {}
2 paused
On hold false
The team is on holdType: rig-roll release`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
