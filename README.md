# rig-roll

A local hub for software factories: standing teams of [Pi](https://pi.dev) agents, each working on one project folder, watched and steered from one browser page.

    rig-roll up --model anthropic/claude-haiku-4-5

The hub opens at http://127.0.0.1:4600. Each factory is a team on one folder: a Lead who talks to you, and members who plan, build and review. You tell the Lead what you want. Each request becomes a task that runs through the team's blueprint, and you watch any member's live session and can write to it while it works.

The server listens only on 127.0.0.1, checks the Host and Origin of every request, and never loads anything from another host.

    rig-roll stop    # stop the server and every team
    rig-roll list    # factories and what they are doing

## A factory

- **Making one.** Press *New factory* and describe the work: a builder agent proposes a team, or you pick a template yourself.
  - *Starter team*: Lead, Analyst, Builder, Reviewer; you approve the plan before anything is built.
  - *Debug and fix*: Lead, Investigator, Fixer.
  - *Solo*: one agent with all the tools.
  - *rig-roll's own team*: the team that develops rig-roll.
- **Where it works.** In a git worktree of your project. Each task gets its own branch, and nothing reaches your checkout until you say Yes on the merge card. Nothing is pushed.
- **The merge card** shows the files the branch changed, with their diffs, and the result of the factory's *check command* (for example `go test ./...`). rig-roll runs the check itself, in its own checkout, not a member. A failed check needs a second Yes.
- **Seats that only read.** In the templates only the Builder (or Fixer) can change files or run any command. The Reviewer judges rig-roll's check and the full diff, and sends the work back when changes are needed.
- **Extra tools, only where a role's spec asks.** A worker's `x-rig-roll` can list `extras`; no other team gets them. Each shows under *Test tools* on the member's *Tools and skills* page, where you can switch it off, and stays as you left it after a restart.
  - `git`: `git_view` reads the branch's commits, diff and status, and changes nothing.
  - `checks`: `run_checks` runs `go vet ./...` and `go test` in the member's folder, and nothing else.
  - `browser`: `testhub` builds rig-roll from the task's worktree and starts it on a free port, with its own data folder (`.testhub/` in the worktree) and a fake Pi, never your hub or your data; `browser` clicks through that copy's page with your Playwright command line (`playwright-cli`) and saves screenshots in the task's folder, which the member can show you. The browser opens only the test hub and addresses on this computer you allow (`browserAllow` in the factory's settings); the browser's own settings block every other address too.
  - `design`: the impeccable design skill from your own Pi (`pi install npm:@herbertgao/pi-impeccable`), and the tool `design`, which writes mock pages only in the team's mocks folder (`.rig-roll/mocks`), shows one in a new tab of your browser on 127.0.0.1 with impeccable's live mode, and tells the member which variant you picked. Each mock page has a "Tell the Lead" bar at the bottom: type an answer and press Send, or press "Pick A" for a choice the Lead marked; it reaches the Lead as your message. The mock stops when the member's Pi ends or the team closes. If impeccable is not installed, the member still starts and says so.
  - In rig-roll's own team the Builder and the Reviewer have the first three, the Analyst has `git`, and the Lead has `git` and `design`. In the Starter team the Analyst and the Reviewer have `git`.
- **Small work.** The Lead may send a small request straight to the Builder, then the check and the merge card.
- **Spend.** Each factory has a daily spend limit (10 USD unless you change it). At the limit it pauses and asks you.
- **Results** lists every finished task: time, cost, the stages with their member and model, the check, and whether it was merged. Use it to compare a team with Solo on your own work.
- **Teamwork.** Members message each other, ask you questions on cards, keep notes between tasks, and show you files. You can attach screenshots and files to any message.
- **The Lead can do what you can.** Whatever you can do to a team on the page, the Lead can do with its tools when you ask it: change a seat's model, thinking, prompt or tools, start a member fresh, set copies and bounds, close, reopen or edit tasks, answer any card, change the team's settings, manage any member's notes, and read the same picture you see. Each change shows in the team's activity with the Lead's reason. A few things ask you first on a card, even in auto mode: the daily limit and the slow-down point, auto mode on or off, removing the whole team, links to other teams, Yes on a merge card, and the list of what the Lead may do without asking. Tick any of them under *The Lead may do without asking* in Factory config to let the Lead do it without the card. Merges still go through the merge card, and nothing is pushed.
- **Notifications.** The tab title counts the cards waiting on you, and the browser can notify you of each new one.

The team is an Open Factory Spec folder: `factory.yaml` and `workers/<name>/worker.md`. Edit members' prompts, tools and models on the page, or export the folder with `rig-roll export`. A new role gets into a team only through a template, or by adding a folder `.rig-roll/factory/workers/<name>/` with its `worker.md` to the team's spec; restart the hub (`rig-roll stop`, then `rig-roll up`) and the team picks it up. Name it in a stage in Factory config to give it work.

## Models

`--model` is the default for members with no model of their own. `--strong-model` (for Leads) and `--review-model` (for Reviewers; best from another provider than the Builder) apply to the members of new factories, and are remembered. Every member's model can be changed on the page. rig-roll runs members with its own Pi folder (`~/.rig-roll/pi-agent`) that shares your Pi sign-in.

## What it does not do yet

- One task runs at a time per factory.
- Links between factories: the list in the hub and the marks on factory cards exist, but nothing is handed over yet and there is no link builder. Schedules, native Windows (it builds, but nobody has tried it), Docker, and members sealed in a container are still to come: `docs/handover-to-factory.md` lists them.
- A member with shell access has your rights on your machine. The worktree is a place to work, not a sandbox.

## Install

rig-roll runs on macOS, on Linux, and on Windows inside WSL (Windows Subsystem for Linux). Nothing is published yet: you build it from a clone of this repository.

| | macOS | Linux | Windows inside WSL | Windows (native) |
|---|---|---|---|---|
| The program | `~/.local/bin/rig-roll` | `~/.local/bin/rig-roll` | `~/.local/bin/rig-roll` in the Linux home | `%LOCALAPPDATA%\Programs\rig-roll\rig-roll.exe`, on PATH |
| rig-roll's own data | `~/.rig-roll` | `~/.rig-roll` | `~/.rig-roll` in the Linux home | `%USERPROFILE%\.rig-roll` |
| Pi and its sign-in | `~/.pi/agent` | `~/.pi/agent` | `~/.pi/agent` in the Linux home | `%USERPROFILE%\.pi\agent` |
| In each project | `<project>/.rig-roll/` (the team and the task worktrees) | same | same; keep projects in the Linux home | same |
| Also needed | git, Node 22.19 or newer, Pi | same | same as Linux, installed inside WSL | Git for Windows, Node, Pi |

**macOS and Linux.** Install git, Node and Pi, sign in to Pi once (`pi`, then `/login`), then in a clone:

    go build -o ~/.local/bin/rig-roll .     # or: go install .

`go install .` puts the program in `$(go env GOPATH)/bin` instead. Either way the program knows its source folder, so *Build and restart* on the page works.

**Windows inside WSL.** Open your Linux shell (for example Ubuntu) and follow the Linux steps there, with git, Node and Pi installed inside WSL, not in Windows. Keep your projects in the Linux home (`~/…`), not under `/mnt/c`: there git is slow and loses track of which files may run. rig-roll opens the page in your Windows browser with `wslview` (from the `wslu` package) or with `explorer.exe`.

**Windows (native).** It builds, but nobody has tried it yet; use WSL for now. If you try it anyway: a project with deep folders (such as `node_modules`) inside a task's worktree can pass Windows' 260-character limit on paths, so first run `git config --global core.longpaths true`.

**Ready-made programs.** `scripts/release.sh` builds rig-roll for macOS, Linux and Windows, each for Intel and ARM, into `dist/` (with `SHA256SUMS`). Nothing is uploaded. Those programs do not know where their source is, so they have no *Build and restart*: replace the file and restart instead.

**A computer with no desktop** (a server over SSH). `rig-roll up` prints the address; open it yourself in a browser, for example through a tunnel from your own computer: `ssh -L 4600:127.0.0.1:4600 <server>`, then http://127.0.0.1:4600. The *Show in folder* buttons are hidden when nothing there can show a folder. A server that has `xdg-open` but no screen may still do nothing when rig-roll tries to open a page.

**If rig-roll cannot use your Pi sign-in.** rig-roll links its own Pi folder's sign-in (`~/.rig-roll/pi-agent/auth.json`) to yours. Where that link cannot be made (on Windows, when the two folders are on different drives, or symbolic links are not allowed), the page says so; then sign in once for rig-roll alone:

    pi --agent-dir ~/.rig-roll/pi-agent     # then type /login

## Build

    go test ./... && go vet ./...
    go build -o ~/.local/bin/rig-roll .

`go test` also builds and vets rig-roll for Linux, Windows and macOS (amd64, arm64); `go test -short` skips that.

`scripts/linux-test.sh` runs the tests in a Linux container with Node (needs Docker); any arguments go to `go test`.

To see new work, build again, then run `rig-roll stop` and `rig-roll up`. The running server keeps using the old program until you restart it. Work done on a branch shows only after it is merged into the branch you build from.

The design is in `docs/superpowers/specs/`; the agreed look is `docs/mockup/hub-and-factory.dc.html`.
