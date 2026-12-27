package web

import (
	"strings"
	"testing"
)

// The page's controls, run on the whole page (see pagewiring_test.go).

func wantSaid(t *testing.T, steps, want string) {
	t.Helper()
	if got := strings.TrimSpace(wired(t, steps)); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePageAutoModeIsInTheHeaderAndInSettings(t *testing.T) {
	wantSaid(t, `
const sent = () => calls.filter((c) => c.startsWith('PATCH')).join(' ; ');
show(); const b = $('auto-toggle'); say(b.getAttribute('aria-pressed'), b.getAttribute('title'));
calls.length = 0; click(b); say(sent());
show({ settings: 'work' }, { auto: true });
say($('auto-toggle').getAttribute('aria-pressed'), $('cfg-auto').getAttribute('aria-checked'));
calls.length = 0; click($('cfg-auto')); say(sent());
`, `false Auto mode: the team goes on without asking, except when really blocked
PATCH /api/f/team/config {"auto":true}
true true
PATCH /api/f/team/config {"auto":false}`)
}

// A task opened again after another view starts at its latest point.
func TestThePageForgetsTheMiddlePaneWhenItIsHidden(t *testing.T) {
	wantSaid(t, `
open(); say(S.centreShown);
show({ mode: 'board', board: { fid: 'team', lanes: [], tasks: [] } }); say(!!$('centre-scroll'), S.centreShown === '');
`, `T-1
false true`)
}

func TestThePageLinksTwoTeamsFromTheirCards(t *testing.T) {
	wantSaid(t, `
const sent = () => calls.filter((c) => !c.startsWith('GET')).join(' ; ');
const card = (id) => ({ id, name: id.toUpperCase(), project: '/' + id, status: 'idle', open: 0, done: 0, members: [] });
const home = (links) => show({ view: 'home', hub: { factories: [card('a'), card('b')], waiting: [], links, templates: [] } });
const dot = (id) => q('[data-conn="' + id + '"]');

home([]); click(dot('a')); paint(); click(dot('b')); paint();
say(q('label[for="lk-prompt"]').textContent);
$('lk-prompt').value = 'pass it on'; fire('input', $('lk-prompt'));
calls.length = 0; click(button('Link')); say(sent());
dropWire();

const links = [{ id: 'l1', from: 'a', to: 'b', prompt: 'old', ask: true, into: '' }];
home(links); click(dot('a')); paint();
for (const label of ['Ask me first', 'Automatic']) { calls.length = 0; click(button(label)); say(sent()); }
say(!!button('Save'));
$('lp-l1').value = 'new'; fire('input', $('lp-l1')); paint();
calls.length = 0; click(button('Save')); say(sent());
calls.length = 0; click(button('Remove')); say(sent());
`, `What should happen between these two?
POST /api/links {"from":"a","to":"b","prompt":"pass it on","ask":true,"into":"","when":"done"}
PATCH /api/links/l1 {"ask":true}
PATCH /api/links/l1 {"ask":false}
false
PATCH /api/links/l1 {"prompt":"new"}
DELETE /api/links/l1`)
}

// The settings window scrolls inside: the page behind stays still, and a
// newly picked page starts at its top.
func TestThePageKeepsStillBehindSettings(t *testing.T) {
	wantSaid(t, `
show({ settings: 'agent' }); say(!!$('set-body'), root.style.overflow);
$('set-body').scrollTop = 50; openSettings('work'); paint(); say($('set-body').scrollTop);
show({ settings: null }); say(root.style.overflow === '');
`, `true hidden
0
true`)
}

func TestThePageSaysWhatWaitsOnTheLead(t *testing.T) {
	wantSaid(t, `
show({ view: 'home', hub: { factories: [{ id: 'a', name: 'A', project: '/a', status: 'idle', open: 0, done: 0, members: [], leadLine: '<b>2 wait</b>' }], waiting: [], links: [] } });
say($('card-a').textContent.includes('<b>2 wait</b>'), !q('#card-a b'));
open({ leadWait: 'Waits for the <Lead>' });
say(q('.lead-wait').textContent);
S.modal = 'jump'; S.jump = 'door'; paint();
say(q('[data-item="T-1"]').getAttribute('title').includes('Waits for the <Lead>'));
`, `true true
Waits for the <Lead>
true`)
}

func TestThePageScalingSignOpensItsOneSwitch(t *testing.T) {
	wantSaid(t, `
show({}, { scaling: { state: 'held', text: 'Held back', hint: 'Spend is high', enabled: true } });
say($('scale-sign').textContent, $('scale-sign').getAttribute('title'));
click($('scale-sign')); say(S.settings);
const on = [];
for (const page of ['agent', 'members', 'work', 'definition']) {
  show({ settings: page, scale: { roles: [], holds: [], tasks: [] } });
  if ($('scale-switch')) on.push(page);
}
say(on.join());
show({ settings: 'members' }); say(!!$('scale-now'));
`, `Held back Held back Spend is high
members
members
true`)
}

func TestThePageShowsTheScalingPieces(t *testing.T) {
	wantSaid(t, `
const sent = () => calls.filter((c) => !c.startsWith('GET')).join(' ; ');
const seats = { members: [member('lead'), member('builder', { waits: ['w1'], copies: [{ name: 'builder-1', displayName: 'Builder 1' }, { name: 'builder-2', displayName: 'Builder 2' }] })] };

// The settings pages: named in the list, and read when opened.
show({ settings: 'agent' });
say(!!button('Scaling'), !!button('Members'));
for (const page of ['scale', 'spend', 'members']) { calls.length = 0; openSettings(page); say(page, calls.includes('GET /api/f/team/scale')); }

show({ settings: 'members', scale: { roles: [], holds: [], tasks: [], notes: ['A <note>'] } });
say(q('.scale-note').textContent);
for (const id of ['cfg-cap', 'cfg-idle']) {
  show({ settings: 'members', cell: id.replace('cfg', 'set') }, { teamCap: 6, idleMinutes: 10 }); calls.length = 0; click($(id).parentNode.querySelectorAll('button').pop()); await due(); say(sent());
}
show({ settings: 'members', cell: 'set-limit' }, { slowAtPercent: 80, baseLimit: 10 }); calls.length = 0; click($('cfg-slow').parentNode.querySelectorAll('button').pop()); await due(); say(sent());

// A held team says so in the top bar, and the line opens what holds it.
show({ settings: null }, { heldLine: 'Held <b>', heldItem: 'T-9' });
say($('held-line').textContent);
click($('held-line')); say(curOpenId());

// A message held back can be sent to a copy now.
show({ mode: 'chat', m: 'builder' }, seats); connectFactory();
streams.find((s) => s.url === '/api/f/team/events').onmessage({ data: JSON.stringify({ kind: 'note', member: 'builder', text: 'held', id: 'w1', raw: 'builder-1' }) });
paint(); say(!!$('copy-all'));
calls.length = 0; click(q('[data-wait="w1"]')); say(sent());
`, `false true
scale true
spend true
members true
A <note>
PATCH /api/f/team/config {"teamCap":7}
PATCH /api/f/team/config {"idleMinutes":11}
PATCH /api/f/team/config {"slowAtPercent":81}
Held <b>
T-9
true
POST /api/f/team/waiting/w1/now {"copy":"builder-1"}`)
}

// How work runs ends with what the Lead asks first, a switch each.
func TestThePageLetsTheLeadDoWithoutAsking(t *testing.T) {
	wantSaid(t, `
show({ settings: 'work' }, { leadAsk: [{ key: 'merge', say: 'Merge <work>', ask: 'It asks first', free: true }] });
const card = () => q('#set-body').textContent;
say(card().includes('The Lead may do without asking'), card().includes('Merge <work>'), card().includes('It asks first'));
const sw = app.querySelectorAll('[role="switch"]').pop(); say(sw.id, sw.getAttribute('aria-checked'));
calls.length = 0; click(sw); say(calls.filter((c) => c.startsWith('PATCH')).join());
`, `true true true
lead-free-merge true
PATCH /api/f/team/config {"leadFree":{"merge":false}}`)
}

func TestThePageEmptiesTheModelSearchOnAPick(t *testing.T) {
	wantSaid(t, `
show({ settings: 'agent', models: [{ provider: 'anthropic', id: 'claude-opus', name: 'Opus' }] });
const box = () => $('model-q');
box().value = 'op'; fire('input', box()); paint(); say(S.modelQ);
click(q('[role="listbox"] button')); say(box().value === '', S.modelQ === '');
`, `op
true true`)
}

// The fields of Members, How work runs and Definition have real
// labels: clicking one puts the cursor in its field, and the field is named
// by it.
func TestThePageLabelsItsSettingsFields(t *testing.T) {
	wantSaid(t, `
const pages = { work: ['cfg-check', 'cfg-retro'], definition: ['cfg-name', 'cfg-export'] };
for (const [page, ids] of Object.entries(pages)) {
  show({ settings: page, scale: { roles: [], holds: [], tasks: [] } });
  say(page, ids.filter((id) => !($(id) && q('label[for="' + id + '"]'))).join() || 'labelled');
}
for (const name of ['cap', 'idle', 'atonce', 'limit', 'slow', 'pauseat']) {
  show({ settings: 'members', cell: 'set-' + (name === 'slow' ? 'limit' : name), scale: { roles: [], holds: [], tasks: [] } }, { baseLimit: 10 });
  if (!($('cfg-' + name) && q('label[for="cfg-' + name + '"]'))) say('no label', name);
}
`, `work labelled
definition labelled`)
}

func TestThePageLinksAddressesInChatText(t *testing.T) {
	wantSaid(t, `
const links = () => app.querySelectorAll('a.lk').map((a) => a.getAttribute('href').split('/').pop()).join();
show({ mode: 'chat', feeds: { lead: [
  { k: 'you', text: 'see https://x.test/you' },
  { k: 'note', text: 'see https://x.test/note' },
  { k: 'error', text: 'see https://x.test/error' },
  { k: 'tool', tool: 'bash', text: 'ran', raw: 'https://x.test/raw', out: 'https://x.test/out', done: true },
] } });
say(links());
open({ decisions: [{ id: 'd1', question: 'Take https://x.test/question ?', evidence: ['https://x.test/evidence'], asked: '' }] });
say(links());
`, `you,note,error
question,evidence`)
}
