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

// The arrow back to the newest (T-422).

// stubs for a page of one conversation: the feed, the button and the window.
const toEndJS = `
let innerWidth = 1440, calm = false, now = 0, frames = [];
const performance = { now: () => now }, requestAnimationFrame = (f) => frames.push(f), stillness = () => calm;
const S = { mode: 'chat' };
const box = (id) => ({ id, scrollHeight: 2000, scrollTop: 1100, clientHeight: 900, focus() { document.activeElement = this; } });
const feed = box('feed'), page = box('page'), b = { hidden: true };
const els = { feed, 'to-end': b };
const document = { activeElement: null, scrollingElement: page, getElementById: (id) => els[id] || null };
const frame = (ms) => { now += ms; frames.splice(0).forEach((f) => f()); };
`

func toEndFuncs(t *testing.T) string {
	t.Helper()
	return barJS(t, "nearEnd", "pageFlows", "chatText", "chatScroll", "toEndSync", "goToEnd", "glideStop") + toEndJS
}

// The arrow shows from the distance at which the page stops following, 80 px;
// where the page flows it is the page that counts, but not beside the Board.
func TestTheArrowShowsWhereThePageStopsFollowing(t *testing.T) {
	want(t, toEndFuncs(t)+`
const see = () => { toEndSync(); console.log(b.hidden ? 'none' : 'arrow'); };
see(); feed.scrollTop = 1021; see(); feed.scrollTop = 1020; see();
innerWidth = 800; see(); S.mode = 'board'; see(); S.mode = 'tasks'; page.scrollTop = 0; feed.scrollTop = 1100; see();
// The story of a task beside the Board, with no copy at work.
S.mode = 'board'; delete els.feed; els['panel-story'] = box('story'); els['panel-story'].scrollTop = 0; see(); delete els['panel-story'];
// No conversation on screen, no arrow.
see();
// Hidden while it has the keyboard, it hands it to the conversation.
els.feed = feed; innerWidth = 1440; document.activeElement = b; see(); console.log(document.activeElement.id);
`, "none", "none", "arrow", "none", "arrow", "arrow", "arrow", "none", "none", "feed")
}

// A press reaches the end also when text arrives on the way, and leaves the
// focus on the conversation. With reduced motion it is there at once; a wheel
// or a finger takes over.
func TestAPressGoesToTheEndAlsoAsItGrows(t *testing.T) {
	want(t, toEndFuncs(t)+`
const at = () => console.log(Math.round(feed.scrollTop) + ' ' + (b.hidden ? 'none' : 'arrow'));
feed.scrollTop = 100; goToEnd(); console.log(document.activeElement.id); at();
frame(100); at(); feed.scrollHeight = 2600; frame(100); at(); console.log(frames.length);
calm = true; feed.scrollTop = 100; goToEnd(); at(); console.log(frames.length);
calm = false; feed.scrollTop = 100; goToEnd(); frame(100); glideStop(); frame(100); at();
`, "feed", "100 none", "600 none", "1700 none", "0", "1700 none", "0", "900 arrow")
}

// The button has a spoken name and stands in the bar in Chat and on a task's
// page; beside the Board it stands in the panel.
func TestTheArrowHasANameAndOnePlace(t *testing.T) {
	want(t, barJS(t, "footBar", "toEndButton", "chatAlone", "curOpenId")+`
const underRow = () => null, weekRow = () => null, lead = () => 'lead', chatBox = () => null, tellBox = () => null, goToEnd = () => {};
let S;
for (const mode of ['chat', 'tasks', 'board', 'analytics']) {
  S = { mode, m: 'lead', open: {}, away: mode === 'chat' };
  const found = all(footBar({}, { name: 'lead', lead: true }), (n) => n.props.id === 'to-end');
  console.log(mode + ':' + found.map((n) => n.props['aria-label'] + ' ' + n.props.type + ' ' + n.props.hidden));
}
`, "chat:Go to the newest message button false", "tasks:Go to the newest message button true", "board:", "analytics:")
}

// The Board's panel has it above its box, over a copy's chat and over a task's
// story alike.
func TestTheBoardsPanelHasTheArrowAboveItsBox(t *testing.T) {
	want(t, boardPanelJS(t)+fn(t, pageScript(t), "toEndButton")+`
const goToEnd = () => {};
for (const id of ['T-1', 'T-5']) {
  openBoardChat(card(id));
  const [middle, at, box] = panel().kids[2].kids;
  console.log([middle.props.id, at.props.class, at.kids.map((k) => k.props.id), area(box).props.id].join(' '));
}
`, "panel-story toend-at to-end say", "chat-of-builder toend-at to-end say")
}

// On a task's page that flows, one read at its end stays there; a task just
// opened is left where it is.
func TestAFlowingTaskPageFollows(t *testing.T) {
	want(t, barJS(t, "footFollows", "nearEnd", "pageFlows", "curOpenId")+`
let innerWidth = 800; const p = { scrollHeight: 3000, scrollTop: 2100, clientHeight: 900 };
const document = { scrollingElement: p }, lead = () => 'lead';
const S = { mode: 'tasks', m: 'lead', open: { lead: 'T-1' } };
console.log(footFollows()); S.centreShown = 'T-1'; console.log(footFollows()); p.scrollTop = 0; console.log(footFollows());
`, "false", "true", "false")
}

// In a real browser, at the desktop width and where the page flows: scroll up,
// see the arrow, read on while text arrives, press it while more arrives, and
// be at the newest and followed. Set up as checkLayout.
func TestTheArrowInABrowser(t *testing.T) {
	if _, err := exec.LookPath(testhub.Command); err != nil {
		t.Skipf("skipped: %s is not installed, so the page was not drawn in a browser", testhub.Command)
	}
	e := testHubTeam(t)
	dir := t.TempDir()
	config := filepath.Join(dir, "browser.json")
	if err := testhub.WriteConfig(config, dir, []string{e.origin()}); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "toend-run.js")
	if err := os.WriteFile(script, fmt.Appendf(nil, "async page => (%s)(page, %q)", toEndRun, e.origin()), 0o644); err != nil {
		t.Fatal(err)
	}
	tmp, err := os.MkdirTemp("/tmp", "toend")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	session := fmt.Sprintf("toend-%d", os.Getpid())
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

// toEndRun answers a line for each thing that was not as it should be.
const toEndRun = `async (page, url) => {
  const wrong = [];
  const LONG = Array.from({ length: 60 }, (_, i) => ({ k: 'said', text: 'Line ' + i + ' of a long answer.' }));
  for (const [width, view, motion] of [[1440, 'chat', 'no-preference'], [800, 'chat', 'reduce'], [1440, 'board', 'no-preference'], [1440, 'story', 'no-preference'], [800, 'tasks', 'no-preference']]) {
    const at = view + ' at ' + width + ' px: ';
    await page.emulateMedia({ reducedMotion: motion });
    await page.setViewportSize({ width, height: 800 });
    const home = url + '/f/test-team';
    const panel = view === 'board' || view === 'story';
    await page.goto(home + (panel ? '?view=board' : '?m=lead&view=chat'));
    if (panel) {
      // The Board's panel: a card with a copy at work has its chat, any other the task's story.
      await page.locator('#board [data-card]').first().waitFor();
      await page.evaluate((view) => openBoardChat(S.board.tasks.find((t) => !atWork(t.id) === (view === 'story'))), view);
      await page.locator(view === 'story' ? '#panel-story .tl' : '#board-panel #feed').waitFor();
    } else await page.locator('.chat-id').waitFor();
    if (view === 'tasks') {
      // The long seed task, which is the one with the most to read.
      await page.evaluate(() => openItem(lead(), 'T-1'));
      await page.locator('#item-title').waitFor();
    } else if (view === 'story') await page.evaluate(() => {
      S.items[S.boardOpen].blocks.push({ who: 'you', text: 'A long word from the owner.' + '\\n\\nOne more line.'.repeat(60) });
      render();
    });
    else await page.evaluate((long) => { S.feeds[S.m] = long; render(); }, LONG);
    const button = page.getByRole('button', { name: 'Go to the newest message' });
    const state = () => page.evaluate(() => {
      const text = chatText(), el = chatScroll(text), b = document.getElementById('to-end');
      return { left: el.scrollHeight - el.scrollTop - el.clientHeight, top: el.scrollTop, shows: !!b && !b.hidden, focus: document.activeElement === text };
    });
    const frame = () => page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
    // Text arrives: a member writing, on a task's page a taller last line, and
    // in a story words that grow, or a new one, which the story goes to (T-414).
    const more = (added) => page.evaluate(([view, added]) => {
      const grown = '\n\nA new paragraph.'.repeat(5);
      if (view === 'tasks') { const a = document.querySelector('#centre-scroll article'); a.style.paddingBottom = (parseFloat(a.style.paddingBottom || 0) + 300) + 'px'; }
      else if (view === 'story') { const blocks = S.items[S.boardOpen].blocks; if (added) blocks.push({ who: 'you', text: grown }); else blocks[blocks.length - 1].text += grown; }
      else {
        const key = S.m + '\u0000' + (view === 'board' ? panelCopy(members().find((m) => m.name === S.m), S.boardOpen).name : '');
        S.partial[key] = (S.partial[key] || '') + grown;
      }
      render();
    }, [view, added]);
    await frame();
    await page.evaluate(() => { const el = chatScroll(chatText()); el.scrollTop = el.scrollHeight; });
    await frame();
    if ((await state()).shows) wrong.push(at + 'the arrow shows at the end');
    await page.evaluate(() => { const el = chatScroll(chatText()); el.scrollTop = el.scrollHeight - el.clientHeight - 400; });
    await frame();
    const up = await state();
    if (!up.shows) wrong.push(at + 'no arrow after scrolling up');
    await more();
    await frame();
    const read = await state();
    if (Math.abs(read.top - up.top) > 1 || !read.shows) wrong.push(at + 'new text moved what was read, from ' + up.top + ' to ' + read.top);
    // The arrow stands clear of the box and Send, and on top where it is.
    const covered = await page.evaluate(() => {
      const b = document.getElementById('to-end'), r = b.getBoundingClientRect();
      const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
      if (!b.contains(top)) return 'it is under ' + (top && top.outerHTML.slice(0, 80));
      const hit = [...document.querySelectorAll('textarea, .cbox button')].find((x) => { const q = x.getBoundingClientRect(); return q.width && q.left < r.right && q.right > r.left && q.top < r.bottom && q.bottom > r.top; });
      return hit ? 'it covers ' + hit.outerHTML.slice(0, 80) : '';
    });
    if (covered) wrong.push(at + covered);
    if (!(await state()).shows) continue;
    // Enter for the desktop widths, a click for the others.
    if (width === 1440) { await button.focus(); await page.keyboard.press('Enter'); } else await button.click();
    await more(true);
    await page.waitForTimeout(400);
    let end = await state();
    if (end.left >= 80 || end.shows) wrong.push(at + 'a press left ' + end.left + ' px, arrow ' + end.shows);
    if (!end.focus) wrong.push(at + 'the focus is not on the conversation');
    await more(true);
    await frame();
    end = await state();
    if (end.left >= 80 || end.shows) wrong.push(at + 'the next text was not followed: ' + end.left + ' px left, arrow ' + end.shows);
  }
  return wrong;
}`
