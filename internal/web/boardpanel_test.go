package web

import (
	"testing"
)

// The Board's panel (T-414): every card opens the same four parts, the task,
// who has it, the middle and a box, and the bar under the page stays.

// boardPanelJS is the panel's code with five cards: Backlog, Blocked, Build
// (builder-1 works on it), Waiting on you and Done.
func boardPanelJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	js := boardJS(t)
	for _, name := range []string{"blockEntry", "decHead", "closeButton", "composer", "attachButton", "tellBox", "footBar", "curOpenId", "viewFactory", "send", "boxOf", "browserZone", "stopMember"} {
		js += fn(t, src, name)
	}
	return js + `
Date.now = () => Date.parse('2026-12-22T12:00:00Z');
const theLead = () => 'the Lead', cur = () => MEMBERS.find((m) => m.name === S.m), nameOf = (n) => (n === 'you' ? 'You' : n);
const blockColor = () => '', blockTo = () => '', atTime = () => '', md = (t) => t, linkify = (t) => t;
const decisionCard = (d) => h('section', { id: 'decision-card' }, d.question);
const underRow = () => h('i', { id: 'under' }), weekRow = () => h('i', { id: 'week' }), attRow = () => null;
const syncBox = () => {}, loadFactory = () => {};
const builder = MEMBERS[1].copies[0];
builder.displayName = 'Builder-1';
S.board = { lanes: BOARD.lanes, tasks: [
  { id: 'T-1', title: 'One', lane: 'backlog', owner: 'You or the Lead', since: '2026-12-22T10:00:00Z' },
  { id: 'T-2', title: 'Two', lane: 'building', why: 'Blocked: it needs T-1 merged first.', owner: 'rig-roll, after a merge', needs: [{ id: 'T-1', place: 'Backlog' }], since: '2026-12-22T11:00:00Z' },
  { id: 'T-5', title: 'Five', lane: 'building', owner: 'Builder-1', ownerRole: 'builder', since: '2026-12-22T11:00:00Z' },
  { id: 'T-6', title: 'Six', lane: 'owner', why: 'Its card waits on you.', owner: 'You', ownerRole: 'you', since: '2026-12-22T11:00:00Z' },
  { id: 'T-7', title: 'Seven', lane: 'done', owner: 'Merged', since: '2026-12-20T09:00:00Z' }
] };
const item = (id, more) => Object.assign({ id, blocks: [{ who: 'you', text: 'Do ' + id }], run: {} }, more);
Object.assign(S, { view: 'factory', fac: { items: [], waiting: [] }, drafts: { lead: 'for the bar' }, atts: {}, sending: false });
S.items = {
  'T-1': item('T-1'), 'T-2': item('T-2'), 'T-5': item('T-5'),
  'T-6': item('T-6', { decisions: [{ id: 'D-1', question: 'Merge T-6?' }], run: { handover: 'Built it.', from: 'builder' } }),
  'T-7': item('T-7', { end: { sentence: 'Merged into main.' }, blocks: [{ who: 'you', text: 'Do T-7' }, { who: 'rig-roll', text: 'an event' }, { who: 'you', text: 'Why?' }, { who: 'lead', to: 'you', text: 'Because.' }] })
};
const panel = () => find(boardView(cur(), {}), (n) => n.props.id === 'board-panel');
const card = (id) => S.board.tasks.find((c) => c.id === id);
const area = (p) => all(p, (n) => n.tag === 'textarea')[0];
const buttons = (p) => all(find(p, (n) => n.props.class === 'cbox-foot') || p, (n) => n.tag === 'button');
const press = (p, label) => buttons(p).find((b) => text(b) === label).props.onclick();
// shape is the panel's parts in order.
const shape = (p) => {
  const [task, who, body] = p.kids, [middle, , box] = body.kids; // the arrow stands between (T-422)
  return [task.props['data-row'], who.props['data-row'], middle.props.id, area(box).props.id].join(' ');
};
const foot = () => footBar({}, cur()).kids.map((k) => k.props.id || (area(k) && area(k).props.id)).join(' ');
const box = (p) => [area(p).props.placeholder, text(find(p, (n) => n.props.id === 'say-to')), buttons(p).map(text).join()].join(' | ');
`
}

func TestEveryCardOpensTheSamePanel(t *testing.T) {
	want(t, boardPanelJS(t)+`
for (const id of ['T-1', 'T-2', 'T-5', 'T-6', 'T-7']) {
  openBoardChat(card(id));
  const p = panel(), who = p.kids[1], story = find(p, (n) => n.props.id === 'panel-story');
  console.log(id + ': ' + shape(p) + ' [' + foot() + ']');
  console.log('  ' + text(p.kids[0]) + ' / ' + text(who));
  console.log('  ' + box(p));
  if (story) console.log('  ' + text(story).replace(/\s+/g, ' '));
}
`,
		"T-1: task who panel-story say [under tell week]",
		"  T-1OneOpen / You or the Leadbacklog · 2 h",
		"  Tell the Lead about T-1 | To the Lead, about T-1 | Send",
		"  YouDo T-1",
		"T-2: task who panel-story say [under tell week]",
		"  T-2TwoOpen / rig-roll, after a mergebuilding · 1 h",
		"  Tell the Lead about T-2 | To the Lead, about T-2 | Send",
		"  Waits for 1 of 1T-1in BacklogYouDo T-2",
		"T-5: task who chat-of-builder say [under tell week]",
		"  T-5FiveOpen / Builder-1building · 1 hPi default",
		"  Steer Builder-1 | To Builder-1 | Stop,Steer",
		"T-6: task who panel-story say [under tell week]",
		"  T-6SixOpen / Youwaiting on you · 1 h",
		"  Tell the Lead about T-6 | To the Lead, about T-6 | Send",
		"  Decision for youMerge T-6?YouDo T-6builder· last hand-overBuilt it.",
		"T-7: task who panel-story say [under tell week]",
		"  T-7SevenOpen / Mergeddone · 2 days",
		"  Tell the Lead about T-7 | To the Lead, about T-7 | Send",
		"  Merged into main.YouDo T-7YouWhy?leadBecause.")
}

// A copy starting or ending its work changes the middle and the box's name,
// keeps what was typed, and each box sends only to the one it names.
func TestTheBoxKeepsItsWordsAndSendsToWhomItNames(t *testing.T) {
	want(t, boardPanelJS(t)+`
api = async (method, path, b) => { console.log(path + ' ' + b.member + ' "' + b.text + '" about=' + b.about + ' only=' + !!b.only); return { item: '' }; };
let shown = 'p:T-5'; const say = { value: 'x', getAttribute: () => shown };
document.getElementById = (id) => (id === 'say' ? say : null);
const draw = () => { viewFactory(); return panel(); };
(async () => {
  openBoardChat(card('T-5'));
  area(draw()).props.oninput({ target: { value: 'Use the helper.' } });
  builder.status = 'idle';
  let p = draw();
  console.log(S.m + ': ' + shape(p) + ' | ' + area(p).props['data-key'] + ' ' + area(p).props.value + ' | ' + box(p));
  builder.status = 'working';
  p = draw();
  console.log(S.m + ': ' + shape(p) + ' | ' + area(p).props['data-key'] + ' ' + area(p).props.value + ' | ' + box(p));
  press(p, 'Steer'); await null; await null; await null;
  console.log('[' + S.drafts['p:T-5'] + '] [' + say.value + '] ' + S.drafts.lead);
  builder.status = 'idle'; p = draw();
  area(p).props.oninput({ target: { value: 'And the docs?' } });
  area(draw()).props.onkeydown({ key: 'Enter', preventDefault() {} }); await null; await null; await null;
  // Another card is open by the time the answer comes: its box is left alone.
  area(draw()).props.oninput({ target: { value: 'Late.' } });
  p = draw(); shown = 'p:T-6'; say.value = 'mine'; press(p, 'Send'); await null; await null; await null;
  console.log('[' + say.value + '] [' + S.drafts['p:T-5'] + ']');
})();
`,
		"lead: task who panel-story say | p:T-5 Use the helper. | Tell the Lead about T-5 | To the Lead, about T-5 | Send",
		"builder: task who chat-of-builder say | p:T-5 Use the helper. | Steer Builder-1 | To Builder-1 | Stop,Steer",
		`/api/f/team/say builder-1 "Use the helper." about= only=false`,
		"[] [] for the bar",
		`/api/f/team/say lead "And the docs?" about=T-5 only=true`,
		`/api/f/team/say lead "Late." about=T-5 only=true`,
		"[mine] []")
}

// Alone in its team the Lead is the one at work, and its name is on the box.
// Stop stops the copy the box names.
func TestTheLoneLeadIsTheOneAtWork(t *testing.T) {
	want(t, boardPanelJS(t)+`
api = async (method, path, b) => { console.log(path + ' ' + b.member); return {}; };
openBoardChat(card('T-5'));
press(panel(), 'Stop');
MEMBERS.splice(0, 2, { name: 'solo', lead: true, displayName: 'Solo', copies: [{ name: 'solo-1', task: 'T-1', status: 'working' }] });
openBoardChat(card('T-1'));
console.log(S.m + ' | ' + box(panel()));
openBoardChat(card('T-5'));
console.log(text(find(panel(), (n) => n.props.id === 'say-to')));
`,
		"/api/f/team/stop builder-1",
		"solo | Steer Solo | To Solo | Stop,Steer",
		"To the Lead, about T-5")
}

// A card that opens in the panel is scrolled to, also when words come with
// it; else new words take the story to its end.
func TestTheStoryShowsACardThatOpens(t *testing.T) {
	want(t, fn(t, pageScript(t), "storyPlace")+`
const S = { boardOpen: 'T-6', said: null };
let said = 1, dec = 'D-1';
const story = { offsetTop: 100, scrollTop: 0, scrollHeight: 900, getAttribute: () => String(said),
  querySelector: () => dec ? { getAttribute: () => dec, parentNode: { offsetTop: 140 } } : null };
const document = { getElementById: () => story };
const at = (n, d) => { said = n; dec = d; story.scrollTop = 500; storyPlace(); console.log(n + ' ' + (d || 'no card') + ': ' + story.scrollTop); };
at(1, 'D-1'); // opened: left as it is
at(2, ''); // Yes, the owner's word
at(2, 'D-2'); // the next card
at(3, 'D-2'); // the Lead's answer
at(4, 'D-3'); // a card and words at once
S.boardOpen = 'T-7'; at(9, 'D-4'); // another task
`,
		"1 D-1: 500",
		"2 no card: 900",
		"2 D-2: 40",
		"3 D-2: 900",
		"4 D-3: 40",
		"9 D-4: 500")
}
