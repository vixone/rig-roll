package web

import "testing"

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
const report = [];
const say = (...xs) => report.push(xs.join(' '));
`

// wired runs steps on the whole page and gives back what they said.
func wired(t *testing.T, steps string) string {
	t.Helper()
	return node(t, browserJS+pageScript(t)+useJS+"\n(async () => {\n"+steps+"\nconsole.log(report.join('\\n'));\n})();\n")
}

func TestThePageRunsInTheFakeBrowser(t *testing.T) {
	if got := wired(t, "show(); say(!!$('task-list'), S.view);"); got != "true factory" {
		t.Fatalf("got %q", got)
	}
}
