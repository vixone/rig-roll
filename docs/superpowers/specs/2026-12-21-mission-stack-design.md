> Dropped by the owner on Dec 21, never built past M1, removed by T-110.

# rig-roll and mission-stack: the mission store as the team's memory

Status: design for the owner to read (T-48). Nothing here is built yet.
Written 2026-12-21 against the `hub` branch at commit afb856e (T-54 merged).
It stands on T-51 (the Lead's `mx` tool, the read-only tool for the others,
the mission section in every prompt, the team's mission "in focus"), which
was queued but not yet started when this was written. Every T-51 name below
is "as T-51 builds it; check at its merge".

This reverses decisions `mission-vuhq.48` and `.49` ("rig-roll has no
knowledge of mx") at the owner's request of Dec 21: "I want full
integration with mission-stack … as an extension somehow. Maybe we also
need to rework this idea of notes … I want the Lead to be the only one
writing memories and stuff, the others just have read-only access."

## Summary

- **Two stores, each the owner of its own things.** rig-roll's files stay
  the truth for what is happening now: tasks, the queue, cards, copies,
  spend. The mission store is the truth for what the team has learned and
  decided: decisions, findings, the plan and the Context Snapshot. Nothing
  is mirrored both ways. A task carries the id of its mission entry and
  nothing more.
- **rig-roll writes plain facts itself, with no model.** A task filed opens
  an `[action]` under the mission; a merge or a stop closes it; an answered
  question card becomes a closed `[decision]`. This is Go code calling the
  `mx` command, so it costs no turn and is never forgotten. It can be
  switched off per team.
- **Only the Lead writes judgment.** Findings, decisions the Lead made,
  remaining work and Context Snapshots are written by the Lead with its
  `mx` tool (T-51), inside turns it already has: the end report of a task,
  its handover before a fresh start, and a short turn when the team stops.
- **Everyone else reads.** Analyst, Builder and Reviewer read and search
  the store. What they find worth keeping they put in their hand-over under
  `For the mission store:`. rig-roll collects those lines and hands them to
  the Lead at the task's end report, all at once, so there is no Lead turn
  per line. A guard in rig-roll's extension also refuses `mx` writes typed
  into a member's shell.
- **Notes shrink and become the Lead's.** Notes stay for a few standing
  facts per role (how to build and test, the owner's preferences), capped
  at 20 notes and 3,000 characters per role. Only the Lead (and the owner)
  writes them. Everything else moves to the mission in a one-time tidy.
  Old notes are archived, never deleted, and can be put back.
- **A fresh session gets a bounded memory:** its worker prompt, the short
  notes, a mission block (the latest snapshot cut at 2,200 characters, at
  most 10 open items, and a live "Now" line from rig-roll), and its
  handover note. Everything else it reads on demand.
- **Missions per task.** The team has a mission in focus (T-51). A task
  copies it when it is filed and may be pointed at a child entry instead.
  Switching the team's focus changes new tasks, not running ones.
- **It works without mx.** When `mx` or its store is missing, or the team
  has no mission, the link is off: no tools, no prompt section, no writes,
  and the page says why in one line. rig-roll works as today.
- The build is cut into eleven small tasks (section 11).

---

## 1. Research: what was checked

The Analyst could not run commands. The Builder ran `mx` (read-only
commands only) and read the files below on 2026-12-21. No mission was
changed.

### 1.1 mission-stack and `mx`

- **What it is.** The owner's own tool (repo
  `/Users/iamvix/sandbox/workshop/mission-stack-public`, README). `mx` is a
  command-line issue store, "bd-compatible subset", installed at
  `~/.local/bin/mx`, version 0.1.1. One global SQLite store at
  `~/.missions/mx.db`, or wherever `MX_DB` points. Writes go only through
  the `mx` command; the Pi adapter reads the database directly
  (`lib/mx-store.ts`) and writes by running `mx`.
- **Commands** (from `mx --help`): `create`, `update`, `note`, `comment`,
  `dep`, `link`, `delete`, `close`, `reopen` change the store; `list`,
  `show`, `children`, `ready`, `search`, `history`, `memories`, `recall`,
  `export`, `version` only read. `remember`, `forget`, `import`, `memory`
  and `knowledge` are the lessons and versioned-knowledge side (schema v2,
  evidence gates). Every command takes `--json`.
- **Shapes used here.** `mx show <id> --json --compact-deps` and
  `mx children <id> --json` give `id, title, description, status, priority,
  issue_type, created_at, updated_at, closed_at, close_reason, labels,
  parent, comment_count` (and `notes` when set). `mx list --parent <id>
  --label <l> --all --json` finds entries by label. `mx create --parent
  <id>` makes `<parent>.<n>`. `--body-file -` and `--stdin` read text from
  stdin, so free text never has to be a command argument.
- **The protocol** (`~/Missions.md`, the same as `protocol/Missions.md`):
  - A mission is an `epic`. Its children are titled `[finding]`,
    `[decision]`, `[action]` or `[question]`, with a matching label.
  - Findings and decisions are closed at once: they are history. Open
    `[action]` = work left, open `[question]` = a decision in the way.
  - Always pass explicit mission ids; the active mission is per session
    (Pi's `/focus`), never a shared pointer.
  - Comments for a timeline, `mx note` for summaries. A **Context
    Snapshot** is an appended note headed `## Context Snapshot <date>Z`,
    with current state and the next action in its first 2,200 characters.
    One per landing; append, never overwrite.
  - Durable cross-project knowledge goes through `mx knowledge apply` with
    evidence; `mx remember` is a legacy lesson write. Never store secrets.
- **Pi's `/focus`** (`adapters/pi/extensions/mission-stack/focus-land.ts`):
  focuses one epic per session (kept as a session entry); on every turn it
  adds a system-prompt block "Active Mission: <id> — <title>" with the
  scope, the latest snapshot (text from the last `## Context Snapshot`
  heading, cut at 2,200 characters) and up to 10 open children. `/land`
  records missing findings and decisions and writes one snapshot;
  `/continue` writes a handover and starts a fresh session.
- **Not loaded in rig-roll.** Members run with rig-roll's own Pi agent
  directory (`.41`, `.42`), so the owner's mission-stack Pi package and
  `/focus` are not in members' sessions (`.45` said so on purpose).

### 1.2 mission-vuhq as a worked example

- 75 children, `.1` to `.75`, all made on Dec 19–20. Twelve are open:
  `.17 .18 .26 .58 .69` (actions) and `.19 .21 .23 .24 .36 .64 .73`
  (questions).
- **It has drifted.** The last headed snapshot is `2026-12-20 18:25Z`.
  Since then the factory ran about 40 tasks (T-14 to T-57: worktrees,
  scaling, Lead parity, queue, stuck tasks). The store has only two
  unheaded lines about T-56 and T-52, added by hand under the last
  snapshot. `.17` (links) and `.58` (several tasks at once) are still
  open, though both were built and merged. That is the gap the brief
  names: the Lead cannot run commands and nobody else was told to.
- History of the idea: `.20` proposed a mission link; slice 2 built one
  (decision cards recorded, a Lead snapshot on stop); `.48` and `.49`
  removed it, because a Mission field was confusing in a tool not built
  around missions. This design answers that by making the link a clear,
  switchable part of the team, shown on the page.

### 1.3 What rig-roll has today that overlaps

| rig-roll today | Where | Overlap |
|---|---|---|
| Tasks `T-n` (and old `C-n`), with blocks, state, branch | `.rig-roll/items/*.json`, `internal/factory/items.go` | Work items = `[action]` |
| Cards `D-n` (`Decision`: kind gate, merge, ask, approve, …; answer, text, by) | inside items | Answers = `[decision]` |
| Notes, per role, up to 100 × 4,000 characters, **all** put in the prompt | `.rig-roll/notes/<role>.json`, `team.go`, `composePrompt` in `prompts.go` | Memory. Today: Lead 52 notes / 22,050 characters, Builder 33 / 11,175, Analyst 2 / 1,829 |
| Stage hand-overs, kept as files | `.rig-roll/conversations/T-n/NN-stage.md`, `keepHandover` in `quality.go` | Source of findings |
| Handover note at a fresh start | `HandoverPrompt`, `freshLocked` in `member.go`; at the token limit or by hand | Snapshot-like, but private to the member |
| End report, a Lead turn before the merge | `reportPrompt`; `engine.go` step `report` then step `merge` | The natural moment to record |
| Team size list, Results page | `scaling.go` `teamLine`; `results.go` | Live state and money: stays in rig-roll |
| Links between factories, handover tasks | `internal/hub/links.go`, `handover.go` (`Item.Origin`) | Shared missions (section 9) |
| Lead's notes used as a running log ("T-55 IS merged…", "Next for Builder2…") | `notes/lead.json` N-56 to N-61 | Exactly what a snapshot is for |

### 1.4 Pi extensions (the "somehow")

From Pi's docs (`extensions.md`, `mcp.md`, `skills.md`, `packages.md`):

- An extension registers tools (`pi.registerTool`), adds to the system
  prompt each run (`before_agent_start`), and can **block** any tool call,
  `bash` included, in a `tool_call` handler with a reason the model sees.
- An extension can add an MCP server (`pi.registerMcpServer`); MCP calls
  go through the same `tool_call` hooks.
- rig-roll already ships one extension, `internal/factory/rigroll-tools.ts`,
  loaded into every member with `-e`. Its tools call the hub over HTTP with
  a per-member token, so the hub knows who calls and checks the role. That
  is where role rules already live.
- Skills are prompt files loaded on demand; packages bundle extensions and
  skills. Neither enforces anything.

### 1.5 What could not be checked

- T-51's code and names: it had not started (no commits on its branch).
- Write behaviour of `mx` (by the task's rule nothing was written), how it
  fills `created_by`, and how two writers at once behave (SQLite in WAL
  mode should serialize them; to prove in build M11).
- Whether labels may hold any characters; this design uses only
  lowercase letters, digits and `-`.

---

## 2. Words used

| Word | Meaning |
|---|---|
| Mission | An `mx` epic, e.g. `mission-vuhq` |
| Mission link | rig-roll's use of `mx` for one team: on, or off with a reason |
| Focus | The mission a team works under (T-51); a task has its own copy |
| Entry | Any child in the store: `[action]`, `[decision]`, `[finding]`, `[question]` |
| Recording | rig-roll's own mechanical writes (section 6.1), a switch per team |
| Keep line | A line in a hand-over under `For the mission store:` |
| Outbox | Writes rig-roll has not managed to make yet, kept and retried |

---

## 3. The mapping (question 1)

### 3.1 Options

**A. Mirror both ways.** Every task, card and note exists in both stores
and a sync keeps them equal. *Cost:* the largest build; two writers on
every record; conflicts on every edit; the store fills with copies of
rig-roll's busy-work (route cards, merge cards, retries).

**B. Split by kind, one way into mx (recommended).** rig-roll owns running
state; the mission owns history and plan. rig-roll writes into the store;
it reads the store only to show it and to build the mission block. A task
keeps only the id of its entry. *Cost:* small; an `[action]` can be
closed in the store by hand while the task runs, so the page must show
that mismatch.

**C. Tasks live in mx.** `.rig-roll/items` goes away; a task is an
`[action]` and its blocks are comments. *Cost:* a rewrite of the engine;
rig-roll stops working without `mx`; every page refresh runs `mx`. Breaks
the rule that the link can be off.

### 3.2 The map (option B)

| rig-roll | Mission store | Truth | Who writes |
|---|---|---|---|
| Team | its focus mission (epic) | owner's setting in rig-roll | owner, Lead (T-51) |
| Task `T-n` filed (any size) | open `[action] T-n: <title>` under the task's focus | rig-roll for its state; store for history | rig-roll (mechanical) |
| Task edited before start | entry retitled | rig-roll | rig-roll |
| Task merged / stopped / closed / reopened | comment, then close (reason) / reopen | rig-roll | rig-roll |
| Plan approved at a gate | comment on the task's `[action]` with the plan file's path | rig-roll | rig-roll |
| Question card (`ask`) answered, or any card answered with own words | closed `[decision] <question in short>`, question, evidence and answer verbatim, who answered | rig-roll (the answer is the owner's or Lead's own words) | rig-roll |
| Merge, route, limit, spend, fold cards | nothing (they are machinery), except the merge comment above | rig-roll | — |
| A decision the Lead makes by itself | closed `[decision]` | store | Lead |
| Something learned (keep line, review) | closed `[finding]` | store | Lead |
| Work left that is not a task yet | open `[action]` | store | Lead |
| Open question for the owner that is not a card | open `[question]` | store | Lead |
| The team's state and next step | `## Context Snapshot … (rig-roll <team>)` note on the epic | store | Lead |
| Queue, copies, spend, Results | nothing | rig-roll | — |

Every entry rig-roll makes carries the labels `rig-roll` and
`rr-<team>-<id>` (e.g. `rr-rig-roll-t-48`, `rr-rig-roll-d-212`), plus the
type label (`action`, `decision`). Before it creates an entry, rig-roll
looks for that label (`mx list --parent <focus> --label rr-… --all
--json`), so nothing is written twice, even after a crash.

### 3.3 When the two disagree

- **What is running** (task state, the queue, who works): rig-roll wins,
  always. The mission block shows a live "Now" line built from rig-roll's
  state, above the snapshot, so a stale snapshot cannot mislead a member.
- **Plan and decisions**: the store wins. A member who finds a task
  contradicting a recorded decision says so in its hand-over; the Lead
  decides.
- **A task's `[action]` closed in the store while the task runs**: the
  task goes on; its chip says "closed in the mission store". At the end
  rig-roll adds its comment and does not reopen it.
- **The entry was deleted or the id is gone**: the chip says "missing in
  the mission store" with a **Record again** button.
- **The focus mission is closed or deferred**: recording pauses, the
  outbox holds the writes, the top bar says "mission-x is closed:
  recording paused".

Mismatches are shown, never fixed by rig-roll on its own.

---

## 4. Notes (question 2)

### 4.1 Options

**N1. Keep notes as they are.** *Cost:* the prompt grows without end (the
Lead's notes are 22,050 characters on every Lead turn today), the Lead
keeps using notes as a running log, and other roles keep writing memory,
against the owner's rule.

**N2. Notes become a view of the store** (lessons via `mx remember`, or
knowledge v2). *Cost:* lessons are global across all the owner's work
(19 today, none about rig-roll) and not per role; knowledge v2 needs
evidence hashes and a project association; a role's "how to run the
tests" is not a mission fact. The owner already turned this down once
(`.48`).

**N3. Notes shrink to standing facts; the rest goes to the mission
(recommended).**

### 4.2 Notes after the change (N3)

- **What a note is for:** a few facts a role needs on every turn and that
  belong to no mission: how to build and test, where things are, the
  owner's preferences, how to route. Decisions, findings, task state and
  "what's next" go to the mission.
- **Caps:** at most 20 notes per role and 3,000 characters in all; one
  note at most 400 characters. A write past a cap is refused in plain
  words ("Builder's notes are full: 20 of 20. Remove one first, or record
  it in the mission store.").
- **Who writes:** the Lead (`note_add`, `note_remove` for itself, and
  `team_notes` from T-56 for any role) and the owner on the Notes page.
  Other roles keep `note_list` only. To ask for a note, a role writes a
  keep line `note for builder: …` (section 5.3).
- **When the link is off,** notes keep today's rules (each role writes its
  own, 100 × 4,000), so teams without mx lose nothing.

### 4.3 The notes that exist today

One tidy per team, done once, in steps the owner sees (section 10):

1. rig-roll copies every role's notes to
   `.rig-roll/notes/archive/2026-12-21/<role>.json`. Nothing is deleted.
2. One Lead turn per role with notes gets the list and answers, for each
   note, **keep** (maybe shortened), **mission** (with the entry type and
   text), or **drop**. It writes nothing yet.
3. The owner sees the proposal on a card: "Lead: keep 9, record 31 in
   mission-vuhq, drop 12" with the list. Yes applies it; Other lets the
   owner say what to change.
4. On Yes, the Lead records the "mission" ones with `mx` in one turn;
   rig-roll then replaces the role's notes with the "keep" ones.
5. The Notes page shows "31 notes moved to mission-vuhq on Dec 21; 12
   archived. **See archive** · **Put back**". Put back restores the
   archived file as it was.

### 4.4 How a fresh session gets its memory

A member's prompt, at a fresh start and on each new task session, is:

| Part | Size |
|---|---|
| Worker prompt (as today) | unchanged |
| Mission section (T-51: what the store is, the commands, when to use them) | short, fixed |
| Mission block: mission title and id, the task's entry, a "Now" line, the latest snapshot | snapshot ≤ 2,200 characters |
| Open work: open `[action]` and `[question]` entries of the task's focus | ≤ 10 lines, then "and N more" |
| Notes | ≤ 3,000 characters |
| Handover note (if fresh-started mid-task) | ≤ 400 words, as today |

So the prompt has a fixed ceiling (roughly 9,000 characters above the
worker prompt) whatever the team's age. Everything else is one read-tool
call away: `show`, `children`, `search`, `history`. The block's words
follow the owner's `/focus` block ("Active Mission: <id> — <title>",
"read the context below before searching the filesystem or asking").

The block is built by rig-roll in Go, at the start of each turn, from a
cache refreshed after every write and at most every 30 seconds. With the
link off, there is no block.

---

## 5. Who writes (question 3)

### 5.1 The three writers

| Writer | What | How |
|---|---|---|
| rig-roll (Go, no model) | the plain facts of section 3.2 | `internal/mission` runs `mx` with arguments as a list, text on stdin |
| The Lead | findings, its own decisions, work left, questions, snapshots, notes | T-51's Lead `mx` tool (all commands) |
| The owner | anything | his own terminal, or the page (notes, focus, recording switch) |

"Only the Lead writes memories" is read as: among the agents, only the
Lead writes. rig-roll's own records are bookkeeping, like a log. Open
question 1 asks the owner to confirm this.

### 5.2 Readers, and the wall

- **Read tools for every role** (T-51): an allow-list of `show`,
  `children`, `list`, `search`, `ready`, `history`, `memories`, `recall`.
  Anything else is refused with T-51's words: "Only the Lead writes to
  the mission store. Put it in your hand-over under 'For the mission
  store:' and the Lead will record it."
- **The shell gap.** A Builder has `bash` and can type `mx create`. T-51
  tells it not to in the prompt. This design adds a guard in
  `rigroll-tools.ts`: a `tool_call` handler that, for any member but the
  Lead, looks at `bash` commands that mention `mx` or `mx.db`, sends the
  command text to the hub, and blocks it with the same words when the hub
  finds a write subcommand (or `sqlite3` on the store). The decision is in
  Go (one tested function); the extension only asks. Commands without
  `mx` never reach the hub, so a normal `go test` costs nothing extra.
- **Honest limits.** The guard is a fence, not a sandbox: a script that
  builds the command at run time, or a copy of `mx` under another name,
  gets past it. The design does not try harder; the store is append-only
  in practice and everything rig-roll wrote is labelled, so a stray write
  is easy to find.
- Alternative considered: a shim `mx` first in the members' `PATH` that
  refuses writes. It also catches scripts, but it needs a file per team,
  breaks when a member calls `~/.local/bin/mx` by path, and gives the model
  a shell error instead of a plain refusal. Not chosen.

### 5.3 Passing something to the Lead: keep lines

Any role ends its hand-over with:

```
For the mission store:
- decision: <what was decided, and why>
- finding: <what was found, with evidence: file, command, commit>
- action: <work left that is not this task>
- question: <something only the owner can decide>
- note for <role>: <a standing fact for that role's notes>
```

- rig-roll parses these lines from every stage hand-over (the block starts
  at a line `For the mission store:`, items are `- <kind>: <text>`, kinds
  as above; one-line form `For the mission store: finding: …` too). Each
  becomes a keep line `K-n` on the task, shown under the task on the page.
- **No Lead turn per line.** The keep lines wait for the task's end
  report. The report prompt lists them and asks the Lead, in the same
  turn, to record those worth keeping, skip the rest, and say which in one
  line of the report ("Recorded: mission-vuhq.81, .82. Skipped: K-3
  (already in .44).").
- A task stopped before its report: its keep lines go to the Lead's next
  snapshot turn (section 6.2) or the next report of any task, whichever is
  first, marked with their task.
- Each keep line is offered once. The page shows its fate: recorded (with
  the entry id), skipped, or waiting.

---

## 6. When the Lead writes (question 4)

### 6.1 Mechanical writes: no model at all

| Moment | Write | Notes |
|---|---|---|
| Task filed (owner, Lead, link) | `[action] T-n: <title>` under the task's focus; description: the request, the team, the branch | skipped if the focus is itself an `[action]` (section 9.1) |
| Task edited before it starts | `update --title` | |
| Plan approved at a gate | comment: "Plan approved by the owner (or by the Lead in auto mode): conversations/T-n/01-understand.md" | |
| Question card answered (`ask` cards; any card answered with own words) | closed `[decision]` with question, evidence, answer verbatim, "Answered by the owner / by the Lead in auto mode", card and task ids | merge/route/limit/spend/fold cards write nothing |
| Merge done | comment "Merged into hub at <commit>", close the `[action]` with reason "Merged (T-n)" | |
| Task stopped or closed without a merge | comment with the reason, close with reason "Stopped: <why>" | |
| Task reopened | `reopen` | |
| Link hands a task over | comment on the sender's entry "Handed to <team> as T-m"; the receiver's entry gets `mx link … --type relates_to` | |

These go through the outbox (section 7.3) and never hold up the task.

### 6.2 Judgment, inside turns that exist already

| Moment | What the Lead writes | Turn used |
|---|---|---|
| Task end report | findings and decisions from the keep lines and the hand-overs; new `[action]` for work left; one Context Snapshot if the task changed the mission's state | the report turn (it runs before the merge, `engine.go` step `report` → `merge`, so the snapshot says "merge card waiting") |
| Fresh start of the Lead (175k limit or by hand) | a snapshot if anything changed since the last one, before its handover note | the handover turn (`HandoverPrompt` gets one sentence for the Lead when the link is on) |
| Before `hub_rebuild` | a snapshot if anything changed | the Lead's own turn; `hub_rebuild`'s answer says "No snapshot since 14:02. Write one first?" when there is none, and goes ahead anyway |
| Team stopped by the owner | a snapshot | one short extra turn, only if something changed and the Lead is idle; at most 2 minutes, then the stop goes on |
| Owner presses **Ask the Lead for a snapshot** | a snapshot | one queued Lead turn |

**"Something changed"** is counted by rig-roll: mechanical writes, task
ends and keep lines since the last snapshot the Lead wrote (rig-roll sees
it in the store: a note on the focus whose newest `## Context Snapshot`
heading is later than the last one it saw). Zero means skip.

The snapshot heading is `## Context Snapshot <YYYY-MM-DD HH:MM>Z
(rig-roll <team>)`, so the owner's own `/focus` in his terminal Pi picks it
up as the latest, and a team can tell its own from another team's.

The report prompt and the handover sentence reuse the words of the
bundled `/land` prompt where they fit (state and next action first, under
60 lines, Recorded and Pending capture). rig-roll never writes a snapshot
itself: a machine snapshot would become "the latest" and hide the Lead's.

### 6.3 What it costs

- No new Lead turn on the normal path: report and handover turns exist.
- The report turn gets longer by the keep lines and the snapshot (about
  one more minute of a strong model per task).
- Extra turns only at a team stop (if anything changed) and when the
  owner asks.

---

## 7. The form (question 5)

### 7.1 Options

| Option | For | Against |
|---|---|---|
| **Pi extension only** (everything in `rigroll-tools.ts`, calling `mx` from Node) | one place | no model = no extension running, so no mechanical writes; the page cannot read the store; role checks would move out of the hub |
| **MCP server** (rig-roll serves `mx` as MCP tools) | standard | another process and protocol; a second path to the store beside the hub's role checks; Pi's MCP config in a clean agent dir is one more thing to set up |
| **mission-stack's own Pi package** | already written | per session and epic-only; brings its own `/land`, memory engine and prompts; `.41` and `.45` keep it out on purpose |
| **Go calls `mx`, the extension only declares tools (recommended)** | one caller of `mx` for page, mechanical writes and member tools; role checks stay in the hub; testable with a fake `mx` | the hub needs `mx` on its own `PATH` or `MX_BIN` |

### 7.2 The recommended form

- **`internal/mission`** (Go) is the only code that runs `mx`. It finds
  it as mission-stack does: `MX_BIN`, else `~/.local/bin/mx`, else `PATH`.
  It passes `MX_DB` through. Arguments go as a list, never through a
  shell; free text goes on stdin (`--stdin`, `--body-file -`), so text
  that starts with `-` is never a flag; ids must match
  `^[a-z0-9][a-z0-9-]*(\.[0-9]+)*$` and are kept whole, dots and all;
  every call has a 10-second limit; output is cut at 20,000 characters.
  If T-51 runs `mx` its own way, M1 moves it here.
- **`rigroll-tools.ts`** declares the tools (T-51's) and the `tool_call`
  guard (section 5.2); each calls the hub with the member's token. The hub
  checks the role.
- **No SQLite in Go.** Reading `mx --json` is fast enough with the 30-second
  cache, and keeps rig-roll free of mx's schema.

### 7.3 The outbox

- Mechanical writes go into an outbox in `.rig-roll/mission.json`, one
  queue per team, kept across restarts, in order per task.
- A worker sends them one at a time; a failure leaves the write at the
  head of its task's queue and tries again after a minute and at the next
  start. The task shows "Not recorded yet: 2 entries (mx: store is
  locked)".
- The outbox is not filled while the link is off or recording is off.
  Turning recording on does not back-fill closed history; it opens entries
  for tasks still open (section 10).

### 7.4 Off, and teams without a mission

The link is **on** only when all hold: `mx` runs (`mx version`), its store
exists, and the team has a focus. Otherwise it is **off** with one reason
in plain words, shown in the top-bar chip and on the Mission page:

- "Mission store: off — the mx command was not found."
- "Mission store: off — no mission store at ~/.missions/mx.db."
- "No mission in focus." (T-51's words) with **Choose a mission** and
  **Start a new mission**.

Off means: no mission tools, no mission section or block in prompts, no
keep-line parsing, notes as today. Start a new mission (owner on the page,
or the Lead with its tool) creates an epic titled after the team and
focuses it.

rig-roll checks again at start, when the focus changes, and every 5
minutes while off, so installing `mx` turns the link on without a restart.

---

## 8. The page (question 6)

All of it follows the page rules: plain JavaScript in `page.html`, text put
in as text (store text is shown with the page's own safe Markdown
renderer or as plain text, never as HTML), nothing loaded from another
host, every route behind the Host and Origin checks.

- **Top bar** (T-51's chip): "Mission: <title> (mission-vuhq)". Its menu
  gets the known missions of this team (the last ones in focus), a search
  of open epics, **Start a new mission**, and **No mission**. When
  recording is paused or writes wait: a small dot and "3 not recorded
  yet".
- **Mission page** in Settings (beside Notes): title, id, status; the head
  of the latest snapshot (who wrote it, when); open work (≤ 10); the last
  write and the outbox; the **Recording** switch ("rig-roll records tasks,
  answers and merges itself"); **Ask the Lead for a snapshot**; "Also in
  focus for: notes-factory" when shared.
- **Task**: a chip with its entry, "mission-vuhq.81 · open", that opens a
  dialog with `mx show` (comments included) as text; "closed in the mission
  store" or "missing" when they disagree, with **Record again**. Under the
  task, its keep lines with their fate.
- **Notes page**: the caps ("9 of 20 notes, 1,840 of 3,000 characters"),
  who may write ("Only the Lead and you write notes"), and after the tidy
  "31 notes moved to mission-vuhq on Dec 21 · See archive · Put back".
- **Every new action gets a row** in `internal/web/actions.go` and a Lead
  tool (T-56):

| Key | Route | Lead tool | Why / note |
|---|---|---|---|
| `task.mission` | `POST /api/f/{id}/items/{item}/mission` | `team_task` action `mission` | point a task at a mission entry |
| `mission.recording` | `POST /api/f/{id}/settings` (field `recording`) | `team_settings` set `recording` | |
| `mission.retry` | `POST /api/f/{id}/mission/retry` | `team_settings` action `mission_retry` | send the outbox now |
| `mission.again` | `POST /api/f/{id}/items/{item}/mission/again` | `team_task` action `record_again` | |
| `mission.snapshot` | `POST /api/f/{id}/mission/snapshot` | none: Why "the Lead writes the snapshot itself with its mx tool" | |
| `mission.start` | `POST /api/f/{id}/mission/start` | Lead uses its `mx` tool, then `team_settings` focus | |
| `notes.restore` | `POST /api/f/{id}/notes/{role}/restore` | `team_notes` action `restore` | |
| `notes.tidy` | `POST /api/f/{id}/notes/tidy` | none: Why "the tidy is the Lead's own turn" | |

Reads (`GET /api/f/{id}/mission`, `GET …/mission/show?id=`) need no row.

---

## 9. Other teams, links, and a mission per task (question 7)

- **A mission may be in focus for several teams.** They share only the id.
  Every write is an append or a labelled entry (`rr-<team>-…`), so two
  teams never touch each other's entries. Titles name the team when the
  mission is shared: `[action] T-4 (notes-factory): …`.
- **Snapshots:** each team's carries its name in the heading. A team's
  mission block shows its own latest snapshot, and one line "notes-factory
  wrote a snapshot at 15:10: <first line>" when another team's is newer.
- **The page** shows "Also in focus for: …" on the Mission page and the
  chip's menu.
- **A task handed over by a link** keeps the receiving team's focus (it is
  that team's work), and its entry is linked to the sender's with
  `relates_to`; the task's first block says "From rig-roll T-48 under
  mission-vuhq.81". If the receiving team has no focus, the task takes the
  sender's mission as its own focus.
- Two rig-roll servers on one store, or the owner's terminal writing at the
  same time, are ordinary concurrent `mx` writers; mx serializes them.

### 9.1 Focus per task, and switching (asked by the Lead)

- A task copies the team's focus when it is filed (`Item.Mission.Focus`).
- A task may be pointed at an entry instead: a child epic, or an existing
  `[action]` (e.g. `mission-vuhq.58`). If it is an `[action]`, rig-roll does
  not open a new one; it comments on that one and does not close it at the
  merge (one action may need several tasks; the Lead closes it).
- The owner sets it on the task (chip menu) or the Lead with `team_task`
  action `mission`; the request text may say "under mission-vuhq.58" and
  the Lead sets it when it files the task.
- **Switching the team's focus** changes new tasks and the members' own
  chats at their next turn. Running and queued tasks keep theirs; the page
  lists them ("3 tasks still under mission-vuhq") with **Move them too**.
- The Lead's turn header names the task's mission:
  `[T-3 · L-7 · route · mission-vuhq.58]`.
- Known missions: `Config.Missions`, the last 10 in focus, newest first.

---

## 10. The move for this team (question 8)

Each step is a separate build or switch, and each can be undone.

| Step | What happens | Undo |
|---|---|---|
| 1 | T-51 merged; the owner focuses `mission-vuhq` | No mission |
| 2 | Builds M1–M6 merged with **recording off** for existing teams; a card asks "Start recording this team's tasks in mission-vuhq?" | switch off |
| 3 | On Yes, rig-roll opens `[action]` entries for tasks still open (T-47, T-49, T-51, T-57, …), nothing for closed ones | the entries carry label `rig-roll`; close them (`mx close`), or the owner deletes them with `mx delete` |
| 4 | **Catch-up**: one Lead turn, asked on a card, writes findings and decisions for T-14 to now from the hand-over files and its notes, closes `.17` and `.58` if the Lead finds them done, and one snapshot | entries are labelled `rig-roll-catchup` |
| 5 | **Notes tidy** (section 4.3), with archive and Put back | Put back |
| 6 | Caps and "only the Lead writes notes" turned on | team setting `notesCap` off |

Steps 2 and 6 are switches in the team's settings; nothing in the store is
ever deleted by rig-roll.

---

## 11. Build order (question 9)

Each task is small enough to build and review alone. All need T-51 merged.
Tests use a **fake `mx`** (`internal/mission/fakemx`, built for tests like
`internal/pirun/fakepi`): it keeps a small JSON store, answers `show`,
`children`, `list`, `search`, `create`, `close`, `comment`, `note`,
`update`, `reopen`, `link` with `--json`, logs every call, and can be told
to fail or hang. No test touches a real store; tests set `MX_DB` and
`MX_BIN` to temp paths.

| # | Task | Needs first | Tests |
|---|---|---|---|
| M1 | `internal/mission`: find `mx`, run it safely, parse show/children/list, on/off with reason, re-check while off; T-51's tool backends moved onto it; hub design §9 points here | T-51 | on/off for each reason; id check refuses `-x` and spaces; text with a leading `-` goes on stdin; time limit; output cut; turns on when `mx` appears |
| M2 | Write guard: `tool_call` in `rigroll-tools.ts` + hub check for `bash` commands | M1 | Go table test of commands (`mx create …` blocked, `mx show` and `go test` passed, `cd x && mx close y` blocked, `sqlite3 ~/.missions/mx.db` blocked); Lead passes |
| M3 | Mission block in prompts: task's mission, Now line, snapshot ≤ 2,200, open ≤ 10, other team's newer snapshot line; Lead turn header | M1 | block present with focus, absent when off; cut at 2,200; 11 open items show 10 and "1 more"; header carries the id |
| M4 | Focus per task and switching: `Item.Mission`, `Config.Missions`, chip menu data, `task.mission` row and `team_task` action, Move them too | M1, T-56 | task copies focus at filing; switch leaves running tasks; `[action]` focus is not closed at merge; old item files load; coverage test passes |
| M5 | Recording: outbox, the mechanical writes of 6.1, labels, idempotence, recording switch and row, retry row | M4 | each moment writes once (fake log); crash and restart does not double; failing `mx` keeps the write and retries; closed mission pauses; off writes nothing |
| M6 | Keep lines: parse, `K-n` per task, report prompt with keep lines and the snapshot ask, "Recorded/Skipped" read back, stopped-task carry-over | M3, M5 | parser cases (block form, one-line form, unknown kind left alone, code fences ignored); report prompt lists them; offered once |
| M7 | Snapshot moments: Lead handover sentence, `hub_rebuild` reminder, stop turn with 2-minute limit, "something changed" counter, Ask the Lead button and row | M5, M6 | no change → no turn; stop waits at most 2 minutes; reminder text; the counter resets when a newer snapshot appears |
| M8 | Notes: caps, Lead-only writes when the link is on, `note for <role>` keep lines, archive, tidy card, Put back, rows | M6 | caps refuse in plain words; Builder's `note_add` refused with link on, allowed with it off; archive then Put back restores byte for byte |
| M9 | Page: Mission page, chip menu, task chip and dialog, keep lines, Notes header, not-recorded line | M4, M5, M8 | page JS tests (tagJS stub): text not HTML, chip states, mismatch line; web tests for the read routes |
| M10 | Links and shared missions: titles with the team, `relates_to`, "Also in focus for", receiver focus rule | M5, hub links | two fake-Pi factories on one fake store (like `handover_test.go`) |
| M11 | Acceptance with real Pi and real `mx` on a scratch `MX_DB`: file, answer, merge, keep lines, snapshot, notes tidy, off without `mx`; `docs/acceptance/mission.md` | all | the acceptance file |

## 12. Open questions for the owner (question 10)

Builds go ahead on the recommended answer unless the owner says otherwise.

| # | Question | Recommended |
|---|---|---|
| 1 | May rig-roll itself record plain facts (task filed, answers, merges), as bookkeeping, while only the Lead among the agents writes? | Yes |
| 2 | Open an `[action]` for every task, small ones too? | Yes: they close at the merge, so open entries stay exactly the work left |
| 3 | Notes capped at 20 per role and 3,000 characters, written only by the Lead and you? | Yes |
| 4 | Snapshot at every task's end report (only when something changed)? | Yes |
| 5 | Plan approvals as a comment on the task's entry, not as a `[decision]`? | Yes; a `[decision]` only when you answer in your own words |
| 6 | May the Lead close the team's focus mission, or only you? | Only you: the Lead asks on a card |
| 7 | Recording for new teams with a mission: on from the start? | On |
| 8 | Recording for existing teams (this one): ask first? | Ask first (step 2 of section 10) |
| 9 | Catch-up for T-14 to now in mission-vuhq: one Lead turn? | Yes |
| 10 | Is the bash guard (a fence, not a sandbox) enough? | Yes |

## 13. Not in this design

- Lessons and versioned knowledge (`mx remember`, `mx knowledge`): the
  Lead may use them with its `mx` tool, but rig-roll does nothing with
  them.
- Showing all of the owner's missions on the hub's home page.
- Editing store entries from the page (only the dialog to read them).
