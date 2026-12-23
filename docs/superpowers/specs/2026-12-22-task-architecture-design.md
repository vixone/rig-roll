# Tasks and the board: one architecture

Date: 2026-12-22 · Task: T-97 · Status: design (no code)

The owner asked on Dec 21 for one architecture for the task logic and the
board: simple, right for teams with other blueprints, and thought through on
logic, technology, storage, tidy-up and stale work. The Lead set seven rules
(mission decision .106). This spec writes them out against the code.

How a task moves (the lanes, the table of moves, moves by hand, the
watchdog, needs) is in the lanes spec,
`docs/superpowers/specs/2026-12-22-lanes-design.md`, in the version T-89
builds (sections 1 to 10). This spec does not repeat those rules; it names
them by section (§4, §9 b, …). What this spec adds: lanes for any team
(§2), the store (§3), tidy-up (§4), stale work (§5), the board (§6), the
order of the builds (§7) and what goes away (§8).

Words: a **task** is an item T-n; its **work items** are the S-, R- and
F-n items whose `parent` is the task; a **record** is what is kept after a
task ends (its file, work items, hand-overs); **work in progress** is what
it needs only while open (worktree, sessions, Lead turns).

## 0. The seven rules against today's code

"Today" is hub at 166e860 plus L1 as T-89 builds it (d35f3cd, 63a4692).

| Rule | How the code meets it | Where it does not |
|---|---|---|
| 1. One task, one file, one place | L1 saves `Item.Lane` (with `LaneWhy`, `LaneOwner`, `LaneAt`, `LanePrev`) in items/T-n.json. | The line and the running tasks are still saved in state.json (`Queue`, `Active`), the run's own `Paused`, `State` and `Step` still decide, `f.lines` and `f.merges` live only in memory, and place.go works out a second place (`TaskPlace`) from all of them. |
| 2. One door | In L1 `shift` in lanes.go is the only code that sets `Lane` (a grep test checks it), and hand moves go through `moveByHand`. | The engine still changes `Paused`, `State` and `Step` first and `track` moves the lane afterwards, from `saveItem`; `enqueue`/`dequeue` change the line outside any move. |
| 3. Frame plus the team's stages | L1 has the fixed lanes and one table of moves. | The work lanes are three fixed names picked by the role's kind (`laneOfStage`), a stage the foreman works shows as "Waiting on the Lead" (the Solo team's only stage), there is no Backlog, and nothing says what a team with no Lead or no git gets. |
| 4. Owner and proof per lane | L1's `proofOf`/`watchOnce` check each open lane every 30 s and end in a card for the owner after two repairs. | Built in T-157 (L3): every kind has its proof, and a copy busy on a task in another lane is let go. Backlog, Stopped and Done have no rule at all. |
| 5. Plain files | `store.WriteJSON` writes a temp file, syncs it and renames it; one `f.mu` per team; no database. | No format number in any file; nothing stops two hubs from opening the same folder; a damaged file is skipped with one event and the task vanishes from every list; a temp file left by a crash stays for ever (items/.T-2.json.2964845216.tmp, Dec 20). |
| 6. A task gives back what it took | `dropWork` removes the worktree on merge, No, close and nothing built; `tidyWork` does it at start for ended tasks; `RemoveTask` commits leftovers first. | No one function names what a task owns. A task stopped while it ran keeps its worktree for ever (T-87). No branch is ever deleted (91 rig-roll branches, 88 merged into hub). Pi sessions, uploads, raw logs and `Sessions` entries are never removed. No log of removals, nothing in Settings. |
| 7. Nothing stale in silence | The watchdog, `Gen` for late answers (§9 b), `syncBase` before the review and the card, the page's reset on a new server and its stale-page check. | No age per lane, no Backlog review, no way for the page to see a lost item event (event numbers have gaps by design, see §5), nothing tells anyone that the code moved under a waiting task. |

Two places where the code speaks against a rule are in the hand-over and
in §2.2 and §3.1: the table cannot be written per kind alone, and a store
other than files gains nothing measurable.

## 1. Inventory: what a task leaves behind

Seen on the live team (.rig-roll of /Users/iamvix/sandbox/rig-roll) on
Dec 21 at 23:15. **Nothing** in the last column means no code removes it.

| # | Place | Made by | Removed today, by whom and when |
|---|---|---|---|
| I1 | items/T-n.json, the task (99 files, 26.8 KB on average) | `saveItem` | Nothing. |
| I2 | items/S-n, R-n, F-n.json, its work items (296 with parent T-, 29 with parent C-) | the engine per stage, review, fix | Nothing. |
| I3 | items/C-n.json, old conversations and team-change items (14) | before tasks; fold.go | Nothing. |
| I4 | items/.T-n.json.*.tmp, a temp file of a write cut short (1: .T-2.json.2964845216.tmp) | `store.WriteFile` | Removed by the same write if it fails; **nothing** removes one left by a crash. |
| I5 | conversations/T-n/: hand-overs, brief.md, check.txt, diff.patch (89 folders, 7.7 MB) | engine, brief.go, check.go | Nothing. |
| I6 | tasks/T-n/, the task's worktree (5 now: T-87, T-88, T-89, T-93, T-97) | `prepareWork` | `dropWork` on merge, No, refused, nothing built, close (stuck.go, items.go); `tidyWork` at start for ended tasks. **Nothing** for a task stopped while running: `stopTask` skips `dropWork` when the task is active, and `ended()` is false for `Paused=stopped`, so T-87's folder stays. Kept while a copy still works there or a clash is being fixed. |
| I7 | .git/worktrees/T-n, git's entry for I6 | `git worktree add` | With I6 (`git worktree remove`); `worktree prune` only when `RemoveTask` meets a missing folder. |
| I8 | branch rig-roll/T-n-… (and rig-roll/T-n-2-… from `freshStart`, L1) | `prepareWork`, `newBranch` | **Nothing** (91 branches, 88 already merged into hub). |
| I9 | <worktree>/.testhub: test hub build, home, shots; its process | factory/testtools.go | Folder with I6; process when the copy's Pi ends. |
| I10 | sessions/<id>.jsonl, Pi sessions of a role on a task (223 of 270 files; 88 MB) | Pi, `--session-dir` | **Nothing.** |
| I11 | state.json `Sessions["role-T-n"]` (139 entries) | roles.go | **Nothing.** |
| I12 | state.json `Members[role].SessionCost[session]` | member.go | **Nothing.** |
| I13 | state.json `LeadQueue` turns of the task | leadq.go | `dropLeadTurns` on stop and close; `pruneLeadQueue` drops orphans (T-70). |
| I14 | lead-mail/L-n.json, pictures of a Lead turn | leadq.go | With its turn (leadq.go:149). **Nothing** for a file whose turn was lost in a crash (none now). |
| I15 | state.json `Queue`, `Active` entries | queue.go, side.go | `dequeue` on end; `sweepStuck` at start. |
| I16 | state.json `Told[card]` | stuck.go | Pruned when the card is answered or closed (stuck.go:237). |
| I17 | uploads/<time>-name, pictures pasted in a task or a chat (47 files, 4.7 MB) | team.go:516 | **Nothing.** |
| I18 | check/ (one shared worktree) and conversations/T-n/check.txt | check.go | Shared by every task and reused; not a task's own. Result files with I5. |
| I19 | agents/<copy>.jsonl raw Pi output (371 MB in total, 57 MB for builder-1), <copy>.stderr.log, <role>.events.jsonl (21 MB) | member.go, factory.go | **Nothing**; they grow with every task. |
| I20 | run/<copy>.prompt.md | member.go | Overwritten; **nothing** removes the file of a copy that no longer runs (builder-3, builder-4). |
| I21 | moves.log (L1) | lanes.go | Never, on purpose (lanes spec Q6). |
| I22 | memory: `f.busy[copy]`, `f.lines`, `f.waits` (W-n), `f.msgWait`, `f.merges`, `Item.Merging`, `testHubs[copy]`, the member's folder | side.go, roles.go, lanes.go | `releaseTask`/`releaseMember` at a stage's end; all at restart. **Nothing** checks a busy copy whose task has moved on. |
| I23 | .rig-roll/work, the shared folder, checked out on rig-roll/T-25-… | factory.go | Not a task's own, but it holds a task's branch: git refuses to delete a branch checked out in a worktree, so T-25's branch can never be tidied. |
| I24 | factory-backups/ (definition updates) and retired/ | redef.go, fold.go | Not a task's; redef.go removes the backup it undoes. Out of scope. |

## 2. Lanes for every team (rule 3)

Built in T-153 (build L6), `internal/factory/teamlanes.go` and
`laneupgrade.go`.

### 2.1 The lanes a team gets

The frame is fixed: `backlog`, `waiting`, `blocked`, `lead`, `owner`,
`merging`, `done`, `stopped`. Between `blocked` and `lead` sits one work
lane per stage of the blueprint, in the order the stages are written
(`ofs.Scope.Stages` keeps file order; a nested scope's stages follow their
parent, depth first). The work lane's id is the stage's name, its plain
name the stage's name with a capital ("Build"), its owner the stage's
role. A stage whose name is a frame lane's id gets the id `<name>-stage`;
none of today's teams has one.

Each lane has a kind. The kind says who owns the lane, what proves it
(lanes spec §4), its age limit (§5 here) and its column on the hub's
home-page board (§6):

| Kind | Lanes | Owner |
|---|---|---|
| park | backlog, blocked | the owner or the Lead; rig-roll for blocked |
| line | waiting | rig-roll |
| work | one per stage | the stage's role (its copy) |
| ask | lead, owner | the Lead; the owner |
| merge | merging | rig-roll, then the Lead in auto mode, the owner with auto mode off (T-127) |
| end | done, stopped | nobody; the owner or the Lead |

Two frame lanes are left out when the team cannot use them, with no code
of the team's own:

- `lead` exists when the blueprint names a foreman that is a member
  (`leadLike()`). The Solo team has one: Solo takes the brief, route and
  report turns, so the lane reads "Waiting on Solo". A team with no foreman
  never asks a Lead turn today (engine.go:604), so no move goes there; a
  hand move to it is refused: "This team has no Lead."
- `merging` exists when the project is a git repository (`f.git`). Without
  git, every move the table allows into `merging` goes to `done` instead,
  as `step merge` already ends the run there; a run at that step stays in
  the lane it is in until it has ended. A hand move to it is refused:
  "This project has no git, so nothing is merged."

The lanes this gives, left to right:

| Team | Lanes |
|---|---|
| factory/ (rig-roll's own) | Backlog · Waiting to start · Blocked · Understand (Analyst) · Build (Builder) · Review (Reviewer) · Waiting on the Lead · Waiting on you · Merging and check · Done · Stopped |
| templates/starter | the same as factory/ |
| templates/debug | Backlog · Waiting to start · Blocked · Investigate (Investigator) · Fix (Fixer) · Waiting on the Lead · Waiting on you · Merging and check · Done · Stopped |
| templates/solo | Backlog · Waiting to start · Blocked · Work (Solo) · Waiting on Solo · Waiting on you · Merging and check · Done · Stopped |
| any team, project without git | as above with no Merging and check |

The lead lane has the foreman's own name when the foreman works a stage
itself, as Solo does; in every other team it is "Waiting on the Lead". A lane
is typed in any case (`task_move`), and a stage called as a frame lane in
another case counts as the same name.

L1 showed Solo's stage in "Waiting on the Lead" (`laneOfStage` put a stage
the foreman works in `lead`). With a lane per stage it has its own lane;
the rule of §9 a that a stage the Lead works itself is not cut still holds,
because it asks who works the stage, not which lane it is in.

### 2.2 The table of moves

W is any work lane; "W → W" is another work lane. A lane to itself is no
move. The rows are the frame lanes and the one W row; this is the whole
table for every team.

| From | To |
|---|---|
| backlog | waiting, done |
| waiting | backlog, blocked, W, lead, owner, stopped |
| blocked | waiting, owner, stopped |
| W | W, lead, owner, merging, stopped |
| lead | W, owner, merging, done, stopped |
| owner | W, lead, merging, waiting, stopped |
| merging | W, lead, owner, done, stopped |
| stopped | backlog, waiting, blocked, W, lead, owner, merging, done |
| done | none: a finished task stays finished (T-100) |

Plus the two rules of §2.1: a missing `lead` drops its row and column; a
missing `merging` sends its moves to `done`. A lane the team does not have,
because its stage was taken out of the blueprint, has the row W.

**It gives the same answers as §9's table.** Put W = {planning, building,
reviewing} and strike the three cells with `backlog`: every row is §9's
row, cell for cell (waiting: blocked, the three, lead, owner, stopped;
blocked: waiting, owner, stopped; a work lane: the other two, lead, owner,
merging, stopped; lead: the three, owner, merging, done, stopped; owner:
the three, lead, merging, waiting, stopped; merging: the three, lead,
owner, done, stopped; stopped: waiting, blocked, the three, lead, owner,
merging, done; done: none). L1's `laneMoves` in lanes.go is that same
table. A test expands this table with L1's three names and compares it to
`laneMoves` (build L6).

**Why not purely per kind.** A table with one row per kind cannot give
§9's answers: `lead` and `owner` are both ask lanes yet differ (lead → done
for "not needed", owner → waiting), and `done` and `stopped` are both end
lanes yet differ. The frame is the same in every team, so writing its rows
by lane costs no team any code; only the work lanes vary, and they are one
row and one column. The kind does the rest: it decides which lanes a team
has, the proof, the age limit and the home board. This is a change to rule
3 as written; the Lead decides (hand-over).

### 2.3 Backlog

Built in T-147 on the lanes of L1, before L2 and L6; what was built is in
the hub design, §4.3. How old a text is (S7) and the weekly look (S5) came
with T-160. Not built: backlog → blocked.

- A task in `backlog` never starts by itself. Only the owner (page) or the
  Lead (`task_move` with a lane, the weekly look of §5) moves it to
  `waiting`; rig-roll never moves into or out of it by itself. Since T-164
  it asks the Lead about it in auto mode when the line is empty (hub design,
  §4.3).
- It does not count as open: not in `openTasks`, `slots()`, `teamOwes`,
  the watchdog or the top bar's counts.
- `task_create` gains `lane: "backlog"` (default `waiting`); the owner's
  new-task box gains "Later (Backlog)". A link (hub/handover.go) gains
  "Into: waiting or backlog", default waiting as today.
- `task_list` gives one line, "Backlog: 50 tasks, the oldest 41 days", and
  lists them only when asked (`backlog: true`), so the Lead's context does
  not grow with the backlog.
- A task that has started never goes to backlog except from `stopped`
  ("park it for later"; the branch is kept, leaving backlog restarts it on
  its branch, §9 j). `backlog → done` closes a task nobody needs.
- A backlog task's card shows how old its text is (§5 row S7).

### 2.4 L1's three saved names

L1 saves `planning`, `building` and `reviewing` in `Lane` and `LanePrev`,
and writes them in moves.log. Build L6 carries them over in its one-time
upgrade (§3.2), for each task:

1. `Lane` is a work lane name of L1: the new lane is `Run.Stage` when that
   stage is still in the blueprint; else the first stage, in blueprint
   order, whose role has the kind L1 mapped to that lane (spec and triage
   to planning, review and verify to reviewing, the rest to building);
   else `owner` with "Moved to the team's own lanes; its stage is gone."
   A task that takes another stage's lane gets that stage as its
   `Run.Stage`; one that goes to `owner` goes on at the `route` step, and the
   watchdog asks the owner with a card that gives this reason.
   Two more cases, for the lanes of §2.1: a stage the foreman was working
   (Solo) goes from `lead` to its own lane, and a task in `merging` of a
   project without git goes to `lead`.
2. `LanePrev` of a stopped task is mapped the same way.
3. The rename is written as one line in the moves log (from `building` to
   `build`, who rig-roll, why "Lanes are named by the stages now") and does
   **not** raise `Gen`: nothing is in flight while a team opens, and a
   card stamped with the old `Gen` must still be answerable.
4. Old lines in the moves logs keep the old names; they are history. The
   Flow page and the retro read them as the first stage of that kind.

### 2.5 A small task that skips stages

When the Lead judges a task small (engine.go `route == "small"`), the run
goes straight to the implement stage and then to the check and the merge
card. On the board in factory/: Waiting to start → Waiting on the Lead
(the size turn) → Build → Waiting on the Lead (report) → Merging and
check. Understand and Review are passed over without a move; that is the
blueprint's own route, so `Run.Skipped` is not written; the task's chat
says "The Lead judged it small, so it goes straight to Builder (build),
then rig-roll's check and the merge card" as today (engine.go:859). Only a hand move
past a stage writes `Skipped` (§9 f). On the Debug team a small task goes
straight to Fix; on Solo there is nothing to skip.

## 3. The store (rules 1 and 5)

### 3.1 Files, SQLite or an event log

Measured on the owner's Mac (Apple M1 Pro, macOS 26.6.2, Go 1.27.4, warm
file cache) with a throwaway test, not committed, that ran rig-roll's own
`loadItems` (`store.ReadJSON` and `json.Unmarshal` into `Item`) on 5,000
task files made from the 99 live task files, three runs each:

- live mix, 26.8 KB a file (134 MB): **0.58 to 0.61 s**;
- every file as large as the largest (59 KB, 296 MB): 1.84 to 1.92 s.

The largest task file on the live team is **items/T-59.json, 59,276
bytes**. What makes it large: `blocks`, 37 KB (30 blocks; nine Builder
hand-overs from five merges with hub, the Analyst's 7.5 KB plan, the
Reviewer's reports; each hand-over is also in conversations/T-59/*.md),
`decisions`, 8 KB (the merge card's check output and file list), and
`run`, 5.6 KB (the request, the last hand-over, the step log).

| | Files (today) | SQLite | Event log, replayed |
|---|---|---|---|
| What a crash can damage | Nothing of a finished write (temp file, sync, rename). A crash mid-write leaves a stray `.tmp` (I4). Two hubs on one folder can overwrite each other (no lock today, §3.6). | Nothing with WAL on a local disk; a copy taken while it writes can be torn. | The last line, half written; skipped on read. |
| Reading and mending by hand | Any editor, `jq`, `grep`; one task is one file. A broken file is found by name. | Needs the `sqlite3` tool (not on Windows by default); JSON inside columns; a broken page is mended with `.recover`. | Read with `grep`; mending means writing a new event, since history is not edited. |
| Load 5,000 tasks | 0.6 s measured. | Not measured. The same JSON is decoded either way, which is most of the 0.6 s; it saves the 5,000 file opens. | Grows with the history, not with the open tasks: every version of every task is read (L1 writes a task on each move and each block). Needs snapshots, which are files again. |
| New dependencies | None. | `modernc.org/sqlite` v1.64.0, pure Go, no cgo: measured on a tiny program, a stripped binary goes from 1.8 MB to 6.2 MB (+4.4 MB; rig-roll is 10.8 MB today), 10 more modules (libc, mathutil, memory, uuid, go-humanize, go-isatty, go-strftime, bigfft, x/sys). It built for all six systems of `TestBuildsForEverySystem` with `CGO_ENABLED=0`. The cgo driver `github.com/mattn/go-sqlite3` v1.14.24 builds with `CGO_ENABLED=0` but fails at first use, and a cgo build from the Mac for linux/amd64 failed here (`linux_syscall.c: implicit declaration of function 'setresuid'`): it needs a C cross-compiler per system, which breaks scripts/release.sh. | None, but a format for every kind of event, kept for ever. |

**Settled: files stay.** At 5,000 tasks they load in 0.6 s; the team has
99 after three days. SQLite adds 4.4 MB and ten modules for no gain a
person would notice, and takes away mending by hand. An event log replays
history to learn the present and needs snapshots. The moves logs (§3.4)
stay an audit trail, never read to learn where a task is.

What does weigh at 5,000 is memory, not load time: every task, with all
its blocks, sits in `f.items`, and every list walks it under `f.mu`. The
archive (§3.5) answers that.

### 3.2 A format number in every file

- Every item file and state.json carry `"format": n`. A file without it is
  format 1 (everything written before build F1).
- Builds that change what a saved field means raise the number by one:
  F1 → 2 (the field itself, the logs per month), L2 → 3 (the line's order
  moves from `Queue` into each task, `Queue`/`Active` no longer written),
  L6 → 4 (work lanes named by stage, §2.4), A1 → 5 (items/archive/).
- On open, when state.json's format is lower than the binary's: first a
  backup, a plain copy of items/ (not the archive), state.json and the
  moves logs into `.rig-roll/backups/format-<from>-<UTC time>/`; then each
  step from one number to the next, in order; each item is written with
  its new number; state.json is written last. A crash midway runs the
  upgrade again at the next start: items already at the new number are
  passed over, so every step can run twice.
- A file with a higher number than the binary knows: the team does not
  open, and the page says "This team's files are from a newer rig-roll
  (format 5; this one reads up to 4). Update rig-roll." Nothing is written.
- A file that does not parse: it is moved to `items/damaged/`, never
  written over, and the owner gets one card listing such files, instead of
  today's single event (items.go:190).

### 3.3 What state.json still holds

Once `Queue` and `Active` are views (L2), state.json holds the team, not
the tasks' places: `format`, `config`, `counters`, `spend`, `order`,
`members` (role settings, cost), `limits`, `leadQueue` and `leadCut` (the
Lead's mailbox, a proof for the `lead` lane, not a place), `sessions`
(roles and open tasks only, §4), `folds`, `pins`, `scaleLog`/`scaleSeq`/
`scaleTold`, `told`, and the new `tidy` (last sweep, last branches card)
and `lookAt` (last weekly look, §5). Gone: `queue`, `active`, `running`.

The owner's order of the line (task_move, T-38) moves into each task:
`Item.Rank`, a number; "move T-7 first" gives T-7 a rank below the first
one's. It is part of the task's place, so it lives in the task's file.

### 3.4 The moves log, one file per month

`.rig-roll/logs/moves-2026-12.jsonl`, one `MoveLine` per line, appended
(L1's `moves.log` is split into months by the F1 upgrade). The tidy log
(§4) is `logs/tidy-<month>.jsonl` beside it. A line is about 180 bytes; at
20 moves a task and 100 tasks a month that is about 360 KB a month. Both
are kept for ever; a month can be read or removed by hand as one file. A
task's history reads the months from its `Created` on.

### 3.5 The archive

- A task in `done` whose `LaneAt` is more than 30 days old moves, with its
  work items, from items/ to `items/archive/` (one rename per file, the
  task file last). This happens in the daily sweep (§4).
- Archived files are not loaded at start and not in `f.items`. They are
  read only when a list, a search or a figure asks for them: the page's
  "Show older" under Done and its search, `task_list` with `archived: true`,
  Results and the Flow page, and any id lookup that misses `f.items`.
- Done is final (T-100), so an archived task is read and found, never
  reopened, moved or written to: each is refused in plain words. Nothing
  moves back from the archive.
- `counters` in state.json keep ids from being used again.
- conversations/T-n/ stays where it is: prompts name those files by path.
- Stopped tasks are not archived; they wait for the branches card (§4).

### 3.6 One process per folder

Rule 5 says one process, and nothing checks it today. Build F1 adds
`.rig-roll/hub.lock` (made with `O_CREATE|O_EXCL`, holding the pid and the
port; no new dependency, works on Windows). On start, a lock whose pid is
alive and whose port answers rig-roll's status call stops the second hub
with "This team is open in another rig-roll at port 4680." A stale lock is
taken over and logged.

## 4. Tidy-up (rule 6)

### 4.1 What a task owns

One function, `owns(it) Owned`, in a new `internal/factory/tidy.go`, names
everything a task has on disk and in git, in two parts:

- **record** (kept while its file exists, in items/ or the archive): the
  task and work item files, conversations/T-n/, the uploads its blocks
  name;
- **work** (kept only while it is open): worktree folder and git entry,
  branch, Pi session files and their `Sessions`/`SessionCost` entries,
  Lead turns and their lead-mail files, the copy and memory it holds.

`tidy` works out a plan, what no task owns (or no open task, for work),
then carries it out one removal at a time. The plan is never saved; each
sweep works it out again, so `tidy` can run any number of times. It runs
at start, once a day, when a task leaves an open lane (for that task
only), and on "Tidy now".

### 4.2 A rule for every row

| # | When it goes | Who |
|---|---|---|
| I1 | Never deleted. Moves to items/archive/ 30 days after `done` (§3.5). | tidy (daily) |
| I2 | With its task, to the archive. A work item whose parent is gone stays (it is a record). | tidy |
| I3 | C-n conversations: archived like a task, 30 days after done. Team items: kept. | tidy |
| I4 | A `.*.tmp` in any .rig-roll folder older than one minute (at start: all, since nothing writes yet). | tidy (start, daily) |
| I5 | Never; stays with the task's file. A folder with no task file in items/ or the archive is removed. | tidy |
| I6 | **Merged**: at once. **Stopped, or closed without a merge**: when the copy's turn on it has ended, work not committed is committed on the branch, then the folder goes (today a stop while running keeps it; this fixes T-87). `done` without merge, refused, nothing built: at once, as today. A folder under tasks/ no open task owns: removed. | the move to done/stopped; tidy for leftovers |
| I7 | With I6; `git worktree prune` once per sweep. | tidy |
| I8 | **Merged**: at once, with `git branch -d` only, so git itself confirms it is merged into its base; if git refuses, it stays and the sweep says why. **Not merged**: kept. Kept longer than 30 days after its task ended: one card to the owner listing all such branches (task, title, last commit, commits ahead of base): Yes deletes them all (`git branch -D`), No keeps them all for another 30 days, Other names those to keep. This card always waits on the owner, also in auto mode: the Lead never answers it. A branch checked out in any worktree (I23) is never deleted. | merge step; tidy + owner |
| I9 | With I6; the process when the copy's Pi ends, as today. | testtools.go |
| I10 | With the archive, 30 days after the task was done, what it cost written down first; never for an open or stopped task; at once for a session of a task that no longer exists. | tidy |
| I11 | With I10; at once for an entry whose task is not open and whose file is gone. | tidy |
| I12 | With I10; its cost is already in `Cost`. | tidy |
| I13 | As today (§9 c drops turns on a hand move); a turn whose task is in no open lane: dropped. | lanes.go, tidy |
| I14 | With its turn; a file with no turn in `LeadQueue`: removed. | tidy |
| I15 | Gone as a store in L2 (views). | — |
| I16 | As today. | stuck.go |
| I17 | When no item (open or archived), no Lead turn and no events log names it, and it is older than 30 days. | tidy |
| I18 | Not a task's; left alone. A check worktree left dirty by a crash is reset by the next check, as today. | — |
| I19 | Raw output and stderr: one file per day (`logs/agents/<copy>-2026-12-23.jsonl`, `.stderr.log`), removed 7 days after its day ended; a month file from before T-178, 7 days after its last write. `logs/agents/<role>.events-<month>.jsonl` (the chat the page shows): one file per month, kept. The page reads the last 2,000 lines, from as many months as that takes. | tidy |
| I20 | The prompt file of a copy that does not run. | tidy |
| I21 | Kept, one file per month (§3.4). | — |
| I22 | Released at the stage's end as today; the watchdog also checks the other way: a busy copy whose task is not in that copy's work lane is released (§5 S1). Built in T-157. | watch.go |
| I23 | The shared folder is put on a detached HEAD at the base when it next starts, so it holds no task's branch. | factory open |
| backups | `.rig-roll/backups/format-*` and `.rig-roll/backups/notes-*` (before a retro's notes clean-up): kept 90 days, the newest of each kind always kept. | tidy |
| Go's build cache | Not in .rig-roll, but the team fills it: Go compiles a package once per folder, so a worktree per task wrote 42 GB in a day (measured Dec 23), and Go itself trims after five days. For a Go project (go.mod), files of `go env GOCACHE` that no build has used for 3 hours go; entries that are folders (cached programs) are left to Go. The cache is the whole machine's. With it go `go-build*` work folders in the temp folder that are 3 hours old and that no running program was started from (`pgrep -f`): a go command that is killed leaves its folder, and Pi kills a member's command when the turn is stopped. A stopped check is interrupted first, so its go commands remove theirs. | tidy (start, daily, each task's end); check.go |

Every removal is one line in `logs/tidy-<month>.jsonl`: time, what, the
task, why ("merged 3 days ago"), and the result. A removal that fails
writes its reason and is tried at the next sweep.

### 4.3 Settings: Tidy

A section "Tidy" in Settings shows what the next sweep would remove, from
the plan, grouped (worktrees, branches, sessions, files) with the size,
and what it keeps and why. A button "Tidy now" runs the sweep and shows its
log lines. New calls: `GET /api/f/{id}/tidy` (the plan) and
`POST /api/f/{id}/tidy` (run it); the Lead's side is `team_settings` with
`tidy_preview` and `tidy` (a row in internal/web/actions.go, so the
coverage test holds). Unmerged branches are removed only through the
owner's card, never by "Tidy now".

### 4.4 When a sweep stops halfway

The plan is worked out fresh each time and every removal is final on its
own (a folder, a file, a branch), so a sweep cut short by a crash or an
error leaves the rest for the next one; nothing is half removed. Order
within one task: worktree before branch (git refuses to delete a branch
still checked out), the session file before its state.json entry. If the
entry goes first and the file stays, the next sweep finds a file no entry
owns; if the file goes first, an entry of a closed task. Either way the
next sweep finishes it.

### 4.5 When a copy still works in a folder that is due

The sweep passes it over, as `dropWork` does today, and does not stop the
copy. Settings lists it under "Kept for now: Builder-1 still works in
tasks/T-87". When that copy's turn ends, the task's own sweep runs
(§4.1), so it does not wait a day.

## 5. Stale state (rule 7)

| # | Kind | How it is noticed | Who acts | What happens | Limit |
|---|---|---|---|---|---|
| S1 | The lane says work but nobody works (lanes spec §4) | Watchdog pass: no proof; also a copy busy on a task in another lane | rig-roll | Repair twice, then a card for the owner; the copy is released | 2 passes of 30 s for a task that is driven, else 1; a running Lead turn after 20 min (`leadPatience`). Built in T-157 (watch.go) |
| S2 | An answer comes after the task moved (§9 b) | `Gen` noted before every wait and compared after | rig-roll | Dropped, one line in the moves log | Any answer from an older `Gen` |
| S3 | The page shows an old board | Each item event carries a list number, one up per item event of the team; the page also re-reads after a lost connection, a reset or 60 s hidden. Built in T-155. A hand move carries the lane it saw (§9 d). | the page; the server | A missing number: the page reads the whole list again: the list, the board and the open task. A move whose lane is not the task's now is refused with the lane it is in now and changes nothing; the page then reads the list again. | 1 missing number; 60 s hidden |
| S4 | A task sits long in one lane | `LaneAt` against the limit of its lane kind; its age is on every card | rig-roll tells, once per stay | Past the limit the age turns amber. Owner's lanes (owner, merging with a card): one count in the top bar, "3 tasks waited on you over 7 days". Others: listed in the Lead's weekly look. `Item.AgeTold` = the `LaneAt` it was told for, so once. | waiting 3 days; blocked 14 days; a work lane 24 h; lead 1 h; owner 7 days; merging 45 minutes (T-127: a task not moving there, with no card, has its check run again after 2 min; still not moving 10 min after that, or a merge card unanswered 10 min in auto mode, or 45 min in the lane: one Lead turn of kind `stuck`, once per stay by `AgeTold`; with auto mode off the card counts toward "Waiting on you" and no turn is made); stopped 30 days (then the branches card); backlog: S5 |
| S5 | A backlog task older than 30 days | Weekly: `LaneAt` (or `Kept.At`) older than 30 days | the Lead | One Lead turn for all of them together, the weekly look: per task keep, start or close. Keep sets `Kept.At`; start moves to waiting; close moves to done. A line it does not answer counts as keep. A team with no Lead gets one owner card instead. Built in T-160 (stale.go) with T-164's question and answer lines; what T-164's turn asks is left out. | 30 days; at most one turn a week |
| S6 | A branch behind its base | At each stage start, and before the review and the merge card (T-71's `syncBase`) | rig-roll | Base merged into the branch; a clash goes to the Builder (T-71) | 0 commits behind at the merge card; at a stage start, behind by 50 commits, by 3 days, or on a file the branch changed |
| S7 | A task text written before the code changed | When it leaves waiting: when its request was written or last changed (`Item.Created`, `Item.Edits`) against when each task was merged; no `FiledAt` is saved, so older tasks work too (T-160) | the Lead, in the brief or size turn it already gets | The turn says "Since this task was written, T-89 (Lanes L1) and T-92 were merged. Check that the request still fits." What does not fit goes into the criteria, since the request is locked by then. No Lead: the first stage's prompt gets the line. Backlog cards show "written 41 days ago, 12 merges since". | Any merge since it was filed |
| S8 | Saved state after a restart (§9 l) | At open: format check, damaged files, then every task seated from its lane and one watchdog pass | rig-roll | Repairs as S1; a damaged file goes to the owner (§3.2); `LeadCut` told once (T-70) | One pass before any task starts |
| S9 | A task it needs was stopped (§5) | Watchdog on blocked tasks | the Lead | `LaneWhy` "T-a was stopped"; a note rides on the Lead's next turn, or the weekly look if none comes in 7 days | Once per task and need |

Notes for the Lead (S4, S9) do not make a turn of their own: they wait in
state.json and are put at the head of the Lead's next turn, whatever its
kind (`State.NotesTold`; built in T-152, the 7 days in T-160).

**Lead turns a week for a team with 50 backlog tasks: at most one**, the
weekly look, asked 7 days after the last one when the Lead is free, and
only when it has something to list. It carries the backlog tasks past 30
days (with 50 tasks kept once each, about 12 a week), the tasks past
their lane limit, and notes no turn took. S1 re-asks a turn that was owed
anyway; S7 and S9 ride on turns that happen anyway; S2, S3, S6 and S8 are
rig-roll's alone. So the rules cost one turn a week, or none in a quiet
week.

## 6. The board

This replaces the lanes spec's §8 as the design of the board. T-99 is the
first build of it and is taken as it is filed.

- **Columns**: the lanes of §2.1 in their order, Backlog first, Done and
  Stopped folded at the right. The server lists them; the page holds no
  list of lanes and no table of moves.
- **Cards**: id, title (wrapped), the lane's owner, `LaneWhy`, age in the
  lane (amber past the limit, §5 S4), a yellow edge when the owner is
  asked anywhere; later the marks and lines for `Needs` (L4). As in the
  mock the owner accepted, .rig-roll/mocks/index.html (T-99 copies it to
  docs/mockup/board.html).
- **Moving**: a card's "Move to" menu, and drag, offer only the lanes the
  server lists for that card. A move sends the lane the card showed.
- **A click on a card** opens that task's chat as a panel on the right,
  the board still behind it; the panel's full-screen button opens the
  full-screen chat, one click away.
- **The switch**: Board is an entry of the top bar's switch,
  Tasks | Chat | Board (T-90 built Tasks | Chat; T-99 adds Board).
- **Same data as the task list**: the board reads the same list call and
  the same events; it is another drawing of them.

Every call and event the board uses:

| Call or event | What for | New? |
|---|---|---|
| `GET /api/f/{id}` | the list: lanes (id, name, kind, owner) and per task its lane, why, owner, age, rank, allowed lanes | the list call (T-99 adds the lane fields) |
| `GET /api/f/{id}/events`, kind `item` with `ItemSummary` | a card changed, with the list number (`list`, W2) | the event stream (as today) |
| `GET /api/f/{id}/events`, kind `reset` | a new server: read the list again | as today |
| `POST /api/f/{id}/items/{item}/move` with `lane`, `seen`, `sure` | the hand move, `moveByHand` as the owner | the hand move (T-99) |
| `GET /api/f/{id}/items/{item}`, `POST /api/f/{id}/say` | the chat panel | no: the task view's own calls, unchanged |

Nothing else is new. The page's lane names, colours (by the stage's role)
and menus come from the list call.

**Later (named, not designed here):** a board over all teams on the hub's
home page, one column per kind of lane (park, line, work, ask, merge,
end), each card with its team. It reads the hub's own list and events.

## 7. The builds

| Build | What it carries | Merged before it | Its tests |
|---|---|---|---|
| **L1** (T-89, building) | As T-89 builds it: `Lane` and its fields, `shift`/`move`/`track`, `moveByHand` (§9), moves.log, `laneOf`, the watchdog pass. Unchanged by this spec. | T-70, T-71, T-73, T-74 | As in the lanes spec. |
| **T-99** (already filed) | The board on L1's lanes: list fields, the hand move route, Tasks \| Chat \| Board, cards, menu, chat panel, the mock copied. | L1 | As filed in T-99. |
| **F1** Store | Format number, backup and one-time upgrade (§3.2); damaged files to items/damaged/ with a card; hub.lock (§3.6); logs per month: moves, tidy, agents (§3.4, I19; raw output and stderr per day, kept 7 days, since T-178). | L1 | Upgrade from a copy of today's .rig-roll keeps every task; a crash midway (killed between files) upgrades on the next start; a newer format refuses to open and writes nothing; a damaged file is moved and carded; a second hub on the folder is refused; moves.log split by month. |
| **L2** One source | Built in T-138 (hub design §4.3, §4.6; the Lead's first turns on a new task keep their slot). As the lanes spec: every list reads `Lane`; `Queue`/`Active`/`f.lines`/`f.merges` are views; `drive` frees its slot in lead/owner; Continue on any stopped task. Plus `Item.Rank` for the line's order (§3.3), `Lane` written first and `Paused`/`State` derived (rule 2 turned round). Format 3. | F1 | As the lanes spec; T-38's reorder tests pass on `Rank`; state.json has no `queue`/`active` after the upgrade. |
| **L6** Lanes per stage | Built in T-153. §2: lane per stage, kinds, the table of §2.2, missing lead/merge, the carry-over of §2.4 (format 4), Solo's stage in its own lane. The board folds the lanes the server marks. | L2 | The table expanded with planning/building/reviewing equals L1's `laneMoves`; **L1's random invariants test runs once per template** (factory/, starter, debug, solo) and once with no git; lanes listed per team as in §2.1; carry-over of each old name, of `LanePrev`, of a gone stage; the rename keeps `Gen`; a hand move to `lead` on a team with no Lead is refused. |
| **L7** Backlog | §2.3: the lane, `task_create` lane, link "Into", the new-task box, task_list's line, not counted as open. | L6 | A backlog task never starts by itself; it does not take a slot; `task_create` files into it; a link lands there; only the owner or the Lead moves it out. |
| **L3** Watchdog per lane | Built in T-157 (hub design §4.3). The lanes spec's L3, with proofs by kind; the busy-copy check both ways (S1, I22). | L6 | One per kind: remove the proof, see the repair, then the card; a busy copy on a moved task is released. |
| **L4** Needs | As the lanes spec; S9's note rides on the next turn. | L2 | As the lanes spec; S9 told once. |
| **T1** Tidy | Built in T-156 (hub design §4.9; it says where the build differs: git's records are forgotten one by one, not with `prune`). §4: `owns`, `tidy`, every rule of §4.2, the branches card (owner only), the stop that drops the worktree (I6), the shared folder detached (I23), Settings Tidy and its calls and Lead verbs, the tidy log. | F1, L2 | Every row of §4.2 has a test named after it; a sweep killed halfway finishes on the next; a folder with a working copy is kept and listed, then removed when the turn ends; `git branch -d` refusing keeps the branch; the branches card is never answered by the Lead; tidy twice in a row removes nothing the second time; T-87's case (stopped while running) leaves no folder. |
| **A1** Archive | Built in T-158 (hub design §4.10). §3.5, format 5; sessions with the archive (I10–I12). | T1 | A done task 31 days old is archived with its work items and not loaded; a list with older tasks, a search and a look-up of its id read it; Reopen and a message to it are refused; ids are not reused; the figures stay the same; a move cut between two files is finished by the next sweep. |
| **W1** Stale rules | Built in T-160 (hub design §4.3). §5: S4 ages and limits, S5 the weekly look, S6 at stage start, S7 and its line, notes riding on the next turn. | L7, L3, T1 | One per row of §5 (named after the row); a team with 50 backlog tasks gets one Lead turn in a simulated week and none in a quiet one; told once per stay. |
| **W2** Board in step | Built in T-155. The list number on item events and the re-read (S3); a refused move reads the list again. The age in amber, Backlog first and the stage lanes were built before it (T-127, L7, L6). | T-99, L2, W1 | A dropped item event makes the page re-read the list; a drag from an old board is refused with the lane it is in now. |
| **Later** | The home-page board over all teams (§6). | W2 | — |

Every rule and row, with its build:

| Item | Build |
|---|---|
| Rule 1 | L1 (the field), L2 (views, `Rank`) |
| Rule 2 | L1 (the door), L2 (lane first) |
| Rule 3 | L6, L7 |
| Rule 4 | L1 (watchdog), L3 |
| Rule 5 | F1 |
| Rule 6 | T1, A1 |
| Rule 7 | L1 (S2, S8), L3 (S1), W1, W2 |
| I1, I2, I3 | A1 |
| I4, I5, I7, I8, I9, I13, I14, I17, I20, I22 (release on move), I23, backups | T1 |
| I6 | T1 (stop and leftovers; merge as today) |
| I10, I11, I12 | A1 (with the archive), T1 (orphans) |
| I15 | L2 |
| I16, I18, I21 | as today (I21 per month in F1) |
| I19 | F1 (per month), T1 (removal), T-178 (raw output and stderr per day, kept 7 days) |
| I22 (busy copy check) | L3 |
| S1 | L1, L3 |
| S2 | L1 |
| S3 | T-99 (`seen`), W2 (list number, re-read) |
| S4, S5, S6, S7 | W1 |
| S8 | L1 (seating, watchdog), F1 (format, damaged files) |
| S9 | L4 |

## 8. What goes away

Once every build is in, these saved fields and this code can be deleted:

- Saved: `State.Queue`, `State.Active`, `State.Running` (L2);
  `Run.Paused` and `Item.State` as stores (L2; derived for old readers,
  then dropped); `MemberState.SessionID`, `Handover`, `Fresh`, `Work`
  (old fields, read once); moves.log as one file (F1); L1's three lane
  names (L6, gone).
- Computed copies of the place: `Item.Stuck`, `Item.Active`, place.go's
  `TaskPlace` and `places()` (a reader of `Lane` instead), `f.lines` and
  `f.merges` as stores (views), `mergeAhead`'s scan of cards.
- Code: stuck.go `sweepStuck`, `stuckOf`, `notInLine` (the watchdog and
  the lists cover them); `laneNow` and `track` (L2: the lane is written
  first); `laneOfStage` and `workLanes` (L6, gone); `resumeRuns` putting tasks
  back by number (seated from lanes); `dropOrphanTurns`' orphan test (the
  lane check, lanes spec §6); work.go `tidyWork` and `ended` (T1);
  `waitingToStart` reading `Summary`; `Queue`/`Active` in `QueueList`.
- The upgrade steps of §3.2 stay one release after the last team was
  upgraded, then go too.

What is left that says where a task is: **one saved store, `Item.Lane`**
(with its parts `LaneWhy`, `LaneOwner`, `LaneAt`, `LanePrev` and the
order `Rank`, all in the task's own file). `Run.Step` and `Run.Stage`
stay as the engine's bookmark inside the lane (which Lead turn is due, or
which stage of a lane runs); they never decide the lane: on load and on
every hand move `seatRun` writes them from the lane, and a test checks
they agree with it.
