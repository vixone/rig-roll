# The Lead owns "done" in every team

Date: 2026-12-21. Task T-64. Follows decision mission-vuhq.68 and builds the
open item mission-vuhq.69 (the question behind them is .67). Design only.

In every team the Lead owns "done": it writes a brief with acceptance
criteria when a task starts, and at the end it checks each criterion and
accepts the task or sends it back naming the one it missed. No model relays
between members; everyone reads the same files.

## 1. What exists today

- **Size turn** (`quality.go` `sizePrompt`, `askLeadSize`): one Lead turn at
  the start, ending `SIZE: small|normal`. Asked only when `sizeAsked()`:
  routing on, more than one stage, and an implement stage.
- **Route turns** (`prompts.go` `routePrompt`): end `NEXT: <stage>`, and may
  pick only a blueprint edge. **Gates** (`gatePrompt`) ask the owner, and
  are answered by the Lead in auto mode.
- **End report** (`reportPrompt`, engine step `report` then `merge`): ten
  lines for the owner, "only what the hand-overs show". The mission-stack
  design (2026-12-21-mission-stack-design.md, §6) already asks this turn to
  record findings in `mx` and take a Context Snapshot.
- **Merge card**: `Decision{Kind:"merge"}` with the check and the files.
- **Hand-overs as files**: `keepHandover` writes `conversations/T-n/NN-stage.md`,
  and `qualityBrief` lists them to every later stage.
- **Lead turn queue** (`leadq.go`): one Lead turn at a time, labelled
  `[T-n · L-n · kind]`. The Lead is `def.Foreman`; Solo's foreman is `solo`.
- **The gap**: nothing holds the owner's request as checkable criteria, and
  the report repeats the hand-overs instead of judging them.

## 2. The brief

- **Written in the size turn**, so it costs no extra turn. The prompt adds:
  "Write 1 to 5 numbered acceptance criteria, each one a thing someone can
  check in the result." The reply ends:

      CRITERIA:
      1. <criterion>
      2. <criterion>
      SIZE: small|normal

- **No size turn** (routing off, or no implement stage): a short "brief"
  Lead turn takes its place at step `size`, with the same format and no
  `SIZE:` line. A team with a Lead never skips the brief.
- **Kept** in `Run.Criteria []Criterion{Text, Mark, Why}` (saved with the
  item, so a restart keeps it) and in `conversations/T-n/brief.md`: the
  request, the criteria, and in auto mode the Lead's assumptions.
- **Seen by members**: `qualityBrief` puts it first, above the hand-over
  list: "## What counts as done: brief.md. Work to these criteria and say in
  your hand-over, by number, which you met." The Analyst's plan covers each
  criterion. The Reviewer judges against them too, but the verdict on
  "done" stays with the Lead.
- Questions for the owner are asked once, here at the start (the existing
  gate cards). In auto mode the Lead writes its assumptions in `brief.md`.

## 3. Acceptance at the end

*Built by T-141 (`internal/factory/accept.go`). The first design had the
Lead judge every task in its report turn. Since T-70 rig-roll writes the
report itself after a clear "ready", so the Reviewer now judges first and the
Lead only what is left (decisions log E-106).*

- **The Reviewer judges first.** Its brief lists the criteria and asks for
  one line per criterion right before its VERDICT line. The review of a
  merge conflict's resolution does not ask, and keeps the marks there are.

      1: met – <why>
      2: not met – <why>
      3: could not verify – <why>
      VERDICT: ready

- **All met**, verdict ready and no failed check: rig-roll records the marks,
  writes the report and goes on to the merge card, with no Lead turn. A
  team with no check command, or no git, has no check that can fail.
- **Changes needed** goes back to the build stage, as before.
- **Anything else** at the end of a run (a criterion not met, not verified
  or without a line, a failed check, a small task or a team with no review,
  `leadRoutes: ask`) gives the Lead one acceptance turn: the report turn with
  the criteria, the hand-over files, the check's result and the path of
  `diff.patch` added. Before it the engine runs `checkBranch`, which reuses
  the result when the commit has not changed. A run the owner ended with No
  at a gate gets the plain report turn.
- The Lead writes its report, then the criterion lines, then a verdict:
  `VERDICT: accept`, or `VERDICT: back <stage> – <criterion number>`. A
  criterion without a line reads "could not verify".
- `<stage>` must be a stage this run has already been through (the
  blueprint allowed it then).
- **Send-back**: the engine adds a note to `Run.Notes` ("The Lead sent this
  back: criterion 2 was not met: <why>"), then `goTo(stage)`. The run goes
  on along the blueprint's own routes and is judged again at its end. A new
  hand-over clears the marks.
- Limits: at most **2 send-backs per task** (`Run.SentBack`). `VisitLimit`
  (5) and its card still apply.
- **A refused send-back** (the third, or a stage not yet run) is read as
  accept with the criterion marked "not met". The merge card carries a
  warning (`Run.Refused`), so auto mode does not say Yes by itself and the
  Lead settles the card. A task the Lead accepts with a criterion not met
  merges as usual.
- A reply the parser cannot read never blocks: every criterion is marked
  "could not verify" and the run goes on to the merge card.
- **The merge card** starts with one line, such as "Met 2 of 3. Not met: 2
  (the readme names it). Sent back 1." A task moved to the merge by hand
  before it was judged has no such line.

## 4. Fixed text and what a team's spec may change

- **Fixed in rig-roll**: a "Your role as Lead" block that `composePrompt`
  puts before the six sections of the foreman only, and that the prompt
  editor cannot remove (.68); the `CRITERIA:` and `VERDICT:` formats, which
  the parser needs.
- **A team's spec may change**: the six sections, including how strict the
  Lead is and its words. It may add standing criteria in the "When the work
  counts as done" section, as lines starting `- Always:` (for example
  "- Always: the tests pass"); rig-roll puts them first in every brief.

## 5. Cost

| | Lead turns before | With this |
|---|---|---|
| Normal task, every criterion met | size + routes | the same |
| Normal task, a criterion not clearly met | size + routes | + 1 report |
| Small task | size | + 1 report |
| Team with routing off | routes | + 1 brief turn, + 1 report when not all met |
| Solo (one stage, no size turn) | report | + 1 brief turn |
| Each send-back | – | + 1 stage, + its routes, + 1 report when not all met |

A route the Reviewer's verdict decides costs no turn (T-70).

- Output tokens: about 100–200 more in the size turn and 100–200 more in
  the report, and as many in the review. Input: a few hundred (criteria,
  check line, file paths). The hand-overs and the diff are named as files,
  not pasted, so the Lead's session stays small (`askTurn` already fresh-starts it).
- **Small tasks stay cheap**: one report turn more, since no one else
  judged the work; 1 to 3 criteria, one-line verdicts, and a
  send-back only to the implement stage.

## 6. What the owner sees

- On the task: a **Criteria** list under the request, each with ● met,
  ○ not met, ? could not verify, and the Lead's one-line reason on hover
  and when opened (a click on the line). The mark has words for a screen
  reader. While the task runs the list has no marks; a task with no
  criteria has no list.
- The merge card repeats the list, with "Met 2 of 3" in its headline. It
  keeps the marks as they stood when the card was raised.
- A send-back is a normal block: "Lead sent it back to Builder (build):
  criterion 2 not met: <why>".
- Results gets two columns: "Criteria met" (n/m) and "Sent back" (n).
  "Sent back" counts every stage run at the same or an earlier stage of the
  blueprint than the run before it, whoever caused it: the Reviewer, the
  Lead, the owner's Other, a conflict, a move by hand. The merge card's
  "Sent back n" counts only the Lead's. A task from before this has empty
  cells; one with no judged criteria has only the count.

## 7. A team with no Lead, and Solo

- **No Lead-like role** (no foreman, or the foreman works no Lead turns):
  today's behaviour, no brief. The task says in one line "This team has no
  Lead, so no criteria were set."
- **Solo**: its foreman is `solo` itself. No size turn, so the brief turn
  of §2 goes to `solo`; acceptance is in its report turn. There is no earlier
  stage to send back to, so "back" is not offered: a missed criterion shows
  as ○ on the merge card, beside rig-roll's check, which is the independent
  part. This reading of .68 for Solo is ours, not the owner's (see §9).

## 8. Build order

- **B1. The brief.** Size-turn prompt and parser, brief turn when there is
  no size turn, `Run.Criteria`, `brief.md`, the `qualityBrief` line, the
  fixed Lead block, standing `- Always:` lines. Tests (fake Pi): the size
  reply is parsed into criteria; a restart keeps them; a Builder stage
  prompt names brief.md; the Lead block survives a prompt edit; routing off
  adds exactly one brief turn; no foreman adds none.
- **B2. Acceptance.** Report prompt, verdict parser, `checkBranch` before
  the report, send-back with the note via `goTo`, the limit of 2, the merge
  card text. Tests: accept; unreadable reply goes on with "could not
  verify"; a stage not yet run is refused; the third send-back is refused.
  **Acceptance run (.69)**: a fake-Pi task with three criteria whose first
  build misses criterion 2; the Lead replies `VERDICT: back build – 2`;
  the Builder's next prompt contains "criterion 2 was not met"; the second
  report accepts; the merge card shows 3 of 3 met and "Sent back 1".
- **B3. The page.** Criteria list on the task, the merge card list, the
  send-back block, the Results columns. Tests: web page tests for the
  marks and the words, and that criteria go in as text, never HTML.

## 9. Open questions, with a recommended answer

1. May the owner edit the criteria? **No for now**; they can write to the
   Lead, who can send the task back. Revisit after B3 is used.
2. Send back to the Analyst or the Builder? **The Lead chooses** among
   stages already run; the prompt suggests the stage that owns the
   criterion, and on a small task only the implement stage.
3. Does "could not verify" block the merge? **No**; it shows as ? on the
   merge card and the owner decides.
4. Solo judging its own work (§7): **accept it**, since rig-roll's check is
   the independent part; the Lead confirms this reading of .68.
5. Does the brief also go to the mission store? **No**; the report's
   existing mission-stack keep lines are enough.

Decided by the Lead for the owner in auto mode (T-73): 1 no, the owner does
not edit criteria for now; 4 yes, Solo judges its own work with rig-roll's
check as the independent part; 5 no, the brief is not written to the
mission store.
