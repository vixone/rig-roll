# Slice 1 acceptance: hub and standing teams

Run on 2026-12-20, macOS (Darwin 25.6), Pi 1.10.0, every member on
`anthropic/claude-haiku-4-5`. The server was the installed binary
(`go build -o ~/.local/bin/rig-roll .`), started with
`rig-roll up --model anthropic/claude-haiku-4-5`. The page was driven and
looked at in Chrome through playwright-cli at 1440×900. Screenshots are in
`slice-1/`.

Checks: `go test ./...` and `go vet ./...` pass. The tests listed in design
section 10 exist and pass with the fake Pi:

- importing spec folders in each dialect;
- a linear run;
- a gate across a restart;
- a conditional edge;
- the visit limit;
- stop and continue;
- the queue;
- Host and Origin refusals;
- the CSP header;
- SSE resume with `Last-Event-ID`;
- the six prompt sections;
- worktree, branch and merge, including a refused merge;
- state files surviving a kill mid-write.

Tests added since then cover a gate answered with Other, a session per
conversation, and a fresh start at the token limit.

## The ten points

1. **Hub at 127.0.0.1:4600 with a Starter team factory on a scratch git
   project. Pass.** I made a small Go package `notes` with one commit, and
   `rig-roll new --project … --name "Notes Factory"` made the factory
   through the running server. The hub showed its card, with Lead, Analyst,
   Builder and Reviewer chips, and the three templates (`a1-hub.png`).
   `up` was run with `--no-open`, so the browser was opened by playwright,
   not by `up`.
2. **A message to the Lead opens a conversation; the members work in turn;
   text and tool calls stream; items appear in their lists. Pass.** I sent
   "Add a function Titles(ns []Note) []string …" from the chat box.
   - C-1 opened on the branch `rig-roll/C-1-…` in `.rig-roll/work`.
   - The Analyst's plan streamed in, and F-1, T-1 and R-1 appeared in the
     members' lists (`a2-working.png`).
   - Tool calls showed as expandable rows; failed ones are outlined red.
3. **A gate shows as a card on the factory page and in the hub's waiting
   strip; Yes continues. Pass.** The Lead wrote the plan-approval question
   with four evidence lines. It showed on the hub (`a3-hub-waiting.png`) and
   in C-1 (`a3-gate-card.png`), and Yes started the build.
4. **Steer changes what a working member does; Stop ends its turn. Pass.**
   - While the Builder worked I steered it to add the doc comment "Titles
     returns the titles of the notes, in order." The steer arrived between
     tool calls (`a4-steer-builder.png`), and the committed `notes.go` has
     exactly that comment.
   - Stop on the working Reviewer ended its turn. R-1 said "Stopped.", the
     pane said "You stopped this member." (`a4-stop.png`), and a message to
     the Lead about C-1 continued the run.
   - My own mistake on the way: the first steer went to the Lead, because the
     chat box still had focus when I pressed `3`. The Lead took it into C-1
     correctly.
5. **`rig-roll stop`, then `rig-roll up`: same state, and a member answers
   "what did you just do?" from its session. Pass.**
   - `stop` left no Pi processes.
   - After `up`, the hub showed the same factory with the merge card still
     waiting.
   - Asked "What did you just do?", the Builder described the Titles change,
     its test and commit 3680de7 (`a5-memory.png`).
6. **A model change shows in `get_state` and survives a restart. Pass.** In
   Agent settings, which lists the models Pi reports (`a6-agent-settings.png`),
   I switched the Analyst to `anthropic/claude-haiku-4-5-20251001`.
   `GET /api/f/notes-factory/members/analyst?live=1` (which asks Pi's
   `get_state`) gave that model before and after the restart.
7. **Reloading `/f/<id>?m=builder&open=T-1` shows the same member and item.
   Pass** (`a7-reload.png`).
8. **The changes are on a branch in the worktree, not in the checkout; the
   merge card merges on Yes. Pass.**
   - Before the merge, `main` in the checkout was still at the first commit
     and had no `Titles`.
   - The card read "Merge rig-roll/C-1-… into main?" with "1 commit" and the
     two files (`a8-merge-card.png`).
   - Yes made the merge commit 16a9136; `go test` passes in the checkout;
     the conversation says "Nothing was pushed." (`a8-merged.png`).
9. **The repository's own factory makes one small real change through to
   the merge card. Pass.**
   - `rig-roll new --project <this repo> --from rig-roll --name rig-roll`,
     with mission `mission-vuhq` set in Factory config.
   - Request: one sentence after the README's first paragraph saying the
     server listens only on 127.0.0.1 and loads nothing from another host.
   - Plan, gate (Yes), build, review, then the card "Merge … into hub?" with
     1 commit to README.md (`a9-merge-card.png`). The diff was that one
     sentence.
   - Yes merged it into `hub` (4000f9e). Nothing was pushed.
10. **The three named examples import and run. Pass.** `rig-roll import
    <example> --project <empty folder>` for `blueprint-linear`,
    `blueprint-human-gate` and `blueprint-revision-loop`, on folders that are
    not git repositories. Each reported "Left out: Other files (README.md)".
    One request each:
    - linear: extract, then handoff, then the report;
    - human gate: prepare, then the audience question as a card. I answered
      Other "Customers" (`a10-gate-other.png`), and the run wrote the
      customer update;
    - revision loop: the Lead routed the conditional start to draft, then
      check, then end.

## Found and fixed during the run

- **Other on a gate re-ran the stage** before going on (human gate: prepare
  ran twice). Other is now the owner's answer to the gate and the run goes
  on with it. There is a test, and design 5.1 says so.
- **A conditional start had no "Started C-n" line.** It now says which stage
  the Lead chose to begin with.
- **When the Lead works a stage itself**, its blocks read "Foreman to
  Foreman"; now there is no "to".
- **A decision answer appeared in the Lead's live pane as a message to it.**
  It is now a plain note.
- **Answer on the hub, and opening any factory, member or item, landed at
  the top.** They now land at the latest point, which is the decision card
  when one waits (owner's report; checked in the browser: scroll position
  2693 of 2693, `d2-answer.png`).
- **The page asked for `/favicon.ico`** (a 404 in the console); an icon is
  now served from the binary.

## Context handling and a clean Pi (decisions .38, .41, .42)

Decided by the owner during the run, built, and checked with real Pi.

- **Sessions.** After a restart, the second conversation C-2 ran the Analyst
  in `notes-factory-analyst-C-2` while the Lead stayed on
  `notes-factory-lead`.
- **Fresh start** on the Lead (button in the live session header) asked for
  a handover note, moved the Lead to `notes-factory-lead.1`, and put the note
  in `run/lead.prompt.md` (`c2-fresh.png`).
- **The automatic limit** (175,000 tokens by default) is covered by a test
  with the fake Pi. Real sessions in this run stayed far below it, so it
  never fired here.
- **Extensions in RPC mode** (finding .40, Pi with the owner's settings):
  billion-context and auto-handover both load. auto-handover replaced the
  session with a random id after each turn over a lowered limit, and
  `new_session` does the same. With `PI_AUTO_HANDOVER_ENABLED=0` the id held.
- **A clean Pi.** Members now run with `--agent-dir ~/.rig-roll/pi-agent`.
  - The hub showed the Set up panel while that directory had no login
    (`d1-setup.png`).
  - I pressed "Yes, use my Pi login" to go on. That links
    `~/.rig-roll/pi-agent/auth.json` to `~/.pi/agent/auth.json`; delete the
    link to undo it.
  - The next run used plain tools (read, edit, bash, ls) with one failed
    call, against many failed `codemode` calls under the owner's settings
    (finding .35). C-2 merged (4adc868).
- **The shared login is safe to refresh:** Pi locks the file a symlinked
  `auth.json` points to (finding .43).

## Not checked, or not as asked

- `rig-roll up` opening the browser itself; every run used `--no-open`.
- The Install Pi button. Pi was already installed, so the install path ran
  only in code review, not for real.
- The page and the server on Linux and Windows. The code builds for both
  and has fallbacks; running it there is slice 6.
- Spend shows Pi's reported cost: $0.38 for the notes factory and $0.22 for
  the repository's own factory over the run.
