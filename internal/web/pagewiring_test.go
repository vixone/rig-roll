package web

import (
	"strings"
	"testing"
)

// The page's wiring: what a key, a press, a click, the server's stream or a
// draw leads to. Each test runs the page's whole script in node against a
// fake browser and checks what happens, never how a line is written.

// browserJS is that browser: a document with just enough of the DOM for the
// page to draw into, its listeners, its timers, the server's streams and a
// server that records what is asked and answers from answers (an unknown
// path is never answered).
const browserJS = `
class Node {
  constructor() { this.childNodes = []; this.parentNode = null; }
  appendChild(c) { if (c.parentNode) c.parentNode.removeChild(c); c.parentNode = this; this.childNodes.push(c); return c; }
  removeChild(c) { this.childNodes.splice(this.childNodes.indexOf(c), 1); c.parentNode = null; return c; }
  replaceChild(nu, old) { if (nu.parentNode) nu.parentNode.removeChild(nu); this.childNodes[this.childNodes.indexOf(old)] = nu; nu.parentNode = this; old.parentNode = null; }
  get firstChild() { return this.childNodes[0] || null; }
  get lastChild() { return this.childNodes[this.childNodes.length - 1] || null; }
  get isConnected() { let n = this; while (n.parentNode) n = n.parentNode; return n === document.documentElement; }
  get textContent() { return this.childNodes.map((c) => c.textContent).join(''); }
  contains(n) { while (n && n !== this) n = n.parentNode; return !!n; }
}
class Text extends Node { constructor(s) { super(); this.nodeType = 3; this.nodeName = '#text'; this.data = s; } get textContent() { return this.data; } }
class Element extends Node {
  constructor(tag) { super(); this.nodeType = 1; this.nodeName = tag.toUpperCase(); this.tagName = this.nodeName; this.attrs = new Map(); this.style = {}; this.value = ''; this.scrolled = 0; this.scrollTop = 0; this.scrollHeight = 0; this.clientHeight = 0; this.clientWidth = 600; this.children_ = null; }
  setAttribute(k, v) { this.attrs.set(k, String(v)); }
  getAttribute(k) { return this.attrs.has(k) ? this.attrs.get(k) : null; }
  hasAttribute(k) { return this.attrs.has(k); }
  removeAttribute(k) { this.attrs.delete(k); }
  get attributes() { return [...this.attrs].map(([name, value]) => ({ name, value })); }
  get children() { return this.childNodes.filter((c) => c.nodeType === 1); }
  get id() { return this.getAttribute('id') || ''; }
  get className() { return this.getAttribute('class') || ''; }
  get classList() { const all = () => this.className.split(' ').filter(Boolean); return { contains: (c) => all().includes(c), add: (c) => this.setAttribute('class', all().concat(c).join(' ')), remove: (c) => this.setAttribute('class', all().filter((x) => x !== c).join(' ')), toggle: () => {} }; }
  matches(sel) { return sel.split(',').some((s) => matches(this, s.trim().split(/\s+(?![^\[]*\])/))); }
  closest(sel) { let n = this; while (n && n.nodeType === 1 && !n.matches(sel)) n = n.parentNode; return n && n.nodeType === 1 ? n : null; }
  querySelectorAll(sel) { const out = []; const walk = (n) => n.children.forEach((c) => { if (c.matches(sel)) out.push(c); walk(c); }); walk(this); return out; }
  querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
  focus() { focused = this; }
  blur() { if (focused === this) focused = null; }
  scrollIntoView() { this.scrolled++; }
  setSelectionRange(a, b) { this.selectionStart = a; this.selectionEnd = b; }
  getBoundingClientRect() { return { left: 0, right: 0, top: 0, bottom: 0, width: 0, height: 0 }; }
}
function matches(el, parts) {
  if (!el || el.nodeType !== 1 || !one(el, parts[parts.length - 1])) return false;
  if (parts.length === 1) return true;
  for (let p = el.parentNode; p; p = p.parentNode) if (matches(p, parts.slice(0, -1))) return true;
  return false;
}
function one(el, sel) {
  const re = /^([\w-]+)|#([\w-]+)|\.([\w-]+)|\[([\w-]+)(?:="((?:[^"\\]|\\.)*)")?\]|:not\(([^()]*)\)|:[\w-]+(\([^()]*\))?/g;
  for (const m of sel.matchAll(re)) {
    const [, tag, id, cls, attr, val, not] = m;
    if (tag) { if (el.nodeName !== tag.toUpperCase()) return false; }
    else if (id) { if (el.id !== id) return false; }
    else if (cls) { if (!el.classList.contains(cls)) return false; }
    else if (attr) { if (!el.hasAttribute(attr) || (val !== undefined && el.getAttribute(attr) !== val)) return false; }
    else if (not) { if (one(el, not)) return false; }
    else return false; // :hover, :has: nothing is under the mouse
  }
  return true;
}
let focused = null;
const listeners = [];
const listen = (on) => (type, fn) => listeners.push({ on, type, fn });
const root = new Element('html'), body = new Element('body');
const document = {
  documentElement: root, body, hidden: false, title: '',
  get activeElement() { return focused && focused.isConnected ? focused : body; },
  createElement: (t) => new Element(t), createElementNS: (ns, t) => new Element(t), createTextNode: (s) => new Text(s),
  getElementById: (id) => root.querySelectorAll('[id="' + id + '"]')[0] || null,
  querySelector: (s) => root.querySelector(s), querySelectorAll: (s) => root.querySelectorAll(s),
  addEventListener: listen('document'),
};
root.addEventListener = listen('root');
root.appendChild(body);
const app = new Element('div'); app.setAttribute('id', 'app'); body.appendChild(app);
const store = {};
const streams = [];
const intervals = [];
let timers = [], frames = [];
const calls = [], answers = {};
let confirms = [];
Object.assign(globalThis, {
  window: globalThis, document, Node, Element, innerWidth: 1440, innerHeight: 900, scrollX: 0, scrollY: 0,
  addEventListener: listen('window'), removeEventListener() {},
  location: { pathname: '/', search: '', host: '127.0.0.1:4600', origin: '', reload() { calls.push('RELOAD'); } },
  history: { pushState: (s, t, a) => goTo(a), replaceState: (s, t, a) => goTo(a) },
  localStorage: { getItem: (k) => (k in store ? store[k] : null), setItem: (k, v) => { store[k] = String(v); }, removeItem: (k) => { delete store[k]; } },
  CSS: { escape: (s) => s },
  EventSource: class { constructor(url) { this.url = url; streams.push(this); } close() {} },
  setTimeout: (fn) => { timers.push(fn); return fn; }, clearTimeout: (fn) => { timers = timers.filter((x) => x !== fn); },
  setInterval: (fn, ms) => intervals.push({ fn, ms }), clearInterval() {},
  requestAnimationFrame: (fn) => frames.push(fn),
  getComputedStyle: () => ({ lineHeight: '20px', paddingTop: '10px', paddingBottom: '10px', borderTopWidth: '1px', borderBottomWidth: '1px' }),
  matchMedia: () => ({ matches: false, addEventListener() {} }),
  confirm: (q) => { confirms.push(q); return true; },
  fetch: (url, opt) => {
    const call = opt.method + ' ' + url;
    calls.push(opt.body ? call + ' ' + opt.body : call);
    if (!(call in answers)) return new Promise(() => {});
    return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(JSON.parse(JSON.stringify(answers[call]))) });
  },
});
function goTo(address) { const [p, q] = address.split('?'); location.pathname = p; location.search = q ? '?' + q : ''; }
`

// useJS is what a test does with the page: it runs after the page's script.
const useJS = `
const $ = (id) => document.getElementById(id);
const q = (sel) => document.querySelector(sel);
// fire sends an event to every listener, the page's own and its delegated one.
function fire(type, target, more) {
  const ev = Object.assign({ type, target, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() {}, stopImmediatePropagation() {} }, more);
  listeners.filter((l) => l.type === type).forEach((l) => l.fn(ev));
  return ev;
}
const press = (key, target) => fire('keydown', target || document.body, { key });
const pressOutside = () => fire('pointerdown', document.body);
const click = (el) => { if (!el) throw new Error('nothing to click'); return fire('click', el); };
const button = (label, within) => (within || app).querySelectorAll('button').find((b) => b.textContent === label || b.getAttribute('aria-label') === label);
const settle = () => new Promise((r) => setImmediate(r));
// due runs what waits on a timeout.
const due = async () => { const all = timers; timers = []; all.forEach((fn) => fn()); await settle(); };
const paint = () => { frames = []; draw(); };
// A team with its Lead and a builder, on screen.
const member = (name, more) => Object.assign({ name, displayName: name[0].toUpperCase() + name.slice(1), role: name === 'lead' ? 'foreman' : 'implement', lead: name === 'lead', key: name === 'lead' ? 1 : 2, status: 'idle', statusText: 'Idle', copies: [], context: {}, tools: [], offered: [], skills: [], toolsOff: [], lowest: 1, highest: name === 'lead' ? 1 : 3, model: '' }, more);
function team(more) {
  return Object.assign({ id: 'team', name: 'Team', project: '/p', address: '127.0.0.1:4600/f/team', status: 'idle', open: 0, done: 0, git: true, spend: 0, spendLimit: 0, scaling: { state: 'on', text: 'Scaling', hint: '', enabled: true }, members: [member('lead'), member('builder')], items: [], fallbacks: [] }, more);
}
function show(more, fac) {
  Object.assign(S, { view: 'factory', fid: 'team', m: 'lead', mode: 'tasks', app: { state: 'idle', newer: 0 }, hub: { factories: [], waiting: [], links: [] }, models: [], fac: team(fac) }, more);
  paint();
}
// open puts a conversation task on screen, in the Tasks view.
function open(more, fac) {
  const it = Object.assign({ id: 'T-1', kind: 'conversation', title: 'Fix the door', state: 'open', member: 'lead', decisions: [], blocks: [] }, more);
  show({ items: { 'T-1': it }, open: { lead: 'T-1' } }, Object.assign({ items: [Object.assign({ lane: 'running', phase: 'running' }, it)] }, fac));
  return it;
}
const report = [];
const say = (...xs) => report.push(xs.join(' '));
`

// wired runs steps on the whole page and gives back what they said.
func wired(t *testing.T, steps string) string {
	t.Helper()
	return node(t, browserJS+pageScript(t)+useJS+"\n(async () => {\n"+steps+"\nconsole.log(report.join('\\n'));\n})();\n")
}

func TestThePageRunsInTheFakeBrowser(t *testing.T) {
	if got := wired(t, "show(); say(!!q('.lbar'), S.view);"); got != "true factory" {
		t.Fatalf("got %q", got)
	}
}

func TestThePageEscapeAndAPressOutsideCloseOnlyWhatIsOpen(t *testing.T) {
	got := wired(t, `
show({ mode: 'board', boardOpen: 'T-1', moreOpen: true });
press('Escape'); say('more', S.moreOpen, S.boardOpen);
press('Escape'); say('panel', S.boardOpen === '');
show({ moreOpen: true }); pressOutside(); say('more outside', S.moreOpen);

show({ settings: 'members', cell: 'mfb-builder' });
press('Escape'); say('line', S.cell === '', S.settings);
show({ settings: 'members', cell: 'mfb-builder' }); pressOutside(); say('line outside', S.cell === '', S.settings);

show({ settings: 'agent', pick: 'set-member' });
press('Escape'); say('picker', S.pick === '', S.settings);
show({ settings: 'agent', pick: 'set-member' }); pressOutside(); say('picker outside', S.pick === '', S.settings);

const skill = { member: 'builder', from: 'skill-add', text: '', repo: '', filter: '', picked: '', ticks: {}, busy: '', error: '', choices: null, skill: null, source: '' };
show({ settings: 'tools', modal: 'skill', sk: skill });
press('Escape'); say('skill', S.sk, S.modal, S.settings, S.focusNext);
`)
	want := `more false T-1
panel true
more outside false
line true members
line outside true members
picker true agent
picker outside true agent
skill   tools skill-add`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePageAsksBeforeItDropsUnsavedPromptText(t *testing.T) {
	got := wired(t, `
const unsaved = () => show({ settings: 'prompt', promptLeave: false, promptFor: 'lead', prompt: { fid: 'team', sections: {}, was: {}, dirty: true } });
const after = (what) => say(what, S.settings, S.m, !!S.promptLeave);
unsaved(); press('Escape'); after('escape');
paint(); say('note', !!$('prompt-leave'));
press('Escape'); say('again', S.settings);
unsaved(); click(button('Close')); after('close');
unsaved(); openSettings('agent'); after('page');
unsaved(); pickMember('builder'); after('member');
`)
	want := `escape prompt lead true
note true
again 
close prompt lead true
page prompt lead true
member prompt lead true`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePageClosesTheMoreMenuWhenTheViewChanges(t *testing.T) {
	got := wired(t, `
const steps = { pickMember: () => pickMember('builder'), openSettings: () => openSettings('agent'), goHome, openFactory: () => { S.lastFid = 'team'; openFactory('team'); }, // the same team: teamSwitched does not close it
  readAddress: () => { location.pathname = '/f/team'; location.search = '?view=chat'; fire('popstate', window); } };
for (const [name, step] of Object.entries(steps)) { show({ moreOpen: true }); step(); say(name, S.moreOpen); }
`)
	want := `pickMember false
openSettings false
goHome false
openFactory false
readAddress false`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePageAsksForTheAppOnReconnectAndTicksRunningChecks(t *testing.T) {
	got := wired(t, `
show(); connectHub(); connectFactory();
const asked = (url) => { const s = streams.find((s) => s.url === url); calls.length = 0; s.onopen(); return calls.includes('GET /api/app'); };
say('hub', asked('/api/events'));
say('team', asked('/api/f/team/events'));
const tick = () => { frames = []; queued = false; intervals.filter((i) => i.ms <= 60000).forEach((i) => i.fn()); return frames.length > 0; };
say('idle', tick());
S.fac.busy = true; say('running', tick());
`)
	want := `hub true
team true
idle false
running true`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePageKeepsFocusAndChoiceAndScrollsToWhatWasAskedFor(t *testing.T) {
	got := wired(t, `
show({ mode: 'chat' });
// A box of another tag under the same id: the draw swaps it for a new one.
const old = $('say'); old.nodeName = 'OLD'; old.focus(); old.setSelectionRange(2, 3); paint();
say('field', $('say') !== old, document.activeElement === $('say'), $('say').selectionStart, $('say').selectionEnd);

const card = (id) => ({ id, title: id, lane: 'waiting' });
show({ mode: 'board', board: { fid: 'team', lanes: [{ id: 'waiting', name: 'Waiting' }], tasks: [card('T-1'), card('T-2')] } });
const stop = (id) => q('[data-stop="' + id + '"]');
stop('T-1').focus(); S.boardSel = 'T-2'; paint();
say('card', document.activeElement === stop('T-2'));

S.hub = { factories: [{ id: 'team', name: 'Team' }], waiting: [], links: [] }; S.squareShown = ''; draw(); q('.lbar-teams').clientHeight = 400; draw();
say('square', S.squareShown.split(' ')[0]);

show({ settings: 'members', seatNext: 'builder' });
say('seat', $('seat-builder').scrolled, S.seatNext === '');
`)
	want := `field true true 2 3
card true
square team
seat 1 true`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePageDrawsItsWindowsPlanPanelAndTopBar(t *testing.T) {
	got := wired(t, `
show({ modal: 'keys' }); say('keys', !!$('keys-title'));
show({ settings: 'tools', modal: 'skill', sk: { member: 'builder', from: 'skill-add', text: '', repo: '', filter: '', picked: '', ticks: {}, busy: '', error: '', choices: null, skill: null, source: '' } });
say('skill', !!$('sk-text'));
open({ decisions: [{ id: 'd1', action: 'skill.propose', question: 'Add the skill?', asked: '' }] });
say('skill card', !!$('sk-read'));

const app = { state: 'idle', newer: 0 };
const app_ = () => (app.menu = q('#more-menu').querySelectorAll('[role="menuitem"]')).map((b) => b.textContent);
show({ view: 'home', app }); say('home', !!$('plan-panel'), !!$('app-button'));
show({ app, mode: 'chat', m: 'lead' }, { heldLine: 'Held', scaling: { state: 'held', text: 'Held back', hint: '', enabled: true } });
say('team', ['scale-sign', 'held-line', 'auto-toggle', 'spend-open', 'team-more'].filter((id) => !$(id)).join() || 'all', !!$('app-button'));
show({ app: Object.assign({}, app, { newer: 2 }) }); say('newer', !!$('app-button'));
show({ app }); click($('team-more')); paint(); say('menu', app_().join(' | '));
click(app.menu.find((b) => b.textContent === 'Rebuild rig-roll')); paint(); say('rebuild', !!$('app-button'), S.moreOpen);
show({ app });
say('spend', $('spend-open').textContent);
click($('spend-open')); say('opens', S.settings, S.part);
show({}, { scaling: { state: 'on', text: 'Scaling', hint: '', enabled: true } }); say('no sign', !$('scale-sign'));
show({ mode: 'chat', chatAlone: true }, { status: 'waiting', pill: 'Waiting on you', pillItem: 'T-1' });
say('sign', !!$('owner-sign'));
`)
	want := `keys true
skill true
skill card true
home true true
team all false
newer true
menu Pause all work | Rebuild rig-roll
rebuild true false
spend $0.00 today
opens members part-spend
no sign true
sign true`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePagesEntriesOpenTheirViews(t *testing.T) {
	got := wired(t, `
analyticsView = () => h('p', { id: 'marker-analytics' });
setTidy = () => h('p', { id: 'marker-tidy' });
const nav = (name) => app.querySelectorAll('button').find((b) => b.textContent.startsWith(name));
show(); click(nav('Analytics')); paint(); say('analytics', S.mode, !!$('marker-analytics'));
show({ settings: 'agent' }); click(button('Tidy')); paint(); say('tidy', S.settings, !!$('marker-tidy'));
show({ mode: 'board' }); click(q('[data-view="chat"]')); say('bar', S.mode);
show({ mode: 'board', boardOpen: 'T-1' }, { members: [member('lead'), member('builder', { copies: [{ name: 'builder-1', displayName: 'Builder 1', task: 'T-1', status: 'working' }] })] }); click($('chat-full')); say('full', S.mode);
`)
	want := `analytics analytics true
tidy tidy true
bar chat
full chat`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePagesMessageBoxesTakeImagesAndGrow(t *testing.T) {
	got := wired(t, `
for (const [id, key, more] of [['say', 'lead', { mode: 'chat' }], ['reply', 'c:lead', { open: {} }]]) {
  show(Object.assign({ drafts: {}, atts: {} }, more));
  const box = () => $(id);
  fire('paste', box(), { clipboardData: { files: [{ name: 'a.png', type: 'image/png' }] } }); paint();
  say(id, 'pasted', JSON.stringify(S.drafts[key]), !!q('.att-row .att-chip'));
  click(button('Remove attachment')); paint();
  say(id, 'removed', JSON.stringify(S.drafts[key]), !q('.att-chip'));
  box().scrollHeight = 100; box().value = 'longer'; fire('input', box()); say(id, 'typed', box().style.height);
  box().scrollHeight = 60; box().value = 'short'; S.drafts[key] = 'short'; paint(); say(id, 'drawn', box().style.height);
  S.atts[key] = [{ name: 'a.png', isImage: true, n: 1, path: '/p/up/1-a.png' }]; S.drafts[key] = 'see [image-1]'; paint();
  calls.length = 0; S.sending = false; fire('keydown', box(), { key: 'Enter' }); await settle();
  say(id, 'sent', calls.some((c) => c.includes('"marks":[1]')));
}
show({ mode: 'chat', feeds: { lead: [{ k: 'you', text: 'See [image-1].\n\nThe owner attached:\n- [image-1] /p/up/1-a.png (shown to you as an image)' }] } });
const mark = q('a.img-mark'); say(mark.textContent, mark.getAttribute('href'), mark.getAttribute('target'));

S.view = 'home'; openNewFactory(); paint();
const bd = () => $('bd-say');
bd().scrollHeight = 100; bd().value = 'longer'; fire('input', bd()); say('bd typed', bd().style.height);
bd().scrollHeight = 60; bd().value = 'short'; S.bd.draft = 'short'; paint(); say('bd drawn', bd().style.height);
`)
	want := `say pasted "[image-1]" true
say removed "" true
say typed 102px
say drawn 62px
say sent true
reply pasted "[image-1]" true
reply removed "" true
reply typed 102px
reply drawn 62px
reply sent true
[image-1] /api/f/team/uploads/1-a.png _blank
bd typed 102px
bd drawn 62px`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePagesTaskActsAndCardsAreWired(t *testing.T) {
	got := wired(t, `
const posted = () => calls.filter((c) => !c.startsWith('GET')).join(' ; ');
const act = (label) => { S.moreOpen = true; paint(); click(app.querySelectorAll('[role="menuitem"]').find((b) => b.querySelector('span').textContent === label)); paint(); };
open({ stuck: true }); calls.length = 0; click(button('Run it')); say('run', posted());

open({ lane: 'waiting', queue: 1, run: { step: 'start', request: 'Do it' } });
act('Edit'); say('edit', !!$('edit-title'), !!$('edit-text'));
calls.length = 0; click(button('Save')); say('saved', posted().includes('/items/T-1/edit'), posted().includes('"text"'));

S.edit = null; open({ run: { step: 'build' } });
act('Rename'); say('rename', !!$('edit-title'), !!$('edit-text'));
$('edit-title').value = 'Fix the gate'; fire('input', $('edit-title'));
calls.length = 0; click(button('Save')); say('renamed', posted());

S.edit = null; S.otherOpen = false;
open({ origin: { factory: 'notes', task: 'T-4' }, decisions: [{ id: 'd1', kind: 'link', question: 'Pass it on?', asked: '' }] });
const card = () => $('decision-card');
say('link', card().getAttribute('aria-label'), app.textContent.includes('notes T-4'));

open({ decisions: [{ id: 'd2', kind: 'retro', question: 'Change it?', asked: '' }] });
S.noText = null; say('retro', !!$('no-reason'), !card().querySelector('[data-answer="other"]'));
$('no-reason').value = 'too dear'; fire('input', $('no-reason'));
calls.length = 0; click(card().querySelector('[data-answer="no"]')); say('no', posted());

show({ settings: 'work' }, { retroEvery: 20 });
calls.length = 0; click($('cfg-retro').parentNode.querySelectorAll('button').pop()); await due(); say('retro every', posted());
`)
	want := `run POST /api/f/team/items/T-1/continue
edit true true
saved true true
rename true false
renamed POST /api/f/team/items/T-1/edit {"title":"Fix the gate"}
link Pass work on true
retro true true
no POST /api/f/team/decisions/d2 {"answer":"no","text":"too dear","confirm":false}
retro every PATCH /api/f/team/config {"retroEvery":21}`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePagesSettingsScalingAndRebuildAreWired(t *testing.T) {
	got := wired(t, `
const sent = () => calls.filter((c) => !c.startsWith('GET')).join(' ; ');
const members = [member('lead'), member('builder', { removable: true, copies: [{ name: 'builder-1', displayName: 'Builder 1' }, { name: 'builder-2', displayName: 'Builder 2' }] })];
const seat = (more) => show(Object.assign({ settings: 'members', cell: 'ms-builder', scale: { roles: [], tasks: [], holds: [] }, scaleDraft: {}, scaleAsk: null }, more), { members });
seat(); calls.length = 0; $('sc-size-hi-builder').value = '4'; fire('input', $('sc-size-hi-builder')); await due(); say('scale', sent());
seat(); calls.length = 0; click(button('Remove Builder from the team')); await settle(); say('remove', sent(), confirms.length);
seat({ scaleAsk: { role: 'builder', text: 'Past Highest?' } });
calls.length = 0; click(button('Yes, fix it past Highest')); say('yes', sent().includes('"anyway":true'));
seat({ scaleAsk: { role: 'builder', text: 'Past Highest?' } }); click(button('No, keep it as it is')); say('no', S.scaleAsk);
seat(); S.moreOpen = 'team'; S.settings = null; S.mode = 'chat'; S.m = 'builder'; paint();
say('strip', !!$('copy-all'));
click(app.querySelectorAll('[role="menuitem"]').find((b) => b.textContent.startsWith('How many copies'))); say('copies', S.settings, S.cell);

show({ settings: 'members', cell: 'set-how', scale: { roles: [], holds: [], tasks: [{ id: 'T-9', short: 'Door', text: 'waits' }] } });
say('team', ['set-cap', 'set-idle', 'set-atonce', 'scale-help', 'scale-switch'].filter((id) => !$(id)).join() || 'all', !!q('.scale-task'));
calls.length = 0; click($('scale-switch')); say('switch', sent());
show({ settings: 'members' }); say('limits', !!$('set-pauseat'), !!$('set-limit'));

modelDetails = () => h('small', { id: 'marker-model' });
show({ settings: 'agent', models: [{ provider: 'anthropic', id: 'claude-opus', name: 'Opus' }] }); say('model details', !!$('marker-model'));

const build = (more) => show({ appOpen: true, app: Object.assign({ state: 'idle', newer: 0 }, more) });
build({ state: 'building', step: 'Building' }); say('steps', !!$('app-steps'), $('app-button').textContent.startsWith('Building…'));
build({ pending: true, pendingBy: 'lead', waitingOn: [] }); say('waits', $('app-waits').textContent.includes('No new stage starts'));
show({ stale: true }); say('stale', !!$('stale-page'));
`)
	want := `scale PUT /api/f/team/roles/builder/scale {"lowest":1,"highest":4,"pin":null,"anyway":false}
remove DELETE /api/f/team/roles/builder 1
yes true
no 
strip true
copies members ms-builder
team all false
switch PATCH /api/f/team/config {"scaling":false}
limits true true
model details true
steps true true
waits true
stale true`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePagesModelsAndResearchTeamsAreWired(t *testing.T) {
	got := wired(t, `
const posted = () => calls.filter((c) => c.startsWith('POST')).join(' ; ');
const web = { title: 'Web search', ready: false, state: 'none', text: 'Free search.', from: 'not installed' };
const form = (ready) => { openNewFactory('research'); Object.assign(S.nf, { busy: false, name: 'Notes', folder: '/p/notes', provider: 'chatgpt', seats: { makers: [], seats: [], web: Object.assign({}, web, { ready }) } }); paint(); return button('Launch factory'); };
S.view = 'home'; S.hub = { factories: [], waiting: [], links: [], templates: [{ id: 'research', name: 'Research', roles: [], members: [] }] };
say('launch', form(false).hasAttribute('disabled'), form(true).hasAttribute('disabled'));
calls.length = 0; click(form(true)); await settle(); say('provider', posted().includes('"provider":"chatgpt"'));
form(false); calls.length = 0; click($('nf-web-install')); say('install', posted());

seatPreview = (req) => h('i', { id: 'marker-seats' }, JSON.stringify(req));
const proposal = (more) => { S.bd = { chat: { id: 'c1' }, name: 'Notes', where: '' }; return proposalCard(Object.assign({ template: 'research', scaling: true, members: [{ name: 'lead', role: 'foreman', highest: 2 }] }, more)); };
const card = () => proposal({ schedule: { words: 'daily', text: 'Look again' } });
const off = () => button('Launch this factory', card()).hasAttribute('disabled');
S.nf.seats = { web }; S.nf.check = { noGit: true };
say('proposal', card().querySelector('#marker-seats').textContent.includes('"chat":"c1"'), off(), card().querySelector('#np-schedule').textContent.includes('daily'), card().textContent.includes('More copies won'));
S.nf.seats = null; say('code proposal', off(), card().textContent.includes('More copies won'));
calls.length = 0; click(button('Launch this factory', card())); await settle(); say('confirm', posted().includes('"provider":"chatgpt"'));
S.modal = null;

const scale = (more) => { show({ settings: 'members', scale: { roles: [], holds: [], tasks: [] } }, Object.assign({ git: false }, more)); return $('set-atonce').closest('.mlim').textContent; };
say('no git', scale({ report: true }).includes('A research team runs one task'), scale().includes('This folder has no git'));
for (const report of [true, false]) {
  show({ open: {} }, { report }); const task = app.textContent.includes('find out');
  show({ settings: 'work' }, { report }); say('words', report, task, app.textContent.includes('where merged work is sent'));
}
open({ blocks: [{ who: 'rig-roll', result: true, text: 'Found' }] }); say('result', !!q('.ev.result'));

const members = [member('lead'), member('builder', { latest: 'Latest Opus', runsOn: 'Now on the fallback' })];
show({ settings: 'members', scale: { roles: [], holds: [], tasks: [] } }, { members, fallbacks: [{ model: 'a/b', fallback: 'a/c', percent: 95, on: true }] });
say('members', $('mm-builder').textContent.includes('Latest Opus'), !!$('set-fb-0'));
show({ mode: 'chat', m: 'builder' }, { members }); say('tab', q('.runs-on').textContent);
`)
	want := `launch true false
provider true
install POST /api/offered/web/install
proposal true true true false
code proposal false true
confirm true
no git true true
words true true false
words false false true
result true
members true true
tab Now on the fallback`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestThePageNamesWhoIsAtWorkAndEachSeatsFreshStart(t *testing.T) {
	got := wired(t, `
open();
S.fac.items[0].atWork = { kind: 'member', name: 'Builder-2', stage: 'build' }; S.modal = 'jump'; S.jump = 'door'; paint();
say('row', q('[data-item="T-1"]').getAttribute('title').includes('Builder-2 · build'));
S.modal = null; S.jump = ''; paint(); say('task', q('.work-tag').textContent);

show({}, { members: [member('lead', { handoverTokens: 90000 }), member('builder', { handoverTokens: 175000 })] });
for (const seat of ['builder', 'lead']) { an().seat = seat; say(seat, anHand()); }
`)
	want := `row true
task Builder-2 · build
builder 175000
lead 90000`
	if strings.TrimSpace(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
