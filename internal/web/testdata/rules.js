// Draws every view and window of the test hub's page at one width and applies
// five layout rules that know nothing about any one fault, and a sixth in a low
// window. browser_check_test.go
// runs it with `playwright-cli run-code`.
async (page, { url, team, long, width, part }) => {
  const faults = [], missing = [];
  // The browser's process: the test kills it, which is quicker than closing it.
  const cdp = await page.context().browser().newBrowserCDPSession();
  const browser = (await cdp.send('SystemInfo.getProcessInfo')).processInfo.find((p) => p.type === 'browser').id;
  // busy is the number of requests on their way, so a view counts as drawn
  // only when its data is in.
  await page.addInitScript(() => {
    const send = window.fetch;
    window.busy = 0;
    window.fetch = (...a) => { window.busy++; return send(...a).finally(() => window.busy--); };
  });
  page.setDefaultTimeout(8000);
  await page.setViewportSize({ width, height: 680 });

  const settle = () => page.evaluate(async () => {
    const frame = () => new Promise((done) => requestAnimationFrame(done));
    do { await document.fonts.ready; await frame(); await frame(); } while (window.busy);
  });

  const rules = (win) => page.evaluate(([win, lowWindow]) => {
    const out = [];
    const shown = (e) => e.getClientRects().length > 0;
    const own = (e) => e.tagName.toLowerCase() + (e.id ? '#' + e.id : typeof e.className === 'string' && e.className.trim() ? '.' + e.className.trim().split(/\s+/)[0] : '');
    // An element with no id or class is named with what holds it, so an
    // exception for it does not hide every other one.
    const name = (e) => own(e) + (/^(div|span|header|section|p|ul|li|h\d)$/.test(own(e)) ? ' in ' + name(e.parentElement) : '');
    const words = (e) => (e.innerText || '').trim().replace(/\s+/g, ' ').slice(0, 60);

    // 1. Nothing scrolls sideways, except what is meant to: the board's row
    // of lanes, the folded bar where it lies along the top, code blocks, a
    // message's table and a chart.
    for (const e of document.querySelectorAll('html, body, body *')) {
      const x = getComputedStyle(e).overflowX;
      if (e !== document.documentElement && e !== document.body && x !== 'auto' && x !== 'scroll') continue;
      if (!shown(e) || e.scrollWidth - e.clientWidth <= 2 || e.matches('#board, .folded .side-tree, pre, .mdtable, .an-chart')) continue;
      const edge = e.getBoundingClientRect().right;
      const out1 = [...e.querySelectorAll('*')].filter((c) => shown(c) && c.getBoundingClientRect().right > edge + 2).pop();
      out.push({ rule: 'scrolls sideways', element: name(e), detail: (e.scrollWidth - e.clientWidth) + ' px' + (out1 ? ', by ' + name(out1) + ' "' + words(out1) + '"' : '') });
    }

    // 2. Nothing is drawn over an open window, the topmost one that matches.
    const d = win && [...document.querySelectorAll(win)].filter(shown).pop();
    if (d) {
      // The page behind a window is inert: not hit, though it may be painted on top.
      const inert = [...document.querySelectorAll('[inert]')];
      inert.forEach((e) => e.removeAttribute('inert'));
      // Only the part of the window that shows: one that opens inside a
      // scrolling page goes on below its edge.
      let { left, top, right, bottom } = d.getBoundingClientRect();
      for (let p = d.parentElement; p; p = p.parentElement) {
        if (getComputedStyle(p).overflowY === 'visible') continue;
        const c = p.getBoundingClientRect();
        left = Math.max(left, c.left); top = Math.max(top, c.top); right = Math.min(right, c.right); bottom = Math.min(bottom, c.bottom);
      }
      const over = new Map();
      for (let i = 1; i < 30; i++) for (let j = 1; j < 30; j++) {
        const e = document.elementFromPoint(left + (right - left) * i / 30, top + (bottom - top) * j / 30);
        if (e && !d.contains(e) && !e.closest('.toast')) over.set(own(e) + (e.parentElement ? ' in ' + name(e.parentElement) : ''), words(e));
      }
      inert.forEach((e) => e.setAttribute('inert', ''));
      for (const [element, text] of [...over].slice(0, 3)) out.push({ rule: 'is drawn over the window', element, detail: '"' + text + '"' });
    }

    // 3. The headings of the Board's lanes are equally high.
    const heads = [...document.querySelectorAll('#board .blane > header')].filter(shown)
      .map((h) => [h.getBoundingClientRect().height, h.parentElement.getAttribute('aria-label')]);
    const low = Math.min(...heads.map((h) => h[0]));
    for (const [px, lane] of heads) if (px - low > 2) out.push({ rule: 'is a taller heading', element: 'heading "' + lane + '"', detail: Math.round(px) + ' px, others ' + Math.round(low) });

    // 4. A message box stays inside what holds it, the Board's panel or the bar.
    for (const e of [...document.querySelectorAll('#board-panel .cbox, .footbar .cbox')].filter(shown)) {
      const holder = e.closest('#board-panel, .footbar');
      const c = e.getBoundingClientRect(), p = holder.getBoundingClientRect();
      const px = Math.max(c.bottom - p.bottom, p.top - c.top, c.right - p.right, p.left - c.left);
      if (px > 1) out.push({ rule: 'runs past what holds it', element: 'message box in ' + own(holder), detail: Math.round(px) + ' px' });
    }

    // Text of more than one line has the whole width of the box in the bar.
    for (const e of [...document.querySelectorAll('.footbar .cbox textarea')].filter(shown)) {
      const lines = e.value ? e.scrollHeight / parseFloat(getComputedStyle(e).lineHeight) : 0;
      const px = e.closest('.cbox').getBoundingClientRect().width - e.getBoundingClientRect().width;
      if (lines > 2 && px > 4) out.push({ rule: 'is squeezed by its buttons', element: 'message box', detail: Math.round(px) + ' px narrower' });
    }

    // 5. The bar under a team's page is one column, centred and at most 720
    // wide: the small line under the box has the box's edges, and in a chat so
    // does the conversation above it.
    const k = +getComputedStyle(document.documentElement).zoom || 1;
    for (const bar of [...document.querySelectorAll('.footbar')].filter(shown)) {
      const box = bar.querySelector('.cbox');
      if (!box) continue;
      const c = box.getBoundingClientRect(), p = bar.getBoundingClientRect();
      const wide = Math.round(c.width / k), left = Math.round((c.left - p.left) / k), right = Math.round((p.right - c.right) / k);
      if (wide > 721 || Math.abs(left - right) > 1) out.push({ rule: 'is not a centred column', element: 'message box', detail: wide + ' wide, ' + left + ' px left of it, ' + right + ' right' });
      const others = [...bar.querySelectorAll('.barfacts')];
      if (S.mode === 'chat') others.push(document.querySelector('#feed > :first-child'));
      for (const e of others) {
        if (!e) { out.push({ rule: 'is missing', element: 'the conversation', detail: 'no row in #feed' }); continue; }
        if (!shown(e)) continue;
        const r = e.getBoundingClientRect();
        const px = Math.max(Math.abs(r.left - c.left), Math.abs(r.right - c.right));
        if (px > 1) out.push({ rule: 'does not line up with the message box', element: e.closest('#feed') ? 'the conversation' : own(e), detail: Math.round(px) + ' px off' });
      }
    }

    // 6. In a low window (part low) the page does not scroll, the bottom bar
    // is on the screen above the notices, what stands above the bar ends there,
    // and the bar at the left is no higher than the window.
    if (lowWindow) {
      const off = (element, px) => { if (px > 1) out.push({ rule: 'runs off a low window', element, detail: Math.round(px) + ' px' }); };
      const rect = (q) => { const e = [...document.querySelectorAll(q)].find(shown); return e && e.getBoundingClientRect(); };
      const page_ = document.scrollingElement, strip = rect('.notices');
      off('html', page_.scrollHeight - page_.clientHeight);
      off('footer.footbar', rect('.footbar').bottom - (strip ? strip.top : innerHeight));
      for (const q of ['#board', '#board-panel', '#feed', '#centre-scroll']) if (rect(q)) off(q, rect(q).bottom - rect('.fbody').bottom);
      if (rect('#board-panel')) off('Send in the panel', rect('#board-panel .cbox .gbtn.ink').bottom - rect('#board-panel').bottom);
      const side = document.querySelector('.side');
      if (innerWidth > 900) off('nav.side', Math.max(side.scrollHeight - side.clientHeight, rect('.side').bottom - innerHeight));
    }
    return out;
  }, [win, part === 'low']);

  // show opens one view or window, waits until it is there, and applies the rules.
  const show = async (view, open, see, win) => {
    try {
      await open();
      await page.locator(see).first().waitFor();
      await settle();
    } catch (e) {
      missing.push(view + ': ' + see + ' did not appear (' + e.message.split('\n')[0] + ')');
      return;
    }
    for (const f of await rules(win)) faults.push({ view, ...f });
  };
  const home = url + '/f/' + team;
  // go opens an address inside the page, as its own links do: a new load for
  // each view would take most of the test's time.
  const go = (address) => () => page.evaluate((a) => { history.pushState(null, '', a); readAddress(); enter(); }, address);
  const run = (code, arg) => () => page.evaluate(code, arg);

  await page.goto(url + '/f/' + team + '?view=board');
  await page.locator('#board .blane').first().waitFor();
  await settle();
  const ids = await page.evaluate(async ([team, long]) => {
    const tasks = (await api('GET', '/api/f/' + team + '/board')).tasks;
    const of = (match) => (tasks.find(match) || {}).id;
    return { long: of((t) => t.title === long), waiting: of((t) => t.lane === 'owner' && t.title !== long), done: of((t) => t.lane === 'done'), build: of((t) => t.lane === 'build') };
  }, [team, long]);

  // Every view and window there is to draw, and how each is opened: a change
  // to the page's views, bars or windows is followed here, in one of the five
  // parts.
  // shut closes every window, so the next one opens on a plain page.
  const shut = () => page.evaluate(() => {
    Object.assign(S, { modal: null, settings: null, tag: null, linkPop: null, you: false, barOver: false, cell: '', moreOpen: false, boardAsk: null, boardOpen: '', sk: null, rm: null, cw: null, jump: '' });
    render();
  });
  const window_ = async (view, open, win, see = win) => { await show(view, open, see, win); await shut(); await settle(); };
  // factories puts made-up factories in the bar, and own gives back the real ones.
  const factories = (n) => run((n) => {
    window.realHub = window.realHub || loadHub; loadHub = async () => {};
    const f = S.hub.factories[0], more = [...Array(Math.max(0, n)).keys()].map((i) => ({ ...f, id: 'more-' + i, name: 'More ' + i }));
    S.hub = { ...S.hub, factories: n < 0 ? [] : [f, ...more], links: n > 0 ? [{ id: 'l1', from: f.id, to: 'more-0', prompt: 'Build it', ask: true }] : [] };
    if (n < 0) { S.view = 'home'; S.fid = ''; }
    render();
  }, n);
  const own = () => page.evaluate(async () => { loadHub = window.realHub; await loadHub(); });
  // tall says what is wrong with the frame: over 900px the bar runs from the
  // top of the window to its bottom, with its logo in the header's row, and the
  // page starts where it ends, or under it when it lies over the page; in a
  // narrower window the folded bar lies along the top.
  const frame = async (view) => {
    for (const o of await page.evaluate(() => {
      const box = (s) => document.querySelector(s).getBoundingClientRect(), out = [];
      const side = box('.side'), logo = box('#app-logo'), hd = box('.hd'), over = !!document.querySelector('.side.over'), tree = box('.side-tree');
      if (innerWidth <= 900 && !over) { if (hd.top < side.bottom - 1) out.push('the header is not under the folded bar'); return out; }
      if (Math.abs(side.top) > 1 || Math.abs(side.bottom - innerHeight) > 1) out.push('the bar does not run from top to bottom');
      if (!over && !document.querySelector('.you-pane') && Math.abs(hd.left - side.right) > 2) out.push('the header does not start at the bar');
      if (innerWidth > 900 && Math.abs((logo.top + logo.bottom) / 2 - (hd.top + hd.bottom) / 2) > 2) out.push('the logo is not in the header’s row');
      const on = document.querySelector('.side-tree [aria-current="page"]'), r = on && on.getBoundingClientRect();
      if (r && (r.top < tree.top - 1 || r.bottom > tree.bottom + 1)) out.push('the open line is out of sight');
      return out;
    })) missing.push(view + ': ' + o);
  };
  if (part === 'pages') {
    await show('No team', factories(-1), '.start h1');
    await own();
    await show('The page without an address', go(url + '/'), '.chat-id');
    await show('New task', async () => { await go(home)(); await settle(); await run(() => newConversation())(); }, '#reply');
    for (const [view, id] of [['A waiting task', ids.waiting], ['A done task', ids.done], ['A task with a long word', ids.long]]) {
      await show(view, go(home + '?m=lead&open=' + id), '#item-title');
    }
    await show('Board', go(home + '?view=board'), '#board .blane');
    // The Board's header is one row in every window from 800px up, with the
    // bar open (above 1180px) or folded, searching or not. One part tries
    // the widths, so the others do not repeat it.
    const oneRow = async (words, at) => {
      await page.evaluate((w) => { S.jump = w; render(); }, words);
      await settle();
      const hd = await page.evaluate(() => Math.round(document.querySelector('.hd').getBoundingClientRect().height));
      if (hd > 64) missing.push('Board searched "' + words + '" at ' + at + ': the header is ' + hd + ' px high, more than one row');
    };
    const long = 'words that no task of this team holds anywhere';
    for (const w of width === 800 ? [800, 901, 1121, 1152, 1181, 1210, 1440, 1728, 1920] : [width]) {
      await page.setViewportSize({ width: w, height: 680 });
      for (const words of ['', 'page', long]) await oneRow(words, w);
    }
    await page.setViewportSize({ width, height: 680 });
    await show('Board with a long search', run((w) => { S.jump = w; render(); }, long), '#jump-reset');
    await shut();
    await show('Board with its folded lanes open', async () => {
      const folded = page.locator('#board .bfold');
      for (let n = await folded.count(); n > 0; n--) { await folded.first().click(); await settle(); }
    }, '#board .blane[data-lane="done"]');
    // More factories than the bar has room for: they scroll.
    await show('Board with many teams', factories(30), '#rail-more-29');
    await own();
    // Stop shows only while the member works: then the box stands under its feed.
    // The questions below take the panel's height, so the notices the views above
    // closed are brought back.
    await show("A card's chat on the Board", run((id) => {
      localStorage.setItem('rigroll.closedCards', '[]');
      openBoardChat(S.board.tasks.find((t) => t.id === id));
    }, ids.build), '#board-panel .cbox .gbtn.bad');
    const notices = await page.locator('.nlist>.notice').count(), need = width > 900 ? 3 : 1;
    if (notices < need) missing.push("A card's chat on the Board: " + notices + ' notices, not ' + need);
  } else if (part === 'chat') {
    await show('Chat with the Lead', go(home + '?m=lead&view=chat'), '.chat-id');
    await show('Chat with a copy', run(() => pickMember('builder', 'builder-2')), '.chat-id');
    await show('Chat in full screen', run(() => { setAlone(true); render(); }), '.shell.alone .chat-id');
    await page.evaluate(() => setAlone(false));
    // The bar with more copies than it has room for, folded and open. Above
    // 1180px it folds, else the open one slides over the page.
    const wide = width > 1180, slides = width > 900 && !wide;
    const fold = (shut) => page.evaluate((shut) => { if (barWide()) setPref('sideShut', shut); else S.barOver = !shut; render(); }, shut);
    for (const [view, address, see] of [['Chat', home + '?m=builder&view=chat', '.chat-id'], ['A task', home + '?m=lead&open=' + ids.waiting, '#item-title']]) {
      await go(address)();
      await page.locator(see).waitFor();
      await settle();
      for (const shut of [true, false]) {
        const name = view + (shut ? ' with the bar folded' : ' with the bar open');
        await show(name, async () => {
          await fold(shut);
          await page.evaluate(() => {
            const b = S.fac.members.find((m) => m.name === 'builder');
            b.copies = [...Array(20).keys()].map((i) => ({ ...(b.copies || [])[0], name: 'builder-' + (i + 1), displayName: 'Builder-' + (i + 1) }));
            S.copySel.builder = 'builder-20'; S.sideShown = ''; render(); // as on coming to it
          });
        }, shut ? '.side.folded [data-seat="builder-20"]' : '.side:not(.folded) [data-key$="/m/builder-20"]');
        await frame(name);
      }
      if (slides) for (const [how, close] of [['The fold button', () => page.locator('#side-fold').click()], ['Escape', () => page.keyboard.press('Escape')]]) {
        await fold(false); await settle(); await close(); await settle();
        if (await page.locator('.side.over').count()) missing.push(view + ': ' + how + ' left the bar open');
      }
      await shut();
      await show(view + ' with For you', run(() => openYou()), '#you-pane .askcard', width > 1180 ? undefined : '#you-pane');
      await frame(view + ' with For you');
      await shut();
    }
    if (slides) {
      for (const [view, address, see] of [['Board', home + '?view=board', '#board .blane'], ['Analytics', home + '?view=analytics', '.an-tbl']]) {
        await go(address)();
        await page.locator(see).first().waitFor();
        await show(view + ' with the bar open', () => fold(false), '.side.over .side-tree');
        await frame(view + ' with the bar open');
        await page.evaluate(() => { S.barOver = false; render(); });
      }
      // The header at its narrowest, beside the folded bar: with a
      // long factory name, a waiting count and the other signs, it keeps one row,
      // with a short member name and with a long one, in Chat and on a task.
      await page.setViewportSize({ width: 901, height: 680 });
      const signs = {
        name: 'A team with a very long name that goes on and on', waiting: Array(12).fill({ item: 'T-1', decision: 'D-1', question: 'A question' }),
        heldLine: 'T-12 waits: the check failed on the main branch and nothing is merged', heldItem: 'T-12',
        lateLine: '3 tasks have waited on you for over a day', busy: true, pill: '12 members are working on 9 tasks',
        scaling: { state: 'held', waiting: 4, text: 'Scaling holds 4 tasks back', hint: 'The account limit is close.' },
      };
      const held = { busy: false, teamHeld: true, heldLine: 'This team was made by a newer rig-roll. Type: rig-roll rebuild' };
      const long = 'A member with a very long name that goes on and on and on, seventy long';
      for (const [where, m, address, see, who] of [['Chat', 'lead', '?m=lead&view=chat', '.chat-id', 'Lead'], ['Chat', 'lead', '?m=lead&view=chat', '.chat-id', long], ['A task', 'builder', '?m=builder&open=' + ids.waiting, '#item-title', 'Builder'], ['A task', 'builder', '?m=builder&open=' + ids.waiting, '#item-title', long]]) {
        await go(home + address)();
        await page.locator(see).waitFor();
        await settle();
        for (const [view, more] of [['every sign', {}], ['a pause', { busy: false, pause: { at: new Date().toISOString(), by: 'you' } }], ['a held team', { pause: null, ...held }]]) {
          const out = await page.evaluate(async ({ m, who, data }) => {
            S.fac.members.find((x) => x.name === m).displayName = who;
            Object.assign(S.fac, data); render();
            await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
            const hd = document.querySelector('.hd'), b = hd.getBoundingClientRect(), out = [];
            if (b.height > 64) out.push('the header is ' + Math.round(b.height) + ' px high, more than one row');
            const items = [...hd.children].map((e) => ({ e, r: e.getBoundingClientRect() })).filter((x) => x.r.width > 1);
            const name = (x) => x.e.id || x.e.className || x.e.tagName;
            // The member's name stands in the header: whole if short, else cut.
            const crumb = [...hd.querySelectorAll('nav button, nav .here, .hd-who b')].find((c) => c.textContent === who);
            const c = crumb.getBoundingClientRect();
            if (c.width < 24 || c.right > hd.querySelector('nav, .hd-who').getBoundingClientRect().right + 1) out.push('the member’s name is not in the header');
            if (who !== data.long && crumb.scrollWidth > crumb.clientWidth + 1) out.push('the short member name is cut');
            for (const [i, x] of items.entries()) {
              if (x.r.right > b.right + 1) out.push(name(x) + ' runs past the header');
              if (x.r.top > b.top + b.height / 2 || x.r.bottom < b.top + b.height / 2) out.push(name(x) + ' is on a second row');
              // A sign squeezed to its "…" alone says nothing.
              if (x.e.matches('.hv') && x.r.width < 36) out.push(name(x) + ' has ' + Math.round(x.r.width) + ' px');
              if (getComputedStyle(x.e).overflowX === 'visible' && [...x.e.querySelectorAll('button, .here')].some((c) => c.getBoundingClientRect().right > x.r.right + 1)) out.push(name(x) + ' spills out of its box');
              for (const y of items.slice(i + 1)) {
                if (Math.min(x.r.right, y.r.right) - Math.max(x.r.left, y.r.left) > 1 && Math.min(x.r.bottom, y.r.bottom) - Math.max(x.r.top, y.r.top) > 1) out.push(name(x) + ' overlaps ' + name(y));
              }
            }
            return out;
          }, { m, who, data: { long, pause: null, teamHeld: false, ...signs, ...more } });
          for (const o of out) missing.push(where + ' at 901 with ' + view + (who === long ? ', a long member name' : '') + ': ' + o);
        }
      }
      await page.setViewportSize({ width, height: 680 });
      // A new load of the data takes the made-up signs away.
      await page.evaluate(() => loadFactory());
      await settle();
    }
    await show('Analytics, the team', go(home + '?view=analytics'), '.an-tbl');
    await show('Analytics, spend as a table', () => page.locator('.an-two').getByRole('button', { name: 'Table' }).click(), '.an-two section:first-child .an-tbl');
    await show('Analytics, one seat', go(home + '?view=analytics&seat=builder'), '#an-main');
    // The bar's column is tried once more in a chat long enough to scroll, at
    // the widths where the column is squeezed and free, the bar open and
    // folded. Headless Chrome draws no scrollbar: a clear border stands in.
    if (width === 800) {
      await go(home + '?m=lead&view=chat')();
      await page.locator('.chat-id').waitFor();
      await settle();
      await page.evaluate(() => { S.feeds[S.m] = [...Array(40).keys()].map((i) => ({ k: 'said', text: 'Line ' + i })); render(); });
      await page.addStyleTag({ content: '#feed{border-right:15px solid transparent}' });
      for (const [w, folded] of [[800], [1152], [1382], [1382, true]]) {
        await page.setViewportSize({ width: w, height: 680 });
        await page.evaluate((folded) => setPref('sideShut', folded), !!folded);
        const at = ' at ' + w + (folded ? ', the bar folded' : '');
        await show('A long chat' + at, run(() => { setAlone(false); render(); }), '.shell:not(.alone) .chat-id');
        await show('A long chat in full screen' + at, run(() => { setAlone(true); render(); }), '.shell.alone .chat-id');
      }
    }
  } else if (part === 'settings') {
    const pages = await page.evaluate(() => SET_NAV.flatMap((g) => g[1]));
    for (const [id, label] of pages) await window_('Settings, ' + label, run((id) => openSettings(id), id), '.setwin');
    await show('Settings over Tasks', async () => { await go(home + '?m=lead&open=' + ids.long)(); await page.locator('#item-title').waitFor(); await run(() => openSettings('agent'))(); }, '.setwin', '.setwin');
    await show('Settings over Chat', async () => { await go(home + '?m=lead&view=chat')(); await page.locator('.chat-id').waitFor(); await run(() => openSettings('agent'))(); }, '.setwin', '.setwin');
  } else if (part === 'low') {
    // A small laptop's window, and the lowest one the page is made for.
    const card = async () => {
      await go(home + '?view=board')();
      await page.locator('#board .blane').first().waitFor();
      await run((id) => openBoardChat(S.board.tasks.find((t) => t.id === id)), ids.build)();
      await page.locator('#board-panel .cbox').waitFor();
    };
    const views = [
      ['Board', go(home + '?view=board'), '#board .blane'],
      ['Chat with the Lead', go(home + '?m=lead&view=chat'), '.chat-id'],
      ['Chat with a copy', run(() => pickMember('builder', 'builder-2')), '.chat-id'],
      ['A waiting task', go(home + '?m=lead&open=' + ids.waiting), '#item-title'],
      ["A card's chat on the Board", card, '#board-panel .cbox'],
      ["A card's chat with long drafts", async () => {
        await card();
        await run(() => { S.drafts['p:' + S.boardOpen] = S.drafts[lead()] = 'a long draft\n'.repeat(12); render(); })();
      }, '#board-panel .cbox'],
    ];
    for (const height of [560, 480]) {
      await page.setViewportSize({ width, height });
      for (const notices of [true, false]) {
        await run(() => { localStorage.setItem('rigroll.closedCards', '[]'); render(); })();
        await settle();
        if (!notices) while (await page.locator('.nx').count()) { await page.locator('.nx').first().click(); await settle(); }
        const at = ' at ' + height + (notices ? ' with notices' : ' without notices');
        for (const [view, open, see] of views) {
          await show(view + at, open, see);
          const n = await page.locator('.nlist>.notice').count();
          if (notices !== n > 0) missing.push(view + at + ': ' + n + ' notices');
          await page.evaluate(() => { S.drafts = {}; });
          await shut();
          await settle();
        }
      }
    }
    // Lower than the page is made for, it scrolls, and a box still shows a line.
    await page.setViewportSize({ width, height: 360 });
    await views.at(-1)[1]();
    await settle();
    for (const [id, px] of await page.evaluate(() => ['tell', 'say'].map((id) => [id, document.getElementById(id).offsetHeight]))) {
      if (px < 44) faults.push({ view: 'Long drafts at 360', rule: 'is too low to show a line', element: '#' + id, detail: px + ' px' });
    }
  } else if (part === 'windows') {
    const titled = (id) => '[aria-labelledby="' + id + '"]';
    await window_('The list of keys', run(() => { S.modal = 'keys'; render(); }), titled('keys-title'));
    await window_('New team', run(() => openNewFactory()), titled('nf-title'));
    await window_('Connect a server', run(() => openConnect()), titled('sv-title'));
    await window_('Phone', run(() => openPhone()), titled('phone-title'));
    await window_('Pause', run(() => { S.modal = 'pause'; render(); }), titled('pause-title'));
    await window_('Remove the team', run(() => { openRemove({ id: S.fid, name: S.fac.name, project: S.fac.project }, ''); }), titled('rm-title'));
    await window_('Describe a new team', run(() => { openNewFactory(); nfMode('chat'); }), titled('nf-title'));
    await window_('Import a team', run(() => { openNewFactory(); nfMode('import'); }), titled('nf-title'));
    await window_('Add a member', async () => { await run(() => { openSettings('members'); openAddMember(); })(); await page.locator('#am-name').waitFor(); }, titled('am-title'));
    await window_('The menu of a member', run(() => { openSettings('members'); S.cell = 'mx-builder'; S.cellShow = true; render(); }), '.mwin');
    await window_('Add a skill', run(() => openSkill(members()[0])), titled('sk-title'));
    for (const [cell, label] of [['mm', 'Model'], ['mt', 'Thinking'], ['ms', 'Copies'], ['mfb', 'Fresh start']]) {
      await window_(label + ' of a member', run((cell) => { openSettings('members'); S.cell = cell + '-builder'; S.cellShow = true; render(); }, cell), '.mwin');
    }
    // Members' Scaling and Limits: a window of each.
    for (const [cell, label] of [['set-how', 'How scaling works'], ['set-atonce', 'Tasks started at once'], ['set-limit', 'Spend limit'], ['set-pauseat', 'Pause at account limit']]) {
      // The page is opened first: it starts at its top, and these lines are lower.
      await window_(label, async () => { await run(() => openSettings('members'))(); await settle(); await run((cell) => { S.cell = cell; S.cellShow = true; render(); }, cell)(); }, '.mwin');
    }
    await window_('The More menu', async () => {
      await run((id) => openBoardChat(S.board.tasks.find((t) => t.id === id)), ids.build)();
      await page.locator('#board-panel #more-btn').click();
    }, '#more-menu');
    await factories(3)();
    // What opens from the bar: over 900px or not, the open bar is there.
    const bar = (open) => async () => { await run(() => { if (!barWide()) S.barOver = true; else setPref('sideShut', false); S.unfold[S.fid] = true; render(); })(); await settle(); await open(); };
    await window_('The rig-roll menu', bar(() => page.locator('#app-logo').click()), '#more-menu');
    await window_("A team's menu", bar(async () => { await page.locator('#rail-more-1').hover(); await page.locator('#more-fac-more-1').click(); }), '#more-menu');
    await window_('A new link', bar(() => page.evaluate(() => openTag('more-1', 'more-2'))), '#link-tag');
    await window_('A link', bar(() => page.locator('.side-link').first().click()), '#link-pop');
    await own();
    await window_("The Board's question", run((id) => boardMove(S.board.tasks.find((t) => t.id === id), 'blocked'), ids.waiting), '#board-ask');
    await window_('Jump to a task, with results', run(() => { openJump(); S.jump = 'a'; render(); }), titled('jump-title'), '.jumpwin [data-item]');
    // The pop-up shows while the pointer is on the day's spend.
    const plan = async (view, button) => {
      await window_(view, () => page.locator(button).hover(), '#plan-panel');
      await page.mouse.move(0, 0);
    };
    await plan('The plan pop-up', '#spend-open');
  }
  return { browser, faults, missing };
}
