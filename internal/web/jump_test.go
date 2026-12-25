package web

import (
	"regexp"
	"strings"
	"testing"
)

// jumpJS is navKeysJS with the Cmd+K box (T-236) cut from the page: tap
// sends a key through the box's listener and then, unless it stopped there,
// the page's own, as the browser does.
func jumpJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	js := strings.NewReplacer("promptKeep = () => false, ", "", "focusAfterDraw = () => {}", "focusAfterDraw = (id) => { S.focusNext = id; }").Replace(navKeysJS(t))
	setNav := regexp.MustCompile(`(?s)\nconst SET_NAV = \[.*?\]\];\n`).FindString(src)
	labels := regexp.MustCompile(`(?m)^const (SL|ENDED) = .*$`).FindAllString(src, -1)
	if setNav == "" || len(labels) != 2 {
		t.Fatal("the page lacks SET_NAV, SL or ENDED")
	}
	js += setNav + strings.Join(labels, "\n") + "\n"
	for _, name := range []string{"jumpKey", "jumpOpen", "jumpClose", "jumpReturn", "jumpList", "jumpSel", "jumpKeys", "jumpGo", "viewJump",
		"promptKeep", "goHome", "openSettings", "slOf", "workTag", "lineTag", "behind", "under"} {
		js += fn(t, src, name)
	}
	return js + `
const navigator = { platform: 'MacIntel' };
let facES = null;
const loadModels = () => {}, loadPrompt = () => {}, loadScale = () => {}, loadSchedules = () => {};
const tap = (key, more) => {
  let hit = false, stopped = false;
  const ev = Object.assign({ key, target: {}, preventDefault: () => { hit = true; }, stopPropagation: () => { stopped = true; } }, more);
  jumpKeys(ev);
  if (!stopped) keydown(ev);
  return hit;
};
const box = { tagName: 'TEXTAREA' }, cmd = (more) => tap('k', Object.assign({ metaKey: true }, more)), ctrl = (more) => tap('k', Object.assign({ ctrlKey: true }, more));
const input = { tagName: 'INPUT', id: 'jump-input' };
const type = (q) => all(viewJump(), (n) => n.props.id === 'jump-input')[0].props.oninput({ target: { value: q } });
const options = () => all(viewJump(), (n) => n.props.role === 'option');
const line = (o) => o.kids.flatMap(function words(k) { return typeof k === 'object' ? k.kids.flatMap(words) : [k]; }).join(' | ');
const found = (q) => { type(q); return options().map(line); };
S.hub.factories.forEach((f, i) => { f.project = ['~/code/alpha', '~/code/beta', '/srv/gamma'][i]; });
S.hub.factories[2].server = { name: 'Attic' };
teams.a.items = [
  { id: 'T-12', member: 'lead', kind: 'conversation', title: 'Draw the board', state: 'open', phase: 'backlog' },
  { id: 'T-11', member: 'lead', kind: 'conversation', title: 'Blocked on the board', state: 'open', phase: 'blocked', place: 'Blocked by T-12' },
  { id: 'T-10', member: 'lead', kind: 'conversation', title: 'Ask you', state: 'waiting' },
  { id: 'T-1', member: 'lead', kind: 'conversation', title: '<img src=x onerror=alert(1)>', state: 'done', ended: 'merged' },
  { id: 'R-1', member: 'lead', kind: 'team', title: 'A retro card' },
];
`
}

func TestCmdKOrCtrlKOpensTheBox(t *testing.T) {
	js := jumpJS(t) + `
(async () => {
  await start();
  navigator.platform = 'MacIntel';
  const shut = () => { S.jump = null; };
  console.log('mac', cmd({ target: box }), !!S.jump); shut();
  console.log('mac ctrl', ctrl({ target: box }), !!S.jump);
  console.log('mac other', cmd({ shiftKey: true }), cmd({ altKey: true }), cmd({ ctrlKey: true }), tap('j', { metaKey: true }), !!S.jump);
  console.log('caps', tap('K', { metaKey: true }), !!S.jump); shut();
  navigator.platform = 'Linux x86_64';
  console.log('other', ctrl({ target: box }), !!S.jump); shut();
  console.log('other meta', cmd({ target: box }), !!S.jump);
  console.log('plain', tap('k', { target: box }), !!S.jump);
  S.settings = 'agent'; console.log('settings', ctrl(), !!S.jump, S.settings); shut(); S.settings = null;
  S.view = 'home'; console.log('home', ctrl(), !!S.jump); shut(); S.view = 'factory';
  for (const [name, v] of [['modal', 'keys'], ['switcher', true], ['wire', {}], ['tag', {}], ['linkPop', {}], ['appOpen', true]]) {
    S[name] = v; console.log(name, ctrl(), !!S.jump); S[name] = null;
  }
  S.mode = 'board'; S.boardAsk = {}; console.log('question', ctrl(), !!S.jump); S.mode = 'tasks'; S.boardAsk = null;
  // While it is open no other key reaches the page, and the key again keeps it.
  ctrl(); console.log('open', tap('w'), tap('2'), S.m, ctrl(), !!S.jump);
  console.log(behind({ setAttribute: (a) => console.log('page', a) }) && '', under({ setAttribute: (a) => console.log('settings', a) }) && '');
})();
`
	want := "mac true true\nmac ctrl false false\nmac other false false false false false\ncaps true true\n" +
		"other true true\nother meta false false\nplain false false\nsettings true true agent\nhome true true\n" +
		"modal false false\nswitcher false false\nwire false false\ntag false false\nlinkPop false false\nappOpen false false\nquestion false false\n" +
		"open false false lead true true\npage inert\nsettings inert"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	src := pageScript(t)
	for _, s := range []string{"addEventListener('keydown', jumpKeys, true);", "S.jump ? viewJump() : null", "jumpReturn(S.jumpBack)"} {
		if !strings.Contains(src, s) {
			t.Errorf("the page lacks %s", s)
		}
	}
}

func TestTheBoxFindsTasksTeamsMembersAndPages(t *testing.T) {
	js := jumpJS(t) + `
(async () => {
  await start();
  navigator.platform = 'MacIntel';
  cmd();
  const show = (q) => console.log(q + ':\n  ' + found(q).join('\n  '));
  console.log(options().length, 4 + 3 + 2 + VIEWS.length + SET_NAV.flatMap((g) => g[1]).length + 1);
  console.log(found('').filter((l) => l.includes('R-1')).length);
  show('t-1');
  show('board');
  show('gamma attic');
  show('beta');
  show('build');
  show('analytics');
  show('settings factory');
  show('all fact');
  console.log(SET_NAV.flatMap((g) => g[1]).every((p) => found(p[1]).some((l) => l.startsWith('Page | ' + p[1] + ' | Settings'))));
  show('nowhere');
  console.log(all(viewJump(), (n) => n.props.role === 'status').map(text).join());
  S.jump = null; S.view = 'home'; cmd();
  console.log(found('').join('; '));
  console.log(found('t-1').length, found('board').length);
})();
`
	want := "25 25\n0\n" +
		"t-1:\n  Task | T-1 <img src=x onerror=alert(1)> | Merged\n  Task | T-12 Draw the board | Backlog\n  Task | T-11 Blocked on the board | Blocked by T-12 | Open\n  Task | T-10 Ask you | Waiting on you\n" +
		"board:\n  Page | Board | View\n  Task | T-12 Draw the board | Backlog\n  Task | T-11 Blocked on the board | Blocked by T-12 | Open\n" +
		"gamma attic:\n  Team | C · Attic | /srv/gamma\n" +
		"beta:\n  Team | B | ~/code/beta\n" +
		"build:\n  Member | builder\n" +
		"analytics:\n  Page | Analytics | View\n" +
		"settings factory:\n  Page | Definition | Settings · Factory\n  Page | Tidy | Settings · Factory\n" +
		"all fact:\n  Page | All factories\n" +
		"true\n" +
		"nowhere:\n  \n" +
		"Nothing matches “nowhere”.\n" +
		"Team | A | ~/code/alpha; Team | B | ~/code/beta; Team | C · Attic | /srv/gamma\n" +
		"0 0"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestChoosingALineGoesThere(t *testing.T) {
	js := jumpJS(t) + `
(async () => {
  await start();
  navigator.platform = 'MacIntel';
  const marked = () => line(options().find((o) => o.props['aria-selected'] === 'true'));
  const go = async (q, more) => { cmd(); type(q); tap('Enter', Object.assign({ target: input }, more)); await tick(); };
  cmd(); type('t-1');
  console.log(marked());
  console.log(tap('ArrowUp'), marked().split(' | ')[1].split(' ')[0]);
  console.log(tap('ArrowDown'), tap('ArrowDown'), marked().split(' | ')[1].split(' ')[0]);
  tap('ArrowDown'); tap('ArrowDown'); tap('ArrowDown'); console.log(marked().split(' | ')[1].split(' ')[0]);
  console.log('composing', tap('Enter', { target: input, isComposing: true }), tap('Enter', { target: { tagName: 'BUTTON' } }), !!S.jump);
  S.settings = 'agent'; S.mode = 'board';
  console.log('task', tap('Enter', { target: input }), !!S.jump, S.settings, S.mode, at(), !!S.jumpBack);
  cmd(); type('t-12'); options()[0].props.onclick(); console.log('click', !!S.jump, at());
  S.mode = 'analytics'; await go('reviewer'); console.log('no such member here', S.mode);
  await go('builder'); console.log('member', S.mode, S.m);
  await go('chat'); console.log('view', S.mode);
  await go('scaling'); console.log('page', S.settings);
  await go('scaling'); console.log('same page', !!S.jump, S.settings, !!S.jumpBack);
  S.jumpBack = null;
  await go('alpha'); console.log('same team', S.fid, S.settings, S.m, !!S.jumpBack);
  S.jumpBack = null;
  await go('beta'); console.log('team', S.view, S.fid);
  await go('all factories'); console.log('home', S.view);
  await go('beta'); console.log('from home', S.view, S.fid);

  // Escape and Close put the cursor back where it was.
  const say = { id: 'say', isConnected: true, selectionStart: 3, selectionEnd: 5, focus: () => console.log('focus'), setSelectionRange: (s, e) => console.log('caret', s, e) };
  document.activeElement = say; document.getElementById = () => null;
  cmd(); console.log('asks', S.focusNext); S.settings = 'agent';
  console.log(tap('Escape'), !!S.jump, S.settings); jumpReturn(S.jumpBack); S.jumpBack = null;
  cmd(); all(viewJump(), (n) => n.props['aria-label'] === 'Close')[0].props.onclick(); console.log('closed', !!S.jump); jumpReturn(S.jumpBack);
  // A field the page drew anew is found by its id.
  cmd(); say.isConnected = false; document.getElementById = (id) => (console.log('by id', id), say); tap('Escape'); jumpReturn(S.jumpBack);
})();
`
	want := "Task | T-1 <img src=x onerror=alert(1)> | Merged\n" +
		"true T-1\ntrue true T-11\nT-10\n" +
		"composing false false true\n" +
		"task true false null tasks a lead:T-10 false\n" +
		"click false a lead:T-12\n" +
		"no such member here analytics\n" +
		"member tasks builder\n" +
		"view chat\n" +
		"page scale\n" +
		"same page false scale true\n" +
		"same team a null builder true\n" +
		"team factory b\n" +
		"home home\n" +
		"from home factory b\n" +
		"asks jump-input\ntrue false agent\nfocus\ncaret 3 5\nclosed false\nfocus\ncaret 3 5\nby id say\nfocus\ncaret 3 5"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestJumpingKeepsTypedTextAndAsksAboutAPrompt(t *testing.T) {
	js := jumpJS(t) + `
(async () => {
  await start();
  navigator.platform = 'MacIntel';
  const go = async (q) => { cmd(); type(q); tap('Enter', { target: input }); await tick(); };
  S.drafts.lead = 'half a thought';
  await go('beta'); console.log(S.fid, S.drafts.lead || '-');
  await go('alpha'); console.log(S.fid, S.drafts.lead);
  for (const q of ['t-12', 'builder', 'chat', 'alpha', 'beta', 'all factories', 'tidy']) {
    S.settings = 'prompt'; S.prompt = { dirty: true }; S.promptLeave = false;
    const was = [S.view, at(), S.mode].join(' ');
    await go(q);
    console.log(q, 'asks', !S.jump && S.settings === 'prompt' && [S.view, at(), S.mode].join(' ') === was && S.promptLeave);
    await go(q);
    console.log(q, 'goes', S.settings);
    if (S.view === 'home') await go('alpha');
    if (S.fid !== 'a') await go('alpha');
  }
})();
`
	want := "b -\na half a thought"
	for _, q := range []string{"t-12", "builder", "chat", "alpha", "beta", "all factories", "tidy"} {
		settings := "null"
		if q == "tidy" {
			settings = "tidy"
		}
		want += "\n" + q + " asks true\n" + q + " goes " + settings
	}
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTheJumpBoxForAScreenReaderAndTheListOfKeys(t *testing.T) {
	js := jumpJS(t) + `
(async () => {
  await start();
  navigator.platform = 'MacIntel';
  cmd(); type('t-1'); tap('ArrowDown');
  const v = viewJump(), one = (ok) => all(v, ok)[0].props;
  const dialog = one((n) => n.props.role === 'dialog'), field = one((n) => n.tag === 'input'), list = one((n) => n.props.role === 'listbox');
  console.log(dialog['aria-modal'], dialog['aria-labelledby'] === field['aria-labelledby'], text(all(v, (n) => n.props.id === 'jump-title')[0]));
  console.log(field.role, field['aria-controls'] === list.id, field['aria-expanded'], field.value);
  console.log(options().map((o) => o.props['aria-selected']).join(), field['aria-activedescendant'] === options()[1].props.id);
  console.log(field['aria-activedescendant']);
  type('zzz'); console.log(all(viewJump(), (n) => n.tag === 'input')[0].props['aria-activedescendant']);
  for (const p of ['MacIntel', 'Win32']) {
    navigator.platform = p;
    console.log(keyRows().kids.map((r) => r.kids.map(text).join(': ')).find((l) => l.includes('Jump to')));
  }
})();
`
	want := "true true Jump to a task, team or page\ncombobox true true t-1\nfalse,true,false,false true\njump-task:T-12\nnull\n" +
		"⌘ K: Jump to a task, team or page, also from a text box\nCtrl K: Jump to a task, team or page, also from a text box"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
