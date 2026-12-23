# Trim the Settings window

Approved by the owner in chat, 2026-12-23. Built on the branch `trim-records-pages`.

This replaces two lines of the Settings window design (2026-12-22): the Records row of its table, and "Results and Decisions log stay in the settings window for now, under Records".

## Why

Counted over 603 session files (23,420 tool calls):

| What | Use |
|---|---|
| `log_search` | 242 calls, by all four roles |
| `log_add` | 80 calls, by the Lead |
| `team_read` what=results | 0 of 56 `team_read` calls |
| Entries the owner wrote in the log | 0 of 164 |
| Notes that are the owner's rules | 2 of 35 |

The team uses the decisions log through its tools. The owner does not use its page.

## What changes

- The Results page, the Decisions log page and the Records group are gone from the Settings window, with their routes: `GET /api/f/{id}/results`, `GET /api/f/{id}/log` and `POST /api/f/{id}/log`.
- The Notes page shows the owner's rules, then the rules the member proposes. A member's plain notes are not on it. Adding a rule, making a proposed one a rule, turning a rule back into a plain note, and Delete work as before. A rule turned back into a plain note leaves the page.
- A member with 100 notes is told to remove some with `note_remove` or `team_notes`. It is no longer sent to Settings.

## What stays

- Both records: `.rig-roll/decisions.jsonl` and the results of ended tasks. Analytics, stale tasks, the archive and failed merges read the results.
- The tools `log_search`, `log_add`, `team_notes` and `team_read`, what=results included.
- The notes routes.
- No new store.

## For the decisions log:

- Decision: the Results and Decisions log pages leave the Settings window, and the Notes page shows only rules and proposed rules. Why: the owner wrote 0 of 164 log entries and 2 of 35 notes are rules, while members called `log_search` 242 times. The records and tools stay. Replaces the 2026-12-22 decision to keep both pages under Records for now.
- Decision: mx, beads and an own SQLite store stay rejected, looked at again on 2026-12-23. mx was dropped in E-80. SQLite was rejected in E-81 (4.4 MB, 10 modules). beads v1.4.2 runs on Dolt only, needs cgo for its embedded mode and ships archives of 51 to 57 MB (from its docs, not run). rig-roll has to work on a fresh computer.
