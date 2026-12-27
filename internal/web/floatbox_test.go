package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"rigroll/internal/testhub"
)

// The floating message box (T-430).

// The box comes first and one small line under it holds what is under way and
// what is left of the limit. The chat alone has no small line.
func TestTheSmallLineStandsUnderTheBox(t *testing.T) {
	want(t, barJS(t, "footBar", "toEndButton", "chatAlone", "curOpenId")+`
const underRow = () => h('i', { id: 'under' }), weekRow = () => h('i', { id: 'week' }), lead = () => 'lead';
const chatBox = () => h('i', { id: 'say' }), tellBox = () => h('i', { id: 'tell' });
let S;
for (const [mode, alone] of [['chat', false], ['chat', true], ['board', false]]) {
  S = { mode, m: 'lead', open: {}, chatAlone: alone };
  console.log(footBar({}, { name: 'lead', lead: true }).kids.map((k) => k.props.id + (k.props.class === 'barfacts' ? '(' + k.kids.map((c) => c.props.id) + ')' : '')).join(' '));
}
`,
		"to-end say barfacts(under,week)",
		"to-end say",
		"tell barfacts(under,week)")
}

// Only the day the week starts over is in its own part, which a narrow line
// leaves out; a warning is beside it, not in it.
func TestOnlyTheDayMayGoFromANarrowLine(t *testing.T) {
	want(t, weekJS(t)+`
const r = row({}, claude(lim('5-hour', 90), lim('Weekly', 74)));
console.log(all(r, (n) => n.props.class === 'again').map((n) => text(n).split(day).join('DAY')).join('|'));
`, ", full again on DAY")
}

// A box that grows leaves a reader further up where they are, also when
// measuring it for a moment made the thread taller.
func TestAGrowingBoxLeavesAReaderFurtherUp(t *testing.T) {
	src := pageScript(t)
	want(t, fn(t, src, "growTo")+fn(t, src, "pg")+fn(t, src, "tallBox")+fn(t, src, "fitBox")+`
const GROW_BOXES = { say: 'feed' }, chatScroll = (x) => x, window = { innerHeight: 1000 };
const thread = { scrollHeight: 2000, clientHeight: 400, scrollTop: 1550 };
const style = {};
const box = { id: 'say', value: 'a\nb\nc\nd\ne', clientWidth: 600, style: new Proxy(style, { set(o, k, v) {
  o[k] = v; if (k === 'height') { thread.clientHeight = v === 'auto' ? 480 : 400; thread.scrollTop = Math.min(thread.scrollTop, thread.scrollHeight - thread.clientHeight); }
  return true; } }), get scrollHeight() { return 120; } };
const document = { documentElement: {}, getElementById: () => thread };
function getComputedStyle() { return { lineHeight: '20px', paddingTop: '10px', paddingBottom: '10px' }; }
fitBox(box); console.log(thread.scrollTop);
`, "1550")
}

// The box to the Lead starts as one line with its buttons beside the text. Text
// that needs a second line gets the whole width, and keeps it until the box is
// empty, also when the wider line would fit it in one again.
func TestALongTextToTheLeadGetsTheWholeWidth(t *testing.T) {
	want(t, fn(t, pageScript(t), "tallBox")+`
const names = new Set(['cbox']);
const cbox = { classList: { remove: (n) => names.delete(n), toggle: (n, on) => on ? names.add(n) : names.delete(n) } };
const getComputedStyle = () => ({ lineHeight: '20px', paddingTop: '0px', paddingBottom: '11px' });
const box = { id: 'tell', value: '', style: {}, closest: () => cbox,
  get scrollHeight() { return 11 + 20 * Math.ceil(this.value.length / (names.has('tall') ? 70 : 40)); } };
for (const n of [0, 30, 50, 60, 30, 0, 30]) { box.value = 'x'.repeat(n); tallBox(box); console.log(n + ' ' + [...names].join(' ')); }
box.id = 'say'; box.value = 'x'.repeat(90); tallBox(box); console.log('say ' + [...names].join(' '));
`, "0 cbox", "30 cbox", "50 cbox tall", "60 cbox tall", "30 cbox tall", "0 cbox", "30 cbox", "say cbox")
}

// In a real browser, at the desktop width and where the page flows: a box of
// eight lines with a file, Steer and Stop keeps the last words above it, a chat
// read at its end stays there and one read further up does not move; there is
// no line across the view, and the Board ends above the box. Set up as
// checkLayout.
func TestTheFloatingBoxInABrowser(t *testing.T) {
	if _, err := exec.LookPath(testhub.Command); err != nil {
		t.Skipf("skipped: %s is not installed, so the page was not drawn in a browser", testhub.Command)
	}
	e := testHubTeam(t)
	dir := t.TempDir()
	config := filepath.Join(dir, "browser.json")
	if err := testhub.WriteConfig(config, dir, []string{e.origin()}); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "floatbox-run.js")
	if err := os.WriteFile(script, fmt.Appendf(nil, "async page => (%s)(page, %q)", floatBoxRun, e.origin()), 0o644); err != nil {
		t.Fatal(err)
	}
	tmp, err := os.MkdirTemp("/tmp", "floatbox")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	session := fmt.Sprintf("floatbox-%d", os.Getpid())
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	browser := func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, testhub.Command, append([]string{"-s=" + session, "--raw"}, args...)...)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "TMPDIR="+tmp)
		out, err := cmd.CombinedOutput()
		if err != nil {
			err = fmt.Errorf("%s %s: %w\n%s", testhub.Command, args[0], err, out)
		}
		return out, err
	}
	t.Cleanup(func() { browser(context.Background(), "close") })
	opened := make(chan error, 1)
	go func() {
		_, err := browser(ctx, "open", "--config="+config)
		opened <- err
	}()
	seeded := testhub.Seed(e.origin(), testhub.LongTask)
	if err := errors.Join(<-opened, seeded); err != nil {
		t.Fatal(err)
	}
	out, err := browser(ctx, "run-code", "--filename="+script)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	if err := json.Unmarshal(out, &seen); err != nil || seen == nil {
		t.Fatalf("the check did not run: %v\n%s", err, out)
	}
	for _, s := range seen {
		t.Error(s)
	}
}

// floatBoxRun answers a line for each thing that was not as it should be.
const floatBoxRun = `async (page, url) => {
  const wrong = [];
  const frame = () => page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
  const lines = (n) => Array.from({ length: n }, (_, i) => 'typed line ' + i).join('\n');
  const home = url + '/f/test-team';
  for (const width of [1440, 800]) {
    const at = width + ' px: ';
    await page.setViewportSize({ width, height: 800 });
    await page.goto(home + '?m=lead&view=chat');
    await page.locator('.chat-id').waitFor();
    await page.evaluate(() => { S.feeds[S.m] = Array.from({ length: 60 }, (_, i) => ({ k: 'said', text: 'Line ' + i + ' of a long answer.' })); render(); });
    await frame();
    const where = () => page.evaluate(() => {
      const el = chatScroll(chatText()), box = document.querySelector('.footbar .cbox').getBoundingClientRect();
      const last = document.querySelector('#feed > :first-child').lastElementChild.getBoundingClientRect();
      return { top: el.scrollTop, left: el.scrollHeight - el.scrollTop - el.clientHeight, under: last.bottom - box.top, high: box.height };
    });
    // The member works, so Steer and Stop show, and a file waits.
    const full = () => page.evaluate(() => {
      S.fac.members.find((m) => m.name === S.m).status = 'working';
      S.atts[S.m] = [{ path: '/tmp/notes.txt', name: 'notes.txt', n: 1 }];
      render();
    });
    await page.evaluate(() => { const el = chatScroll(chatText()); el.scrollTop = el.scrollHeight; });
    await frame();
    const one = await where();
    for (const [what, step] of [['eight lines', () => page.locator('#say').fill(lines(8))], ['a file, Steer and Stop', full]]) {
      await step();
      await frame();
      const w = await where();
      if (w.left > 4) wrong.push(at + 'with ' + what + ' the chat left its end by ' + w.left);
      if (w.under > 0) wrong.push(at + 'with ' + what + ' the last words are ' + w.under + ' px under the box');
    }
    if ((await where()).high < one.high + 100) wrong.push(at + 'the box did not grow');
    // Read further up: a box that grows and new text leave it where it is.
    await page.evaluate(() => { const el = chatScroll(chatText()); el.scrollTop = el.scrollHeight - el.clientHeight - 100; });
    await frame();
    const up = await where();
    await page.locator('#say').fill(lines(9));
    await frame();
    if (Math.abs((await where()).top - up.top) > 1) wrong.push(at + 'typing moved what was read, from ' + up.top + ' to ' + (await where()).top);
    await page.evaluate(() => { S.feeds[S.m].push({ k: 'said', text: 'One more.' }); render(); });
    await frame();
    if (Math.abs((await where()).top - up.top) > 1) wrong.push(at + 'new text moved what was read, from ' + up.top + ' to ' + (await where()).top);
    await page.locator('#say').fill('');
  }
  // No line across the view, and Board and Analytics end above the box.
  await page.setViewportSize({ width: 1440, height: 800 });
  for (const view of ['chat', 'board', 'analytics']) {
    await page.goto(home + '?m=lead&view=' + view);
    await page.locator('.footbar .cbox').waitFor();
    await frame();
    const seen = await page.evaluate(() => {
      const bar = document.querySelector('.footbar'), box = bar.querySelector('.cbox'), body = document.querySelector('.fbody');
      return { line: getComputedStyle(bar).borderTopWidth, gap: box.getBoundingClientRect().top - body.getBoundingClientRect().bottom,
        fill: getComputedStyle(box).backgroundColor, page: getComputedStyle(bar).backgroundColor };
    });
    if (seen.line !== '0px') wrong.push(view + ': a line ' + seen.line + ' across the view');
    if (seen.fill === seen.page) wrong.push(view + ': the box is the colour of the page');
    if (view === 'chat' ? Math.abs(seen.gap) > 1 : seen.gap < 7) wrong.push(view + ': ' + seen.gap + ' px between the view and the box');
  }
  return wrong;
}`
