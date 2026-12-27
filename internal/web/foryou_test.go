package web

import (
	"encoding/json"
	"strings"
	"testing"
)

// For you: the cards of every factory that wait on the owner, and what ended
// since they last looked.

type homeNews struct{ Factory, FactoryName, ID, Title, Lane, EndedAt string }

// The hub gives For you the ended tasks of every team, a server's too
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

// hubJS is a page with three teams of this computer and one of a server, For you
// open on the third: each other team has a task T-1 whose card is D-1.
const hubJS = `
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
const you = async (hub) => { answers['GET /api/hub'] = hub || HUB(); Object.assign(S, { view: 'factory', fid: 'c', fac: team({ id: 'c', name: 'Gamma' }), you: true, app: { state: 'idle', newer: 0 } }); await loadHub(); await settle(); await settle(); paint(); };
const ask = (fid) => q('[data-ask="' + fid + '/D-1"]');
const sent = () => calls.filter((c) => c.startsWith('POST') && c.includes('decisions')).map((c) => c.replace(/ \{.*"answer":"(\w+)".*/, ' $1'));
`

func TestAnAnswerReachesOnlyTheTeamThatAsked(t *testing.T) {
	got := wired(t, hubJS+`
await you();
// A team visited before has a T-1 with a D-1 of its own: none of it shows here.
S.items = { 'T-1': task_('Of another team?') }; S.teamItems = {}; paint();
say(q('#you-pane').textContent.includes('Of another team?'), !!button('Yes', ask('b')));
await you();
say($('for-you').textContent, q('#you-pane').querySelectorAll('[data-ask]').map((c) => c.querySelector('.askq').textContent).join(' / '));
click(button('Yes', ask('b'))); say(sent().join()); calls.length = 0;
click(button('No', ask('a'))); say(sent().join()); calls.length = 0;
// The server's team sends no card details: its question shows and opens it.
say(ask('lab~a').querySelectorAll('button').length);
click($('ask-lab~a-D-1-q')); say(S.view, S.fid, S.open.lead);
// With details it is answered at the server, and its links are no links here.
answers['GET /api/s/lab/f/a/items/T-1'] = task_('Delta asks?');
S.teamItems = {}; await you();
say(!!ask('a').querySelector('a'), !!ask('lab~a').querySelector('a'));
calls.length = 0; click(button('Yes', ask('lab~a'))); say(sent().join());
// Two cards of one number keep their own numbers and second question.
answers['GET /api/f/a/items/T-1'] = task_('Plan?', { kind: 'plan', plan: { workers: 2, cap: 5 } });
answers['GET /api/f/b/items/T-1'] = task_('Merge?', { kind: 'merge', check: { ok: false } });
S.teamItems = {}; await you();
calls.length = 0; click(button('Merge into main', ask('b'))); paint(); say(sent().length, !!ask('b').querySelector('[role="alert"]'), !!ask('a').querySelector('[role="alert"]'));
$('ask-a-D-1-cap'); planDraft(S.teamItems['a/T-1'].decisions[0], 'a').cap = '12'; paint(); click(button('Yes', ask('a')));
say(calls.filter((c) => c.startsWith('POST')).join());
`)
	want := `false false
For you3 Alpha · T-1Alpha asks? / Beta · T-1Beta asks? / Delta (Lab) · T-1Delta asks?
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

func TestForYouTellsWhatEndedInEveryTeam(t *testing.T) {
	got := wired(t, hubJS+`
await you();
const rows = () => q('.rnews').querySelectorAll('[data-news]').map((r) => r.querySelector('button').querySelector('span').textContent);
say(rows().join(' / '), '|', q('#you-pane').children.map((c) => c.className).join());
answers['GET /api/f/b/items/T-2'] = { id: 'T-2', member: 'lead', decisions: [], blocks: [], end: { sentence: 'Beta is done.' } };
click($('news-b/T-2')); await settle(); await settle(); paint();
say(q('[data-news="b/T-2"] .nmore').textContent, !!q('[data-news="a/T-2"] .nmore'));
click($('news-open-b/T-2')); say(S.view, S.fid, S.open.lead);
`)
	want := `NewestBeta / MiddleDelta (Lab) / OlderAlpha | you-top,foryou,rnews
Beta is done.Open T-2 false
factory b T-2`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// youJS is a team with ended tasks and waiting cards and For you open, on a wide
// page unless a test says otherwise.
const youJS = `
innerWidth = 1728;
const ago = (min) => new Date(Date.now() - min * 60000).toISOString();
const ended = (n, title, min, more) => Object.assign({ id: 'T-' + n, kind: 'conversation', title, member: 'lead', factory: 'team', factoryName: 'Team', lane: 'done', endedAt: ago(min) }, more);
const looked = (seenMin, since) => { store['rigroll.looked.*'] = JSON.stringify({ seen: Date.now() - seenMin * 60000, since: since ? Date.now() - since * 60000 : 0 }); };
const card = (n, more) => Object.assign({ id: 'D-' + n, kind: 'ask', question: 'Question ' + n + '?' }, more);
// waits puts cards on screen as the server gives them: the list of those for
// the owner, and each one on its task.
function waits(decs, show_, more, fac) {
  const teamItems = {}, waiting = [], list = [];
  decs.forEach((d, i) => {
    const id = 'T-' + (i + 1);
    teamItems['team/' + id] = { id, kind: 'conversation', title: 'Task ' + (i + 1), member: 'lead', state: 'open', decisions: [d], blocks: [] };
    list.push({ id, kind: 'conversation', title: 'Task ' + (i + 1), member: 'lead', state: 'open', lane: 'waiting', phase: 'waiting' });
    waiting.push({ factory: 'team', factoryName: 'Team', item: id, decision: d.id, kind: d.kind, question: d.question });
  });
  const hub = { factories: [], links: [], waiting };
  show(Object.assign({ hub, teamItems, items: Object.fromEntries(Object.values(teamItems).map((it) => [it.id, it])), open: {}, you: true }, more), Object.assign({ items: list, waiting }, fac));
}
const bar = () => q('#you-pane');
const asks = () => bar().querySelectorAll('[data-ask]').map((c) => c.getAttribute('data-ask').replace('team/', ''));
const ask = (d) => q('[data-ask="team/' + d + '"]');
const words = (el) => el.querySelectorAll('button').map((b) => b.textContent);
const sent = () => calls.filter((c) => c.startsWith('POST')).map((c) => c.replace('POST /api/f/team/decisions/', ''));
`

// What was last looked at is kept once, for every factory.
func TestForYouMovesLastLookedOnAfterHalfAnHour(t *testing.T) {
	got := wired(t, `
let clock = 1000000; Date.now = () => clock;
const look = (min, leaving) => { clock += min * 60000; return seeTeam(leaving); };
const at = (t) => t ? (t - 1000000) / 60000 : 0;
say('first', at(look(0)));
say('29 min', at(look(29)));
say('29 more', at(look(29)));
say('30 min away', at(look(30)));
S.fid = 'b'; say('another factory', at(look(1)));
// A hidden tab writes nothing; hiding it notes that the page was seen.
document.hidden = true; const was = store['rigroll.looked.*']; look(5); say('hidden', store['rigroll.looked.*'] === was);
look(0, true); say('on hiding', JSON.parse(store['rigroll.looked.*']).seen === clock);
document.hidden = false;
localStorage.getItem = localStorage.setItem = () => { throw new Error('private'); };
say('private', at(look(0)) > 0, at(look(45)) > 0);
`)
	want := `first 0
29 min 0
29 more 0
30 min away 58
another factory 58
hidden true
on hiding true
private true true`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestForYouTellsWhatEndedSinceTheOwnerLooked(t *testing.T) {
	got := wired(t, youJS+`
const items = [
  ended(1, 'Page: old news', 300),
  ended(2, 'Cards: say what Yes does', 20, { summary: 'Merged into main.' }),
  ended(3, 'the door sticks', 10, { lane: 'stopped', failed: true }),
  ended(4, 'Top bar: halt', 5, { lane: 'stopped' })];
const news = (list, more) => show(Object.assign({ you: true, hub: { factories: [], links: [], waiting: [], news: list } }, more));
const rows = () => bar().querySelectorAll('[data-news]').map((r) => r.querySelector('button').querySelector('span').textContent);
const head = () => q('.rnews .rh').textContent;
looked(45);
news(items);
say(head().replace(/\d.*/, 'N'), '|', rows().join(' / '));
looked(1, 1); paint(); say(head(), '|', rows().join(' / '));
looked(45); news(items.concat([1, 2, 3].map((n) => ended(10 + n, 'More ' + n, n))), { newsAll: false });
say(rows().length, $('news-more').textContent); click($('news-more')); paint(); say(rows().length, $('news-more').textContent);
// A task that ended before T-389 has no sentence: its summary shows.
news(items, { newsAll: false });
answers['GET /api/f/team/items/T-2'] = { id: 'T-2', member: 'lead', decisions: [], blocks: [], summary: 'Merged into main.', end: { sentence: '', need: '' } };
answers['GET /api/f/team/items/T-3'] = { id: 'T-3', member: 'lead', decisions: [], blocks: [], end: { sentence: 'The model is down.', need: 'look at the task.' } };
click($('news-team/T-2')); click($('news-team/T-3')); await settle(); await settle(); paint();
say($('news-team/T-2').getAttribute('aria-expanded'), q('[data-news="team/T-2"] .nmore').textContent);
say(q('[data-news="team/T-3"] .nmore').textContent);
click($('news-open-team/T-3')); paint(); say(S.mode, S.open.lead);
news([]); say(head(), '|', q('.rnews .rnone').textContent);
`)
	want := `Done since N | Halt · stoppedTeam / The door sticks · failedTeam / Say what Yes doesTeam
Last done | Halt · stoppedTeam / The door sticks · failedTeam / Say what Yes doesTeam / Old newsTeam
4 2 more
6 Show fewer
true Merged into main.Open T-2
The model is down.You need to: look at the task.Open T-3
tasks T-3
Last done | No task has ended yet.`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestForYouShowsAndAnswersTheCardsThatWait(t *testing.T) {
	cards, _ := json.Marshal([]map[string]any{
		{"id": "D-1", "kind": "ask", "question": "Ship it?", "yes": "Ships the fix.", "no": "Keeps the old one."},
		{"id": "D-2", "kind": "ask", "question": "Where next?", "choices": []string{"build", "end"}, "yes": "Goes to build.", "no": "Waits."},
		{"id": "D-3", "kind": "merge", "question": "Merge rig-roll/x into hub?", "yes": "Merges.", "no": "Keeps the branch.", "check": map[string]any{"ok": false}},
		{"id": "D-4", "kind": "ask", "question": "An old question, in full?"},
		{"id": "D-6", "kind": "plan", "question": "Build the goal?", "plan": map[string]any{"workers": 2, "cap": 5}},
		{"id": "D-7", "kind": "plan", "question": "Build the other?", "plan": map[string]any{"workers": 3, "cap": 9}},
	})
	got := wired(t, youJS+`
const decs = `+string(cards)+`;
// D-5 is a member's question the Lead holds: on its task, not on the list.
waits(decs, null, {}, {});
S.teamItems['team/T-4'].decisions.push(card(5));
paint();
say($('for-you').textContent, asks().join(), '|', !!ask('D-5'));
for (const d of ['D-1', 'D-2', 'D-3', 'D-4']) say(d, ask(d).querySelectorAll('p').map((p) => p.textContent).join(' ') || '-', '|', words(ask(d)).slice(1).join(', '));
say(ask('D-4').querySelector('.askq').textContent);
say(!!ask('D-1').getAttribute('data-decision'), !!$('decision-card'));
click(button('Yes', ask('D-1'))); click(button('No', ask('D-1')));
click(button('Build', ask('D-2'))); click(button('End here', ask('D-2'))); click(button('No', ask('D-2')));
say(sent().join(' '));
calls.length = 0;
click(button('Merge into main', ask('D-3'))); paint(); say(sent().length, q('[data-ask="team/D-3"] [role="alert"]').textContent, document.activeElement.id);
click(button('Cancel', ask('D-3'))); paint(); say(!!q('[data-ask="team/D-3"] [role="alert"]'));
click(button('Merge into main', ask('D-3'))); paint(); click(button('Merge anyway', ask('D-3')));
click(button('Do not merge', ask('D-3'))); say(sent().join(' '));
calls.length = 0;
const cap = (n) => $('ask-team-D-' + n + '-cap');
say(cap(6).value, cap(7).value);
planDraft(decs[4], 'team').cap = '12'; paint(); say(cap(6).value, cap(7).value);
click(button('Yes', ask('D-6'))); click(button('Yes', ask('D-7'))); say(sent().join(' '));
// Words typed on the open task's card stay when another card is answered.
S.open.lead = 'T-4'; S.otherOpen = true; S.otherText = 'mine';
answers['POST /api/f/team/decisions/D-1'] = {};
click(button('Yes', ask('D-1'))); await settle(); await settle(); say(S.otherText);
click($('ask-team-D-1-q')); paint(); say(S.mode, S.open.lead, !!$('decision-card'));
show({ you: true }); say($('for-you').textContent, '|', q('.foryou .rnone').textContent);
`)
	want := `For you6 D-1,D-2,D-3,D-4,D-6,D-7 | false
D-1 Yes: Ships the fix. No: Keeps the old one. | Yes, No
D-2 No: Waits. | Build, End here, No
D-3 Yes: Merges. No: Keeps the branch. | Merge into main, Do not merge
D-4 - | Yes, No
Team · T-4An old question, in full?
false false
D-1 {"answer":"yes","text":"","confirm":false} D-1 {"answer":"no","text":"","confirm":false} D-2 {"answer":"yes","text":"","confirm":false} D-2 {"answer":"other","text":"end","confirm":false} D-2 {"answer":"no","text":"","confirm":false}
0 The check failed. Merge anyway?Merge anywayCancel ask-team-D-3-cancel
false
D-3 {"answer":"yes","text":"","confirm":true} D-3 {"answer":"no","text":"","confirm":false}
5 9
12 9
D-6 {"answer":"yes","text":"","confirm":false,"workers":2,"cap":12} D-7 {"answer":"yes","text":"","confirm":false,"workers":3,"cap":9}
mine
tasks T-1 true
For you | Nothing waits for you.`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// For you opens beside the bar and pushes the page aside; in a narrow window it
// lies over the page, and goes when the page is used.
func TestForYouOpensBesideTheBarOrOverThePage(t *testing.T) {
	got := wired(t, youJS+`
const state = (what) => say(what, !!bar() && bar().className, $('for-you') && $('for-you').getAttribute('aria-expanded'), document.activeElement.id);
waits([card(1), card(2)], null, { you: false }, {});
state('shut'); say($('for-you').getAttribute('aria-label'), $('for-you').classList.contains('warm'));
click($('for-you')); paint(); state('open');
press('Escape'); paint(); state('escape');
click($('for-you')); paint(); click($('you-close')); paint(); state('close');
click($('for-you')); paint(); setMode('board'); paint(); state('another view');
S.mode = 'chat'; S.chatAlone = true; paint(); say('alone', !!bar(), q('.shell').className); S.chatAlone = false;
innerWidth = 1180; paint(); state('narrow'); pressOutside(); paint(); say('outside', !!bar());
innerWidth = 1728; show({}); say($('for-you').textContent, $('for-you').classList.contains('warm'));
`)
	want := `shut false false 
For you, 2 cards wait on you true
open you-pane true you-close
escape false false for-you
close false false for-you
another view you-pane true you-close
alone false shell alone
narrow you-pane over true 
outside false
For you false`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// While For you is open its cards need no notice; shut, they have theirs.
func TestTheCardsInForYouNeedNoNotice(t *testing.T) {
	got := wired(t, youJS+`
const notes = () => app.querySelectorAll('.notice').map((n) => n.textContent.includes('Elsewhere') ? 'other' : 'own').join();
const hub = { factories: [], links: [], waiting: [
  { factory: 'team', factoryName: 'Team', decision: 'D-1', item: 'T-1', question: 'Here?' },
  { factory: 'far', factoryName: 'Elsewhere', decision: 'D-1', item: 'T-1', question: 'There?' }] };
waits([card(1)], null, { hub, you: false }, {});
say('shut', notes(), !!q('.column .notices'));
click($('for-you')); paint(); say('open', notes() || 'none');
click($('for-you')); paint(); say('shut again', notes());
`)
	want := `shut own,other true
open none
shut again own,other`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The list says when a task ended, and the task itself tells its end.
func TestForYouIsToldWhenATaskEndedAndHow(t *testing.T) {
	e := startLead(t)
	base := "/api/f/" + e.id
	if resp, b := e.do("POST", base+"/say", e.origin(), map[string]any{"member": "lead", "text": "Count the pages", "new": true, "later": true}, nil); resp.StatusCode != 200 {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	type task struct {
		EndedAt string
		End     *struct{ Sentence, Need string }
	}
	read := func() (listed, one task) {
		var team struct{ Items []task }
		_, b := e.do("GET", base, "", nil, nil)
		json.Unmarshal(b, &team)
		_, b = e.do("GET", base+"/items/T-1", "", nil, nil)
		json.Unmarshal(b, &one)
		if len(team.Items) != 1 {
			t.Fatalf("team: %s", b)
		}
		return team.Items[0], one
	}
	if listed, one := read(); listed.EndedAt != "" || one.End != nil {
		t.Fatalf("open: %+v %+v", listed, one)
	}
	if code, out := moveOnBoard(e.env, e.id, "T-1", map[string]any{"lane": "done", "seen": "backlog", "sure": true}); code != 200 {
		t.Fatalf("to done: %d %v", code, out)
	}
	if listed, one := read(); listed.EndedAt == "" || one.End == nil || one.End.Sentence == "" {
		t.Fatalf("done: %+v %+v", listed, one.End)
	}
}
