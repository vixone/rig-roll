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

## Debug and fix, after the review

All four failures were a Debug and fix team changing code that already did
what was asked. Its stage prompts, Fixer, Lead and Investigator now let it end
with no code change. That wording ran at `8ad23df`, as `new2`:

| Template | Prompts | Jobs right | Cost | A run | Time a run | rounding | search |
|---|---|---|---|---|---|---|---|
| debug | new2 | 4 of 4 | $1.10 | $0.27 | 1.4 min | 1/1 | 3/3 |

The search job went from 1/3 to 3/3 (each run added a test only), and one real
fault was still fixed. This is not proof that the template is better: the
wording was written for the job it was then tried on, the runs are few, and
rig-roll itself had changed in between.

Spent $28.48 of $30 at list prices in all, $2.41 of it on runs that were not
judged (the script was being fixed, or was killed).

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
- After the trial, one line of Solo's prompt changed (when to ask the owner).
  That wording was not run.
- No prompt is longer than the old one, apart from a section it did not have.
- In auto mode rig-roll refused the Yes on a merge card the Lead had handed to
  the owner. The script then merged the branch itself before judging.

## Running it again

    go run ./scripts/prompttest -base 994c41d

`ledger.json` holds every run and its cost, and counts towards the $30: cells
in it are not run again. git does not hold it, so a new clone starts with an
empty ledger and the $30 limit counts only the runs made there. A changed
wording runs in its own row with `-arms new2`. `-table` prints the table
without running anything.

## Splitting work (T-280)

`go run ./scripts/prompttest -split -base 6d2b45d`: the Lead's first turn on a
request, then everything stops, so no member is paid for. 60 runs, $8.37 of
$10 at list prices. `old` is the base commit's rig-roll and templates, `new3`
this change, and `kept3` this change with the old templates: a team made
before.

The requests: three independent parts; currencies, where an invoice, a report
and the CSV files build on one new type; and one change (the order date in the
CSV export). "Needs T-1" means the Lead kept the groundwork and filed the rest
behind it. A task for a rounding bug the Lead found on the way is not counted.

| Lead | Arm | Independent | Groundwork | One change |
|---|---|---|---|---|
| Lead and workers | old, 2 rounds | 3 and 3 tasks, no needs | 4 and 4 tasks, 3 need T-1 | 1 and 1 |
| Lead and workers | new3, 2 rounds | 3 and 3 tasks, no needs | 4 and 4 tasks, 3 need T-1 | 1 and 1 |
| Lead and workers | kept3, 1 round | 3 tasks, no needs | 4 tasks, 3 need T-1 | 1 |
| Starter | old, 2 rounds | 1 and 1 task | 1 and 1 task | 1 and 1 |
| Starter | new3, 2 rounds | 3 and 3 tasks, no needs | 4 and 4 tasks, 3 need T-1 | 1 and 1 |

One run each with `new3`: a Swarm crew's Lead filed 3 pieces with `goal_split`,
none needing another, and no task; Debug and fix's Lead filed one task for each
of two faults.

Two wordings were tried and dropped. "Under about 20 minutes of building stays
together" kept all three independent parts in one task, also for `workers`: a
Lead judges a part "a few minutes of building". "A few lines are not big enough"
kept the currency request whole. What works is judging a part by whether it has
files of its own.

## Prompts say each rule once (T-356)

The old arm is rig-roll as built from `1e11d481`, the new one as built from the
branch, where each rule stands once across the prompt, the role file and the
tool descriptions. The Lead ran Claude Opus 5.6 at medium. The runs cost
$7.08.

Jobs run to the merge (`-teams solo,starter -jobs rounding,search -rounds 2`):

| Team | Prompts | Jobs right | A run |
|---|---|---|---|
| solo | old | 4 of 4 | $0.16 |
| solo | new | 4 of 4 | $0.16 |
| starter | old | 4 of 4 | $0.32 |
| starter | new | 4 of 4 | $0.29 |

The Lead's first turn only (`-split -teams starter,swarm -jobs
independent,groundwork -arms old,new -rounds 2`):

- starter: one task for the whole job in all 8 runs, old and new.
- swarm, independent: old 3 and 3 pieces side by side; new 3, and 3 with a
  last piece for the README, as the split rules ask of shared documents.
- swarm, groundwork: old 5 pieces both times (1, 3, 1 side by side); new 5
  (1, 3, 1) and 6 (1, 4, 1).
- No split was refused.
- swarm again after the swarm Lead's one-owner rule moved from its role file
  into goal_split's description (arm `new2`): independent 3 pieces side by
  side both times (once with a last README piece), groundwork 6 (1, 4, 1) and
  5 (1, 3, 1). No split was refused.

The new text did no worse in any of these. It is a small sample, and it tries
neither the debug and research teams, nor the factory/ team, a goal in
trouble, a crew, mocks or schedules.
