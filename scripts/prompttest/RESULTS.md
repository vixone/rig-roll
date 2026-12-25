# Old and new role prompts, tried on the same jobs

**No template is shown to be better.** Old and new prompts got the same number
of jobs right: 46 of 48 each.

Old is the templates at `994c41d`, new at `c899178`. Each of four jobs ran
three times per template and arm, 96 judged runs, with a real Pi in auto mode
with the route choice off. A hidden test run by `go test` judged each
(`grade.go`).

| Template | Prompts | Jobs right | Cost | A run | Time a run | rounding | csv-date | negative | search |
|---|---|---|---|---|---|---|---|---|---|
| solo | old | 12 of 12 | $2.38 | $0.20 | 1.0 min | 3/3 | 3/3 | 3/3 | 3/3 |
| solo | new | 12 of 12 | $2.26 | $0.19 | 1.0 min | 3/3 | 3/3 | 3/3 | 3/3 |
| starter | old | 12 of 12 | $3.60 | $0.30 | 1.6 min | 3/3 | 3/3 | 3/3 | 3/3 |
| starter | new | 12 of 12 | $3.56 | $0.30 | 1.6 min | 3/3 | 3/3 | 3/3 | 3/3 |
| workers | old | 12 of 12 | $3.25 | $0.27 | 1.4 min | 3/3 | 3/3 | 3/3 | 3/3 |
| workers | new | 12 of 12 | $3.10 | $0.26 | 1.4 min | 3/3 | 3/3 | 3/3 | 3/3 |
| debug | old | 10 of 12 | $3.25 | $0.27 | 1.5 min | 3/3 | 3/3 | 3/3 | 1/3 |
| debug | new | 10 of 12 | $3.59 | $0.30 | 1.6 min | 3/3 | 3/3 | 3/3 | 1/3 |

Research was not run (about $1.56 to $1.92 a run): not shown to be better.

Spent $27.38 of $30 at list prices, $2.41 of it on runs that were not judged
(the script was being fixed, or was killed).

## What it says

- The jobs are too easy to tell the prompts apart: the old ones already passed
  everything except one job in one team. The traps did not catch these models.
- The four failures are one thing, in both arms of Debug and fix: the search
  already ignored case, and the team changed it anyway for Greek letters such
  as a final sigma. The change is arguably right, but the job was judged as
  set beforehand: no code changes.
- Cost and time differ little, and three runs are few. Debug and fix costs
  about a tenth more a run with the new prompts; its Investigator now runs
  commands.

## Limits

- Models: `anthropic/claude-opus-5-6` (Lead, Solo) and
  `anthropic/claude-sonnet-5-6` (the others), thinking medium. The prompts
  were not run on ChatGPT, Gemini or Grok.
- After the trial, two Debug and fix prompts (Investigator, Lead) were
  shortened by a few words, so that no prompt is longer than the old one apart
  from a section it did not have. That wording was not run again.
- In auto mode rig-roll refused the Yes on a merge card the Lead had handed to
  the owner. The script then merged the branch itself before judging.

## Running it again

    go run ./scripts/prompttest -base 994c41d

`ledger.json` holds every run and its cost, and counts towards the $30: cells
in it are not run again. `-table` prints the table without running anything.
