package web

import (
	"encoding/json"
	"strings"
	"testing"
)

// The right bar (T-400): the news since the owner last looked, the cards that
// wait on him and the team.

// rightBarJS is a team with ended tasks and waiting cards, on a wide page unless a
// test says otherwise.
const rightBarJS = `
innerWidth = 1728;
const ago = (min) => new Date(Date.now() - min * 60000).toISOString();
const ended = (n, title, min, more) => Object.assign({ id: 'T-' + n, kind: 'conversation', title, member: 'lead', state: 'done', lane: 'done', phase: 'done', endedAt: ago(min) }, more);
const looked = (seenMin, since) => { store['rigroll.looked.team'] = JSON.stringify({ seen: Date.now() - seenMin * 60000, since: since ? Date.now() - since * 60000 : 0 }); };
const card = (n, more) => Object.assign({ id: 'D-' + n, kind: 'ask', question: 'Question ' + n + '?' }, more);
// waits puts cards on screen as the server gives them: the list of those for
// the owner, and each one on its task.
function waits(decs, show_, more, fac) {
  const items = {}, waiting = [], list = [];
  decs.forEach((d, i) => {
    const id = 'T-' + (i + 1);
    items[id] = { id, kind: 'conversation', title: 'Task ' + (i + 1), member: 'lead', state: 'open', decisions: [d], blocks: [] };
    list.push({ id, kind: 'conversation', title: 'Task ' + (i + 1), member: 'lead', state: 'open', lane: 'waiting', phase: 'waiting' });
    waiting.push({ item: id, decision: d.id, kind: d.kind, question: d.question });
  });
  show(Object.assign({ items, open: {} }, more), Object.assign({ items: list, waiting }, fac));
}
const bar = () => q('#rbar');
const asks = () => bar().querySelectorAll('[data-ask]').map((c) => c.getAttribute('data-ask'));
const ask = (d) => q('[data-ask="' + d + '"]');
const words = (el) => el.querySelectorAll('button').map((b) => b.textContent);
const sent = () => calls.filter((c) => c.startsWith('POST')).map((c) => c.replace('POST /api/f/team/decisions/', ''));
`

func TestTheBarMovesLastLookedOnAfterHalfAnHour(t *testing.T) {
	got := wired(t, `
let clock = 1000000; Date.now = () => clock;
const look = (fid, min, leaving) => { S.fid = fid; clock += min * 60000; return seeTeam(leaving); };
const at = (t) => t ? (t - 1000000) / 60000 : 0;
say('first', at(look('a', 0)));
say('29 min', at(look('a', 29)));
say('29 more', at(look('a', 29)));
say('30 min away', at(look('a', 30)));
say('again', at(look('a', 1)));
say('other team', at(look('b', 0)), at(look('b', 40)));
say('the first keeps its own', at(look('a', 0)));
// A hidden tab writes nothing; hiding it notes that the page was seen.
document.hidden = true; const was = store['rigroll.looked.a']; look('a', 5); say('hidden', store['rigroll.looked.a'] === was);
look('a', 0, true); say('on hiding', JSON.parse(store['rigroll.looked.a']).seen === clock);
document.hidden = false;
localStorage.getItem = localStorage.setItem = () => { throw new Error('private'); };
say('private', at(look('c', 0)), at(look('c', 45)) > 0);
`)
	want := `first 0
29 min 0
29 more 0
30 min away 58
again 58
other team 0 89
the first keeps its own 89
hidden true
on hiding true
private 0 true`
	// 58: left at minute 58, back at 88. b: left at 89. a: unseen since 89.
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTheBarTellsWhatEndedSinceTheOwnerLooked(t *testing.T) {
	got := wired(t, rightBarJS+`
const items = [
  ended(1, 'Page: old news', 300),
  ended(2, 'Cards: say what Yes does', 20, { summary: 'Merged into main.' }),
  ended(3, 'the door sticks', 10, { lane: 'stopped', failed: true }),
  ended(4, 'Top bar: halt', 5, { lane: 'stopped' }),
  ended(5, 'Page: a part', 1, { partOf: 'T-2' }),
  { id: 'T-6', kind: 'conversation', title: 'Still open', member: 'lead', state: 'open', lane: 'running' }];
const rows = () => bar().querySelectorAll('[data-news]').map((r) => r.querySelector('button').querySelector('span').textContent);
const head = () => q('.rnews .rh').textContent;
looked(45);
show({}, { items });
say(head().replace(/\d.*/, 'N'), '|', rows().join(' / '));
looked(1, 1); paint(); say(head(), '|', rows().join(' / '));
looked(45); show({ newsAll: false }, { items: items.concat([1, 2, 3].map((n) => ended(10 + n, 'More ' + n, n))) });
say(rows().length, $('news-more').textContent); click($('news-more')); paint(); say(rows().length, $('news-more').textContent);
// A task that ended before T-389 has no sentence: its summary shows.
show({ newsAll: false }, { items });
answers['GET /api/f/team/items/T-2'] = { id: 'T-2', member: 'lead', decisions: [], blocks: [], summary: 'Merged into main.', end: { sentence: '', need: '' } };
answers['GET /api/f/team/items/T-3'] = { id: 'T-3', member: 'lead', decisions: [], blocks: [], end: { sentence: 'The model is down.', need: 'look at the task.' } };
click($('news-T-2')); click($('news-T-3')); await settle(); await settle(); paint();
say($('news-T-2').getAttribute('aria-expanded'), q('[data-news="T-2"] .nmore').textContent);
say(q('[data-news="T-3"] .nmore').textContent);
click($('news-open-T-3')); paint(); say(S.mode, S.open.lead);
click($('news-all')); paint(); say(S.mode, S.boardUnfold.done);
show({ mode: 'tasks' }, { items: [] }); say(head(), '|', q('.rnone').textContent);
`)
	want := `Since N | Halt · stopped / The door sticks · failed / Say what Yes does
Last done | Halt · stopped / The door sticks · failed / Say what Yes does / Old news
4 2 more
6 Show fewer
true Merged into main.Open T-2
The model is down.You need to: look at the task.Open T-3
tasks T-3
board true
Last done | No task has ended yet.`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTheBarShowsAndAnswersTheCardsThatWait(t *testing.T) {
	cards, _ := json.Marshal([]map[string]any{
		{"id": "D-1", "kind": "ask", "question": "Ship it?", "yes": "Ships the fix.", "no": "Keeps the old one."},
		{"id": "D-2", "kind": "ask", "question": "Where next?", "choices": []string{"build", "end"}, "yes": "Goes to build.", "no": "Waits."},
		{"id": "D-3", "kind": "merge", "question": "Merge rig-roll/x into hub?", "yes": "Merges.", "no": "Keeps the branch.", "check": map[string]any{"ok": false}},
		{"id": "D-4", "kind": "ask", "question": "An old question, in full?"},
		{"id": "D-6", "kind": "plan", "question": "Build the goal?", "plan": map[string]any{"workers": 2, "cap": 5}},
		{"id": "D-7", "kind": "plan", "question": "Build the other?", "plan": map[string]any{"workers": 3, "cap": 9}},
	})
	got := wired(t, rightBarJS+`
const decs = `+string(cards)+`;
// D-5 is a member's question the Lead holds: on its task, not on the list.
waits(decs, null, {}, {});
S.items['T-4'].decisions.push(card(5));
paint();
say(q('.foryou .rh').textContent, asks().join(), '|', !!ask('D-5'));
for (const d of ['D-1', 'D-2', 'D-3', 'D-4']) say(d, ask(d).querySelectorAll('p').map((p) => p.textContent).join(' ') || '-', '|', words(ask(d)).slice(1).join(', '));
say(ask('D-4').querySelector('.askq').textContent);
say(!!ask('D-1').getAttribute('data-decision'), !!$('decision-card'));
click(button('Yes', ask('D-1'))); click(button('No', ask('D-1')));
click(button('Build', ask('D-2'))); click(button('End here', ask('D-2'))); click(button('No', ask('D-2')));
say(sent().join(' '));
calls.length = 0;
click(button('Merge into main', ask('D-3'))); paint(); say(sent().length, q('[data-ask="D-3"] [role="alert"]').textContent, document.activeElement.id);
click(button('Cancel', ask('D-3'))); paint(); say(!!q('[data-ask="D-3"] [role="alert"]'));
click(button('Merge into main', ask('D-3'))); paint(); click(button('Merge anyway', ask('D-3')));
click(button('Do not merge', ask('D-3'))); say(sent().join(' '));
calls.length = 0;
const cap = (n) => $('ask-D-' + n + '-cap');
say(cap(6).value, cap(7).value);
planDraft(decs[4]).cap = '12'; paint(); say(cap(6).value, cap(7).value);
click(button('Yes', ask('D-6'))); click(button('Yes', ask('D-7'))); say(sent().join(' '));
// Words typed on the open task's card stay when another card is answered.
S.open.lead = 'T-4'; S.otherOpen = true; S.otherText = 'mine';
answers['POST /api/f/team/decisions/D-1'] = {};
click(button('Yes', ask('D-1'))); await settle(); await settle(); say(S.otherText);
click($('ask-D-1-q')); paint(); say(S.mode, S.open.lead, !!$('decision-card'));
show({}, { waiting: [] }); say(q('.foryou .rh').textContent, q('.foryou .rnone').textContent);
`)
	want := `For you (6) D-1,D-2,D-3,D-4,D-6,D-7 | false
D-1 Yes: Ships the fix. No: Keeps the old one. | Yes, No
D-2 No: Waits. | Build, End here, No
D-3 Yes: Merges. No: Keeps the branch. | Merge into main, Do not merge
D-4 - | Yes, No
T-4An old question, in full?
false false
D-1 {"answer":"yes","text":"","confirm":false} D-1 {"answer":"no","text":"","confirm":false} D-2 {"answer":"yes","text":"","confirm":false} D-2 {"answer":"other","text":"end","confirm":false} D-2 {"answer":"no","text":"","confirm":false}
0 The check failed. Merge anyway?Merge anywayCancel ask-D-3-cancel
false
D-3 {"answer":"yes","text":"","confirm":true} D-3 {"answer":"no","text":"","confirm":false}
5 9
12 9
D-6 {"answer":"yes","text":"","confirm":false,"workers":2,"cap":12} D-7 {"answer":"yes","text":"","confirm":false,"workers":3,"cap":9}
mine
tasks T-1 true
For you (0) Nothing waits for you.`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTheBarFoldsSlidesOverAndGoesWithTheChatAlone(t *testing.T) {
	got := wired(t, rightBarJS+`
const btn = () => $('bar-toggle');
const state = (what) => say(what, !!bar() && bar().className, btn() && btn().getAttribute('aria-expanded'), btn() && (btn().textContent || '-'), !!q('#rbar .tm'), !!q('.tm') && q('.tm').parentNode.classList.contains('fgrid'));
waits([card(1), card(2)], null, {}, {});
state('wide'); say(btn().getAttribute('aria-label'));
click(btn()); paint(); state('folded'); say(btn().getAttribute('aria-label'), '|', store['rigroll.barShut']);
show({}); say('kept', !bar());
click(btn()); paint(); state('back');
for (const mode of ['chat', 'board', 'analytics']) { analyticsView = () => h('p'); S.mode = mode; paint(); state(mode); }
innerWidth = 1440; S.mode = 'tasks'; waits([card(1), card(2)], null, {}, {}); state('narrow');
click(btn()); paint(); state('over'); say(document.activeElement.id);
press('Escape'); paint(); state('escape'); say(document.activeElement.id);
click(btn()); paint(); click($('bar-close')); paint(); say('close', !bar(), document.activeElement.id);
click(btn()); paint(); click($('news-all')); paint(); say('left', S.mode, !bar());
click(btn()); paint(); say('kept in the browser', store['rigroll.barShut']);
press('Escape'); innerWidth = 1728; S.mode = 'chat'; S.chatAlone = true; paint(); state('alone');
`)
	want := `wide rbar true - true false
Hide news and questions
folded false false 2 false false
Show news and questions, 2 waiting | 1
kept true
back rbar true - true false
chat rbar true - true false
board rbar true - false false
analytics rbar true - false false
narrow false false 2 false true
over rbar over true - false true
bar-close
escape false false 2 false true
bar-toggle
close true bar-toggle
left board true
kept in the browser 0
alone false   false false`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTheOpenBarsCardsNeedNoNotice(t *testing.T) {
	got := wired(t, rightBarJS+`
const notes = () => app.querySelectorAll('.notice').map((n) => n.textContent.includes('Elsewhere') ? 'other' : 'own').join();
const hub = { factories: [], links: [], waiting: [
  { factory: 'team', factoryName: 'Team', decision: 'D-1', item: 'T-1', question: 'Here?' },
  { factory: 'far', factoryName: 'Elsewhere', decision: 'D-1', item: 'T-1', question: 'There?' }] };
waits([card(1)], null, { hub }, {});
say('open', notes());
click($('bar-toggle')); paint(); say('folded', notes());
click($('bar-toggle')); paint(); say('open again', notes());
innerWidth = 1440; paint(); say('narrow', notes());
click($('bar-toggle')); paint(); say('over', notes());
`)
	want := `open other
folded own,other
open again other
narrow own,other
over other`
	if strings.TrimSpace(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The list says when a task ended, and the task itself tells its end.
func TestTheBarIsToldWhenATaskEndedAndHow(t *testing.T) {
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
