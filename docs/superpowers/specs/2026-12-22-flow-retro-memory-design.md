# Flow, retro and the Lead's memory

Date: 2026-12-22 · Status: design, waiting for the owner's approval · Mission: mission-vuhq (.111, .113, .116)

The owner wants the factory to get better by itself: to see where time and
money go, to have the team propose its own improvements, and to stop the
Lead from holding the factory together by memory.

## 1. What the records say today

Read from `.rig-roll/items`, `moves.log`, `state.json` and `notes/lead.json`
on 2026-12-22.

| Fact | Figure |
|---|---|
| Tasks in 2.5 days | 127, of which 101 merged |
| Spend | 545 USD: Builder 310, Lead 240, Analyst 25, Reviewer 16 |
| Time standing in Merging | 50 h in total (median 16 min, worst 8 h) |
| Time standing in Waiting | 19 h (median 39 min) |
| Time in Building and Reviewing | 8 h and 5 h |
| Lead notes | 97 notes, 52 KB, all of them put into every Lead turn |
| Notes that name only finished tasks | 76 of 97 |
| Notes that say "each turn, do X" | 6 |

Three things follow:

1. The work is a quarter of the elapsed time. The rest is standing. No page
   shows this; I had to compute it by hand.
2. Nobody looks back. Faults like the drain test (failed every second check
   for a day) were found by accident.
3. The Lead's notes are one bucket. Task status, the owner's rules,
   temporary workarounds and work still to file all sit there, and nothing
   ever leaves. Every Lead turn pays for all 52 KB.

## 2. Goals

- The owner opens one page and sees where tasks stand, for how long, and
  what each seat costs.
- After each batch of merges the Lead proposes at most three changes, with
  the figure behind each. The owner answers Yes or No.
- A Lead turn carries only what is still true: rules, live workarounds, and
  the line as rig-roll knows it.

Not goals: comparing teams with each other; charts from a library on
another host; changes applied without the owner's Yes.

What would make this a failure: a page of figures nobody acts on, or a
retro that costs more Lead turns than it saves.

## 3. Approaches

**The Lead's memory**

| Approach | For | Against |
|---|---|---|
| A. Build on mx, the mission store | One store for the owner and the team | Tried and dropped (E-80): a second tool with its own rules, outside the factory folder |
| B. Keep one bucket; add search and let rig-roll shorten old notes | Small change | Task status is still copied by hand and still goes stale; a shortened wrong note is still wrong |
| C. Four homes, each owned by rig-roll | Each kind of fact has one place and an end | Four small changes instead of one |

Chosen: **C**. Most of the bucket (76 of 97 notes) is task status that
rig-roll already knows better than any note.

**Flow figures**

| Approach | For | Against |
|---|---|---|
| A. Compute on each read from `moves.log` and the task files | Nothing new to store or migrate; old tasks are covered at once | Slower on a very long log |
| B. Keep running totals in `state.json` | Fast | A second store that can disagree with the log |

Chosen: **A**. The log has about 2,000 lines after 2.5 days; a read takes
milliseconds. If it ever becomes slow, cache in memory, not on disk.

## 4. The Flow page

A new tab beside Results. Results stays the list of finished tasks.

```
Flow                                   [ Today | 7 days | All ]

 41 merged      38 min           27 %              4.30 USD
 tasks          request to       of that time      per merged
                merge (median)   was work          task

 Lane        Now   Oldest      Median   9 in 10 under   Total
 Waiting       3   T-131 52m     39m        2h 10m        19h
 Planning      0   -              4m          11m          1h
 Building      4   T-126 1h 5m   12m          31m          8h
 Reviewing     1   T-125 6m       5m          14m          5h
 Lead          0   -              1m           3m          1h
 Owner         2   T-101 3h      22m        1h 40m         9h
 Merging       2   T-128 18m     16m        1h 55m        50h   <- amber
 Blocked       0   -              -            -            -

 Sent back                          Cost by seat
 Review -> Building    14 (T-99 x3) Builder   310 USD  3.07 per task
 Merging -> Building    9 (T-85 x2) Lead      240 USD  2.38 per task
 Check failed          11           Analyst    25 USD
                                    Reviewer   16 USD

 Standing longest now
 T-101  Owner     3h      Board: drag a card to another lane
 T-131  Waiting   52m     Lead: one clash note per pair of tasks
```

- The lane with the largest total is marked amber. That is the one place
  the page gives an opinion.
- "Was work" is time in the stages' own lanes over all time
  from request to the end.
- A click on a task opens it, as everywhere else.
- Source: `GET /api/f/{id}/flow?period=`; the Lead reads the same figures
  with `team_read`, what `flow`.
- Before stage times are shown, one known fault is checked: Results shows
  most reviews as under 30 seconds, which is probably a clock fault.
- Built in T-132 (F1). Cost by seat is over all time whatever the period:
  spend is kept per seat only as one running total. Median and 9 in 10 are
  over the stays that ended in the period; Total counts every stay's time
  inside the period, open ones up to now. Lane time starts at a task's
  first line in `moves.log`, so tasks from before the log are left out.
- The clock was checked (T-132): no fault. A review stage really takes
  10 to 30 seconds (T-127: work item made 18:02:18, hand-over 18:02:32).
  The Reviewing lane is longer because it also holds rig-roll's check
  before the review (T-127: 484 s). The page shows lane times only.

## 5. The Lead's memory: four homes

| Kind of fact | Today | Home |
|---|---|---|
| Where each task stands | Notes, copied by hand | Nothing to write: each Lead turn gets "The line now", made by rig-roll from the task files |
| The owner's standing rules | Notes marked RULE | **Rules**: a short pinned list, in every turn, shown and editable in Settings |
| "Until T-n is live, do X" | Notes | **A note with an end**: `note_add` takes `until: T-n`; rig-roll removes it when that task is merged and tells the Lead once |
| Work still to file | Notes ("still to file: B3, B4") | **Backlog lane**: a task that is not in line and costs nothing until someone pulls it into Waiting |

On top of that:

- **A size limit.** At most 8 KB of notes go into a turn: the rules and
  the notes with an end first, then the newest. The rest are listed by
  their first line; the Lead reads one with `note_list` or finds it with a
  new `note_search`.
- **Duties move into rig-roll.** A note that says "each turn, check X" is a
  missing watchdog. The six that exist are each turned into a check by
  rig-roll or dropped. Example: "check that the checkout is a working tree"
  becomes a check before each merge (already filed as T-130).
- **Moving over.** One Lead turn sorts the 97 notes: rule, note with an
  end, Backlog task, entry for the decisions log, or delete. The owner gets
  one card with the counts and the list of rules, and answers Yes or No.
  The old file is kept as `notes/lead.before-sort.json`.

Members other than the Lead get the size limit and `note_search`, nothing
else. The Builder's notes (42 KB, mostly maps of files per commit) are
shortened by the same limit.

## 6. The Backlog lane

A lane before Waiting. A Backlog task has a title and a description and
nothing else: no branch, no seat, no cost. The owner or the Lead moves it
to Waiting; then it is a task like any other. The board shows it as the
first column, folded by default.

It holds only ideas nobody has decided on (T-164). Agreed work goes to
Waiting, or waits in Blocked for the tasks it needs. In auto mode, when
nothing is in Waiting and a new task has room, the Lead gets one turn with
every Backlog task it has not judged and answers for each: start, start
after another task, keep with a reason, or close with a reason. rig-roll
carries that out and tells the owner in one message. A task the owner put
there is started or closed only by the owner. A kept task shows its reason
and is asked about again when its request changes, or after 30 days (T-160). The details are in
the hub design, §4.3.

`task_create` takes `lane: backlog`. The moves table in the lanes design
gains two moves: Backlog to Waiting, and Waiting to Backlog while nothing
has started.

## 7. The retro

- **When.** After every 20 merged tasks, and when the owner presses
  "Retro now" on the Flow page.
- **What the Lead gets.** The Flow figures since the last retro, the same
  figures for the period before, the tasks sent back more than once, and
  what the last retro proposed with the figure it was meant to move. It
  also gets every member's notes, its own included.
- **What the Lead gives.** At most three proposals. Each is a card to the
  owner with three lines: what the figures show, the change, and the
  figure that should move. A change is one of: a task for the Backlog, a
  setting (team size, a seat's model, the check command), or a rule.
- **Yes** files the task, applies the setting or pins the rule. **No** is
  recorded in the decisions log with the owner's reason, so it is not
  proposed again.
- The retro itself is one entry in the decisions log (kind `retro`), so
  the next one can say whether the last proposals worked.
- **The notes are cleaned up too** (T-167). The Lead also says, per member,
  which notes to remove and which new ones sum up what is worth keeping, with
  about 10 per member as the goal. rig-roll saves a copy and carries that out
  with no card, because it can be undone. Rules stay: they are the owner's.
  The owner reads the figures and where the copy is in the Lead's chat; the
  retro's entry has them too. The hub design, 8.10, has the details.
- In auto mode the cards still go to the owner. The retro is the owner's
  lever on the team; the Lead does not approve its own proposals.

```
Retro 3 · after T-151 · 20 tasks, 2 days

 1. Merging holds tasks 16 min (median), 3 times longer than Building.
    Change: check waiting merges together (task for the Backlog).
    Should move: median time in Merging, under 8 min.     [Yes] [No]

 2. 6 of 20 tasks came back from review for missing tests.
    Change: rule for the Builder: "a changed behaviour has a test".
    Should move: sent back from review, under 3 of 20.    [Yes] [No]

 Last retro: "split the tests" -> check 357 s to 80 s. Worked.
```

## 8. Build order

Each slice is used by the owner before the next is built.

| Slice | What | Why in this place |
|---|---|---|
| F1 | Flow page, read only | Needs nothing else; shows at once whether the figures are right |
| F2 | Lead memory: "The line now", rules, notes with an end, size limit, `note_search`, moving over | Makes every Lead turn cheaper before the retro adds Lead turns |
| F3 | Backlog lane | F2's moving over needs a place for "work still to file" |
| F4 | Retro | Needs F1's figures and F3's Backlog |

F2 and F3 may swap if the team prefers; F2's moving over waits for F3.

The team builds it: one task per slice, with the Analyst's design for the
details the owner has not decided here.

## 9. Left to the builder

- The exact layout and wording of the Flow page, within the mockup's look.
- How "The line now" is worded in the Lead's prompt, and its size.
- Where the rules are stored (a kind on the note, or their own file).
- Which of the six "each turn" duties become checks and which are dropped,
  each with a reason in the task.

## 10. Open questions, with the recommended answer

1. Retro every 20 merged tasks? **Yes**; a setting, so it can change.
2. Note limit of 8 KB per turn? **Yes**; today's rules and live
   workarounds together are about 9 KB before sorting and should be under
   5 KB after.
3. May the Lead pin a rule without asking? **No**: the Lead proposes, the
   owner pins. Rules are the owner's voice in every turn.
4. Flow as its own tab, or inside Results? **Its own tab.**
