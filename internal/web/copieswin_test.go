package web

import (
	"os"
	"strings"
	"testing"
)

// The window at a member's copies in Settings, Members (T-318): a box for
// each copy, one status line, then the two choices.

// copiesJS is the window with its real fields; calls go to calls, and a
// change waits in later until it is run.
func copiesJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	js := treeJS
	for _, name := range []string{"isOff", "offText", "scaleMost", "scaleStatus", "scaleBase", "draftChanged", "scaleDraftOf", "scaleChecks", "scaleBody", "scaleBad", "saveScale", "undoScale", "copyBoxes", "scaleEditor", "scaleChoice", "stepTo", "stepEnds", "numField", "facPath", "flashSaved"} {
		js += fn(t, src, name)
	}
	return js + `
const SCALE_DECIDES = 'rig-roll decides', SCALE_FIXED = 'Fixed number';
const S = { fid: 'team', fac: { teamCap: 40 }, scaleDraft: {}, scale: { roles: [] }, settings: 'members', setBack: 'lead', cell: 'ms-worker' };
function render() {} function loadFactory() {} function loadScale() {}
const opened = [], calls = [], later = {}, answers = [];
function showItem(id) { opened.push(id + ' ' + S.settings + ' [' + S.setBack + '] [' + S.cell + ']'); }
function soon(key, run) { later[key] = run; }
async function api(method, path, body) {
  calls.push(method + ' ' + path + ' ' + JSON.stringify(body));
  const a = answers.shift();
  if (a) { const e = new Error(a.error || 'ask'); e.data = a; throw e; }
  return { result: 'Saved.' };
}
const copy = (i, task, status) => ({ name: 'worker-' + i, displayName: 'Worker-' + i, task: task || '', status: status || (task ? 'working' : 'idle') });
const seat = (o) => Object.assign({ name: 'worker', displayName: 'Worker', lowest: 1, highest: 10, copies: [] }, o);
const draw = (m) => scaleEditor(m, 'size');
const cls = (n, c) => all(n, (x) => (' ' + (x.props.class || '') + ' ').includes(' ' + c + ' '));
const byId = (n, id) => all(n, (x) => x.props.id === id)[0];
const run = async () => { const fns = Object.values(later); for (const k in later) delete later[k]; fns.forEach((f) => f()); await null; await null; };
`
}

func TestTheCopiesWindowShowsABoxForEachCopy(t *testing.T) {
	js := copiesJS(t) + `
const m = seat({ highest: 5, copies: [copy(1, 'T-2'), copy(2), copy(3, '', 'working')] });
const boxes = (m) => all(draw(m), (n) => n.tag === 'li').map((li) => li.kids[0]);
console.log(boxes(m).map((b) => b.tag + ':' + (b.props.class || '') + ':' + text(b) + ':' + b.props.title + ':' + b.props['aria-label']).join('\n'));
console.log(text(cls(draw(m), 'chead')[0]));
boxes(m)[0].props.onclick(); console.log(opened.join());
// Room is up to the number the seat may run now.
const free = (o) => cls(draw(seat(Object.assign({ lowest: 0, highest: 3 }, o))), 'free').length;
console.log([free({}), free({ pin: { n: 2 } }), free({ pin: { n: 0 } })].join());
S.fac.scaling = { enabled: false }; console.log([free({}), free({ lowest: 2 })].join()); S.fac.scaling = null;
// Past 20 boxes the last one says how many more.
const many = (n, highest) => boxes(seat({ highest, copies: Array.from({ length: n }, (_, i) => copy(i + 1, 'T-' + i)) }));
console.log([many(20, 20), many(25, 25), many(3, 24)].map((b) => b.length + ' ' + text(b[b.length - 1])).join(' | '));
console.log(all(draw(seat({ lowest: 0, pin: { n: 0 } })), (n) => n.tag === 'ul').length);
`
	want := strings.Join([]string{
		"button::T-2:Worker-1, open T-2:Worker-1, open T-2",
		"i:idle:idle:Worker-2, idle:Worker-2, idle",
		"i:busy:busy:Worker-3, busy:Worker-3, busy",
		"i:free::Room for one more:Room for one more",
		"i:free::Room for one more:Room for one more",
		"Copies of Worker3 running",
		"T-2 null [] []",
		"3,2,0",
		"1,2",
		"20 T-19 | 21 +5 more | 21 +4 more",
		"0",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// One status line in the mock's words; red only when a copy cannot start.
func TestTheCopiesWindowSaysWhatHappensInOneSentence(t *testing.T) {
	js := copiesJS(t) + `
const busy = (n) => Array.from({ length: n }, (_, i) => copy(i + 1, 'T-' + (i + 2)));
const say = (o, waiting, off) => console.log(scaleStatus(seat(o), off, waiting || 0));
say({});
say({}, 1);
say({ copies: busy(10) }, 1);
say({ copies: busy(10) }, 2);
say({ copies: busy(3) });
say({ copies: busy(3) }, 1);
say({ copies: busy(3) }, 2);
say({ copies: busy(1) });
say({ copies: busy(3).concat(copy(4)) });
say({ copies: busy(3).concat(copy(4)) }, 2);
say({ copies: busy(6), pin: { n: 6, by: 'lead', why: 'more work is coming.' } }, 1);
say({ copies: busy(1), pin: { n: 1, by: 'owner' } });
say({ copies: busy(1) }, 2, true);
// At its highest the server's words name every task: the short sentence stands.
say({ copies: busy(10), hold: { kind: 'highest', wait: 'Waiting for Worker (busy with T-2 and T-3).' } }, 1);
// Kept where it says more: new tasks held by another seat.
say({ copies: busy(3), hold: { kind: 'highest', wait: 'New tasks wait for the Reviewer.' } }, 2);
say({ copies: busy(10), hold: { kind: 'highest', wait: '2 new tasks wait in line.' } }, 0);
say({ copies: busy(3).concat(copy(4)), hold: { kind: 'highest', wait: 'Reviewer is behind.' } }, 2);
say({ copies: busy(3), hold: { kind: 'failing', wait: 'Waiting for Worker: it cannot start.' } }, 2);
for (const kind of ['failing', 'cap', '']) {
  const p = cls(draw(seat(kind ? { hold: { kind, wait: 'Held.' } } : {})), 'scale-status')[0];
  console.log(p.props.class + ' ' + p.props['aria-live']);
}
S.scale.roles = [{ name: 'worker', waiting: 1 }];
console.log(text(cls(draw(seat({ copies: busy(10) })), 'scale-status')[0]));
`
	want := strings.Join([]string{
		"None runs now. One starts when work comes.",
		"One is starting for the task that waits.",
		"All 10 are busy, and 1 task waits.",
		"All 10 are busy, and 2 tasks wait.",
		"All 3 are busy. No task waits.",
		"One more is starting for the task that waits.",
		"One more is starting for the 2 tasks that wait.",
		"The one Worker is busy. No task waits.",
		"3 busy, 1 idle. No task waits.",
		"3 busy, 1 idle. 2 tasks wait.",
		"Fixed by the Lead: more work is coming.",
		"The one Worker is busy. No task waits.",
		"Scaling is switched off for the team, so it stays at Lowest (1). The Scaling switch is in Settings, Members, under Scaling. 2 tasks wait for a free Worker.",
		"All 10 are busy, and 1 task waits.",
		"New tasks wait for the Reviewer.",
		"2 new tasks wait in line.",
		"Reviewer is behind.",
		"Waiting for Worker: it cannot start.",
		"scale-status bad polite",
		"scale-status polite",
		"scale-status polite",
		"All 10 are busy, and 1 task waits.",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Both rows stand; the one not chosen is dimmed and a change in it chooses
// it. A change is sent a moment after the last one.
func TestAChangeInTheDimmedRowChoosesItAndSavesItself(t *testing.T) {
	js := copiesJS(t) + `
const m = seat({ highest: 4, copies: [copy(1), copy(2)] });
const state = () => cls(draw(m), 'pick').map((r) => cls(r, 'radio')[0].props['aria-checked'] + ' ' + cls(r, 'range')[0].props.class + ' ' + all(r, (n) => n.tag === 'input').map((i) => i.props.value + (i.props.disabled ? '!' : '')).join('-')).join(' | ');
const press = (label) => all(draw(m), (n) => n.props['aria-label'] === label)[0].props.onclick();
const type = (k, v) => byId(draw(m), 'sc-size-' + k + '-worker').props.oninput({ target: { value: v } });
(async () => {
  console.log(state());
  press('One more: Fixed number of copies of Worker'); press('One more: Fixed number of copies of Worker');
  console.log(state() + ' sent ' + calls.length + ' waiting ' + Object.keys(later));
  await run(); console.log(calls.pop());
  type('lo', '2'); console.log(state());
  await run(); console.log(calls.pop());
  byId(draw(m), 'sc-size-fixed-worker').props.onclick(); await run(); console.log(calls.pop());
})();
`
	want := strings.Join([]string{
		"true range 1-4 | false range unused 2",
		"false range unused 1-4 | true range 4 sent 0 waiting scale-worker",
		`PUT /api/f/team/roles/worker/scale {"lowest":1,"highest":4,"pin":4,"anyway":false}`,
		"true range 2-4 | false range unused 2",
		`PUT /api/f/team/roles/worker/scale {"lowest":2,"highest":4,"pin":null,"anyway":false}`,
		`PUT /api/f/team/roles/worker/scale {"lowest":1,"highest":4,"pin":2,"anyway":false}`,
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTheCopiesWindowKeepsItsQuestionAndItsErrors(t *testing.T) {
	js := copiesJS(t) + `
const m = seat({ highest: 4 });
const type = (k, v) => byId(draw(m), 'sc-size-' + k + '-worker').props.oninput({ target: { value: v } });
const said = (c) => cls(draw(m), c).map(text).join(' + ');
const btn = (label) => all(draw(m), (n) => n.props['aria-label'] === label)[0];
(async () => {
  // Wrong input: answered beside its field, and not sent.
  type('hi', '0'); await run();
  const row = cls(draw(m), 'pick')[0];
  console.log(said('scale-err') + ' | ' + text(row).includes('Highest must be at least 1.') + ' ' + byId(row, 'sc-size-hi-worker').props['aria-invalid'] + ' | ' + said('scale-wait') + ' | ' + calls.length);
  // The row not chosen keeps quiet about it.
  byId(draw(m), 'sc-size-fixed-worker').props.onclick();
  console.log('[' + said('scale-err') + '] ' + byId(draw(m), 'sc-size-hi-worker').props['aria-invalid']);
  delete S.scaleDraft.worker; calls.length = 0; for (const k in later) delete later[k];
  // Past Highest the server asks; Yes sends it with anyway, No takes it back.
  answers.push({ confirm: '9 is past Highest (4). Fix it anyway?' });
  type('n', '9'); await run();
  console.log(all(draw(m), (n) => n.props.role === 'alert').map(text).join());
  await btn('Yes, fix it past Highest').props.onclick(); console.log(calls.pop());
  answers.push({ confirm: 'Past Highest?' });
  type('n', '9'); await run();
  btn('No, keep it as it is').props.onclick();
  console.log(!!btn('Yes, fix it past Highest') + ' ' + all(draw(m), (n) => n.tag === 'input').pop().props.value);
  // A refusal stands in the window with Take it back.
  answers.push({ error: 'The Lead is busy with it.' });
  type('n', '3'); await run();
  console.log(said('scale-err'));
  btn('Take the change back').props.onclick(); console.log('[' + said('scale-err') + ']');
  // The team cap, and a number outside the range.
  S.fac.teamCap = 4;
  console.log(text(draw(m)).includes('The team cap allows at most 3 here, so Highest 4 is never reached.'));
  type('n', '7'); console.log(said('scale-err'));
  delete S.scaleDraft.worker; S.fac.teamCap = 0;
  console.log(text(cls(draw(seat({ highest: 4, pin: { n: 9, by: 'owner' } })), 'scale-status')[0]));
  console.log(text(cls(draw(seat({ pin: { n: 0, by: 'owner' } })), 'scale-status')[0]));
})();
`
	want := strings.Join([]string{
		"Highest must be at least 1. | true true | Not saved: it is sent once the field above is right. | 0",
		"[] null",
		"9 is past Highest (4). Fix it anyway?YesNo",
		`PUT /api/f/team/roles/worker/scale {"lowest":1,"highest":4,"pin":9,"anyway":true}`,
		"false 1",
		"The Lead is busy with it.",
		"[]",
		"true",
		"The team cap is 4 copies, the Lead included, so at most 3 here. Raise the team cap in Settings, Members, under Scaling.",
		"Fixed at 9 by you, which is above Highest (4). A number you fix can go past the range; the Lead's cannot.",
		"Off: fixed at 0 copies by you. No work goes to this seat.",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The focus ring goes round the joined number box, not the number alone,
// where it would cover the box's border and the steps beside it.
func TestTheCopiesWindowRingsTheWholeNumberBox(t *testing.T) {
	src, err := os.ReadFile("page.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		".scale-ctl .num-field>input:focus-visible{outline:none}",
		".scale-ctl .num-field:has(input:focus-visible){outline:2px solid var(--accent);outline-offset:1px}",
		".scale-ctl .num-field>.num-step:focus-visible{outline-offset:-2px}",
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

// Remove this seat stays where it was offered, under the two choices.
func TestTheCopiesWindowKeepsRemoveThisSeat(t *testing.T) {
	js := memberLineJS(t) + `
const has = () => all(wins()[0], (n) => n.tag === 'button' && text(n) === 'Remove this seat').length;
click('ms-builder'); console.log(has() + ' ' + wins()[0].props.class);
BUILDER.removable = false; console.log(has());
`
	want := "1 mwin right copies-win\n0"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
