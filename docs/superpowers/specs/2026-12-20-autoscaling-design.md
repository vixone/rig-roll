# rig-roll: roles that scale up and down on demand

Status: design for the owner to read (T-30). Nothing here is built yet.
Written 2026-12-20 against the `hub` branch at commit 17dd2f2 (T-28 merged).

## Summary

- A team is made of **roles** (Lead, Analyst, Builder, Reviewer, ...), not
  named members. Each role runs as one or more **copies** (Builder-1,
  Builder-2). The Lead is always exactly one.
- Each role has a **lowest** and a **highest** number of copies, written in
  its `worker.md`. Old teams load unchanged: every member becomes a role with
  lowest 1 and highest 1.
- One **scaling loop** in each factory is the only thing that starts or stops
  copies. It counts the stages waiting for a role plus the stages running,
  and keeps the number of copies between the role's lowest and highest. It
  starts a copy at once when a stage waits and no copy is free. It stops a
  copy only after the copy has sat idle for 10 minutes, and never while the
  copy is in a stage.
- **Money comes before demand.** No new copy starts above a cap for the whole
  team (6 copies by default) or once today's spend reaches 80% of the daily
  limit. When a limit holds work back, the task says so in plain words, with
  what lifts it.
- **By hand, like `kubectl scale`.** On the page the owner can set a role to a
  number of copies, which pins it until they press Automatic. They can also
  change its lowest and highest. The Lead gets a `scale_role` tool that can
  pin a role within its highest, and nothing more.
- Copies hold nothing worth keeping. A role owns its prompt, model, notes and
  the owner's direct chat. A task owns its branch, its work folder, its
  hand-overs and its sessions. Any copy of the role can pick up the task's
  session, so stopping a copy loses only an idle Pi.
- **Add member goes away.** A new role gets into a team only through a
  template or the team's spec file. On first start, an unused near-copy like
  Builder2 is offered, on a card, to become a second copy of Builder.
- This needs **tasks side by side** first (T-29, changed as described in
  section 15). Without it, only one stage runs at a time and a second copy
  would never get work. The build is cut into seven tasks that can each be
  merged and used on their own (section 17).

---

## 1. Why

The owner's words: "I don't like the manual add member feature. Design an
autoscaling feature … that allows each rig to be scaled up and down on
demand, Kubernetes style. … I want the manual add member removed."

Today a second builder means asking the builder agent for a new member
(Add member). That writes a whole new worker with its own prompt, notes and
model. It then sits unused, because no stage names it and the engine runs one
task at a time. Builder2 in this team is exactly that. Its prompt has drifted
from Builder's, and it has never been given work.

What the owner wants instead: say how much of a role the team may use, and
let rig-roll bring copies up when work waits and take them down when it is
done.

## 2. Words used

| Word | Meaning | Kubernetes idea it borrows |
|---|---|---|
| role | One worker of the team's spec file: its folder, `worker.md`, prompt, model, notes. Today's "member". | Deployment |
| copy | One running Pi playing a role. Named after the role and a number: Builder-1, Builder-2. | Pod |
| lowest / highest | How few and how many copies a role may have. | minReplicas / maxReplicas |
| demand | Stages waiting for a role plus stages running on it. | the metric the autoscaler reads |
| scaling loop | The code that compares what is wanted with what runs, and puts it right. | controller / reconcile loop |
| idle wait | How long a copy must sit idle before it is stopped. | scale-down stabilisation window |
| pin | A count set by hand, obeyed until cleared. | `kubectl scale` with the autoscaler paused |
| team cap | Most copies the whole team may run at once, the Lead included. | ResourceQuota |
| Team size list | Every start and stop with its reason and time. | `kubectl describe` events |

The spec file already has a field called `workerRole` (implement, review,
...). It stays as it is and is a different thing: two roles may both be of
kind "implement". In this design, "role" always means the worker itself.
Scaling never mixes two roles because they share a kind. T-29 went that way,
and section 15 explains why this design does not.

## 3. What the code does today (facts the design stands on)

Checked in the code on this branch:

1. **One task at a time.** `State.Running` is a single task id. `loop()` in
   `internal/factory/engine.go` drives one task to a stop before taking the
   next. A second copy of any role would never get work until this changes.
2. **A member is a worker folder.** `Member.Name` is the folder name. Model,
   thinking, tools switched off, cost and the long session id are kept per
   member in `state.json` (`MemberState`). Notes live in
   `.rig-roll/notes/<member>.json` and the live log in
   `events/<member>.events.jsonl`, both keyed by the same name. Because the
   role keeps today's name, all of this stays where it is.
3. **Working members already use one session per task**, named
   `<factory>-<member>-<task>` (`ConversationSession`). It lives in the
   task's own work folder (T-28). The session is reused when the same stage
   comes round again: a rebuild after review carries on the build session.
   It is **not** a fresh session per stage, as the starting shape said, and
   this design keeps it that way. Only the Lead keeps one long session.
4. **A work folder per task is built** (T-28, `internal/factory/work.go`).
   Two copies never share a folder, because each works in its task's folder.
5. **Real Pi finds a session only from the folder it was made in.** A task's
   session is made in the task's folder, and any copy started there can open
   it. That is what makes copies interchangeable.
6. **An idle Pi costs memory, not tokens.** Spend comes only from turns.
   The cost guard is therefore how many stages run at once (the highest and
   the team cap), not how long idle copies stay up. Stopping idle copies is
   tidiness and memory, not money.
7. **The spend limit lives in `spend.go`** and `Config.SpendLimit`, not in
   `limits.go`. `limits.go` holds tool allowlists and the `x-rig-roll`
   reader (`extOf`). When the limit is reached, `nextRunnable` holds queued
   tasks with "Held: today's spend limit is reached…", and `step` raises one
   spend card.
8. **The spec file has room for this.** `worker.md` front matter allows any
   `x-` key, and `x-rig-roll` (tools, tier) is already read by `extOf`.
9. **An empty stage reply still counts as a finished stage**
   (`step`, case "work": no error and not aborted means done, even when the
   reply is empty). A model error or a Pi that ended now stops the run with a
   plain message. Retrying on another copy needs the empty-reply fault fixed
   first (T-31).
10. **Builder2 is never used.** It sits in the owner's `.rig-roll/factory/workers/`
    only (it is not in `factory/` or `templates/`). No stage names it, and its
    prompt has drifted from Builder's.
11. **The Lead's turns already go one at a time** through the member's
    `askMu` lock, but in no fixed order and with no task label (T-32).
12. **Answers to a member's question card** are sent back to the member by
    name (`items.go`, kind "ask"), into whatever session it is on.

## 4. Roles and copies

### 4.1 Where the bounds live

In the role's `worker.md`, next to the existing settings:

```yaml
---
workerRole: implement
x-rig-roll:
  tier: strong
  scale:
    lowest: 1
    highest: 3
---
```

- Missing `scale` means lowest 1, highest 1. Every old team behaves exactly
  as before.
- Lowest may be 0: the role has no running copy until work comes. Highest is
  at least 1 and at least lowest. Anything else is a load error in plain
  words ("Builder: highest must be at least lowest").
- The Lead (foreman) is always lowest 1, highest 1. A `scale` written on it
  is ignored with a warning on the Factory config page.
- Bounds live in the spec file because they belong to the team's design.
  They are exported with it and shipped in templates. The settings of the
  owner's machine live in Factory config (`state.json`), like the spend limit:
  - the team cap (default 6)
  - the idle wait (default 10 minutes)
  - the slow-down point (default 80% of the daily limit)
- A role name may not end in a dash and a number (`builder-2`), so a copy's
  name can never be mistaken for a role.

### 4.2 Copy names

- A copy is named `<role>-<n>`, shown as "Builder-1". Its address for tools
  is `builder-1`.
- A new copy takes the lowest free number. The loop stops the highest-numbered
  idle copy first, so Builder-1 is the copy that is nearly always there.
- A number is free again once its copy has stopped. A later Builder-2 is a
  new copy and carries nothing from the old one.

### 4.3 What belongs to whom

| Belongs to the role | Belongs to the task | Belongs to the copy (lost when it stops) |
|---|---|---|
| prompt, model, thinking, tools switched off | branch and work folder | its Pi process |
| notes (`notes/<role>.json`) | sessions `<factory>-<role>-<task>`, with their handover notes | which task it is on right now |
| the owner's direct chat and its session `<factory>-<role>` | hand-overs, cards, the stage log (which now says which copy ran each stage) | its number |
| cost over all copies, live log (each line tagged with the copy) | | |

### 4.4 Sessions

- A stage of task T for role R always uses the session
  `<factory>-<R>-<T>`, in T's work folder, whichever copy runs it. Today's
  names stay as they are, so tasks already under way carry on.
- When a stage comes round again (build after review), the loop prefers the
  copy that last worked on that task if it is free: its Pi is already in that
  folder and session. If that copy is busy or gone, any free copy opens the
  same session. Nothing is lost either way.
- Two copies never hold the same session at once. A session in use belongs to
  a stage that is running, and a task runs one stage at a time.
- The fresh-start count and handover note (`MemberState.Fresh`, `Handover`)
  move from the member to the session, because a copy changes sessions with
  every task.

## 5. The scaling loop

### 5.1 What it reads

For each role R:

- **waiting(R)**: things in line for R: stage briefs, and messages that need
  a copy (section 7) when no copy can take them now.
- **running(R)**: stages and messages a copy of R is working on.
- **copies(R)**: copies up or starting, and which of them are idle, and since
  when.
- Bounds, pin, team cap, today's spend and limit, and start failures.

### 5.2 What it wants

```
wanted(R) = clamp(running(R) + waiting(R), lowest(R), highest(R))
            or the pin, if R is pinned
```

Then, in this order:

1. **Scale up** when `wanted(R) > copies(R)` and something waits for R. Start
   one copy, wait until it is ready, then decide again. One copy at a time per
   role means a burst never starts more than it needs. Roles take turns in the
   order of their oldest waiting stage.
2. **Hold** the start if the team cap is reached, or today's spend is at or
   past the slow-down point. The waiting stage says why (5.5).
3. **Scale down** when a copy has been idle for the idle wait and
   `copies(R) > wanted(R)`. Stop the highest-numbered idle copy. A copy
   counts as busy while it is in a stage, answering a message, or has a
   question card of its own still open in a task that is running. It is never
   stopped then.
4. **Draining**: a copy picked for stopping takes no new work. If work
   arrives during the stop, the loop starts a copy again in the usual way. It
   does not cancel the stop half-way.

Scaling up happens at once, because a waiting stage is the owner waiting.
Scaling down is slow, because starting a Pi again takes seconds and a burst
of work often comes in waves. This is the same lopsided choice Kubernetes
makes by default.

### 5.3 The order in line

- **Finish before you start.** A stage of an older task goes before a stage
  of a newer task for the same role. Work already under way finishes first,
  and the team never has many half-done tasks.
- A new task starts only when a copy of its first role is free or can be
  started. Otherwise it stays "Queued" as today, holding no work folder.
- The owner's direct messages go ahead of stages (7.4).

### 5.4 When it runs

On every change, and on a 30-second timer for the idle wait. Changes include
a stage queued or finished, a copy started, stopped or lost, a setting or a
pin changed, the spend moved, and the hub started.

It is one function per factory that takes the current state and returns a
list of starts and stops with reasons. A small runner carries them out. Only
the runner starts or stops a copy. Nothing else in rig-roll does, which
avoids two places racing each other. After a hub restart, the same loop
rebuilds the team (section 11), with no special recovery code.

### 5.5 Guards

| Guard | Default | What it does | What the owner sees |
|---|---|---|---|
| highest per role | 1 | No more copies of the role. | Task: "Waiting for Builder: both copies are busy (T-31, T-32), and 2 is Builder's highest. It goes on when one is free." |
| team cap | 6, the Lead included | No new copy for any role. | Task: "Waiting for Reviewer: the team is at its cap of 6 copies. Raise it in Factory config, or it goes on when a copy is free." |
| slow-down point | 80% of the daily limit | No new copy above the role's lowest. Running copies go on working. | Task: "Waiting for Builder: today's spend is 8.10 of 10.00 USD, so no extra copies start. Raise the limit in Factory config." Top bar: "Slowed: 80% of today's limit". |
| daily spend limit | as today | Nothing new is sent to any copy, and the spend card is raised as today. | As today: "Held: today's spend limit is reached…" |
| start failures | 3 tries, then waits of 1, 2, 4 … up to 10 minutes | A role whose Pi will not start is not started in a tight loop. | Role tab in red: "Builder cannot start: <the error in short>. Fix it in Models, then press Try again." |
| idle wait | 10 minutes | Stops nothing sooner. | Team size list: "Stopped Builder-2: idle for 10 minutes." |

Only the spend limit stops work outright. The cap and the slow-down point
only stop the team from growing, so work always moves at the speed of the
copies it already has.

### 5.6 The Team size list

Every start, stop and hold is written with a reason in plain words to a list
kept per team in `state.json`. It keeps the last 200 lines and is readable at
`GET /api/f/{id}/scale`:

- "12:04 Started Builder-2: 2 stages waiting for Builder."
- "12:19 Stopped Builder-2: idle for 10 minutes."
- "12:20 Held Reviewer-2: the team is at its cap of 6."
- "12:31 Pinned Builder at 3, by you." / "… by the Lead: three tasks need building."
- "12:40 Started Analyst-1 again: Analyst-1 ended unexpectedly."

A hold is written once when it begins and once when it ends, not every 30
seconds.

### As built (T-43, step 6 of section 17)

- The loop is `Scale(ScaleInput) ScaleOutput` in `internal/factory/scale.go`:
  pure, no lock and no process; table tests in `scale_test.go`. The runner
  is `internal/factory/scaling.go` (`scaleLoop`, `scaleOnce`), a third
  engine goroutine woken by `wakeScale` on every change and by a 30-second
  ticker (`scaleTick`). It is the only code that adds or drops a copy
  (`addCopy`, `dropCopy`); `StopCopy` is a by-hand stop that then runs one
  pass.
- A copy is a `Member`; its Pi still starts when its first stage or
  message is sent, so "start a copy" adds the copy and the waiting stage
  takes it at once. Start failures are counted in `ensure` (`noteStart`)
  and hold further starts of that role with the back-off.
- A role with no copy (lowest 0, or pinned at 0) has a stand-in
  (`Role.parked`) for its chat, notes and settings; the next copy started
  takes it over.
- Lowest starts and restarts ignore the cap and the slow-down point; those
  only hold copies above lowest. A pin up also waits for the cap and the
  spend. A pin down stops idle copies after the idle wait too.
- A copy whose Pi ends mid-stage keeps its place: the next try starts its
  Pi again in the task's session, and the list says "Started Builder-1
  again: Builder-1 ended unexpectedly." An idle copy that ended is dropped,
  and started again only below lowest.
- Messages waiting for a free copy count as waiting work (`msgWait`).
- `slots()` now counts each implement role's highest (or a higher pin), so
  a second task starts and its stage waits in line as demand.
- State: `pins`, `scaleLog` (200 lines), `scaleSeq`, `scaleTold`; Config:
  `teamCap`, `idleSeconds`, `slowAtPercent` (patched as `teamCap`,
  `idleMinutes`, `slowAtPercent`).
- API: `GET /api/f/{id}/scale`, `PUT /api/f/{id}/roles/{role}/scale` with
  `{pin, anyway, why}` or `{lowest, highest}`. The Lead's `scale_role`
  (`Factory.ScaleRole`). The Lead's next prompt carries the team line
  after its `[T-n · L-k · kind]` label, only when the list has new lines.

## 6. Scaling by hand

The owner, on the page, per role:

- **Minus / count / plus** sets a pin. The role then runs exactly that many
  copies until the owner presses **Automatic**. A pin may go past highest. The
  owner is the one who set highest, so the page only asks "Builder's highest
  is 2. Pin at 3 anyway?". It may not go past the team cap, which the owner
  raises in Factory config. A pin below the copies now busy stops only idle
  copies, and the rest stop as they finish.
- **Lowest / highest** fields write the bounds back into the role's
  `worker.md`, through the same path the prompt editor uses (checked with
  `ofs.Load` before it is kept, and the old file put back on failure).

Decision: **a hand-set count pins the role.** It does not just move the
bounds. That matches `kubectl scale` and is easy to see: the tab says
"pinned at 3". Bounds are the long-term design of the team. A pin is "right
now".

The Lead gets one tool, `scale_role(role, count | "auto", why)`:

- It may pin a role between its lowest and highest, or clear the Lead's own
  pin. It may not change bounds, the team cap or the spend limit, and it may
  not lift or change a pin the owner set. An agent never raises its own
  spending room.
- `why` is required and goes to the Team size list ("Pinned Builder at 2, by
  the Lead: …").
- A pin by the Lead ends by itself when nothing has waited for the role for
  the idle wait. That avoids a forgotten pin that holds copies up for days
  (open question 4).

API: `PUT /api/f/{id}/roles/{role}/scale` with `{pin: n | null}` or
`{lowest, highest}`. Origin and Host are checked as for every change.

## 7. Addressing a role with several copies

### 7.1 Stage briefs

Blueprint stages name a role as today (`worker: builder`). The engine gives
the brief to a copy chosen in one place in the code, in this order:

1. The copy that last worked on this task, if it is free.
2. The lowest-numbered free copy.
3. A new copy, if the loop may start one.
4. Otherwise the stage waits in line and its task says why.

The brief names the copy ("You are Builder-2, a copy of Builder"). The
prompt explains that copies share notes and that other copies may be working
on other tasks.

### 7.2 message_member

`to` may be a role (`builder`) or a copy (`builder-2`).

- **A copy** gets the message itself. If it has stopped, the error says so
  and names the role ("Builder-2 has stopped. Write to builder.").
- **A role, about a task** (the `about` given, or the sender's own task) goes
  to the copy working on that task. If none is, it opens that task's session
  of the role on a free copy, or waits in line like a stage and counts as
  demand. The sender's tool call returns at once with "Queued for Builder:
  all copies are busy."
- **A role, with no task** goes to the role's direct-chat session on a free
  copy, the same way.

The rule is simple: a message about a task always lands in that task's
session of the role, whichever copy carries it. That is the only place its
reply can make sense.

### 7.3 Answers to question cards

Today the answer goes back to the member who asked. Now it goes to the
**role's session for that task**: the copy on the task if there is one,
otherwise a free copy opens that session. A copy may stop while its card
waits, and the answer still lands where the question was asked.

### 7.4 The owner's direct chat

- The chat belongs to the **role**. The role's tab shows it, whatever copies
  come and go. The log stays in `events/<role>.events.jsonl`, and each line
  carries the copy that said it.
- A message from the owner with no task goes to the role's own session
  `<factory>-<role>` (today's long session). It runs on a free copy, ahead of
  any waiting stage. If none is free and the role is at its highest, the
  message waits for the first free copy. The chat shows "Waiting for a free
  Builder (2 busy: T-31, T-32)" with a button, **Send to Builder-1 now**,
  which steers it into the running copy as today.
- A message about a task goes to that task's session (7.2).
- When a copy is stopped, nothing in the chat is lost. Only the Pi process
  ends.

## 8. The Lead

- The Lead is one copy and never scales. Its tab shows no copies row, and
  its card on Settings → Team size has no scale control.
- **Turns in order** (T-32). Gate, route, size and report questions from
  tasks running side by side go into one queue for the Lead, in the order
  they arrive, each starting with its task id. An answer is tied to the turn
  that asked, so a route choice for one task can never be read as another's.
  The owner's direct messages go ahead of queued task turns.
- **Told of size changes without a turn of its own.** A change to the team's
  size does not interrupt the Lead and costs no tokens by itself. The Lead's
  next prompt starts with a one-line summary of the team since its last turn:
  "Team: Builder ×2 (started Builder-2: 2 stages waiting), Reviewer ×1,
  Analyst ×0." Holds by a cap or the spend limit are named there too, so the
  Lead can say so in its reports.
- **The Lead's prompt lists roles**, not members: each with its bounds,
  and the `scale_role` tool among its tools. The copies running now are in the
  Team line only, so the prompt stays the same when one starts or stops
  (T-166).
- The Lead's long session fills faster when many tasks pass through.
  Hand-over at the token limit (hub design 4.7) already covers it. T-32 may
  add a fresh start between task turns.
- **As built (T-41).** `internal/factory/leadq.go`. Every Lead turn is a
  `LeadTurn` (id L-n) in `State.LeadQueue`, taken one at a time by one
  worker. Order: the running turn, a second try of the turn just answered,
  the owner's messages, then the rest as they came. Each prompt starts
  `[T-n · L-k · kind]` (kinds: size, gate, route, report, stage, card,
  member, note, owner). A run's turn waits on its own reply channel, so an
  answer goes only to the turn that asked. Members' messages, question
  cards, rig-roll's notes and the owner's words to the Lead are queued too;
  nothing is steered into a running Lead turn. After a restart a run's turn
  is taken over by the run when it asks again, keeping its id and place;
  stopping a task drops its waiting turns. The context check (and a fresh
  start past the limit) runs before each turn, never inside one. The page
  shows "3 waiting on Lead: T-41 gate, T-42 report, …" and each task's
  "Waiting for the Lead: route choice (2 ahead)." The one-line team summary
  above is left for the scaling loop (T-35).

## 9. Tasks side by side

Scaling needs the engine to run several tasks at once. This is T-29's core,
kept:

- `State.Running` becomes a list. An old `state.json` with one id still
  loads.
- Each running task has its own driver. A driver that needs a copy waits in
  line for the role, not on a lock.
- **Merges one at a time.** Only one merge card is open at a time. A second
  finished task shows "Waiting to merge: T-31's merge card is open." Clashes
  go to the conflict fixer (T-17), which works per task branch. It needs a
  Builder and a Reviewer copy like any other stage.
- rig-roll's own check before a review (`checkBranch`) runs in the task's
  folder. Two reviews at once run two checks at once. That is fine for this
  project, and the team cap bounds it.
- **Spend** is one daily limit for the whole factory, counted over all copies.

## 10. Faults

| What happens | What rig-roll does |
|---|---|
| Empty reply, model error, or the copy's Pi ends mid-stage | A failed try (T-31). The loop marks the copy lost and starts a replacement if needed. The same brief is given again, to any copy, in the task's session, at most 2 more times. After that the task pauses: "Builder could not answer three times: <error>. Fix the model in Models, then press Continue." |
| A copy's Pi ends while idle | Nothing waits on it. The loop starts a copy only if the role is now under its lowest. Team size list: "Builder-1 ended unexpectedly; started it again." |
| A copy will not start | Start-failure back-off (5.5). Stages for the role wait with the reason. |
| A stage runs very long | Not handled by scaling. A stage is never cut short to free a copy (open question 6). |

## 11. A hub restart

What survives, because it is on disk:

- the spec file with the bounds
- Factory config: team cap, idle wait, slow-down point
- pins and the Team size list (`state.json`)
- every task with its step, branch, folder and sessions
- notes, the role chat logs, the Lead's session

What does not survive: the Pi processes, so every copy is gone.

On start the loop rebuilds:

1. It starts the Lead, and each role up to its lowest.
2. Tasks that were running go back in line in their old order, as today.
   Their stage brief is given again with "You were interrupted, continue."
3. The loop starts copies for that demand as usual.

A stage that ran on Builder-2 before the restart may run on Builder-1 after
it. It reopens the same session in the same folder, so the work goes on.
The stage log notes the change of copy.

## 12. The page

- **One tab per role**, not per copy, in the member bar with its number key:
  "Builder ×2 · 1 working". With one copy the tab looks as today, "Builder ·
  working". A role at 0 copies keeps its tab, quiet: "Reviewer · starts when
  needed". Pinned: "Builder ×3 · pinned".
- **Opening a role** shows its chat (the role's) and, above the live pane, its
  copies as small chips: "Builder-1 · T-31 build", "Builder-2 · idle 4 min".
  Choosing a chip shows that copy's live session on the right. Model, notes
  and prompt are per role, so they stay in their usual places (Team models,
  Notes, Prompt). This follows decision `.4`: the model is not shown on the
  tabs.
- **Scale control** on the role, under the copies: minus, count, plus,
  Automatic, and "Lowest 1 · Highest 2" that opens two small fields. No
  control on the Lead.
- **Why it scaled**, in one line under the control: "Started Builder-2: 2
  stages were waiting." The full **Team size** list is a page in Settings,
  newest first, with times.
- **Holds** show in the task's line ("Waiting for Builder: …", section 5.5).
  When anything is held, the top bar adds a short note, "2 tasks held: team
  cap", which opens the first held task.
- **Status pill**: removed from the top bar at the owner's word (T-60); the
  member tabs and the held note say what works and what waits.
- **Factory config** gains three fields: Team cap, Stop idle copies after,
  and Slow down at (% of the daily limit).
- The mockup (`docs/mockup/hub-and-factory.dc.html`) and the hub design are
  updated to match in the page task (17, task 6).

All agent text goes in as text through `h()`, never as HTML, as today.

### As built (T-44, step 7 of section 17)

- Decision `.4` checked in the mission store: "Model is shown and changed in
  the agent chat header and on a Team models page, not on the member tabs".
  The tabs carry no model; the chat header chip stays.
- `GET /api/f/{id}` (`Summary`) gains `teamCap`, `idleMinutes`,
  `slowAtPercent`; `runs` (each running task as "T-31 build", with the item
  and member a click opens); `heldLine` and `heldItem`. Each member gains
  `pin`, `hold`, `scaleWhy` (its last Team size line) and `waits`; each copy
  its task's `stage`.
- Holds use one source of words: the task's line is `ScaleHold.Wait` and the
  top bar is "N tasks held. " followed by that same text.
- The server still builds the pill text with several runs ("3 working: T-1
  build, …", cut after three) in Summary.Pill and Runs; the factory's top
  bar no longer shows it (T-60).
- "Send to Builder-1 now": a queued message has an id (W-n, `f.waits`); the
  note "Waiting for a free Builder (2 busy: T-31, T-32)" carries it (`id`) and
  the role's copies (`raw`). `POST /api/f/{id}/waiting/{wait}/now {copy}`
  (`Factory.SendNow`) marks it taken and steers it into that copy;
  `deliverLater` sees it taken and stops, so it is given once, and `msgWait`
  drops as before.
- A pin past highest without `anyway` is a `*factory.PastHighest`; the route
  answers 400 with `{error, confirm}` and the page asks `confirm` in the
  role's pane, then sends the pin again with `anyway`.
- Team size is a settings page (`setScale`), loaded when opened and again on
  every factory change while it is open.

### The scale control reworked (T-54)

The owner could not tell what the three numbers did. The owner's word for a
pin is now **fixed**: no text the owner reads says "pin" (a page test checks
the page's strings). The JSON field `pin`, the Go names and the Lead's
`scale_role` tool keep their names.

- One control, `scaleEditor(mem, where)`, sits on Settings → Team size,
  one per seat, and only there (T-112). A seat's chat shows the saved
  choice and "Change", which opens Team size on that seat's card.
- Two choices side by side in a radio group: **rig-roll decides** — "Runs
  between [1] and [3] copies, depending on how much work waits." with
  "Lowest copies stay up even when idle. Highest is the most rig-roll will
  start." — and **Fixed number** — "Always run [−] 2 [+] copies until you
  switch back to rig-roll decides." Only the chosen side's fields are on.
- Choosing and typing change a draft (`S.scaleDraft[role]`); a refresh does
  not wipe it. One **Save** sends the range and the choice in one call,
  `PUT /api/f/{id}/roles/{role}/scale {lowest, highest, pin, anyway}`
  (`Factory.SetSize`: everything is checked first against the new range, so
  a refusal changes nothing; the old range is put back if the second step
  fails). "Undo changes" and "Not saved yet." sit beside it. Wrong input is
  answered beside its field. Past Highest the control asks "Builder's highest
  is 1. Fix it at 2 anyway?". The old `{pin}` and `{lowest, highest}` bodies
  still work.
- One status line (`scaleStatus`): "2 copies running: Builder-1 on T-45
  build, Builder-2 has no task yet. rig-roll is deciding." or "Fixed at 2 by
  you, which is above Highest (1). A number you fix can go past the range;
  the Lead's cannot.", the hold in the Team size list's words, and "Last
  change: …". The Lead shows only "The Lead always runs as one."
- Team size: the sign with a **Scaling on** switch, a Limits card (team cap,
  idle wait, slow-down point, spend limit, each with what it does), one card
  per seat with the control and Remove this seat, held now, the log, and a
  "How this works" fold.
- The log and the sign say "Fixed Builder at 2, by you.", "Builder is fixed
  at 2", "Builder is back to rig-roll decides, by you."; the sign's words for
  the two choices are the page's (`wordDecides`, `wordFixed`, checked by a
  test).

## 13. Removing Add member, and how a new role gets in

Removed (task 1 of the build plan):

- `internal/web/page.html`: the dashed **Add member** button after the member
  tabs (about line 1068) and `openMemberBuilder` (about line 771), with any
  dialog code only it uses.
- `internal/builder/builder.go`: `propose_member` in `Tools` (line 35), the
  `case "member"` in `Open` (line 88), the Add member part of `context`
  (from line 173), and the line 2 comment.
- `internal/builder/propose.go`: `ProposeMember` (about lines 123–164) and the
  `case "member"` of `Confirm` (about lines 203–222). `MemberSpec`,
  `checkMember` and `writeWorker` stay: the New factory proposal (a custom
  team) uses them too.
- `internal/builder/tools.ts`: the `propose_member` tool (about line 94).
- `internal/web/builder.go`: the `propose_member` case (line 111).
- `internal/builder/skills/new-member/`.
- Tests: `internal/builder/builder_test.go` line 191 (the tool and skill
  lists) and the member dialog test at lines 139–165.
- Hub design: line 541 ("Add member" in the later-slices list), lines 653–658
  (`propose_member`, "new member" skill) and 669–675 (the Add member
  paragraph). The starting shape's lines 497 and 625 are about other things
  (the content policy and notes) and stay.
- Mockup: the button at lines 263–265 and `openMemberBuilder` at line 1504.
- Not touched: `docs/acceptance/slice-3.md`, a record of the past.
- **"Add a stage"** in Factory config stays. It now offers roles.
- The mission store's decision `.7` ("new member … made by talking to a
  builder agent") is superseded for members. It still holds for new
  factories and links.

The removal does not need the rest of this design. Add member has never given
the team a working second builder (fact 10), so nothing that works today is
lost by removing it first.

**A new role** (not a copy) gets into a team only through a template, when
the factory is made, or by adding a folder under `.rig-roll/factory/workers/`
in the team's spec file. rig-roll picks it up when the factory's definition
is read again: after a prompt or setting edit, or a hub restart. The Factory
config page gets a **Read the spec file again** button, which runs the
existing `Reload` with its checks. The owner confirmed this route through the
Lead (in T-34's brief). It stays an open question only in case the owner
also wants the builder agent to be able to propose a role.

## 14. The one-time change for existing factories

Nothing changes silently:

- Every existing member becomes a role with lowest 1 and highest 1. Same
  names, notes, models and sessions. Tasks under way go on.
- `state.json` gets the new fields (running list, pins, Team size list), and
  the old single `running` id is read into the list.

For a near-copy like **Builder2**, rig-roll offers to fold it into its
original. A worker counts as a near-copy when no stage names it and it has
the same `workerRole` as exactly one worker that a stage does name. On
the first start after the update, a card asks the owner (never auto-answered
by the Lead): "Builder2 is never given work. Make it a second copy of
Builder instead? Builder2's prompt is set aside, and its notes join
Builder's."

On **Yes**:

- Builder's highest becomes its old highest plus one, so 2 for this team.
- Builder2's notes are added to Builder's notes, each marked "(from Builder2)".
- The `builder2` folder moves out of the definition to
  `.rig-roll/retired/builder2/`, together with its log and its state record.
  Nothing is deleted.
- The definition is read again. The Team size list says "Builder2 became a
  second copy of Builder."

On **No**: Builder2 stays its own role (lowest 1, highest 1), and the card
does not come back.

Builder's prompt is kept and Builder2's is not: Builder2's drifted version
is shorter and drops this team's rules (work only in the folder, never
switch branches). That is open question 2.

### As built (T-42, step 5 of section 17)

- Bounds: `ofs.Worker.Lowest/Highest` from `x-rig-roll.scale`
  (`internal/ofs/scale.go`, with `ofs.SetScale` for writing them back).
  A scale on the Lead is ignored and listed under "Ignored" in Factory
  config. `factory/` sets Builder to 1..2; every other worker is 1..1.
- `internal/factory/roles.go`: `Role` (bounds, kind, copies); `Member` is
  now one copy (`Name` is the role, `Copy` is `builder-2`; the Lead's copy
  is `lead`). Every role runs `max(lowest, 1)` copies; a copy's Pi starts
  when first needed. No scaling loop yet (T-35).
- Sessions: `State.Sessions[root]` holds the session in use, fresh count,
  handover note and folder; old `MemberState` fields are moved there on
  load. A copy only knows which session line it is on.
- One place picks the copy for a stage (`takeMember`/`freeCopy` in
  `side.go`, `memberFor` in `engine.go`); `routeCopy`/`deliver` in
  `roles.go` route messages, card answers and the owner's chat
  (section 7). A message waiting for a free copy is polled, not counted as
  demand yet. The page's "Send to Builder-1 now" button is left for T-36.
- The Builder2 card is `fold.go`: a run-less item of kind `team` (C-n),
  asked once (`State.Folds`). Yes raises the original's highest by one;
  until the scaling loop exists, the role still runs at its lowest.
- Copies get `RIGROLL_ROLE` and `RIGROLL_COPY`; the hub's
  `RIGROLL_MEMBER` and token are the copy's name, resolved to its role by
  the server.

## 15. T-28, T-29 and the tasks already made

- **T-28 (a work folder per task)** is built and merged into `hub` (commit
  6ecf411, `internal/factory/work.go`). It is not a step of this plan any
  more. It is what makes copies safe.
- **T-29 (tasks side by side)** is still needed first, but **changed**:
  - **Kept:** several tasks run at once, each in its own folder. Every task
    that waits for a member says so ("Waiting for Reviewer (busy with T-n)").
    Merge cards go one at a time, clashes go to the conflict fixer, and there
    is one spend limit for the whole factory. The Lead's questions queue.
  - **Changed:** "the first free member with the implement role" becomes "the
    stage's own role, which is busy or free". Builder2 is no longer counted as
    a builder. Picking among workers of the same kind would be thrown away
    by part 3, and it mixes two prompts in one stage.
  - **Dropped:** "as many tasks at once as there are implement members". The
    limit on tasks at once is now the copies: a task starts only when its
    first stage can get a copy (5.3).
  - **What T-29 alone still gives:** pipelining. With one copy of each role,
    the Analyst plans T-b while the Builder builds T-a and the Reviewer
    reviews T-c. That is real speed on its own, before any scaling.
  - Recommendation: change T-29's brief to the above. Do not drop it.
- **The Lead's split of the build (T-31 to T-36)** matches this plan, with
  two changes:
  - "Remove Add member" (T-34) needs nothing else, so it can go first.
    Leaving it last does no harm either.
  - The fold of Builder2 is a card (section 14), not a change made by hand
    in the owner's checkout. A build task can never touch the owner's
    checkout.

## 16. Testing with the fake Pi

The fake Pi (`internal/pirun/pitest`) already has the parts these tests need:
rules with delays, `Exit` to end a Pi, `Fail` for a failed model call,
`Once`, and a log of every command with the copy's name from
`RIGROLL_MEMBER`.

- **The loop as a pure function**, with table tests and no processes:
  - waiting and running counts, lowest and highest, pins
  - the idle wait, with the clock passed in
  - the team cap, the slow-down point and the spend limit
  - start failures and their back-off
  - the order roles take turns in
  - the reason written for each decision
- With the fake Pi, in `internal/factory` (helpers `project()`, `open()`,
  `waitFor()`). Factory config sets the idle wait to 100 ms in tests.
  - Builder highest 2, two tasks queued: both builds run at once, on
    Builder-1 and Builder-2, each in its own folder. After the idle wait
    Builder-2 stops, and the Team size list has both lines.
  - A copy in a long stage (delay) is never stopped, even when it is past
    the idle wait and pinned down.
  - Team cap 3 with Lead, Analyst and Builder up: a second Builder stage waits
    with the cap message and starts once a copy is free.
  - Spend past the slow-down point: no new copy, and the message is shown.
    At the limit: the spend card as today.
  - A copy's Pi exits mid-stage (`Exit`): a copy is started again, the brief
    is given again in the same session, and the task finishes.
  - Hub restart (close and open the factory) with two stages running: both
    are given again, and the copies come back. Pins and the Team size list
    are kept.
  - `message_member` to a role about a task reaches the copy on that task.
    To a stopped copy it returns the plain error. To a busy role it queues,
    and the message arrives later.
  - A question card's answer reaches the task's session after the asking
    copy was stopped.
  - The Builder2 fold: Yes moves notes and the folder and raises highest. No
    leaves everything as it was.
  - An old spec file with no `scale` and an old `state.json` load and run as
    before. This team's own tests keep passing unchanged.
- In `internal/web`: the scale and bounds route (Origin checked, bad bounds
  refused in plain words), and the Lead's `scale_role` refused above highest
  or over an owner's pin.
- The page has no browser test. Each page task lists, in its hand-over, what
  the owner should click through by hand in Chrome.

## 17. Build plan

Each task can be merged and used on its own. The order is the order to
build in.

1. **Remove Add member** (T-34). Section 13. Needs nothing.
   Usable: the dialog and the button are gone, and New factory still works.
2. **A failed stage is tried again** (T-31). An empty reply, a model error or
   a Pi that ended counts as a failed try. Up to 2 more tries, then a plain
   pause. "Which member runs this try" is chosen in one place.
   Usable: no more empty reviews that "pass".
3. **Tasks side by side** (T-29, brief changed as in section 15). Running
   list, a driver per task, waiting for a busy role with a plain line, merge
   cards one at a time, and the status pill for several runs.
   Usable: pipelining across Analyst, Builder and Reviewer.
4. **The Lead takes turns in order** (T-32). Section 8.
   Usable: tasks side by side no longer mix the Lead's answers.
5. **Roles with copies** (T-33). Bounds in `worker.md` and their reader. Copy
   names. Role and task state split from the copy. Sessions keyed by role
   and task (as now). Addressing (section 7). The Builder2 fold card. Every
   role runs at its lowest, with no automatic scaling yet. A tab per role
   with the copies as chips.
   Usable: Builder at lowest 2 gives two builders today.
6. **The scaling loop** (T-35). Sections 5, 6 (API and `scale_role`), 10
   and 11. Includes the Team size list and the three Factory config fields.
   Usable: the team grows and shrinks by itself.
7. **The page for scaling** (T-36). Section 12: the count and Automatic
   control, the bounds fields, the "why" line, the Team size page, the hold
   notes. Mockup and hub design updated.
   Usable: everything by hand from the page.

Tasks 6 and 7 can be one task if the owner prefers. Task 6 alone is usable
through the API and the Lead's tool.

## 18a. The scaling sign and the switch (T-46)

The top bar of a team's page always shows one sign that says whether
scaling is on. The server works it out (`scalingState` in
`internal/factory/scaling.go`) and sends it in the Summary as `scaling`:
`enabled` (the switch), `state`, `text`, `hint`, `copies` (the Lead
included) and `teamCap`. The page adds no words of its own. A click opens
Team size, whose top repeats the sign with its hint.

It looks at the roles other than the Lead and takes the first state that
fits:

| State | When | Sign |
|---|---|---|
| `off` | the Scaling switch in Factory config is off | Scaling: off · switched off in Factory config · 3 of 6 copies |
| `noroom` | no role has highest above lowest | Scaling: off · every role has the same lowest and highest. Hint: Raise Highest for a role in Team size (and choose "rig-roll decides" for a role fixed by hand). |
| `fixed` | every role with room is fixed by hand (by you or the Lead) | Scaling: off · Builder is fixed at 2 by you. Choose "rig-roll decides" to turn it on. |
| `held` | a role is held by the team cap, the daily limit or the slow-down point (not one that cannot start) | Scaling: on, held by the team cap of 6 · 6 of 6 copies; the hint is the hold's own words |
| `on` | otherwise | Scaling: on · 3 of 6 copies ("3 copies" with no cap) |

On is green, held yellow, the off states grey. A role fixed by hand does
not make the sign off while another role is free.

**The switch.** `Config.NoScale` (off by default, so scaling is on; old
state files load unchanged), set with `PATCH .../config {"scaling": bool}`
and the Scaling checkbox in Factory config. Off, the loop (`ScaleInput.Off`)
wants each role's lowest: no copy starts for waiting work, a copy below the
lowest still starts (so a copy that ends is replaced), a pin is still
obeyed, and an idle extra copy stops after the idle wait ("Stopped
Builder-2: scaling is switched off, so Builder stays at its lowest of 1.").
Switching writes a line to the Team size list.

**The role's tab** says who decides the count: "Fixed number: 2, set by
you. Choose “rig-roll decides” to give it back to rig-roll.", "rig-roll
decides: 1 to 3 copies, by the work waiting.", "rig-roll decides, but Lowest
and Highest are both 1, …", or, switched off, "Scaling is switched off for
the team, so this role stays at its lowest." The scale control's button is
"rig-roll decides" (was Automatic). Since T-112 the role's tab shows only
the saved choice in a few words and "Change"; these sentences stay on the
seat's card in Settings → Team size, where the scale control is.

## 18b. Why nothing scaled, in plain words (T-52)

Why the second task did not start beside T-45: `slots()` counts the highest
(or a higher pin) of each implement role a stage names. Builder was 1..1
and Builder2 is named by no stage, so one task ran at a time, and the
others only said "Queued. Another task is running."

- Defaults: Builder (this repository's `factory/` and the Starter
  template) and Debug's Fixer are lowest 1, highest 3. Analyst, Reviewer
  and Investigator stay 1..1. Teams made before keep their own bounds.
- A task in line with every place taken says why: "Queued: 3 tasks are
  ahead of it, and 3 is Builder's highest. It starts when a place is
  free." (or "Builder is fixed at 2 by you"). Without git: "Queued: this
  folder has no git, so tasks cannot run side by side."
- A stage waiting with every copy busy says the limit too (section 5.5):
  "…its only copy is busy (T-1), and 1 is Reviewer's highest…", "…and
  Builder is fixed at 2 by you…", "…and scaling is switched off in Factory
  config…".
- At its highest with work waiting, the runner (`highestHold` in
  `scaling.go`, not the pure `Scale`) adds a hold of kind `highest`: "Held
  Builder-4: 3 is Builder's highest." in the Team size list, once, and
  "Builder is no longer held." when it ends. It shows under Held now and on
  the role, but not in the top bar's held line or the scaling sign: scaling
  is on, the role is only full.
- The Team size list has standing notes (`ScaleView.Notes`): no git, and
  work waiting for the Lead, who runs as one.
- The team line reads "Builder ×2 (1 to 3; started Builder-2: …)", and the
  Lead's `task_list` always ends with it.
- The Analyst's prompt names "Parts that can run side by side"; the Lead
  files each as its own task and orders them.

## 18. Not in this design

- Scaling the Lead, or several Leads.
- A limit across all factories of the hub (open question 5).
- Starting copies ahead of time ("an Analyst stage is running, a Build is
  coming"). Starting a Pi takes a few seconds, and stages take minutes, so
  it is not worth the extra code.
- Moving a running stage from one copy to another.
- Scaling on anything other than waiting work (time of day, cost per task).

## 19. Open questions for the owner

1. **Defaults.** Team cap 6, idle wait 10 minutes, slow-down at 80% of the
   daily limit, and Builder highest 2 for this team. Are these right?
   Should Analyst and Reviewer go to lowest 0 (no Pi until there is work)?
2. **Builder2.** Fold it into Builder and set its drifted prompt aside, as
   proposed? Or keep it as its own role?
3. **New roles.** Through a template or the spec file only (as the Lead
   confirmed). Or should the builder agent still be able to *propose* a new
   role, as a card you accept, without the Add member button?
4. **The Lead's pins.** Should a pin set by the Lead end by itself once its
   role has had nothing waiting for the idle wait (proposed)? Or last until
   cleared?
5. **A limit for the whole hub.** Several factories on one laptop each have
   their own team cap. Do you want one cap across all factories too (for
   example 12 copies), or is the per-team cap enough for now?
6. **Long stages.** Should a stage that runs longer than a set time (for
   example 45 minutes) raise a card? Today nothing watches for that, and
   this design leaves it out.
7. **T-29.** Change its brief as in section 15 (proposed), rather than drop
   it?
