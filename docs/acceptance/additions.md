# Acceptance: trust and team quality (design 8.6)

Run on 2026-12-20, macOS, Pi 1.10.0. Screenshots are in `additions/`.

## Setup

- The installed binary served 127.0.0.1:4600. The previous binary was kept as
  `~/.local/bin/rig-roll.prev`.
- It was started with `--model anthropic/claude-haiku-4-5`,
  `--strong-model anthropic/claude-sonnet-4-6` and
  `--review-model openai-codex/gpt-5.6-luna`. Step 6 is about model choice,
  so the Lead got Sonnet and the reviewer got a model from another family.
  Everything else ran on Haiku.
- I looked at it in Chrome through playwright-cli.
- Project: a new git repository `trust`, a small Go package with one function
  and one test.
- Factory *Trust*, made from the Starter template, with the check command
  `go test ./... && go vet ./...`.
- Factory *Trust Solo*, made from the Solo template, on a clone of the same
  repository reset to its first commit.

`go test ./...` and `go vet ./...` pass. These are the new tests.

| Step | Tests |
|---|---|
| 1 | `TestMergeCardCarriesTheCheckAndTheDiff`, `TestFailedCheckNeedsASecondYes`, `TestConfirmedYesMergesDespiteAFailedCheck`, `TestMergeCardWarnsWhenTheBranchWasRewritten` |
| 2 | `TestSpendLimitPausesAndAsks`, `TestNoAtTheSpendLimitStops`, `TestRaisingTheLimitInConfigAnswersTheCard` |
| 3 | `TestReadOnlySeatsGetAnAllowlist`, `TestTemplatesLetOnlyTheBuilderWrite` |
| 4 | `TestNewWaitingCardsNotifyOnce` and `TestPageScriptParses`, both run through Node and skipped without it |
| 5 | `TestEndedConversationLeavesAResult`, `TestSoloTemplateRuns`, `TestTemplatesLoad` |
| 6 | `TestSmallWorkGoesStraightToTheBuilder`, `TestNormalWorkRunsTheBlueprintWithFilesAndTheCheck`, `TestRouteCanBeTurnedOff`, `TestTierModelsForNewMembers`, `TestTeamModelsWarnsWhenReviewAndBuildShareAProvider` |

## 1. Check and diff on the merge card: pass, with two fixes

- **The first run.** C-1, "Add a function Unique…", ran plan, gate, build and
  review. It reached a merge card showing *Check passed*
  (`go test ./... && go vet ./...`, 1s, commit d0b41944), "Run the check
  again", and three changed files with added and removed counts. Opening
  `words.go` showed its diff in colour (`t1-merge-card.png`).
- **The second confirmation.** I changed the check so that it needs a
  CHANGELOG, then pressed "Run the check again".
  - The card turned red: *Check failed*, exit 1, ending with "CHANGELOG.md is
    missing" (`t1-failed-check.png`).
  - Pressing Yes did not merge. It showed "The check failed. Merge anyway?"
    with *Merge anyway* and *Cancel* (`t1-confirm.png`).
  - A plain Yes sent straight to the server was refused with "The check
    failed. Confirm to merge anyway."
  - I pressed Cancel, put the real check back, and ran it again. It passed,
    and Yes merged (f357166).
- **Fix 1.** The card's evidence list still said "passed" after the rerun
  failed. The result now lives only in the check box, which the rerun
  updates.
- **Fix 2, finding `.62`.** In C-2 ("Fix the typo Helo") the Haiku builder
  searched the owner's checkout instead of the worktree, did not find the
  typo, and ran `git reset --hard` back to the first commit. The merge was
  refused with "nothing was changed", which is safe but came late. Two
  guards now:
  - the members' prompt forbids reset, rebase and history rewrites, and says
    to read files in the worktree, not in the owner's checkout;
  - rig-roll keeps the commit each branch started from, and the merge card
    warns when the branch no longer contains it.

## 2. Daily spend limit: pass, with three fixes

- **Setting it.** In Factory config I set Trust's limit to 0.05 USD. Trust
  had already spent 0.27 USD that day. The row read "Today: $0.27 of $0.05"
  (`t2-config.png`).
- **The card.** I started C-4 ("Longest") while watching the hub.
  - Before any member was asked anything, C-4 got the card "Trust spent 0.27
    USD today, its limit. Raise the limit for today?".
  - The hub's waiting strip showed it as *Spend limit*, and the header showed
    "$1.56 today" over all factories (`t2-hub-spend.png`).
- **No.** C-4 stopped with "Stopped at today's spend limit". C-5, started
  after that, did not run.
  - **Fix 3.** C-5 said "Queued. Another conversation is running", which was
    wrong. It now says "Held: today's spend limit is reached…".
- **Continuing.** A message about C-4 brought the card back
  (`t2-spend-card.png`).
  - While the card waited, the Lead tried to message the Analyst. The limit
    refused that team message, as designed. The Lead then asked the owner
    with `ask_owner`.
- **Yes.** Yes raised today's limit.
  - **Fix 4.** Yes used to add one limit on top of the limit. Because spend
    (0.27) was far above it, the factory would still have been over the limit
    and would have asked again at once. Yes now allows one more limit's worth
    above today's spend: the limit became 0.32.
  - The Lead's own turn then reached 0.33, and a new card came, which is
    correct.
- **Raising it in Factory config.** I set the limit back to 10 USD.
  - **Fix 5.** Nothing restarted: a change in Factory config did not wake the
    engine, and the open card stayed. Now a config change that puts the
    factory under its limit answers the open spend cards ("The limit was
    changed in Factory config") and the runs go on.
  - Checked after the fix: C-4 went on at once, ran to its merge card, and
    was merged.
- **Your answer.** While I was driving this, you answered C-5's plan gate
  Yes from the page. That was the answer my script would have given. C-5 had
  looked stuck because it was waiting behind C-4.

## 3. Tool limits per role: pass

- In the templates, the Lead, Analyst, Reviewer and Investigator carry
  `x-rig-roll: {tools: [read, grep, find, ls]}`.
- Trust's Reviewer reported these active tools: find, grep, ls and read,
  plus the team tools. There was no bash, edit or write
  (`t3-reviewer-tools.png`). The Builder reported bash, edit and write as
  well.
- In C-1 the reviewer only read: the plan, `diff.patch`, `check.txt`, the
  build hand-over and the code. It sent one `message_member`.
- **Not checked:** a read-only member asking for more tools, or trying to
  write. None of them tried in these runs.

## 4. Notifications: partly checked, honestly limited

- **The tab title.** It showed `(1) Trust · rig-roll` while C-1's merge card
  waited, and `(1) rig-roll` on the hub while the spend card waited.
- **The switches.** Hotkeys and app shows *Count in the tab title* and
  *Desktop notification*, with the browser's permission explained
  (`t4-settings.png`).
- **The desktop notification itself was not seen.** The test browser
  (headless Chromium under playwright-cli) reports the permission as
  `denied`, and playwright-cli cannot grant it.
- **What I did instead.** I replaced the page's `Notification` with a
  recorder that reports permission granted, then let a real card arrive from
  the server. The page's code made exactly one notification: "Trust is
  waiting on you | C-4: Trust spent 0.27 USD today, its limit…".
- **Still to check:** the owner sees a real notification in their own
  browser, and that clicking it opens the factory.

## 5. Solo template and Results: pass

- *Solo* is in the templates list (one member, solo). It ran C-1 with the
  same request as Trust's C-1, on Sonnet: 56s, $0.10, check passed, merged
  (`t5-results-solo.png`).
- Trust's Results lists its five conversations
  (`t5-results-team.png`).
  - Totals: merged 3 of 5, check passed 5 of 5, average time 4m 57s,
    average cost $0.16, total $0.79.
  - Each row shows the route, time, cost, each stage with its member and
    model, the check, and whether it was merged.
- On this one small request the team took 2m 50s and Solo 56s, at the same
  cost ($0.10). The team's time includes my answer at the plan gate. One
  request decides nothing; Results is there to collect more.

## 6. Team quality: pass

- **Independent review.**
  - In C-1 the reviewer ran on `openai-codex/gpt-5.6-luna`. Its brief named
    rig-roll's check result (PASSED) and the paths of `check.txt` and
    `diff.patch`, and it read both before judging.
  - In C-4 the reviewer said `VERDICT: changes needed`. The work went back
    to the builder (build, then review again: five stage rows in Results),
    and the second review said ready.
  - The Team models page of the older Notes Factory warns that its Reviewer
    reviews on the same provider as its Builder (`t6-models-warning.png`).
- **Routing by size.**
  - C-3 ("Rename the test TestCount to TestCountWords") was judged small. It
    went straight to the builder, then the check and the merge card, with
    the line "The Lead judged it small…" (`t6-small-route.png`). It was
    merged.
  - C-1, C-4 and C-5 were judged normal.
  - C-2 also took the small route; its failure is the reset of step 1.
- **Hand-overs as files.**
  - `.rig-roll/conversations/C-1/` holds `01-understand.md`, `02-build.md`,
    `03-review.md`, `diff.patch` and `check.txt`.
  - The builder's first tool call was a read of `01-understand.md`.
- **Model mix.** With `--strong-model` and `--review-model`, a new Starter
  factory got Lead on Sonnet 4.6, Reviewer on gpt-5.6-luna, and Analyst and
  Builder on Haiku. Results shows the model of each stage.

## Found by the tests and fixed

- **An answer could be lost.** It was given while the run that raised the
  card was still stopping. `enqueue` skipped a conversation still counted as
  running, and `drive` re-queued only runs paused on a card. This happened
  half the time in `TestRaisingTheLimitInConfigAnswersTheCard`, and could
  happen with a very quick Yes on any card. Now `drive` puts back in line a
  run that is neither paused nor finished. That test passed 8 of 8 times
  after the fix.
- **A message right after a member's reply could fail.** It went as a steer
  to a Pi whose turn had just ended, with "Pi refused steer: Agent is not
  running" (`TestEventsResumeAfterLastEventID` failed once in three runs). A
  refused steer is now sent as a prompt.

## Found and not fixed

- **Finding `.63`.** A conversation queued behind another branches from
  `main` before the first is merged. C-5 conflicted with C-4 in `words.go`,
  and its merge was refused with nothing changed. This belongs to the
  parallel-conversations slice (`.58`).
- **C-2's branch** is kept as it is, unmerged.
