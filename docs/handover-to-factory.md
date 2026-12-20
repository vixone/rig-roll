# Handing rig-roll to its own factory

From decision `mission-vuhq.60` on, rig-roll is built by its own factory,
*rig-roll's own team*, one conversation per feature. This page says how to
run that day to day, and lists the remaining work as requests to paste into
the Lead's box, in order.

## The factory as it is set up

| Seat | Model | Tools |
|---|---|---|
| Lead | `anthropic/claude-opus-5-5` | reads only |
| Analyst | `anthropic/claude-sonnet-5-5` | reads only |
| Builder | `anthropic/claude-sonnet-5-5` | all; the only seat that writes |
| Reviewer | `openai-codex/gpt-6.2-sol` | reads only; another model family than the Builder |

- These models are an open question, `.64`. Change them in Team models.
- **Blueprint:** understand (Analyst), then the owner approves the plan, then
  build (Builder), then review (Reviewer). The review either goes back to
  build or ends with the merge card.
- **Small route:** a request the Lead judges small goes straight to the
  Builder, then the check and the merge card.
- **Check:** `go test ./... && go vet ./...`, run by rig-roll itself on each
  branch before review and before the merge card. A failed check needs a
  second Yes to merge.
- **Spend limit:** 30 USD a day. At the limit the factory pauses and asks.
- **Where it works:** in its own git worktree at `.rig-roll/work`. Each
  conversation gets its own branch, made from the branch your checkout is on.
  On Yes, rig-roll merges into that branch in your checkout. Nothing is
  pushed.

**Keep your checkout on `hub`, or another work branch, never on `main`.**
AGENTS.md: nothing is committed to `main` without your Yes, and the merge
card merges into whatever branch you are on.

## After a merge: build, install, restart, keep the previous binary

Do this when the factory is idle. Stopping the server stops its members; an
unfinished conversation goes on from where it was after the restart.

```bash
cd ~/sandbox/rig-roll                      # on branch hub
go test ./... && go vet ./...              # the same check the factory ran
cp ~/.local/bin/rig-roll ~/.local/bin/rig-roll.prev
go build -o ~/.local/bin/rig-roll .
rig-roll stop
rig-roll up --model anthropic/claude-haiku-4-5
```

- `--strong-model` and `--review-model` are kept in
  `~/.rig-roll/settings.json` from the first time they were given, so they
  need not be repeated.
- A member that already has a model keeps it.

If the new version is worse, go back:

```bash
rig-roll stop
cp ~/.local/bin/rig-roll.prev ~/.local/bin/rig-roll
rig-roll up --model anthropic/claude-haiku-4-5
```

Keep `rig-roll.prev` until you have used the new version for a while. Copy
it again before the next install, not after.

## How to give it work

- Paste one request at a time into the Lead's box ("New conversation"), in
  the order below.
- Approve or correct the plan at the gate. Read the merge card: the check,
  the files and their diffs. Then answer.
- When the Lead proposes splitting a request, approve the split, or say
  which part comes first.
- Look at **Results** (settings → Results) after five or so conversations:
  time, cost, stage visits, check and merge for each.
- If the factory cannot carry a feature (stuck, poor results, the same
  review failing again and again), record it as a `[finding]` on
  `mission-vuhq` with what went wrong. That feature may go back to a Claude
  Code session (`.60`).

## The remaining work, in order

Each request names its mission action. Close the action when its last
conversation is merged and you have used it.

### Links between factories (`mission-vuhq.17`, design 8.3)

Half of this was built before `.60` and parked on the branch
`slice-4-links-wip`. It was tested with the fake Pi only, never with real Pi
or in the browser.

**L1. Links: store and hub page.** *Built (branch C-2): the list, the routes, the Links column and the marks on cards. No handover yet.*

> Build the first part of links between factories (mission-vuhq.17, design section 8.3). Start from the parked branch slice-4-links-wip: read `git diff 2c52e1b slice-4-links-wip` and take what fits, do not merge the branch. This part only: ~/.rig-roll/links.json with {id, from, to, when, why, ask}; the hub API to add, switch between Ask me first and Automatic, and remove a link (Origin-checked like every change); removing a factory removes its links; the hub's Links column and the "sends to / receives from" marks on factory cards as in docs/mockup/hub-and-factory.dc.html. No handover yet. Tests for the store and the routes.

**L2. Links: the handover.**

> Build the handover of links (mission-vuhq.17, design 8.3), on top of the Links column that is merged. When a conversation in the sending factory ends as done, ask that factory's Lead whether each of its links applies (YES or NO on the first line, then the handover), and either put a card in front of the owner (Ask me first; it shows in the hub's waiting strip) or open a conversation in the receiving factory at once (Automatic). The new conversation says where it came from and carries the chain of factories, and a link never delivers to a factory already in the chain. A factory at its spend limit does not start handed-over work. slice-4-links-wip has a version of this in internal/hub/links.go. Tests with the fake Pi for automatic, ask-first, the Lead saying no, and loops.

**L3. Links: the link builder.**

> Build the link builder (mission-vuhq.17, decision mission-vuhq.7): the "Link two factories" dialog from the mockup, where the owner picks the factory that hands over and the one that receives, then describes when and why, and the builder agent proposes the link with a new propose_link tool and a new-link skill (internal/builder). The card is "Create this link", and the link starts as Ask me first. slice-4-links-wip has a version, including a page crash fix in proposalCard. Then write docs/acceptance/slice-4.md from a real run with two factories.

### Schedules (`mission-vuhq.18`, design 8.4)

`mission-vuhq.18` says the owner does not need schedules for now and that
they are built only when the owner asks. Send these only after you decide
you want them.

**S1. Schedules.**

> Build schedules (mission-vuhq.18, design 8.4): .rig-roll/schedules.json per factory with {id, every or at, text, enabled}; at the set time the schedule opens a conversation with its text, like a message from the owner. It runs only while the server runs, and missed times are not replayed. A factory at its spend limit, or with a stop for the day, does not start scheduled work; the schedule says why it skipped. A Schedules page in the factory's settings: list, add, switch off, remove. Tests with a fake clock.

**S2. Schedules from imported automations.**

> When a spec folder is imported (rig-roll import), turn its cron automations into schedules of the new factory, switched off, and say so in the import's output. Tests with a spec folder that has an automation.

### Several conversations at once (`mission-vuhq.58`, decision `.56` point 2)

**P1. The design first.**

> Write the design section for running several conversations of one factory at once (mission-vuhq.58), as a new subsection of section 8 of docs/superpowers/specs/2026-12-20-rig-roll-hub-design.md, and change no code. It must settle: a worktree and branch per conversation; a limit on how many run at once (default 2) in Factory config; how the Lead's one session follows several conversations; merge order and conflicts between branches, including finding mission-vuhq.63 (a branch made from main before an earlier conversation was merged conflicts at the merge; offer to bring it up to date instead of only refusing); how the check worktree is shared; the spend limit with several runs; and what the page shows. Record what only the owner can decide as questions on the mission.

**P2. Build it.** Send this only after you have approved P1's design.

> Build several conversations at once to the approved design section for mission-vuhq.58, in the order the design gives. If it is more than one reviewable change, propose the split first and build the first part.

### Linux, Windows, Docker, and members in a container (`mission-vuhq.26`, design 8.5, `.53` point 3b)

**X1. Builds and tests on Linux and Windows.**

> Make rig-roll build and test on Linux and Windows (mission-vuhq.26, design 8.5): GOOS=linux go build ./... and GOOS=windows go build ./... succeed, and go test ./... passes on Linux in a golang container. Read Pi's windows.md first. Everything that depends on the operating system stays in internal/platform; list what you changed there and why. The check command already runs through cmd /C on Windows.

**X2. rig-roll in Docker.**

> Add a Dockerfile that builds an image with Pi and rig-roll serving the hub, with a project folder and the owner's Pi sign-in mounted in (design 8.5; read Pi's containerization.md first). serve gains --listen <addr> and --allow-host <host:port>, and the Host and Origin checks then compare against the allowed host. Write the documented run command so the port is published on the host's 127.0.0.1 only. Tests for the new Host and Origin checks.

**X3. Members in a container.**

> Add a per-factory option to run its members inside a container that mounts only the factory's worktree and rig-roll's Pi folder, so a member cannot touch the rest of the machine (mission-vuhq.53 point 3b). It is off by default and set in Factory config. The page says plainly which mode a factory is in. The check command keeps running on the host, in rig-roll's own checkout. Then write docs/acceptance/slice-6.md from a real run.

## After that

The factory keeps developing rig-roll (`.60`): every later change, fix and
idea goes in as a conversation the same way. Planning and questions about
direction can still happen in a Claude Code or Pi session, and reach the
factory as conversations.
