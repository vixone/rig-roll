# Lanes: every task sits in exactly one lane with one owner

Date: 2026-12-22 · Task: T-76 · Status: design, no code yet

The owner wants tasks to move like cards on a Jira board: a task is never
"stuck", it always sits in exactly one lane, the lane says who must act next,
and a task only moves from one lane to another. Tasks can also wait on other
tasks. A full-screen board comes later.

## 1. What exists today

A task's place is not one field. It is spread over these stores:

| Store | Where | What it says |
|---|---|---|
| `Item.State` | items/T-n.json | open, waiting (a card is open), done |
| `Item.Ended`, `Item.Summary` | items/T-n.json | how it ended; free text, which code also reads (`waitingToStart`) |
| `Run.Step` | items/T-n.json | start restart size work gates conflict route report merge done |
| `Run.Stage`, `Run.Paused` | items/T-n.json | stage in flight; decision, stopped, declined, closed |
| `Run.Conflict`, `Item.Checking`, `MergeCommit` | items/T-n.json | a clash being fixed, a check running, the merge made |
| `State.Queue`, `State.Active` (old `Running`) | state.json | the line, and the tasks being driven now |
| `State.LeadQueue` | state.json, leadq.go | Lead turns; a driven turn is tied to a step by `turnStep` |
| Open cards | `Item.Decisions` | `To=="lead"` means the Lead holds the card |
| Holds | `Config.StoppedOn`, scaling's highest hold | spend limit; a role at its highest |
| `f.lines`, `f.msgWait`, `f.merges` | memory only (side.go) | who waits for a copy; the merge line |
| `Item.Stuck` | computed on the copy | open, yet in none of the above |

How the lists are built: `task_list` (queue.go `QueueList`) prints `Active`
as "Running" and the raw `Queue` as "In line" with `waitWord`; the page
reads `Summary`, `State` and `Stuck`; Team size counts `f.lines` per role;
`slots()` adds up each role's highest, not the copies that run.

Where two stores can disagree (each was seen or is possible):

1. `Step=report` with no Lead turn. `dropOrphanTurns` drops a driven turn
   when its task is not in `Queue`, or when the step moved on. The report
   turn is asked inside `drive`, so the task waits on a call that is gone.
   This is the likely cause of T-62 waiting for ever after review.
2. `Paused=decision` with no open card. `sweepStuck` mends it only at start.
3. `Paused=closed` while `State` is open ("stuck: closed but open").
4. A task in `Queue` and `Active` at once, or in neither (`Stuck`).
5. `resumeRuns` puts started tasks back in `Queue` by number, so a task at
   report or merge prints as "In line (waiting)" behind newer running ones.
6. `task_list` (Queue/Active), Team size (`f.lines`) and the page (Summary)
   each count running tasks from a different store.
7. Continue tests `Paused`: a task with `Paused==""` that nothing drives is
   refused with "has not stopped", although nothing will ever move it.
8. A task waiting in `drive` on a Lead turn holds a slot in `Active`.
9. `f.lines` and `f.merges` live in memory only; after a restart they are
   rebuilt from guesses (`mergeAhead` scans the cards).

(T-71's place.go, built since, computes one `TaskPlace` from these stores
for the lists, which removes faults 5 and 6 from the lists but not from the
stores themselves: the place is still derived, not saved.)

Cause, confirmed in the code: no single field says where a task is, so each
reader guesses from a different mix of these stores.

## 2. The lanes

One new field, `Item.Lane`, with `Item.LaneWhy` (plain text) and
`Item.LaneOwner` (the copy or role, when there is one). It is the only
source for the page, `task_list`, `team_read` and Team size.

| Lane | Owner | Moves out when |
|---|---|---|
| `waiting` Waiting to start | rig-roll | a slot and a copy of the first stage's role are free |
| `blocked` Blocked by another task | rig-roll | every task it needs is merged |
| `planning` Planning | the Analyst copy | the stage hands over |
| `building` Building | the Builder copy | the stage hands over |
| `reviewing` Reviewing | the Reviewer copy | the stage hands over |
| `lead` Waiting on the Lead | the Lead | the size, route, gate or report turn answers, or the Lead answers its card |
| `owner` Waiting on the owner | the owner | the card (any kind but merge) is answered |
| `merging` Merging and check | rig-roll, then the owner | merged, the owner says No, or a clash goes back to Building |
| `done` Done | nobody | the owner or the Lead reopens it |
| `stopped` Stopped | the owner or the Lead | Continue or close |

The three work lanes come from the stage's role, not its name: a stage of a
role with no lane of its own (Fixer, Builder2) shows in Building, with the
role named as owner. The merge card is shown in Merging, with
`LaneWhy` "Waiting for your Yes to merge", so the owner sees it there and
the board keeps merges together.

What is not a lane but a reason (`LaneWhy`) in one:
- spend limit or a role at its highest: Waiting to start, "Held: …";
- waiting for a free copy after a stage: the next work lane, "Waiting for a
  free Builder"; the copy is named once it starts;
- a merge ahead of it: Merging, "After T-n's merge";
- a failed check or a merge clash: Merging; a clash sent back for a fix
  moves to Building with "Fixing the merge clash";
- a Lead-held card in auto mode: Waiting on the Lead, "Card D-n".

`Run.Step` stays as the place inside the blueprint (which turn or stage
comes next). `Queue`, `Active`, `f.lines` and `Stuck` become views built
from `Lane` (plus the start order, `Item.LaneAt`); they are no longer saved.
`Run.Paused` and `Item.State` are kept only as old fields read once (§7).

## 3. The moves

One function makes every move: `f.move(it, to, who, why)` in a new
`internal/factory/lanes.go`. It holds `f.mu`, checks the pair against the
table below, sets `Lane`, `LaneWhy`, `LaneOwner`, `LaneAt`, writes the item
atomically (temp file + rename, as `saveItem` does), appends one line to
`.rig-roll/moves.log` (time, task, from, to, who, why) and sends the page
event. A move the table does not allow is an error, logged and shown to
whoever asked. No other code sets `Lane`; a test greps the package for
`.Lane =` outside lanes.go.

Allowed moves (`who`: rig-roll, a copy, lead, owner):

- waiting → blocked, planning, building, reviewing, lead (size or brief turn), stopped
- blocked → waiting, stopped
- planning, building, reviewing → any work lane, lead, owner (a member's card), merging (blueprint ends), stopped
- lead → any work lane, owner (the Lead passes a card on), merging, done (Lead closes as not needed), stopped
- owner → any work lane, lead, merging, waiting, stopped
- merging → done, building (clash fix), owner (No to merge, failed check kept), stopped
- stopped → waiting, blocked, the lane it stopped in (Continue), done (close)
- done → waiting (reopen)

By hand: the owner (page) and the Lead (`task_move` gains `lane`) may make
any move in the table. Moving by hand into a work lane restarts that stage;
into `lead` queues the turn the step needs.

How the pieces fit: a Lead turn is the `lead` lane plus a `LeadTurn` with
the task's id; a card is `owner` (or `lead` when `To=="lead"`) plus the
`Decision`; a hold, a clash and a check are a `LaneWhy`. `drive` no longer
blocks a slot while it waits on the Lead or a card: it moves the task and
returns, and the answer moves it on.

## 4. Never stuck

A watchdog (`f.watch`, every 30 s and once at start) checks each open task
for proof that its lane's owner will act:

| Lane | Proof | When it is missing |
|---|---|---|
| waiting, blocked | rig-roll's own rule (slot free, needs merged) | re-run the rule now |
| planning / building / reviewing | a copy holds the task and the stage runs, or the task is in that role's wait | put it back in the role's wait |
| lead | a `LeadTurn` for this task of the kind `Run.Step` needs, or an open card with `To=="lead"` | queue the turn again |
| owner | an open card with `To=="you"` | move to `owner` with a new card "Nothing was asked; what next?" |
| merging | a merge running, an open merge card, or a place in the merge line | ask the merge card again |

A repair is tried twice. If the proof is still missing after the second,
the task moves to `owner` with a plain `LaneWhy` ("The Lead did not answer
the report turn twice. Continue, or move it by hand.") and a card. So the
worst case is a card for the owner, never silence. Each repair is a line in
moves.log (from = to, why = the repair).

After a restart, every open task is seated from its saved `Lane`: work lanes
go back into their role's wait, `lead` re-queues its turn, `merging`
rebuilds the merge line in `LaneAt` order. Nothing is guessed from Summary.
Continue works on any task in `stopped` and on any task the watchdog moved
to `owner`; it is never refused with "has not stopped".

## 5. Dependencies

`Item.Needs []string`: "T-b needs T-a". T-b sits in `blocked` until every
needed task is merged (`Ended == merged`), then moves to `waiting` by
itself, with who = rig-roll. Merged, not just done: a later task builds on
the code, and done-without-merge (the owner said No) gives it nothing.

- Set by `task_create` and `task_edit` (`needs: ["T-60"]`), and on the page
  in the task's Edit form ("Needs: T-60"). Only while the task has not
  started; a started task can be moved to `blocked` by hand.
- A cycle (direct or through others) or an unknown id is refused with a
  plain error ("T-a already needs T-b").
- Shown as "Needs T-60 (Reviewing)" on the task and in task_list.
- If a needed task is stopped or closed without merging, T-b stays
  `blocked` with `LaneWhy` "T-a was stopped" and the Lead is told once; the
  owner or the Lead drops the need or stops T-b.
- The Lead's prompt says: use `needs`, not "needs T-60 merged" in the text.

## 6. Work already filed

This spec was written on a branch from before these were merged; they
have since been built on their own branches (T-70 6c71697, T-71
6817754..faaa9c1, T-73 10eced5, T-74 03535b5). The lanes build on them;
nothing is done twice.

- T-70 (Lead mailbox, routing without the Lead, `pruneLeadQueue`): builds
  on. Routing by verdict becomes a direct move reviewing → merging; the
  mailbox is the proof for the `lead` lane; `pruneLeadQueue`'s "orphan"
  test is replaced by the lane check (a turn is kept while its task is in
  `lead`).
- T-71 (place.go `TaskPlace` phases, started first, drain, clash.go):
  folded in. `places()` is the nearest thing to a lane today, but computed
  from the stores on every read. L1 turns its phases into the saved
  `Lane` and `places()` into a reader of it; "started first" becomes "pick
  from `waiting` only while started tasks have their slots". The drain and
  clash.go stay; they call `move` instead of setting steps.
- T-73 (the brief, step size, kind "brief"): builds on unchanged; the
  brief turn is the first `lead` move from `waiting`.
- T-74 (`Reply`/`replyCopy`): changes a little: `replyCopy` reads
  `LaneOwner` (the copy in a work lane, else the Lead) instead of the busy
  map.

## 7. Moving the live team over

On load, a task with no `Lane` is seated once by `laneOf(old)`, in order:

1. `State=="done"`: `done`, or `stopped` when `Ended` is closed.
2. `Paused` stopped, declined or closed: `stopped`.
3. an open card: `lead` if `To=="lead"`, `merging` if kind merge, else `owner`.
4. `Step=="merge"`: `merging`; `Step` size, route, gates, report: `lead`.
5. `Step=="work"` (or in `Active`): the lane of `Run.Stage`'s role.
6. in `Queue` with `Step` start: `waiting`.
7. anything else: `owner`, `LaneWhy` "Moved to lanes; its place was unclear."

Each is logged as a move from "old". Old state.json still loads; `Queue`
and `Active` are read for rule 5–6, then no longer written. A test loads a
copy of today's .rig-roll (items + state.json) and checks that every open
task gets exactly one lane and none is lost.

## 8. The board (later)

A full-screen view from the hub's factory page: one column per lane, left
to right in the order of §2 (Done and Stopped folded at the right), tasks
as cards (id, title, owner, `LaneWhy`, age in lane), a small mark and line
for each `Needs`, drag a card to a lane to move it by hand (only to lanes
the table allows; others are greyed). Note for
docs/mockup/hub-and-factory.dc.html: add a "Board" button next to the task
list and a board screen as above; built only after L1–L4.

## Build order

- **L1. The lane field and the one move function.** On top of hub with
  T-70/T-71/T-73/T-74 merged. `lanes.go` (`move`, the table, moves.log),
  `laneOf` migration, the engine calls `move` at every step change. Tests: every allowed move works and others fail; the
  grep test; the migration test on a copy of today's state; **the T-62
  replay**: a task saved at `Step=report`, lane `lead`, with no Lead turn,
  reopened: within one watchdog pass the turn is queued again, and with a
  Lead that never answers it ends in `owner` with a card, never staying put.
- **L2. One source for every list.** task_list, team_read, Team size,
  `slots()`, the page and Continue read `Lane`; `Queue`/`Active`/`f.lines`
  become views; `drive` frees its slot on `lead`/`owner`. Tests: a started
  task is never listed behind a new one; the three lists agree on a mixed
  team; Continue works on a watchdog-moved task.
- **L3. The watchdog per lane.** Proofs and repairs of §4. Tests: one per
  lane, removing the proof and seeing the repair, then the owner card.
- **L4. Dependencies.** `Needs`, cycle check, tool fields, Edit form.
  Tests: unblock on merge, stay on No-merge, cycle refused, stopped need.
- **L5. The board.** After the owner has seen a mockup.

## Open questions (with the recommended answer)

1. Unblock on merged or on done? Merged (§5).
2. Keep `Run.Step`? Yes, as the place in the blueprint; `Lane` is the place
   on the board.
3. Watchdog interval? 30 s, plus at start and after every move into `lead`.
4. Show the merge card in Merging or in Waiting on the owner? Merging, with
   "Waiting for your Yes"; the top bar still counts it as waiting on you.
5. Does a hand move into a work lane restart the stage from scratch? Yes,
   with "You were moved here by the owner" as a note in the prompt.
6. Keep moves.log for ever? Yes; it is small, one line per move.
