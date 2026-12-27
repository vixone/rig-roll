package web

import "testing"

// Settings, Members holds Scaling and Limits too, as tables: each value is
// changed in a small window at it.

// settingsMembersJS is a team's Members page with its settings' values.
const settingsMembersJS = `
const sent = () => calls.filter((c) => !c.startsWith('GET')).join(' ; ');
const fac = (more) => Object.assign({ teamCap: 6, idleMinutes: 10, tasksAtOnce: 0, baseLimit: 10, spendLimit: 10, slowAtPercent: 80, pauseAtPercent: 90,
  scaling: { state: 'on', text: 'Scaling: on · 2 of 6 copies', hint: 'rig-roll <adds>', enabled: true } }, more);
const page = (more, f) => show(Object.assign({ settings: 'members', cell: '', scale: { roles: [], holds: [], tasks: [] } }, more), fac(f));
const open = (id) => { click($(id)); paint(); };
const lines = () => app.querySelectorAll('.mlim').filter((l) => !l.classList.contains('mhead')).map((l) => l.children.map((c) => { const v = c.querySelector('.mval, .luse'); return (v || c).textContent; }).join(' / ')).join(' | ');
const plan = (...providers) => { S.hub = { factories: [], waiting: [], links: [], plan: { warnAt: 80, providers } }; paint(); };
const soonAt = new Date(Date.now() + 864e5).toISOString(), gone = new Date(Date.now() - 864e5).toISOString();
const lim = (label, percent, resetAt) => ({ label, percent, resetAt: resetAt === undefined ? soonAt : resetAt });
const used = (n) => app.querySelectorAll('#part-spend .mrow')[n].querySelector('.luse').textContent.replace(/resets .*/, 'resets');
`

func TestMembersHoldsScalingAndLimits(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
page({ scale: { roles: [], holds: [{ role: 'builder', kind: 'cap', wait: 'Waits for <room>' }], tasks: [{ id: 'T-9', short: 'Door', text: 'waits' }], notes: ['A <note>'] } });
say(SET_NAV[1][1].map((n) => n[1]).join());
say(q('#set-title').textContent);
say(q('#set-body').querySelectorAll('h3').map((x) => x.textContent).join());
say(q('.scale-note').textContent, q('#part-scale').textContent.includes('Waits for <room>'), !!$('scale-help'), !!q('.scale-task'));
say(q('#set-body').querySelectorAll('.mhead').map((x) => x.children.map((c) => c.textContent).join()).join(' | '));
say(lines());
say(!!$('cfg-cap'), !!q('.mwin'), q('#part-spend').querySelectorAll('[role="meter"]').length);
`, `Members,How work runs,Schedules,Definition,Tidy
Members
Scaling,Limits
A <note> true false false
Member,Model,Thinking,Copies,When full | Team cap,Idle copies,Tasks at once | Limit,Used now,When it is near
6 copies / Stop after 10 min / Auto / Waits for <room> / A <note> | Spend today / $0.00of $10 / Slows at 80%, pauses at $10 | Your plan / not known yet / Pauses at 90%
false false 1`)
}

// The heading of Scaling says what runs or what holds it, and has the one
// switch; the longer words are behind How it works.
func TestTheHeadingOfScalingSaysHowItIsAndSwitchesIt(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
const now = (state, text, more) => { page({}, { scaling: Object.assign({ state, text: 'Scaling: ' + text, hint: 'Do <this>.', enabled: state !== 'off' }, more) }); say($('scale-now').textContent, '#', $('scale-now').getAttribute('style').includes('--you'), $('scale-switch').getAttribute('aria-checked')); };
now('on', 'on · 2 of 6 copies');
now('off', 'off · 2 of 6 copies');
now('off', 'off · 2 tasks wait', { waiting: 2 });
now('held', 'on, held by the team cap · 6 of 6 copies');
now('noroom', 'on · no role has room to grow');
calls.length = 0; click($('scale-switch')); say(sent());
open('set-how'); say(q('.mwin').textContent.startsWith('Do <this>.'), !!$('scale-help')); open('set-how'); say(!!q('.mwin'));
`, `2 of 6 copies running # false true
Off: each seat stays at its lowest · 2 of 6 copies # false false
Off: each seat stays at its lowest · 2 tasks wait # true false
Held by the team cap · 6 of 6 copies # true true
No role has room to grow # false true
PATCH /api/f/team/config {"scaling":false}
true true
false`)
}

func TestEverySettingOfScalingAndLimitsSavesFromItsWindow(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
for (const [line, field] of [['set-cap', 'cfg-cap'], ['set-idle', 'cfg-idle'], ['set-atonce', 'cfg-atonce'], ['set-limit', 'cfg-limit'], ['set-limit', 'cfg-slow'], ['set-pauseat', 'cfg-pauseat']]) {
  page(); open(line);
  const win = q('.mwin'), named = !!q('label[for="' + field + '"]'), help = win.querySelectorAll('p').length > 0;
  calls.length = 0;
  if (line === 'set-atonce') { $(field).value = '3'; fire('change', $(field)); } else click($(field).parentNode.querySelectorAll('button').pop());
  await due(); say(app.querySelectorAll('.mwin').length, named, help, sent()); S.cfgCap = S.cfgIdle = S.cfgAtOnce = S.cfgLimit = S.cfgSlow = S.cfgPauseAt = null;
}
// Enter in a field closes its window; a press on the value again does too.
page(); open('set-cap'); press('Enter', $('cfg-cap')); paint(); say('enter', S.cell === '', !!q('.mwin'));
open('set-cap'); open('set-cap'); say('again', !!q('.mwin'));
`, `1 true true PATCH /api/f/team/config {"teamCap":7}
1 true true PATCH /api/f/team/config {"idleMinutes":11}
1 true true PATCH /api/f/team/config {"tasksAtOnce":3}
1 true true PATCH /api/f/team/config {"spendLimit":11}
1 true true PATCH /api/f/team/config {"slowAtPercent":81}
1 true true PATCH /api/f/team/config {"pauseAtPercent":91}
enter true false
again false`)
}

func TestEscapeDropsANumberTypedInASettingsWindow(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
for (const [cell, field] of [['set-cap', 'cfg-cap'], ['set-limit', 'cfg-limit'], ['set-limit', 'cfg-slow']]) {
  page(); open(cell); const box = $(field);
  box.value = '40'; fire('input', box); box.focus(); calls.length = 0;
  press('Escape', box); paint(); await due();
  say(S.cell === '', S.settings, box.value, sent() === '');
}
`, `true members 6 true
true members 10 true
true members 80 true`)
}

// What says that a setting has no effect stays under its line; the
// slow-down point is offered only with a spend limit.
func TestTheReasonASettingHasNoEffectStaysInSight(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
const why = () => app.querySelectorAll('.mlim .mhint').map((x) => x.textContent).join(' | ') || '-';
page(); say(why());
page({}, { git: false }); say(why());
page({}, { git: false, report: true }); say(why());
page({}, { spendLimit: 0, baseLimit: 0, pauseAtPercent: 0, tasksAtOnce: 2, teamCap: 1, idleMinutes: 1 }); say(why()); say(lines());
open('set-limit'); say(!!$('cfg-limit'), !!$('cfg-slow'));
page({}, { spendLimit: 14 }); say(why());
`, `-
This folder has no git, so tasks run one at a time.
A research team runs one task at a time.
-
1 copy / Stop after 1 min / 2 tasks | Spend today / $0.00 / No limit | Your plan / not known yet / Goes on
true false
Today's limit is the spend limit of $10 and $4 more that you allowed on a card.`)
}

func TestLimitsSayWhatIsUsedAndWhenItIsNear(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
for (const spend of [7.99, 8, 10]) { page({}, { spend }); say(used(1)); }
const on = (...models) => ({ members: models.map((m, i) => member(i ? 'builder' : 'lead', { model: m })) });
const claude = { id: 'anthropic', name: 'Claude', kind: 'plan', limits: [lim('5-hour', 34.6), lim('Weekly', 71), lim('Fable weekly', 99)] }, gpt = { id: 'openai-codex', name: 'ChatGPT', kind: 'plan', limits: [lim('5-hour', 93)] };
const row = () => { const r = app.querySelectorAll('#part-spend .mrow')[2]; say(r.children[0].textContent, '#', used(2), '#', r.querySelectorAll('[role="meter"]').length); };
page({}, on('anthropic/a', 'anthropic/b')); plan(claude, gpt); row();
page({}, on('anthropic/a', 'openai-codex/b')); plan(claude, gpt); row();
page({}, on('anthropic/a')); plan({ ...claude, limits: [lim('Weekly', 95, gone)] }); row();
page({}, on('anthropic/a')); plan({ ...claude, kind: 'key' }); row();
page({}, { ...on('anthropic/a'), far: 'srv' }); plan(claude); row();
`, `$7.99of $10
$8.00of $10, no extra copies start
$10.00of $10, the limit is reached
Claude plan # 71%of the week, resets # 1
Your plans # 93%of ChatGPT's 5 hours, resets # 1
Claude plan # not known yet # 0
Your plan # not known yet # 0
Your plan # not known here # 0`)
}

func TestTheOldPagesOpenMembersAtTheirPart(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
const seen = () => ['part-scale', 'part-spend'].map((id) => $(id).scrolled).join();
for (const name of ['scale', 'spend']) {
  show({ settings: null, scale: null }, fac()); openSettings(name); paint();
  say(name, S.settings, seen());
  // Data that comes late brings the part back into sight, once.
  paint(); say(seen());
  S.scale = { roles: [], holds: [], tasks: [] }; paint(); say(seen());
  paint(); say(seen());
  S.settings = null; paint();
}
// Loaded already: once is enough.
show({ settings: null }, fac()); openSettings('spend'); paint(); paint(); say(seen());
// The plain page starts at its top.
S.settings = null; paint(); openSettings('members'); paint(); say(seen());
// The top bar's sign and the plan's row lead there.
show({ settings: null }, fac({ scaling: { state: 'held', text: 'Held', hint: '', enabled: true } }));
click($('scale-sign')); paint(); say(S.settings, seen());
`, `scale members 1,0
1,0
2,0
2,0
spend members 0,1
0,1
0,2
0,2
0,1
0,0
members 1,0`)
}
