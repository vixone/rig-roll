# Trim the Settings window

Built on the branch `trim-records-pages`. The owner approved the first part (Results and Decisions log pages) in chat on 2026-12-23. The same day he tried it, decided that rules move to the Prompt page and members no longer propose them, and asked for the remaining next steps to be done too. What he has not decided is listed under "Chosen without asking".

This replaces three lines of the Settings window design (2026-12-22): Notes in the Member row of its table, the Records row, and "Results and Decisions log stay in the settings window for now, under Records". It also replaces the rules parts of the memory design (2026-12-22): a rule is no longer a note, and the Lead no longer proposes one.

## Why

Counted over 603 session files (23,420 tool calls):

| What | Use |
|---|---|
| `log_search` | 242 calls, by all four roles |
| `log_add` | 80 calls, by the Lead |
| `team_read` what=results | 0 of 56 `team_read` calls |
| Entries the owner wrote in the log | 0 of 164 |
| Notes that are the owner's rules | 2 of 35 (Builder's N-153 and N-174) |

A second count, for the later steps:

| What | Use |
|---|---|
| `note_add` with rule | 0 of 474 calls |
| `log_search` that found nothing | 28 of 248 calls |
| `log_search` that hit its limit | 15 of 248 calls |

The team uses the decisions log through its tools. The owner does not use its page. Members never proposed a rule.

## What changes

**Pages.** Notes, Results, Decisions log and the Records group are gone from the Settings window, with their routes: `GET /api/f/{id}/results`, `GET` and `POST /api/f/{id}/log`, and the notes and rules routes under `/api/f/{id}/members/{m}/`.

**Rules.**

- Each member's Prompt page has a Rules box. It is the Rules section of the member's `worker.md`, so it is in every prompt in full. A prompt with rules says that they are the owner's and hold in every task.
- Yes on a retro's rule adds it to that member's box. A rule that is there already is not added again. The retro is shown every member's rules.
- Members cannot propose a rule: `note_add` has lost `rule`.
- When a team opens, the rules kept as notes move into the Rules section, once. A seat that is put back has its rules moved then. A note that was proposed as a rule becomes a plain note.
- Saving a member's prompt restarts that member only. Before, it restarted all of them.

**Notes.** A note is a member's own and is never in a prompt. A member may keep 100. `note_add`, `note_list`, `note_search`, `note_remove` and the Lead's `team_notes` stay.

**Results.** `team_read` has no what=results. The results of ended tasks are still recorded: Analytics, stale tasks, the archive and failed merges read them.

**The decisions log.**

- `log_search` leaves out the entries a later one replaced. Asking for an entry by its id still finds it, marked as replaced. The retro and the clean-up of notes still see all of them.
- `rig-roll log [--team ID] [WORDS]` searches the log from a terminal: the newest 20 entries that hold every word, or one entry in full by its number (E-7). The team is the one named, else the innermost project that holds the current folder, else the only team. It reads the file, so it works with the server stopped.

## Chosen without asking

The owner was told of these and has not answered yet:

- The Lead cannot change a member's Rules with `team_seat`. The whole call is refused, in words.
- A template update keeps the owner's Rules, also when it replaces the prompts.
- The Prompt page sends only the sections that changed, so saving an old page cannot undo a rule a retro just added.
- Folding a seat into another leaves its Rules in the retired folder with its prompt. Before, they were copied to the other seat as plain notes.

## Looked at and left alone

- **`state.json`.** A 340 KB file saves in 6.2 ms and a 115 KB one in 7.2 ms, so a smaller file gains nothing. The live team saved 29 times in 60 seconds.
- **Ranking in `log_search`.** 15 of 248 searches hit the limit, too few to need it.
- **A new store.** See the second decision below.

## For the decisions log:

- Decision: the Notes, Results and Decisions log pages leave the Settings window. Why: the owner wrote 0 of 164 log entries, 2 of 35 notes were rules, and no `team_read` asked for results, while members called `log_search` 242 times. The records stay, and `rig-roll log` searches the decisions log from a terminal. Replaces the 2026-12-22 decision to keep Results and Decisions log under Records for now.
- Decision: a member's rules are the Rules section of its prompt. The owner writes them on the Prompt page, and Yes on a retro's rule adds one. Members and the Lead cannot. Why: 0 of 474 `note_add` calls proposed a rule. Replaces the rule notes of the 2026-12-22 memory design.
- Decision: `log_search` hides replaced entries unless asked for by id. Why: a member that finds an old decision may follow it.
- Decision: mx, beads and an own SQLite store stay rejected, looked at again on 2026-12-23. mx was dropped in E-80. SQLite was rejected in E-81 (4.4 MB, 10 modules). beads v1.4.2 runs on Dolt only, needs cgo for its embedded mode and ships archives of 51 to 57 MB (from its docs, not run). rig-roll has to work on a fresh computer.
- Finding: the size of `state.json` does not slow its saves (340 KB in 6.2 ms, 115 KB in 7.2 ms).
