package web

import "testing"

// aboutJS is the bar's box to the Lead with a task open, and the task's row of
// who works on it.
func aboutJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	js := boardJS(t)
	for _, name := range []string{"composer", "attachButton", "tellBox", "send", "boxOf", "browserZone", "workBox"} {
		js += fn(t, src, name)
	}
	return js + `
const theLead = () => 'the Lead', cur = () => MEMBERS.find((m) => m.name === S.m), nameOf = (n) => n;
const attRow = () => null, autoButton = () => null, syncBox = () => {}, loadFactory = () => {};
Object.assign(S, { drafts: { lead: 'for the bar' }, atts: {}, items: { 'T-5': { id: 'T-5', kind: 'conversation' }, 'T-6': { id: 'T-6', kind: 'conversation' }, 'F-1': { id: 'F-1', kind: 'item' }, 'T-7': { id: 'T-7', kind: 'conversation', archived: true } } });
const area = (v) => find(v, (n) => n.tag === 'textarea');
`
}

// With a task open, on its page or over the Board, the box writes to the Lead
// about it and its draft is the task's; else it is the Lead's own.
func TestTheBoxNamesTheOpenTask(t *testing.T) {
	want(t, aboutJS(t)+`
S.drafts['p:T-5'] = 'Use the helper.';
const see = (what, more) => { Object.assign(S, { mode: 'tasks', boardOpen: '', open: {} }, more); const a = area(tellBox()); console.log(what + ': ' + a.props.placeholder + ' | ' + a.props.value + ' | ' + a.props['data-key']); };
see('over the Board', { mode: 'board', boardOpen: 'T-5' });
see('page', { open: { lead: 'T-5' } });
see('Board', { mode: 'board', open: { lead: 'T-5' } });
see('Analytics', { mode: 'analytics', open: { lead: 'T-5' } });
see('a part', { open: { lead: 'F-1' } });
see('archived', { open: { lead: 'T-7' } });
`,
		"over the Board: Tell the Lead about T-5 | Use the helper. | p:T-5",
		"page: Tell the Lead about T-5 | Use the helper. | p:T-5",
		"Board: Tell the Lead what you want | for the bar | null",
		"Analytics: Tell the Lead what you want | for the bar | null",
		"a part: Tell the Lead what you want | for the bar | null",
		"archived: Tell the Lead what you want | for the bar | null")
}

// The words go to the Lead about the task they were typed for and move it
// nowhere; the task stays open and shows them. An answer that comes once
// another task is open leaves that one's box alone.
func TestTheBoxSendsAboutTheTaskItNames(t *testing.T) {
	want(t, aboutJS(t)+`
api = async (method, path, b) => { console.log(path + ' ' + b.member + ' "' + b.text + '" about=' + b.about + ' only=' + !!b.only); return { item: '' }; };
let shown = 'p:T-5'; const tell = { value: 'x', getAttribute: () => shown };
document.getElementById = (id) => (id === 'tell' ? tell : null);
loadItem = async (id) => { console.log('read ' + id); };
let picked = ''; pickMember = (m) => { picked = m; };
const type = (value) => area(tellBox()).props.oninput({ target: { value } });
const enter = async () => { area(tellBox()).props.onkeydown({ key: 'Enter', preventDefault() {} }); for (let i = 0; i < 6; i++) await null; };
(async () => {
  openCard('T-5');
  type('Use the helper.'); await enter();
  console.log('[' + S.drafts['p:T-5'] + '] [' + tell.value + '] ' + S.drafts.lead + ' ' + S.boardOpen + ' ' + S.toLast + ' [' + picked + ']');
  type('Late.'); shown = 'p:T-6'; tell.value = 'mine'; await enter();
  console.log('[' + tell.value + '] [' + S.drafts['p:T-5'] + ']');
})();
var pickMember;
`,
		`/api/f/team/say lead "Use the helper." about=T-5 only=true`,
		"read T-5",
		"[] [] for the bar T-5 T-5 []",
		`/api/f/team/say lead "Late." about=T-5 only=true`,
		"read T-5",
		"[mine] []")
}

// Whoever has the task now has a button to its own chat on the task, also
// before a stage has ended or while the team is paused; the Lead only where it is the whole team.
func TestTheWorkerOnATaskHasItsChatThere(t *testing.T) {
	want(t, aboutJS(t)+`
let picked = []; pickMember = (m, c) => picked.push(m + ' ' + c);
MEMBERS[1].copies[0].displayName = 'Builder-1';
const see = (what, it) => { const b = workBox(it); console.log(what + ': ' + (b ? text(b) : 'none')); return b && find(b, (n) => n.props['data-chat']); };
see('at work', { id: 'T-5' }).props.onclick(); console.log(picked.join());
see('ended stage', { id: 'T-5', run: { log: [{ member: 'builder', copy: 'builder-1', stage: 'build', seconds: 120 }] } });
see('nobody', { id: 'T-6' });
S.fac = { items: [{ id: 'F-1', parent: 'T-6', member: 'builder', state: 'open' }] };
see('paused', { id: 'T-6', run: { members: { builder: 'builder-1' } } });
S.fac.items[0].state = 'done';
see('its stage over', { id: 'T-6', run: { members: { builder: 'builder-1' } } });
S.fac = null;
MEMBERS[0].copies = [{ name: 'lead', displayName: 'Lead', task: 'T-6' }];
see('the Lead of a team', { id: 'T-6' });
MEMBERS.pop(); see('the Lead alone', { id: 'T-6' });
var pickMember;
`,
		"at work: Builder-1at workOpen chat",
		"builder builder-1",
		"ended stage: Builder-1build2 minOpen chat",
		"nobody: none",
		"paused: Builder-1at workOpen chatOpen F-1",
		"its stage over: builderdoneOpen F-1",
		"the Lead of a team: none",
		"the Lead alone: Leadat workOpen chat")
}

// A task opens at its top, or at the card that waits on the owner.
func TestATaskOpensAtItsTopUnlessACardWaits(t *testing.T) {
	want(t, fn(t, pageScript(t), "opensAtTop")+`
const S = { items: { none: {}, waits: { decisions: [{ }] }, answered: { decisions: [{ answer: 'yes' }] }, lead: { decisions: [{ to: 'lead' }] }, relayed: { decisions: [{ to: 'lead', relayed: true }] } } };
console.log(Object.keys(S.items).map((k) => k + ' ' + opensAtTop(k)).join(', '));
`, "none true, waits false, answered true, lead true, relayed false")
}
