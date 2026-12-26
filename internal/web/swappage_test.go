package web

import (
	"strings"
	"testing"
)

// wallJS is the page's own code for moving a card, on a small stand-in for the
// wall: four places in a row, their elements reused by place, as the page's
// redraw does. only is the cards the wall shows, as a filter would.
func wallJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	i := strings.Index(src, "\n// ---------- moving a card")
	j := strings.Index(src, "\n// ---------- removing a factory ----------")
	if i < 0 || j < i {
		t.Fatal("no part about moving a card")
	}
	return fn(t, src, "homeAll") + fn(t, src, "pg") + `
const S = { view: 'home', hub: { factories: ['a', 'b', 'c', 'd'].map((id) => ({ id })) } };
const listeners = {}, sent = [], toasts = [], pressed = [];
let still = false, fails = false, wanted = null, clone = null, finish = [];
const addEventListener = (t, f) => { (listeners[t] = listeners[t] || []).push(f); };
const removeEventListener = (t, f) => { listeners[t] = (listeners[t] || []).filter((x) => x !== f); };
const fire = (t, e) => (listeners[t] || []).slice().forEach((f) => f(Object.assign({ type: t, preventDefault() {}, stopPropagation() {} }, e)));
const matchMedia = () => ({ matches: still }), CSS = { escape: (x) => x }, getSelection = () => ({ removeAllRanges() {} });
const requestAnimationFrame = () => 0, innerHeight = 800, scrollBy = () => {};
const rect = (x, y) => ({ left: x, top: y, width: 90, height: 50, right: x + 90, bottom: y + 50 });
const slid = [];
const wall = { getAttribute: () => '', getBoundingClientRect: () => rect(0, 0), querySelectorAll: () => shown };
const places = [0, 1, 2, 3].map((i) => ({ card: '', gone: false, offsetLeft: i * 100, offsetTop: 0, offsetWidth: 90, offsetHeight: 50,
  getAttribute() { return this.card; }, getBoundingClientRect() { return rect(this.offsetLeft, 0); }, closest: (s) => s === 'button' ? null : wall,
  contains: () => false, focus() {}, getAnimations: () => [], animate(f) { slid.push(this.card + ' ' + f[0].transform); },
  addEventListener() {}, removeEventListener() {},
  cloneNode: () => (clone = { style: {}, attributes: [], classList: { add() {} }, setAttribute() {}, querySelectorAll: () => [], remove() { clone = null; },
    animate() { const a = {}; finish.push(() => a.onfinish()); return a; } }) }));
let shown = [], only = null, queued = false;
const onWall = (f) => !only || only.includes(f.id);
function draw() {
  queued = false;
  shown = homeAll().filter(onWall).map((f, i) => { places[i].card = f.id; places[i].gone = !!S.drag && S.drag.id === f.id; return places[i]; });
}
const render = draw;
const document = { documentElement: { currentCSSZoom: 1 }, activeElement: null, addEventListener: (t, f) => { if (t === 'pointerdown') pressed.push(f); }, body: { appendChild() {}, classList: { add() {}, remove() {} } },
  querySelectorAll: () => shown,
  querySelector(s) { const m = s.match(/data-card="(.*)"/); if (m) return shown.find((p) => p.card === m[1]) || null; return s.startsWith('[data-wall=') ? wall : null; } };
async function api(method, path, body) { sent.push(method + ' ' + path + ' ' + body.a + ',' + body.b); if (fails) throw new Error('disk full'); wanted = body; }
async function loadHub() { S.hub = { factories: swapped(S.hub.factories, wanted.a, wanted.b) }; }
const toast = (m) => toasts.push(m), factoryName = (id) => id.toUpperCase();
function h(tag, props, ...kids) { return { props, kids }; }
` + src[i:j] + `
const order = () => shown.map((p) => p.gone ? '(' + p.card + ')' : p.card).join('');
const tick = (ms) => new Promise((r) => setTimeout(r, ms || 0));
const down = (id, x, type) => cardDown({ button: 0, pointerId: 1, pointerType: type || 'mouse', clientX: x, clientY: 10, target: shown.find((p) => p.card === id) }, id);
const to = (x, y) => fire('pointermove', { pointerId: 1, clientX: x, clientY: y === undefined ? 10 : y });
const up = (x, y) => fire('pointerup', { pointerId: 1, clientX: x, clientY: y === undefined ? 10 : y });
const land = async () => { finish.splice(0).forEach((f) => f()); await tick(); };
const reset = () => { S.hub = { factories: ['a', 'b', 'c', 'd'].map((id) => ({ id })) }; only = null; sent.length = 0; slid.length = 0; draw(); };
`
}

// Cards swap places by dragging (T-306).
func TestACardIsDraggedToAnotherPlace(t *testing.T) {
	js := wallJS(t) + `
(async () => {
  draw();
  // A click: nothing is lifted and nothing swallows it.
  down('a', 10); up(10); console.log('click', !!S.drag, (listeners.click || []).length, sent.length);

  down('a', 10); to(13); console.log('under 6px', !!S.drag);
  to(210); console.log('over c', order(), clone.style.transform);
  const was = clone;
  S.hub = { factories: ['a', 'b', 'c', 'd'].map((id) => ({ id, activity: 'works' })) }; draw(); // a team reports
  to(212); console.log('after an update', order(), was === clone, clone.style.transform);
  to(110); console.log('over b', order()); to(195); console.log('in a gap', order()); to(210);
  up(210); console.log('swallows the click', (listeners.click || []).length);
  await tick(5); console.log('landing', order(), !!clone, (listeners.click || []).length, sent.length);
  await land(); console.log('dropped', order(), !!S.drag, !!clone, !!S.moved, sent.join(';'));

  reset(); down('a', 10); to(210); dragKey({ key: 'Escape', preventDefault() {} }); await land(); up(210); console.log('escape', order(), sent.length);
  reset(); down('a', 10); to(210); to(210, 300); up(210, 300); await land(); console.log('let go elsewhere', order(), sent.length);
  reset(); down('a', 10); to(210); fire('pointercancel', { pointerId: 1 }); await land(); console.log('cancelled', order(), sent.length);

  reset(); fails = true; down('a', 10); to(310); up(310); await land(); console.log('not saved', order(), toasts.join()); fails = false;

  reset(); only = ['a', 'c']; draw(); down('a', 10); to(110); up(110); await land(); only = null; draw(); console.log('filtered', order());

  reset(); keyPick('b'); dragKey({ key: 'ArrowRight', preventDefault() {} });
  console.log('keys', order(), S.drag.how, viewMoveHint().kids[0]);
  dragKey({ key: 'Enter', preventDefault() {} }); await tick(); console.log('placed', order(), !!S.drag, sent.join());

  reset(); down('a', 10, 'touch'); to(60); await tick(450); console.log('swipe', !!S.drag); up(60);
  down('a', 10, 'touch'); await tick(450); console.log('long press', !!S.drag, order()); to(110); up(110); await land(); console.log('touch', order());

  reset(); still = true; down('a', 10); to(210); up(210); await tick(); console.log('reduced motion', slid.length, order(), !!S.drag);
})();`
	want := strings.Join([]string{
		"click false 0 0",
		"under 6px false",
		"over c cb(a)d translate(200px, 0px)",
		"after an update cb(a)d true translate(202px, 0px)",
		"over b b(a)cd",
		"in a gap (a)bcd",
		"swallows the click 1",
		"landing cb(a)d true 0 0",
		"dropped cbad false false false POST /api/factories/swap a,c",
		"escape abcd 0",
		"let go elsewhere abcd 0",
		"cancelled abcd 0",
		"not saved abcd The new places could not be saved: disk full",
		"filtered cbad",
		"keys ac(b)d key Moving B: Enter swaps it with C. Escape cancels.",
		"placed acbd false POST /api/factories/swap b,c",
		"swipe false",
		"long press true (a)bcd",
		"touch bacd",
		"reduced motion 0 cbad false",
	}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// The cards shown or their places change while a card is held: a team changes
// state under a filter, one is removed, or the window narrows. The card under
// the pointer is the one swapped with, and a card that left the wall is not.
func TestTheWallChangesUnderADraggedCard(t *testing.T) {
	js := wallJS(t) + `
(async () => {
  // b leaves the wall while a is held: the third place now holds d.
  reset(); down('a', 10); to(30); only = ['a', 'c', 'd']; draw(); to(210); console.log('one left', order(), S.drag.over);
  up(210); await land(); console.log('dropped', order(), sent.join());
  // The same before the page has drawn it.
  reset(); down('a', 10); to(30); only = ['a', 'c', 'd']; queued = true; to(210); console.log('not drawn yet', order(), S.drag.over);
  up(210); await land(); console.log('dropped', sent.join());
  // The card aimed at leaves the wall: the one now under the pointer counts.
  reset(); down('a', 10); to(210); only = ['a', 'b', 'd']; draw(); console.log('aimed one left', order(), S.drag.over === '');
  up(210); await land(); console.log('dropped', sent.join());
  // The card aimed at is removed, and no redraw comes before the release.
  reset(); down('a', 10); to(310); S.hub = { factories: S.hub.factories.slice(0, 3) }; up(310); await land(); console.log('removed', order(), sent.length);
  // The held card leaves the wall: there is no place to swap.
  reset(); down('a', 10); to(30); only = ['b', 'c', 'd']; draw(); to(110); console.log('held one left', order(), S.drag.over === '', !!clone);
  up(110); await land(); console.log('dropped', order(), sent.length, !!clone);
  // The wall turns into two columns under the pointer.
  reset(); down('a', 10); to(30); places.forEach((p, i) => { p.offsetLeft = (i % 2) * 100; p.offsetTop = Math.floor(i / 2) * 100; });
  to(110, 110); console.log('narrowed', order(), S.drag.over);
  up(110, 110); await land(); console.log('dropped', sent.join());
  places.forEach((p, i) => { p.offsetLeft = i * 100; p.offsetTop = 0; });
  // By keyboard: the arrows follow the wall as it is now.
  const key = (k) => dragKey({ key: k, preventDefault() {} });
  reset(); keyPick('a'); only = ['a', 'c', 'd']; draw(); key('ArrowRight'); console.log('key', order(), S.drag.over);
  only = ['a', 'd']; draw(); console.log('key, it left', order(), viewMoveHint().kids[0]);
  key('Enter'); await tick(); console.log('key placed', !!S.drag, sent.length);
  reset(); keyPick('a'); only = ['b', 'c', 'd']; draw(); key('ArrowRight'); console.log('key, held left', order(), S.drag.over === '');
  key('Escape');
  // A press ends a move by keyboard; the card it lands on moves back, so the
  // click opens nothing.
  reset(); keyPick('a'); key('ArrowRight'); pressed.forEach((f) => f()); fire('pointerup', { pointerId: 2 });
  console.log('press', !!S.drag, order(), (listeners.click || []).length); await tick(5); console.log('after it', (listeners.click || []).length);
})();`
	want := strings.Join([]string{
		"one left dc(a) d",
		"dropped dca POST /api/factories/swap a,d",
		"not drawn yet dc(a) d",
		"dropped POST /api/factories/swap a,d",
		"aimed one left (a)bd true",
		"dropped POST /api/factories/swap a,d",
		"removed abc 0",
		"held one left bcd true true",
		"dropped bcd 0 false",
		"narrowed dbc(a) d",
		"dropped POST /api/factories/swap a,d",
		"key c(a)d c",
		"key, it left (a)d Moving A: choose the card to swap places with, using the arrow keys. Escape cancels.",
		"key placed false 0",
		"key, held left bcd true",
		"press false abcd 1",
		"after it 0",
	}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Moving a card changes no outline colour: they follow the links.
func TestMovingACardChangesNoLinkColour(t *testing.T) {
	js := "const LINK_COLOURS = ['c1', 'c2'];\n" + fn(t, pageScript(t), "linkGroups") + `
const links = [{ from: 'a', to: 'b' }, { from: 'c', to: 'd' }];
const of = (ids) => { const g = linkGroups(ids.split(''), links); return 'abcd'.split('').map((id) => g[id]).join(' '); };
console.log(of('abcd') + ' | ' + of('cbad'));`
	if got := node(t, js); got != "c1 c1 c2 c2 | c1 c1 c2 c2" {
		t.Error(got)
	}
}
