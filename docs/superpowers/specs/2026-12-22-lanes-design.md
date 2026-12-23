# Lanes: every task sits in exactly one lane with one owner

Date: 2026-12-22 · Task: T-76 · Status: design; L1 built in T-89 (section 9 and 10 added then)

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
`slots()` is the limit on new tasks: only tasks that have not got past the
limit seat's last stage count against it, and a later seat with more than
twice its highest waiting also holds new tasks (T-111, `newTaskHold` in
place.go), so tasks waiting for review or merge leave the Builder free.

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

Since T-153 (build L6) `planning`, `building` and `reviewing`, here and in
the tables below, stand for the team's own work lanes: one per stage of its
blueprint, by the stage's name (task architecture spec, §2).

| Lane | Owner | Moves out when |
|---|---|---|
| `backlog` Backlog (T-147) | the owner or the Lead | one of them moves it to Waiting, or closes it; rig-roll never does by itself, but in auto mode it asks the Lead when the line is empty and carries out the answer (T-164) |
| `waiting` Waiting to start | rig-roll | a slot and a copy of the first stage's role are free |
| `blocked` Blocked by another task | rig-roll | every task it needs is merged |
| `planning` Planning | the Analyst copy | the stage hands over |
| `building` Building | the Builder copy | the stage hands over |
| `reviewing` Reviewing | the Reviewer copy | the stage hands over |
| `lead` Waiting on the Lead | the Lead | the size, route, gate or report turn answers, or the Lead answers its card |
| `owner` Waiting on the owner | the owner | the card (any kind but merge) is answered |
| `merging` Merging and check | rig-roll, then the Lead in auto mode, the owner with it off (T-127) | merged, the owner says No, or a clash goes back to Building |
| `done` Done | nobody | nobody: Done is final; more work is a new task (T-100) |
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

- backlog → waiting, done (closed, nothing merged) (T-147)
- waiting → backlog (by hand, while nothing has started), blocked, planning, building, reviewing, lead (size or brief turn), stopped
- blocked → waiting, stopped
- planning, building, reviewing → any work lane, lead, owner (a member's card), merging (blueprint ends), stopped
- lead → any work lane, owner (the Lead passes a card on), merging, done (Lead closes as not needed), stopped
- owner → any work lane, lead, merging, waiting, stopped
- merging → done, building (clash fix), owner (No to merge, failed check kept), stopped
- stopped → backlog (by hand; the branch is kept), waiting, blocked, the lane it stopped in (Continue), done (close)
- done → nothing. Done is final: no move, Reopen, Continue or message takes a task out of it; each is answered "T-5 is done. File a new task for more work." (T-100)

By hand: the owner (page) and the Lead (`task_move` gains `lane`) may make
any move in the table. Moving by hand into a work lane restarts that stage;
into `lead` queues the turn the step needs.

How the pieces fit: a Lead turn is the `lead` lane plus a `LeadTurn` with
the task's id; a card is `owner` (or `lead` when `To=="lead"`) plus the
`Decision`; a hold, a clash and a check are a `LaneWhy`. `drive` no longer
blocks a slot while it waits on the Lead or a card: it moves the task and
returns, and the answer moves it on.

## 4. Never stuck

A watchdog (`internal/factory/watch.go`, every 30 s and once at start)
checks each open task for proof that its lane's owner will act (built in
T-157; what the words mean is in the hub design, §4.3):

| Kind (lanes) | Proof | Repair |
|---|---|---|
| park (blocked) | a needed task is not merged, and every needed task exists | all merged: it starts at once. One that is gone cannot be mended, so the passes are only counted. A stopped need is a proof: the Lead is told once (S9) |
| line (waiting) | in line, or driven and worked on | put back in line |
| work (each stage) | in line, or driven and worked on | put back in line; a run that waits for nothing is let go first, with its copy |
| ask (lead) | an open card for the Lead, in line, or driven and worked on; a Lead turn over 20 minutes (`leadPatience`) is no proof | as for work; a late turn is only counted |
| ask (owner) | an open card for the owner | the card itself, at once: "Nothing was asked about T-n; what next?" |
| merge (merging) | an open merge card, in line, or driven and worked on | put back in the merge line; mergewatch.go then makes no repair of its own in this stay |

A copy held for a task that is not in that copy's own work lane is let go.

A repair is tried twice in one stay in a lane. If the proof is still missing after the second,
the task moves to `owner` with a plain `LaneWhy` ("The Lead did not answer
the report turn twice. Continue, or move it by hand.") and a card. So the
worst case is a card for the owner, never silence. Each repair is a line in
moves.log (from = to, why = the repair).

After a restart, every open task is seated from its saved `Lane`: work lanes
go back into their role's wait, `lead` re-queues its turn, `merging`
rebuilds the merge line in `LaneAt` order. Nothing is guessed from Summary.
Continue works on any task in `stopped` and on any task the watchdog moved
to `owner`; it is never refused with "has not stopped".

## 5. Dependencies (built in T-152, L4)

`Item.Needs []string`: "T-b needs T-a" (`internal/factory/needs.go`). T-b
sits in `blocked` until every needed task is merged (`Ended == merged`),
then moves to the end of the line in `waiting` by itself, with who =
rig-roll. Merged, not just done: a later task builds on the code, and
done-without-merge (the owner said No, nothing was built) gives it nothing.
In a team without git nothing is ever merged; there a needed task counts
once its run ended by itself.

- Set by `task_create`, `task_edit` and `team_task` (`needs: ["T-60"]`),
  and on the page in the task's Edit form (the field Needs). On an edit the
  list is the whole new one; an empty list drops them, no list leaves them.
  Only while the task has not started; a started task can be moved to
  `blocked` by hand.
- A task goes into `blocked` for its needs when it is made, when its needs
  change, and when it leaves the Backlog for Waiting. At no other time: one
  started anyway by hand (rule h of §9) stays in line, also when it is
  saved again with the same needs.
- The needed task's own move sets it off at once; the watchdog looks again
  every 30 s, so a merge just before a restart is not missed.
- An unknown id, the task's own id or a circle, direct or through others, is
  refused with a plain error and changes nothing ("T-3 already needs T-1
  (through T-2), so T-1 cannot wait for it."). A move to Blocked by hand
  refuses a circle too.
- Shown as "Needs T-60 (Reviewing)" on the task and on its card until it is
  done, and in task_list.
- If a needed task is stopped, closed or ends without a merge, T-b stays
  `blocked` with `LaneWhy` "T-a was stopped. Blocked: …" and the Lead is
  told once per task and need (`Item.NeedTold`), in a line at the head of
  its next turn, never in a turn of its own. The owner or the Lead changes
  the need or stops T-b; when T-a goes on again, T-b simply waits on.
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
- T-74 (`Reply`/`replyCopy`): removed by T-134 with the box under an open
  task.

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

## 8. The board (built in T-99, L5)

The look is the mock the owner approved, kept as docs/mockup/board.html.
What was built:

- **The view.** Board is the middle entry of the factory's top-bar switch,
  Tasks | Board | Chat, kept in the address as `?view=board`. It takes the
  full width: one column per lane, in the order of §2, with Backlog folded
  at the left (T-147) and Done and Stopped at the right as narrow rails
  that open on a click (an opened Done or Stopped draws its 30 newest cards
  and says "and N older ones"; Backlog draws all of its cards).
- **One read.** `GET /api/f/{id}/board` (`Factory.Board`, board.go) gives
  the lanes in order with their names and who acts in each ("The Analyst",
  "rig-roll starts it"), and every task with its lane, `LaneWhy`, who acts
  next (a copy such as Builder-1, You, rig-roll; Merged or Closed in Done),
  the time it came into the lane, the lanes a move by hand may take it to
  (`laneMoves`, so the page keeps no copy of the table) and whether a card
  of it waits on the owner. The page draws whatever lanes it is given: a
  lane id it has never seen is a column like any other, for the
  lanes named after a blueprint's stages that come later. On
  the board the owner's lane reads "Waiting on you" and Blocked reads
  "Blocked"; the Lead's tools keep `LaneName`.
- **Cards.** Id, age in the lane, title (wrapped), who acts next with that
  member's colour, and why. A card that waits on the owner has the yellow
  edge in every lane but Done and Stopped, and its lane's header says "1
  waits on you". All task text is set as text.
- **Move to.** A menu in the card's top row (shown on hover or focus, in
  place of the age) lists only the lanes the server allows. It sends
  `POST /api/f/{id}/items/{item}/lane` `{lane, seen}` with the lane the card
  showed; the route calls `moveByHand` as the owner (rule d holds). A move
  that would stop a member's stage (rule a) answers 409 with `stops` and a
  question; the page asks it ("Move it to Building anyway?") and sends the
  move again with `sure`. Every other refusal is a toast with its plain
  error. The route stands in the table of actions as `task.lane`; the
  Lead's side is `task_move` with a lane.
- **Live.** A move saves the task, which sends an item event on the
  team's stream; the page reloads the board with the factory.
- **The chat panel.** A click on a card opens its chat as a panel on the
  right, the board still in view behind it: the chat of the copy at work on
  the task, else the Lead's with the task open. Its header has the task's
  title, "Show in Tasks", Close (or Escape), and the chat's own full-screen
  button, which goes to the Chat view.
- **Moving cards.** Cards move by the Move to menu or by the Lead
  (`task_move`). Drag and drop was dropped by the owner on Dec 22 (E-84).
  Blocked in the menu asks "Which task does it wait for?" and sends that
  id as `need`.
- **An empty board.** When every open column is empty, one line stands in
  their place with the counts of the folded columns: "No task is open.
  97 done, 3 stopped: click a folded column to open it." The Backlog is
  counted there when it holds a task.
- **Needs (T-152).** A card, in every lane but Done, shows a pill for each
  task it needs with the lane that one is in, "Needs T-60 (Reviewing)":
  green once merged, amber when it was stopped or ended without a merge. The
  plain line "Blocked: it needs …" is left out there, since the pills say it.
- **Not built.** The mock's lines between a card and the ones it needs.

## 9. Moves by hand

The owner's condition (Dec 21): a move by hand, by the owner or the Lead,
never breaks the flow of a running task, and every edge case is settled
here before it is built. Each rule names the build that carries it. Every
rule that lives in `f.move` is L1.

A hand move is `f.moveByHand(who, id, to, HandMove{Seen, Stage, Need,
Sure})`: the Lead's `task_move` with `lane` (L1), the owner's board (L5).
It works under `f.mu`, checks everything first, and changes nothing when
it refuses; a refusal is one line in moves.log and a plain error to the
mover.

**a. A copy is mid-stage on the task (L1).** The move first tells the
mover what stops and changes nothing: "Moving T-5 stops Builder-1's stage
build. Its work so far stays on the branch. Move it again with sure to go
on." With `sure` the move ends that stage the way a stop does: the copy's
turn is ended (`m.stop()` after the lock is let go), the copy and the
role's wait are let go at once (`releaseTask`), the stage's work item says
"Stopped.", and what the copy wrote stays in the task's worktree and is
committed on the branch by the next check or stage. A task has one copy at
most: `takeMember` gives a task one copy of the stage's role, and the
move frees it before the task is seated anywhere else. A stage the Lead
works itself is not cut (its one session is shared); its answer is dropped
by rule b.

**b. Late answers (L1).** Every move raises `Item.Gen`. The engine notes
`Gen` before each wait without the lock (a stage's hand-over in
`tryStage`, a Lead turn for size, brief, gate, route or report, the check,
the merge, the clash check, the wait for a free copy) and compares after
it (`f.moved`). An answer from an older count is dropped and logged in
moves.log ("Dropped a late stage hand-over …", from = to), and the run
does nothing with it. A run card (gate, limit, route, merge, spend, hand,
lane) is stamped with the count it was raised at (`Decision.Gen`); an
answer to a card from an older count is refused and logged. A Lead turn
waited on by a task that left the `lead` lane is let go (its waiter gets
`errLeadDropped`), so the Lead's answer reaches no run.

**c. Leaving `owner`, `lead` or `merging` by hand (L1).** The open run card
is closed with Answer other, text "Moved by hand", `Used` and `Withdrawn`
(so no step ever acts on it), and the task's Lead turns of the driven
kinds are dropped (a running one is let go as in b). A member's question
card (`ask`) and a link card are not the run's: they stay.

**d. The lane the mover saw (L1).** `seen` is required. When the task is
no longer in it: "T-5 is now in Reviewing." Nothing changes. Two hand moves
at once are ordered by `f.mu`; the second one fails on `seen`.

**e. `merging` (L1).** While rig-roll merges the branch into the owner's
checkout (`Item.Merging`, set around `worktree.Merge`, never saved) every
move is refused: "T-5 is being merged now. Wait for it to end." A running
check is stopped (each task's check has its own cancel), the task's
`CheckStopped` is set, and the check runs again when the task comes back
to `merging` or the review.

**f. Skipping a stage by hand (L1).** A move from a work lane or `lead`
straight to `merging` writes `Run.Skipped`: the stages the blueprint
would still have run from where the task was and that did not run. The
merge card's evidence starts with "Not reviewed: review (Reviewer) did not
run; T-5 was moved to the merge by hand." (or "Not run: …" for a stage
that is not a review). `Skipped` is cleared when the task is merged, or
when it goes back to a work lane.

**g. `done` by hand (L1; needs L4).** `done` by hand means closed, not
merged: `Ended` closed, the branch kept, the worktree removed, open cards
closed. A task that needs it stays blocked (§5, L4). Done is final
(T-100): a task in Done, merged or not, is never reopened, by hand, by
Reopen, by Continue or by a message to it; each is refused with "T-5 is
done. File a new task for more work." and changes nothing, not even
moves.log. More work is a new task. Stopped still goes back to waiting.

**h. `blocked` (L1 rule; L4 needs).** In by hand needs a named need: a
task that exists, is open and is not the task itself (`need`), kept in
`Item.Needs`; without one the move is refused ("Name the task T-5 waits
for."). Out by hand to `waiting` is "start anyway": logged as such, with
`Needs` kept and still shown. The watchdog moves a blocked task to
`waiting` once every need is merged (the rule of §5).

**i. Into a work lane with no free copy or under a hold (L1).** The move
only seats the task: `Run.Step` work at the stage, and the task in line.
The engine then takes a copy with `takeMember` as for any stage, so the
role's highest, the team cap, the spend limit (a spend card) and the
drain all hold, and the task waits in its lane with the usual reason.

**j. `Run.Step` follows the lane (L1).** One table in lanes.go
(`seatRun`): a work lane is Step work at the named stage (or the first
stage of that lane, the current one when it is of that lane), with a note
"You were moved here by …" in the next prompt; `lead` keeps a Lead step
(size, gates, route, report) or becomes route (the Lead chooses the next
stage); `merging` is Step merge; `owner` is a run card of kind hand ("The
Lead moved T-5 to you. Go on?") with the run paused; `waiting` is Step
start for a task that has not started, else restart (round the blueprint
again on its branch); `blocked` and `stopped` pause the run; `done` closes
it. A task that has not started gets its branch and worktree first
(`begin`), as the start step does; if that fails the move is refused.

**k. Continue from `stopped` (L1).** `Item.LanePrev` is set on every move
into `stopped`; the hand move "Continue" is stopped → `LanePrev`. When the
run cannot go on there because its worktree or branch is gone
(`prepareWork` fails), the task goes to `owner` with a card of kind lane:
"T-5 cannot go on: <reason>. Start it again from today's base on a new
branch?" Yes starts it fresh (rule g), No leaves it stopped.

**l. Drain and crash (L1).** The saved `Lane` is the truth. A drain parks
the task in its lane (the engine stops before a stage, the lane does not
change). `move` writes the item (temp file and rename) before its line in
moves.log, so a crash leaves the old lane or the new one, never half. On
start every task is seated from its saved lane (resumeRuns puts the open
ones in line), then one watchdog pass checks each lane's proof and
repairs it (§4).

**m. `Run.Paused` and `Item.State` (L1, then L2).** In L1 they are still
written where they are written today, and `Lane` follows them: every
`saveItem` of a task asks lanes.go which lane the run now means
(`laneNow`) and, when it differs, moves the task there through the table
(`track`). A hand move writes them from the lane it chose (`seatRun`), so
the two never disagree; the random test checks `laneNow == Lane` after
every step. L2 turns this round: `Lane` is the only store and `Paused`,
`State`, `Queue` and `Active` are derived for old readers.

**n. Cases found beyond a to m (L1).**
- A move to the lane the task is in now is refused ("T-5 is in Building
  already"). A move of a work item, or of a task with no run, is refused.
- A task in the old shared worktree cannot be moved into a work lane while
  another task runs (it runs alone, `f.shared`).
- A hand move while a merge clash is being fixed (`Run.Conflict`) undoes
  the half-made merge in the worktree and drops the clash, unless it goes
  to `stopped` (kept, as a stop does today) or back to the Builder's own
  stage.
- Cards answered by auto mode go through the same path: the answer clears
  the pause and the next save moves the task.
- A spend card can be raised on a task that has not started, so
  `waiting` → `owner` is allowed; the watchdog's last resort is a move to
  `owner`, so `blocked` → `owner` and `stopped` → `owner` (rule k) are
  allowed too.
- A merge card answered with the owner's own words starts the run again
  (restart, then the Lead's route), and a resolved clash goes on to the
  review: `merging` → `lead`, `planning`, `reviewing` are allowed beside
  `building`.
- A stopped task goes on at whatever its run's step means: when the stop
  closed a card, the step asks again (a gate card becomes a Lead turn), so
  `stopped` → any open lane is allowed. A hand Continue goes to
  `LanePrev`.
- A stuck task closed by the Lead or the owner goes to `done` through
  `stopped` (two lines in moves.log), since a work lane may not go to
  `done` directly.
- A Lead turn of the driven kinds that runs longer than `leadPatience`
  (20 minutes) counts as no proof for the `lead` lane: after two passes the
  task goes to `owner` (the T-62 replay).
- A move by the engine that the table does not allow is refused like a
  hand move, logged, and the task keeps its lane; the random test fails
  on any such line.

The table of §3 with these additions (a lane to itself is no move; the
engine going from one stage to the next of the same lane keeps the lane):

| From | To |
|---|---|
| backlog | waiting, done |
| waiting | backlog, blocked, planning, building, reviewing, lead, owner, stopped |
| blocked | waiting, owner, stopped |
| planning, building, reviewing | another work lane, lead, owner, merging, stopped |
| lead | planning, building, reviewing, owner, merging, done, stopped |
| owner | planning, building, reviewing, lead, merging, waiting, stopped |
| merging | planning, building, reviewing, lead, owner, done, stopped |
| stopped | backlog, waiting, blocked, planning, building, reviewing, lead, owner, merging, done |
| done | (none: Done is final, T-100) |

## 10. Where the run's place changes today, and the move for each

Every one of these goes through `track` in L1 (it is followed by a
`saveItem`); the move it makes is named. Hand moves go through
`moveByHand`.

| Place (internal/factory) | What it sets | Move |
|---|---|---|
| engine.go `drive`: prepareWork fails | Paused stopped | → owner, card kind lane (rule k) |
| engine.go `drive`: a step fails | Paused stopped | → stopped |
| engine.go `step` start: size/brief asked | Step size | waiting → lead |
| engine.go `step` start: one first stage | Step work | waiting → planning/building/reviewing |
| engine.go `step` start: several | Step route | waiting → lead |
| engine.go `step` work: limit No | Step report | work lane → lead |
| engine.go `step` work: limit card (`raise`) | Paused decision | work lane → owner |
| engine.go `step` work: stopped, every try failed | Paused stopped | work lane → stopped |
| engine.go `step` work: hand-over | Step gates | work lane → lead (a gate is due) or stays (route decides) |
| engine.go `step` gates: conflict | Step conflict | → merging |
| engine.go `step` gates: done, No | Step route, report | → lead or stays |
| engine.go `step` gates: gate card | Paused decision | lead → owner |
| engine.go `step` size: small / normal | Step work / restart | lead → building / stays |
| engine.go `step` route: `goTo` | Step work / report | → the stage's lane / lead |
| engine.go `step` route: route card | Paused decision | lead → owner |
| engine.go `step` report: own or Lead's report | Step merge | lead → merging |
| engine.go `step` report: stopped | Paused stopped | lead → stopped |
| engine.go `step` merge: no git | Step done, State done | merging → done |
| engine.go `step` merge: Yes, No, refused, nothing built | Step done, State done | merging → done |
| engine.go `step` merge: Other | Step restart | stays, then → lead |
| engine.go `step` merge: card | Paused decision | stays merging |
| engine.go `raise` / `autoAnswer` | Paused decision, State | → owner/merging, or stays |
| conflict.go `sendBack`, `conflictStep`, `afterResolved` | Step work/merge | merging ↔ building, → reviewing |
| clash.go `syncBase` | Step work | reviewing/merging → building |
| stop.go `stopTask` | Paused stopped, State done | → stopped (LanePrev kept) |
| stop.go `reopen`; items.go `carryOn`, `Continue` | Paused "" | stopped → the step's lane |
| stuck.go `restartRun` | Step restart (fresh start when merged) | stopped → waiting (never from done, T-100) |
| stuck.go `closeTask`; items.go `SetItemState` done | Paused closed, State done | → stopped → done |
| stuck.go `sweepStuck` | carryOn | → the step's lane |
| items.go `answerCard` (default, spend, hand, lane) | Paused "" or stopped | owner/merging → the step's lane, or → stopped |
| items.go `SayWith` on a stopped task (a done one is refused, T-100) | reopen, restartRun | stopped → the step's lane / waiting |
| settings.go `PatchConfig` spend limit raised | Paused "" | owner → the step's lane |
| team.go `raiseCard` (talk, ask), leadacts.go, fold.go | State waiting | no move: not a run card |
| leadq.go `orphan` | drops turns | now: a driven turn is kept while its task is in the lane it fits |
| lanes.go `watchOnce` | enqueue, card | repairs; → owner after two |

## Build order

- **L1. The lane field and the one move function.** On top of hub with
  T-70/T-71/T-73/T-74 merged. `lanes.go` (`move`, the table, moves.log),
  `laneOf` migration, the engine calls `move` at every step change. Tests: every allowed move works and others fail; the
  grep test; the migration test on a copy of today's state; **the T-62
  replay**: a task saved at `Step=report`, lane `lead`, with no Lead turn,
  reopened: within one watchdog pass the turn is queued again, and with a
  Lead that never answers it ends in `owner` with a card, never staying put.
- **L2. One source for every list.** Built in T-138; what was built is in the
  hub design, §4.3 and §4.6. task_list, team_read, Team size,
  `slots()`, the page and Continue read `Lane`; `Queue`/`Active`/`f.lines`
  become views; `drive` frees its slot on `lead`/`owner`. Tests: a started
  task is never listed behind a new one; the three lists agree on a mixed
  team; Continue works on a watchdog-moved task.
- **L3. The watchdog per lane.** Built in T-157 (§4). Proofs and repairs of §4. Tests: one per
  lane, removing the proof and seeing the repair, then the owner card.
- **L4. Dependencies.** Built in T-152 (§5). `Needs`, cycle check, tool
  fields, Edit form.
  Tests: unblock on merge, stay on No-merge, cycle refused, stopped need.
- **L5. The board.** Built in T-99 (§8), after the owner approved the mock.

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
