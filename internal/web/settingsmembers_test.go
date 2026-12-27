package web

import "testing"

// Settings, Members holds Scaling and Spend too (T-411): one line for each
// setting, changed in a small window at its value.

// settingsMembersJS is a team's Members page with its settings' values.
const settingsMembersJS = `
const sent = () => calls.filter((c) => !c.startsWith('GET')).join(' ; ');
const fac = (more) => Object.assign({ teamCap: 6, idleMinutes: 10, tasksAtOnce: 0, baseLimit: 10, spendLimit: 10, slowAtPercent: 80, pauseAtPercent: 90,
  scaling: { state: 'on', text: 'Scaling: on · 2 of 6 copies', hint: 'rig-roll <adds>', enabled: true } }, more);
const page = (more, f) => show(Object.assign({ settings: 'members', cell: '', scale: { roles: [], holds: [], tasks: [] } }, more), fac(f));
const open = (id) => { click($(id)); paint(); };
const lines = () => app.querySelectorAll('.mset').map((l) => l.textContent).join(' | ');
`

func TestMembersHoldsScalingAndSpend(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
page({ scale: { roles: [], holds: [{ role: 'builder', kind: 'cap', wait: 'Waits for <room>' }], tasks: [{ id: 'T-9', short: 'Door', text: 'waits' }], notes: ['A <note>'] } });
say(SET_NAV[1][1].map((n) => n[1]).join());
say(q('#set-title').textContent, q('#set-title').parentNode.textContent);
say(q('#set-body').querySelectorAll('h3').map((x) => x.textContent).join());
say(!!$('seat-builder'), !!$('part-scale'), !!$('part-spend'), !!q('#part-scale [id="set-cap"]'), !!q('#part-spend [id="set-limit"]'), !!q('#part-spend [role="meter"]'));
say(q('.scale-note').textContent, q('#part-scale').textContent.includes('Waits for <room>'), !!$('scale-help'));
say(q('#set-body').textContent.includes('Tasks now'), !!q('.scale-task'), !!q('#set-body .lnk'));
say(lines());
say(!!$('cfg-cap'), !!$('scale-switch'), !!q('.mwin'));
`, `Members,How work runs,Schedules
Members MembersWho works in Team, how it grows and what it may spend. A change applies at once.
Scaling,Held now,Spend
true true true true true true
A <note> true true
false false false
ScalingOn · 2 of 6 copies | Team cap6 copies | Stop idle copies after10 minutes | Tasks started at onceAuto | Spend limit$10.00 a day | Slow down at80% | Pause at account limit90%
false false false`)
}

func TestEverySettingOfScalingAndSpendSavesFromItsWindow(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
page(); open('set-scaling'); say(q('.mwin').textContent.includes('rig-roll <adds>'), q('label[for="scale-switch"]').textContent);
calls.length = 0; click($('scale-switch')); say(sent());
for (const [line, field] of [['set-cap', 'cfg-cap'], ['set-idle', 'cfg-idle'], ['set-atonce', 'cfg-atonce'], ['set-limit', 'cfg-limit'], ['set-slow', 'cfg-slow'], ['set-pauseat', 'cfg-pauseat']]) {
  page(); open(line);
  const win = q('.mwin'), named = !!q('label[for="' + field + '"]'), help = win.querySelectorAll('p').length > 0;
  calls.length = 0;
  if (line === 'set-atonce') { $(field).value = '3'; fire('change', $(field)); } else click($(field).parentNode.querySelectorAll('button').pop());
  await due(); say(app.querySelectorAll('.mwin').length, named, help, sent()); S.cfgCap = S.cfgIdle = S.cfgAtOnce = S.cfgLimit = S.cfgSlow = S.cfgPauseAt = null;
}
// Enter in a field closes its window; a press on the value again does too.
page(); open('set-cap'); press('Enter', $('cfg-cap')); paint(); say('enter', S.cell === '', !!q('.mwin'));
open('set-cap'); open('set-cap'); say('again', !!q('.mwin'));
`, `true Scaling
PATCH /api/f/team/config {"scaling":false}
1 true true PATCH /api/f/team/config {"teamCap":7}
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
page(); open('set-cap'); const box = $('cfg-cap');
box.value = '40'; fire('input', box); box.focus(); calls.length = 0;
press('Escape', box); paint(); await due();
say(S.cell === '', S.settings, box.value, S.cfgCap, sent() === '');
`, `true members 6  true`)
}

// What says that a setting has no effect stays on its line.
func TestTheReasonASettingHasNoEffectStaysOnItsLine(t *testing.T) {
	wantSaid(t, settingsMembersJS+`
const why = () => app.querySelectorAll('.mset .mhint').map((x) => x.textContent).join(' | ') || '-';
page(); say(why());
page({}, { git: false }); say(why());
page({}, { git: false, report: true }); say(why());
page({}, { spendLimit: 0, baseLimit: 0, pauseAtPercent: 0, tasksAtOnce: 2, teamCap: 1, idleMinutes: 1 }); say(why()); say(lines());
`, `-
This folder has no git, so it is always one.
A research team runs one task at a time.
No effect without a spend limit
ScalingOn · 2 of 6 copies | Team cap1 copy | Stop idle copies after1 minute | Tasks started at once2 tasks | Spend limitNo limit | Slow down at80%No effect without a spend limit | Pause at account limitOff`)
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
