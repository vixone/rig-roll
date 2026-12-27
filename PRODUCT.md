# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

One developer on their own computer, who runs standing teams of Pi agents on their own project folders. They tell the Lead what they want, watch any member work, write to a member while it works, and answer the cards the team puts to them.

Today the only user is the owner. The owner intends to release rig-roll as open source so that other developers can use it. Nothing is published yet.

## Product Purpose

Roll your own AI team. One agent does a bit of everything. rig-roll gives you a team built for the job: a Lead to talk to, and specialists who plan, build and check. Let it run on its own, or steer it as it goes. rig-roll is a local hub: a team is a standing group of Pi agents that works on one project folder. It has a Lead who talks to the user, and members who plan, build and review. Each request becomes a task that runs through the team's stages. One browser page lists every team and lets the user watch and steer each one.

Success is a team that works unattended while the user only answers cards.

## Positioning

- No work of the team reaches the user's checkout without their Yes on the merge card. Nothing is pushed unless they turn "Send merged work to" on; then new commits on that branch also come into the checkout before a task starts.
- A team is an Open Factory Spec folder, so it can be exported and imported.

## Operating Context

- rig-roll is one Go binary. It runs on macOS and Linux, and in Docker on Windows, macOS and Linux. `rig-roll up` starts the server and the hub opens at http://127.0.0.1:4600. Each team has its own address, `/f/<id>`.
- Agents run on Pi (`pi --mode rpc`) with the user's Pi sign-in.
- In a git project each task gets its own branch in a worktree. rig-roll runs the team's check command itself and shows the result on the merge card.
- One bar at the left holds what waits on the user in every team, and each team with its members and who works on what. Beside it a team's page has a header and one centred column for the open task or a chat. Its views are Tasks, Chat, Board and Analytics. Settings open in a window over the page.
- The page is made for a computer's screen. From a phone the user talks to the team through Telegram.
- The tab title counts the cards that wait on the user, and the browser can notify of each new one.
- The first team is the one that develops rig-roll itself, so the owner uses rig-roll to build rig-roll.

## Capabilities and Constraints

What it does:

- A team is made from a template found by a few letters or plain words (Starter team, Lead and workers, Debug and fix, Solo, Research, rig-roll's own team), or from a description, for which a builder agent proposes one. A member is added by saying what it should do: 21 ready-made ones are matched to the words, or one is made from them.
- A team's folder can be imported, exported and updated from the folder it came from.
- The user reads and writes in any member's live session, and answers cards with Yes, No or Other.
- The Lead can do with its tools what the user can do on the page. A few things ask the user first on a card, even in auto mode.
- A seat can run several copies within its bounds, under a team cap.
- Each team has a daily spend limit. At the limit it pauses and asks.

What holds for every change:

- The page is one HTML file inside the binary. It has no build step.
- The page is served on 127.0.0.1, and a rig-roll on a server answers only with its key. The server checks the Host and Origin of every request.
- The page has a strict content policy. Fonts and scripts ship in the binary, because nothing may load from another host.

Words the product uses: hub, team, member, seat, copies, Lead, task, card, stage, blueprint (the stages in order), check command, merge card, retro, decisions log. A conversation is called a task.

Not built yet: there are no members sealed in a container. A member with shell access has the user's rights on the computer. The worktree is a place to work, not a sandbox.

The licence is MIT (`LICENSE`). Undecided: the date of the open-source release.

## Brand Commitments

- The name is rig-roll, in lower case, also at the start of a sentence.
- The look is Graphite. `DESIGN.md` describes it and `docs/mockup/` has the mockups the owner approved in December 2026. Read both before design work. They take the place of the look of decision E-2.
- Still ruled out: animations, themes, preferences for the look, and native select dropdowns.
- The keys on the page's own list (`?`) must work. No key answers a card.

## Evidence on Hand

- `README.md`: what a team does, in the words shown to users.
- `docs/mockup/`: the approved mockups (`task.html`, `chat.html`, `board.html`, `analytics.html`).
- `DESIGN.md`: the look. `docs/design.md`: the design of the whole build.
- `.rig-roll/decisions.jsonl` in the owner's checkout, not in git: the decisions and findings. `rig-roll log WORDS` searches it.

There are no users besides the owner, no testimonials, no published release, no prices and no usage figures beyond the owner's own teams. Do not invent any.

## Product Principles

1. The user decides what lands. Work stays on its branch until Yes on the merge card.
2. Everything stays on the user's computer.
3. The team works without the user and asks only on cards.
4. The user sees what every member does as it happens, and can step in.
5. A team is a folder the user can read, export and import.

## Accessibility & Inclusion

- The page works from the keyboard.
- Every settings field has a label.
- No standard such as WCAG is set.
