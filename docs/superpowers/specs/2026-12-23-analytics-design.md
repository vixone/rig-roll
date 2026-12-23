# Analytics: a page for what the team spends and what each seat carries

Date: 2026-12-23 · Status: design, waiting for the owner's approval · Mission: mission-vuhq (.130, .131)

Mock the owner saw and accepted in outline:
`.superpowers/brainstorm/46422-1798006739/content/analytics-v1.html`
(two screens). `docs/mockup/analytics.html`, kept with this design, is the
same mock with the seat picker he asked for.

## 1. Why

The owner likes the dsh-context plugin (github.com/bowenliang123/dsh-context)
and wants the same kind of view for a rig-roll team: where the money and
the tokens go, and what exactly sits in each seat's context. Flow was a
first try at this, but it is a table inside the Settings window and it
only knows about tasks and lanes.

The owner's words, 2026-12-23:

- A page of its own, in the top switch beside Tasks, Board and Chat.
- Not named after dsh-context; a usage analytics page.
- Flow probably leaves Settings and becomes part of it.
- Leave out the parts of dsh-context that are no use to rig-roll.
- The view of what is in a seat's context, by category and by item, is
  in. Both views may live in the one page; he wants to pick any seat and
  see its context.

## 2. What exists today

- **Flow** (`internal/factory/flow.go`, `GET /api/f/{id}/flow?period=`,
  `setFlow()` in `internal/web/page.html`): tiles, the lane table, Sent
  back, Cost by seat, Standing longest, and the Retro row. Computed on
  each read from `logs/moves-*.jsonl` and the task files. It is the page
  `flow` of the Settings window, in the Records group. The Lead reads the
  same figures with `team_read`, what `flow`, and the retro
  (`internal/factory/retro.go`) builds its text from them.
- **Pi session files** (`.rig-roll/sessions/<time>_<session id>.jsonl`,
  469 files, 280 MB on 2026-12-23). One file per conversation: a seat's
  own chat (`rig-roll-lead`, then `rig-roll-lead.1`, `.2`, ... after each
  handover or fresh start) or a seat's work on one task
  (`rig-roll-builder-T-143`). Each file holds:
  - one `session` line (id, start time, folder), `model_change` and
    `thinking_level_change` lines;
  - one or more `message` lines with role `system`: the prompt in named `sections`
    (`preamble`, `tools`, `rules`, `docs`, `addendum`, `project_context`,
    `skills`, `model`, `cwd`) and `toolsAdded`, the full definition of
    every tool. `addendum` is rig-roll's own prompt, in Markdown with `##`
    headings. rig-roll's prompt is sent again when it changed: 134 of 473
    conversations hold it more than once, the Lead's up to 16 times. The
    earlier copies mostly stay in the context: a resend adds about 16,600
    tokens to the Lead's next request (median of 224). Other later system
    messages change only the model or add tools;
  - every `message` after it (user, assistant, toolResult) with its time.
    An assistant message has `usage`: `input`, `output`, `cacheRead`,
    `cacheWrite`, and `cost` in USD. A toolResult has `toolName` and
    `isError`;
  - `usage` lines for requests that are not messages (`kind:
    "cache_warm"`), `compaction` lines, and `context_edit` lines, which
    drop a failed assistant message from the context.
- **Live context size**: `Member.ctx` (tokens and window), asked from Pi
  with `get_session_stats`; the handover limit is `handoverTokens`.
- **Spend**: `state.json` keeps one running total per seat, per day
  (`spend`) and per task (`Item.Cost`), fed by the same Pi call.
- **The top switch**: `VIEWS` in `page.html` (`tasks`, `board`, `chat`),
  kept in the address as `?view=`.

One fault found while reading: the two sources of spend disagree. The
session files sum to about 658 USD; `state.json` says about 875 USD (Lead
154 against 299, Builder 425 against 494). The session files are right;
rig-roll counts some spend twice. See 6.2.

## 3. Goals

- One page answers: what did the team spend, on which seat, which task
  and which day; where do tasks stand; which tools fail.
- For any seat and any of its conversations: how the context grew, and
  what it holds now or held at any request, down to the text of one item.
- Flow and Retro are on this page and nowhere else.

Not goals:

- Comparing factories with each other.
- The parts of dsh-context left out: the agent network and collaboration
  lanes (the Board and Chat show who works on what), the 8-week heatmap,
  file activity, the list of shell commands, the slash command, the
  preferences card, other languages.
- Changing anything from this page. It is read only, except Retro now.
- Storing new figures on disk.

What would make this a failure: figures that disagree with each other or
with the top bar's spend; a page that takes seconds to open because it
reads 280 MB each time; a context view whose sizes are so far off that
the owner cuts the wrong thing.

## 4. Approaches

**Where the usage figures come from**

| Approach | For | Against |
|---|---|---|
| A. Read every session file on each look | Nothing kept anywhere | 280 MB after three days; seconds per look and growing |
| B. Read each file once, keep a small summary of it in memory, read a file again only when its size or time changed | Fast after the first look; nothing new on disk; old sessions are covered at once | The first look after a start reads everything; memory grows with the number of sessions (small: a few KB each) |
| C. Write running totals to `state.json` as requests happen | Fast from the first look | A second store that can disagree with the files (it already does, see 2); no history for what ran before |

Chosen: **B** (the agent's call; the owner left the how to the agent).
It is the Flow decision again: compute from the record, cache in memory,
never on disk.

**Where the page lives**

| Approach | For | Against |
|---|---|---|
| A. A fourth entry in the top switch; the seat's context is a second view inside it | What the owner asked for; one address per view | The page is long |
| B. Two top entries, Analytics and Context | Shorter pages | Five entries in the switch; the owner said one page is fine |
| C. Stay in Settings, more pages under Records | No new view | The window is too small for charts; it is the thing the owner wants to leave |

Chosen: **A**, by the owner.

**How item sizes in the context are known**

Pi reports the size of a whole request, not of its parts. The parts are
estimated from the length of their text (characters over 4), then scaled
so that they add up to what Pi reported for that request. Every part
size is shown with `≈`; the total is Pi's and is shown without. No
tokenizer is added (it would be another dependency and still not exact
for every model).

## 5. The page

### 5.1 Getting there

- `VIEWS` gets a fourth entry: `['analytics', 'Analytics']`. Address:
  `?view=analytics`; with a seat open, `&seat=<seat>&conv=<session id>`.
- A hotkey in the style of the others, shown on Notifications and
  hotkeys. The builder picks a free key.
- The Settings window loses the `flow` page. Everything that says "on the
  Flow page" (the retro's messages, the Factory config help text, the
  Lead's prompt) says "on the Analytics page".
- `openFlowTask` no longer has a window to close: a click on a task id
  opens the task as a click anywhere else does.

### 5.2 Team view

Top to bottom, as on screen 1 of the mock. The period switch (Today, 7
days, All) is at the top right and applies to everything on the view
except "Context now".

1. **Tiles**: Spend, Merged tasks, Per merged task, Request to merge
   (median), Of that time was work, Read from cache. "Read from cache" is
   `cacheRead / (input + cacheRead + cacheWrite)` over the period.
2. **Spend per day**: one bar per day, stacked by seat in the seats'
   colours, the day's total above it. Today and 7 days show up to 7 bars;
   All shows every day, scrolling sideways past 30. Drawn by the page as
   plain elements or inline SVG; nothing is loaded.
3. **Seats**: one row per seat: spend, spend per merged task,
   conversations, share read from cache, and "Context now": one bar per
   running copy against its window, with a mark at the handover limit.
   Spend here follows the period (today's Flow shows all time only). A
   click on a row opens the seat view for that seat.
4. **Retro**: the row as it is today.
5. **Flow**: the lane table, Sent back and Standing longest, as today.
   "Cost by seat" is dropped: the Seats table replaces it.
6. **Costliest tasks**: the ten tasks with the most spend in the period,
   with how often each was sent back. A click opens the task.
7. **Tools**: one row per tool: calls and failed calls with the share,
   most called first, ten rows and a "Show all". A share of 10 % or more
   is amber.

Under 760px every pair of panels stacks into one column and the tiles
wrap.

### 5.3 Seat view

As on screen 2 of the mock, with the owner's change: the seat's name in
the heading is a picker.

- **Heading**: a back link to the team view, a **seat picker** (every
  seat of the team, in the team's order, with its colour), a
  **conversation picker**, and at the right the model, thinking level and
  the conversation's spend.
- **Conversation picker**: the seat's conversations, newest first: its
  own chat by handover ("Chat 37 · since 06:14 today · live") and its
  tasks ("T-143 · yesterday 20:42, 16 min"). A seat with copies lists
  them all; a live one says which copy runs it. Past ones do not: the
  files do not record it. It opens on the live
  conversation, or the newest when none is live. Typing filters it.
- **Context over time**: one bar per request, as high as the context Pi
  reported for it (`input + cacheRead + cacheWrite`), stacked by
  category. A dashed line at the handover limit when one is set. A mark
  where the context was compacted. A hover names the request, its time,
  size and cost; a click selects it. Past about 150 requests the bars
  scroll sideways.
- **What the context holds**: for "Now" or the selected request. A bar
  split by category, then one row per category with its item count, size
  and share. A category opens to its items; an item opens to its full
  text. The categories:

  | Category | Items | From |
  |---|---|---|
  | Pi system prompt | the sections other than `addendum` | the system message |
  | Tool definitions | one per tool: name, where it comes from (Pi or rig-roll), times called in this conversation, size | `toolsAdded` |
  | rig-roll prompt | one group per time it was sent ("Sent at request 41, 3 of 5"), newest first; in it one item per `##` heading, with the file it comes from when rig-roll knows it | every system message with an `addendum` |
  | Messages in | what the owner, rig-roll and other members sent | user messages |
  | The seat's replies | text, thinking and tool calls; three chips filter them | assistant messages |
  | Tool results | tool, first line of the call, request number, size; failed ones marked | toolResult messages |

  Inside a category the largest items come first; Tool definitions can
  also sort by calls, so a tool that is never called but costs a
  thousand tokens on every request stands out. A category shows its
  first 50 items and a "Show all". An item's text is fetched when it is
  opened, not before.
- When the prompt was sent more than once the category says so in its row
  ("sent 5 times"), and each resend has a mark on Context over time.
- Tools added later are items of Tool definitions from that request on. A
  message dropped by a `context_edit` is not listed after it.
- After a compaction the context holds the summary and what came after
  it; items before it are not listed for later requests.
- A conversation that is live refreshes when the seat finishes a request,
  by the page's existing event stream; the selection stays where it is.

## 6. The parts behind it

### 6.1 The usage index (`internal/factory/usage.go`, new)

- For each session file a summary: session id, seat, task, start
  and end, model, and per request the time, the four token counts and
  the cost; per tool the calls and failures; where it compacted.
- Kept in memory per factory. A file is read again only when its size or
  change time differs. The first read after a start goes through the
  files in the background; the page shows what is ready and says "Still
  reading 212 of 469 conversations" until it is done.
- The seat and the task come from the session id: `<factory>-<seat>`,
  optional `-<task id>`, optional `.<n>` last
  (`rig-roll-builder-T-126.1`). A copy's scratch session is
  `<factory>-<copy>` and belongs to its seat. Ids are checked against the
  team's seats; a file that matches no seat is counted under "Other".
- A line that does not parse is skipped. A file that is being written is
  read up to its last full line.

### 6.2 The spend total counts handed-over conversations twice

`refreshStats` (`internal/factory/member.go`) asks Pi for the cost of the
conversation, and only after the answer looks up which conversation the
member is on (`sid := m.sess().ID`). When a handover or a change of task
came in between, the old conversation's whole cost is booked again under
the new id; the new conversation's first report, 0, then clears the
mark.

Evidence, 2026-12-23: Pi's own reports for the Lead's 38 conversations
sum to 153.81 USD. Adding every handed-over one a second time comes to
within about 8 USD of the 299.34 USD in `state.json`. This is read from
the code and matched on the totals; no test shows it yet.

What it touches: today's spend in the top bar, the spend limit (it stops
the team too early), the cost on tasks, and Cost by seat and Per merged
task on the Flow page.

The fix is a task of its own, before slice 2: a failing test first, then
book the cost under the session id Pi's answer carries (`sessionId`). The
totals already in `state.json` are corrected once from the session files,
with a backup, only after the owner's Yes. On the Analytics page every
spend figure comes from the session files.

### 6.3 What each cost means

One definition each, used on this page, in Results, in the retro and in
`team_read`:

- **Spend**: every request made in the period, `cache_warm` included, by
  the time of the request.
- **Per merged task**: spend over the tasks merged in the period. It
  includes the Lead. Flow today divides only the cost of tasks that ended.
- **A task's cost**: the conversations that carry its id. The Lead's own
  chat belongs to no single task, so it is shown as "Lead", never shared
  out. Stored task costs hold Lead time and the double count, so they are
  higher today (T-126: 31.73 stored, 12.55 in its conversations).

Slice 1 keeps today's Flow figures; slice 2 changes them in all four
places at once. Four Analyst conversations (about 1.20 USD) have no file
and are not counted.

### 6.4 Routes

All read only, behind the same Host, Origin and token checks as
`/api/f/{id}/flow`.

| Route | Gives |
|---|---|
| `GET /api/f/{id}/analytics?period=` | the team view: the Flow figures as today, plus days, seats, tasks, tools, and how far the index has read |
| `GET /api/f/{id}/analytics/seats/{seat}` | the seat's conversations for the picker |
| `GET /api/f/{id}/analytics/conv/{session}` | one conversation: its requests with size by category, and the categories with their items (name, size, id; no text) at `?at=<request>` or now |
| `GET /api/f/{id}/analytics/conv/{session}/item/{item}` | one item's full text |

`/api/f/{id}/flow` stays until the page no longer calls it, then goes.
The session id in a route is checked against the files in the factory's
own `sessions` folder; nothing outside it can be read.

The Lead's `team_read` keeps `flow` and gains `usage` (the team view's
new figures as text), so a retro can cite spend per day, cache share and
failing tools. The seat view is not offered to members: it would put a
context's text into another context.

### 6.5 The page code

`page.html`, in its own section, in the page's style (`h()`, `morph`,
delegated events). The item text is shown as text, never as HTML. Tests
follow the house pattern in `internal/web/*_test.go`.

## 7. Slices

Each is built, then used by the owner, before the next.

1. **The tab, with Flow and Retro moved.** The fourth view, the tiles
   Flow has today, Retro, the Flow tables. Settings loses its Flow page.
   No session files are read yet.
2. **Usage figures.** After the fix of 6.2: the index, then Spend
   and Read from cache tiles, Spend per day, Seats, Costliest tasks,
   Tools, and `team_read` usage.
3. **A seat's context.** The seat view: pickers, Context over time, What
   the context holds, item text.

The settings redesign (mission-m3kk, branch `settings-redesign`) is
under way. Its slice 4 moves Results and Decisions log to the shared
rows; it already lists Records as those two pages only, so it and this
design agree. Whichever of slice 1 here and slice 4 there lands second
takes the other's change to the Settings list into account.

## 8. Left to the builder

- The layout in detail, following the mock and E-2's colours and fonts.
- The hotkey, the wording of empty states, the exact widths.
- How the index is locked and how many files it reads at once.
- How items are given ids that stay the same between two reads.

## 9. Calls the agent made (the owner did not decide these)

- The name of the tab is "Analytics".
- Approach B for the index; sizes of parts estimated and scaled to Pi's
  total.
- "Cost by seat" in Flow is replaced by the Seats table.
- The conversation picker lists a seat's own chats and its tasks
  together.
- Members cannot read another seat's context through a tool.
- Three slices, in the order above.
- What each cost means (6.3): a task's cost leaves the Lead out, and
  Results changes to match.
- Every resend of the prompt is listed, not only the latest.
- Past conversations do not say which copy ran them.

## For the decisions log:

- Decision: the team's figures live on a fourth top view, Analytics; Flow
  and Retro move there from Settings. Owner, 2026-12-23.
- Decision: Analytics shows what each seat's context holds, by category
  and item, for any seat and conversation. Owner, 2026-12-23.
- Finding: rig-roll's spend totals are about a third too high.
  `refreshStats` books a conversation's cost again under the next one's id
  after a handover. Real spend to 2026-12-23 is about 658 USD, not 875.
- Finding: rig-roll's prompt is sent again inside a conversation when it
  changed, and earlier copies stay: about 16,600 tokens each time for the
  Lead, up to 16 times in one conversation.
