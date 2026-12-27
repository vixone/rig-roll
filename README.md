# rig-roll

Roll your own rig. A local hub for software factories: standing teams of [Pi](https://pi.dev) agents, each working on one project folder, watched and steered from one browser page.

This is rig-roll version 0.1.0. You build it from a clone, in Docker or directly on macOS or Linux.

To run it on a rented server with one command (beta), see [Your own rented server](#your-own-rented-server-beta).

Nobody has tried it yet on a clean Mac, on Windows, in Docker on a Linux computer, or with a real model working inside the container.

## Quick start with Docker (Windows, macOS, Linux)

You need Docker (Docker Desktop, or Docker Engine with the compose plugin) and git. Ports 4600 and 4610 to 4617 on your computer must be free.

1. **Clone.**

       git clone https://github.com/vixone/rig-roll.git
       cd rig-roll

2. **Start.** `~/code` is the folder your projects are in; the first build downloads about 2 GB. **On Linux,** run this once first. It saves your user's numbers in `.env` for every later `up`, so your files stay yours:

       printf 'RIGROLL_UID=%s\nRIGROLL_GID=%s\n' "$(id -u)" "$(id -g)" >> .env

   Then (in PowerShell: `mkdir C:\code`, then `$env:RIGROLL_PROJECTS="C:\code"; docker compose up --build -d`):

       mkdir -p ~/code
       RIGROLL_PROJECTS=~/code docker compose up --build -d

3. **Sign in.** Run this, type `/login` and follow it, then type `/quit`:

       docker compose exec -it rig-roll pi --agent-dir /home/rigroll/.rig-roll/pi-agent

4. **First team.** Open http://127.0.0.1:4600. Press *New factory*, then *Pick a template or import a folder*. Type `/projects/demo` as the project folder (it is made for you, as `~/code/demo` on your computer), give the team a name, pick *Starter team* and press *Launch factory*.

5. **First task.** Open *Chat* and tell the Lead what you want, or press *New task* on the *Board*, write it there and press *Start it*. Say Yes on the cards: first the plan, then the merge.

**Update:** in the clone, `git pull`, then the start command of step 2 again, without the Linux line. More under [With Docker](#with-docker-windows-macos-linux).

## Quick start without Docker (macOS, Linux)

You need git, [Go](https://go.dev/dl/) 1.27 or newer and [Node.js](https://nodejs.org) 22.19 or newer. Linux distributions often have older ones, so take them from those two pages.

1. **Clone.**

       git clone https://github.com/vixone/rig-roll.git
       cd rig-roll

2. **Install.** Pi runs the team members; skip the first line if `pi --version` already says 1.11.0 or newer. Members commit with git, so give it your name if you never did.

       npm install -g --ignore-scripts --prefix "$HOME/.local" @earendil-works/pi-coding-agent
       export PATH="$HOME/.local/bin:$PATH"
       go build -o ~/.local/bin/rig-roll .
       git config --global user.name "Your Name"
       git config --global user.email you@example.com

   Add the `export` line to `~/.profile` (`~/.zshrc` on macOS) so that new terminals find both programs.

3. **Sign in.** Run `pi`, type `/login` and follow it, then type `/quit`.

4. **Start.** `rig-roll up` opens http://127.0.0.1:4600, or prints the address. If the page shows *Set up*, press *Yes, use my Pi login*.

5. **First team.** Press *New factory*, then *Pick a template or import a folder*. Type `~/code/demo` as the project folder (it is made for you), give the team a name, pick *Starter team* and press *Launch factory*.

6. **First task.** Open *Chat* and tell the Lead what you want, or press *New task* on the *Board*, write it there and press *Start it*. Say Yes on the cards: first the plan, then the merge.

**Update:** in the clone, `git pull`, `go build -o ~/.local/bin/rig-roll .`, `rig-roll stop`, `rig-roll up`. More under [Install](#install).

## Using it

![The page: the bar with every factory at the left, For you with the cards that wait, and the chat with the Lead](docs/screenshots/hub.png)

The hub opens at http://127.0.0.1:4600. Each factory is a team on one folder: a Lead who talks to you, and members who plan, build and review. You tell the Lead what you want. Each request becomes a task that runs through the team's blueprint, and you watch any member's live session and can write to it while it works.

The page is served on 127.0.0.1, and a rig-roll on a server answers only with its key ([On a server](#on-a-server-that-others-reach)). It checks the Host and Origin of every request, and the page never loads anything from another host. The server calls Telegram only once you give it a bot ([Your phone](#your-phone)).

### The page

The page is made for a computer's screen. At the left is one bar with everything that is not the page itself. The rig-roll logo at its top opens *Phone*, *Servers*, *Keys* and *Rebuild*. *For you* lists what waits on you in every factory, with its buttons, and what ended since you last looked. Under it stand your factories, a line each; the open one shows its members and what each works on, its Board, its Analytics and its links. The ⋯ on a line holds what you can do to that factory: pause it, link it, make a crew, move it or remove it. `` ` `` folds the bar to a strip. A factory has four views:

- **Tasks.** One task's page. Open it from the Board, or find it with *Jump to a task* (the search button at the top, or `/`). It tells its story from top to bottom: what you asked, how it is judged, who worked on it, and the card that wants your answer.
- **Chat.** Your talk with one member, the Lead for most things. Pick a member in the bar to read or write in its session while it works. `F` shows the chat alone, without the bar, and `F` again brings it back.
- **Board.** Every task as a card in its lane. *Move to* on a card moves it by hand, and *New task* at the top starts one.
- **Analytics.** What the team spent, where the time goes, and what fills each member's context.

A click on a member opens its chat, with every step. The top says who you talk to; its ⋯ menu holds what you can do to that member, and *Full screen*. *Rebuild rig-roll*, under the logo, builds rig-roll from its source and restarts it. When there is a newer version, a button at the top says so. Under every view stands a message box: what is under way and next, a box that writes to the Lead (in a chat, to that chat) with the *Auto* switch (the team goes on without asking unless it is really blocked), and what is left of your plan's week with today's spend.

**A restart and running work.** *Rebuild* (also by the Lead, and auto mode's own update) builds while the team works. Then, before it restarts, a running check or merge ends and no new one starts, while the members go on working. Then each member finishes the command it is in and waits before the next one, and its chat says so. After the restart each member goes on where it was. rig-roll waits at most 5 minutes. After that *Rebuild* restarts anyway and names what it cut; auto mode's update lets the members go on and tries again later. A merge is never cut. While it waits, the page names what it waits for, and you can press *Restart now* or *Cancel*. Commands a member started in the background are not waited for.

Keys take you around. None of them answers a card.

| Key | Goes to |
|---|---|
| `T` `C` `B` `A` | Tasks, Chat, Board, Analytics |
| `F` | the chat in full screen, and back |
| `W` | what waits on you, and with each press the next |
| `J` `K` | the next or previous task |
| `1` to `9` | that member's chat |
| `[` `]` | the factory above or below |
| `` ` `` | fold or unfold the bar |
| `N` | a new factory |
| `/` | find a task |
| `,` | Settings |
| `?` | the whole list |

### Running it

On a Mac, rig-roll keeps the computer awake while a member works or a check or merge runs (it runs `caffeinate`), and lets it sleep again when every team is idle, unless you turned on the switch for your phone ([Your phone](#your-phone)). The screen can still go dark. On Linux and in Docker it does nothing about sleep, so there you keep the computer awake yourself.

    rig-roll stop    # stop the server and every team, at once
    rig-roll list    # factories and what they are doing
    rig-roll log merge check    # search the team's decisions log, from its project folder

`rig-roll stop` and Ctrl-C do not wait for running commands, checks or merges.

To stop all work for a while, for example before an account's limit is reached, tell the Lead "pause all work", on the page or the phone, or choose *Pause all work* in the ⋯ menu of its line in the bar. The team and the crews made for it start nothing new, and each member finishes the command it is in and waits before its next step. A check under way finishes; no merge happens. You can still add tasks and write to the Lead, which answers you. "Resume", said or pressed, goes on where everything was: the same session, the same folder with its uncommitted work. A pause stays through a restart, a rebuild and midnight. You can name an end, "until the 5-hour limit resets" or a time such as 18:00; work then goes on by itself and you are told.

A team also pauses by itself when the 5-hour or the weekly limit of a Claude or ChatGPT plan its members run on reaches 90%, together with its crews, and goes on when that limit resets. You are told once, on the page and the phone. A weekly reset can be days away: *Resume* goes on at once and uses up what is left, and that limit does not pause the team again before it resets. Change the percent, or switch it off with 0, in *Settings > Members*, under *Spend*. When rig-roll does not know how full a limit is or when it resets, it does not pause.

In a team member's shell, `stop`, `new`, `import`, `remove`, `restore`, `release` and `save --move` refuse the rig-roll that runs that member, so a member cannot stop or change it by mistake. They still work on a test server started with its own `RIGROLL_HOME`.

## A factory

A factory is one team on one project folder. You tell its Lead what you want, the team builds each task on a branch of its own, and nothing reaches your checkout until you say Yes on the merge card. A Lead whose team can work on several tasks at once splits what you ask: parts that can be built side by side become tasks of their own and are filed at once, a part waits for another only when it needs its code, and small or tangled work stays one task.

![A task that waits for its merge: the request, the criteria, who worked on it, and the card with the changed file and the three answers](docs/screenshots/merge-card.png)

### Making one

Press *New factory* and describe the work. A builder agent proposes a team, or you pick a template yourself:

- *Starter team*: Lead, Analyst, Builder, Reviewer. You approve the plan before anything is built.
- *Lead and workers*: a Lead and one Worker, two when tasks wait. Each Worker checks its own, and the Lead judges it.
- *Debug and fix*: Lead, Investigator, Fixer.
- *Solo*: one agent with all the tools.
- *Swarm crew*: a Lead and one to ten Workers, for one big goal. See [A swarm crew](#a-swarm-crew).
- *Research*: finds something out on the web and reports it, such as the three best offers for a thing you want to buy. It needs no code and no git; an empty folder is enough. It needs web search, which the window offers to install.
- *rig-roll's own team*: the team that develops rig-roll.

A new team starts with one copy of each member and *Scaling* off, so nothing grows by itself. Switch it on in *Settings > Members*, under *Scaling*, or ask your Lead, and rig-roll adds copies while work waits, up to each member's highest. *Lead and workers* and *Swarm crew* start with it on, and so does a team you asked for with several copies; the card says so before your Yes. Teams you already have keep what they have.

A template is the builder's first choice. For other work it builds a team of its own: as few members as do the job, each with its own prompt, tools and extras, and a check that can send the work back. Press a member on the card to read its whole prompt and tools before you launch, and ask in the chat for a change.

**From a git address.** Instead of a project folder you can give an `https://…`, `ssh://…` or `git@host:owner/repository` address and, if you want, a branch: switch *New factory* to *Git address*, or run `rig-roll new --git ADDR --branch NAME`. rig-roll clones the repository into its projects folder (`~/rig-roll-projects`, in Docker `/projects`), into a folder named after the repository, and makes the team on that clone. It never clones over a folder that is there already, and a clone that fails leaves nothing behind. The team's work stays in the clone unless you turn on *Send merged work to*, below; the window has a field for it.

A private repository needs an access token (https) or a deploy key without a passphrase (ssh). Give it in the window, or with `--token-file FILE` or `--key-file FILE` (`-` reads it from stdin). rig-roll keeps it in `~/.rig-roll/keys/`, readable by your user only, and deletes it when you remove the factory. **Every member of every team on this computer can read this key**, because members run as your user. Use a key for this one repository only. Read access is enough to clone; sending merged work back needs write access.

### Where it works

The team works in a git worktree of your project, and each task gets its own branch.

- Nothing reaches your checkout until you say Yes on the merge card. Nothing is pushed unless you turn on *Send merged work to*.
- Once a branch is merged, rig-roll deletes it and its worktree. A branch that was never merged goes only when you say so on a card. *Settings, Tidy* shows what is left over, what is kept and why.
- A member that tries to edit or write a file in your checkout is refused and sent to the same file in its worktree. So is a shell git command that would commit, reset, switch, stash or merge there, and a `git push` from your checkout or a worktree.
- If your checkout still changed while a member worked on it, the task and its merge card say what changed. rig-roll does not undo it.
- A linked team's project folder is read only for the team that gets its work.
- A project without git has no worktree. The team works in the folder itself.

### Send merged work to

For a project whose folder has a git address (`origin`), *Settings > How work runs > Send merged work to* names a branch at that address. It is off for every team until you name one, also a team made from a git address, whose window has the same field.

- After each merge rig-roll itself sends your checkout's branch there, with your own commits on it. It never forces and deletes nothing. A merge into another local branch is not sent, and the task says so.
- A merge made while the address could not be reached, or just before a restart, is sent later.
- Before a new task starts, new commits on that branch come into your checkout when it can simply move forward. When it cannot, the checkout stays as it is, the task says why and it still starts.
- When both sides have new commits, or the address refuses a push, a card says what happened. Yes merges their commits and sends (or tries again), No turns sending off, Other names another branch. Nothing is lost, and the team goes on working.
- `main` or `master` is sent to only when you name it yourself. When the Lead asks to turn sending on or change it, it asks you on a card.
- Sending needs write access. A new key can be given in the same place. Without a key of its own, the team uses your own git setup.

What this does not stop: members are refused `git push` from your checkout and its worktrees, but they run as your user and can read the team's key. A script, another clone of the repository or the key used directly can still push. Give rig-roll a key for this one repository only, and protect at the server any branch that must not change.

### The merge card

The merge card shows the files the branch changed, with their diffs, and the result of the factory's *check command* (for example `go test ./...`). rig-roll runs the check itself, in its own checkout. No member runs it. A check that fails is run once more on the same commit before it counts. If the second run passes, the card names the tests that failed the first time, and the Lead is told of each once, to have it fixed. A test that the task's own branch adds or changes still counts as failed. In that second run the limit on a test's time (see the guard below) fails nothing: when all that is wrong there is tests over the limit, the check passes, the card names each with its seconds, and the Lead is told of each once. A test over the limit that the task's own branch adds or changes still counts as failed. A failed check needs a second Yes.

*Merge into main* is your Yes. *Send back* returns the work to the team with your words. *Do not merge* ends the task and keeps its branch.

### How the team works

![The board: each task in its lane, from Waiting to start to Done](docs/screenshots/board.png)

- **Seats that only read.** In the templates only the seats that build (Builder, Fixer, Worker, Solo) have the tools that change files. Some others have a shell, to look things up and to check: every Lead but Research's, the Reviewer of the Starter team and the Investigator of *Debug and fix*. They are told not to change the project's files, but a shell has your rights on the computer. The Reviewer judges rig-roll's check and the full diff, and sends the work back when changes are needed.
- **Small work.** The Lead may send a small request straight to the Builder, then the check and the merge card.
- **Teamwork.** Members message each other, ask you questions on cards, keep notes between tasks, and show you files. You can attach screenshots and files to any message.
- **Rules.** Rules you want a member to follow in every task go in the *Rules* box on its *Prompt* page. Only you change them, or say Yes to one a retro proposes.
- **Spend.** Each factory has a daily spend limit (10 USD unless you change it; a new [swarm crew](#a-swarm-crew) starts at 150). At the limit it pauses and asks you.
- **Plan limits.** Signed in with a Claude or ChatGPT subscription, point at the small line under the message box (or reach it with the keyboard), to see how much of each limit is used and when it starts over. From 80% it says so without pointing. The Lead reads the same figures. The dollars are list prices, not a bill. rig-roll takes the figures from your members' model answers; for what they do not give it asks `api.anthropic.com/api/oauth/usage` or `chatgpt.com/backend-api/wham/usage`, at most once in five minutes. Neither address is documented for other programs, so they may change or stop; the figures then read as not known. It reads Pi's sign-in token for this and never renews or keeps it.
- **Notifications.** Each card that waits on you shows as a notice in the open page until you open it, close the notice or answer it. The tab title counts them, and the browser can notify you of each new one. *Settings* > *Notifications and hotkeys* says whether the browser allows that and sends a test notification.
- **Links.** Drag a factory's line in the bar onto another's, or choose *Link to…* in its ⋯ menu, and say what should happen between the two. The link then stands as a line under both; click it to change or remove it. Each finished task of the first factory then goes to the other's Lead, or into its Backlog, with your words. A link asks you before each handover until you set it to *Automatic*; the link a crew comes with starts as *Automatic*.
- **Handing work to a team.** Pick *What the Lead hands over* when you link two teams whose folders are clones of one repository. Such a link passes nothing by itself: say "pass T-5 and T-8 to the crew" or "give this goal to the crew", and the Lead hands them over. The task stays on your Board and says how far it is over there. While it is there, the two Leads can write to each other about it, at most 20 messages a day for each such task, and both tasks show what was said. When the other team is done, its work comes back to your team, which reviews, checks and asks you to merge it. You can take a task back at any time.
- **A crew.** To have a second team on the same project, press *Make a crew* in the ⋯ menu of a factory's line in the bar, or in *New factory*, and pick a template and a name. rig-roll clones the project's last commit into `~/rig-roll-projects`, makes the team there with the same check command and links the two so that you can hand work over. A crew starts on auto mode, whatever its template, and work you tell your Lead to hand over goes to it without a card. You can switch either back: *Auto* on the crew's page, *Ask me first* on the link. Crews you already have get both once, at the first start of the new rig-roll, and say so in their activity. Changes not committed and files git ignores are not in the clone. The crew has its own daily limit, and both teams share one model sign-in, so together they reach its usage limit sooner. The project must be a git repository on this computer. Removing a crew keeps its clone on disk.

### Cards of a team that was given work

A card about work your Lead handed to a linked team, and every card of a crew, goes to your Lead instead of you: it is not sent to your phone and not counted in *Waiting on you*. Your Lead answers it, also a plan, a higher spending cap or the daily limit, within what you said about the work, and the card there says so. You can still open that team and answer the card first.

Some things your Lead can refuse or pass on to you, but not approve: links, a git address, deleting branches that were never merged, installing something or adding a skill from the internet, and removing a team. A card your Lead passes on reaches you once, as a card of your own team. If your team cannot take a card (it was removed, is held, or the link is gone), the card comes to you.

### A swarm crew

A swarm crew takes one big goal. Its Lead cuts it into pieces that do not edit the same files, up to ten Workers build the pieces side by side, and the Lead judges the finished goal. It has been tried only with a stand-in model, not yet with a real one.

- **Make one.** *New factory*, the *Swarm crew* template, on a git project.
- **What you send.** One goal in words, such as "add user accounts with sign up, sign in and password reset".
- **The plan.** A swarm crew runs on auto mode, so the plan of your goal starts by itself, with 6 Workers at once and a spending cap of $100, or the numbers your words name ("10 workers", "no cap"). The plan card stays on the task, quotes the words it took each number from, and says when the number of Workers was lowered to the most the crew can run. *Stop goal* stops it. With *Auto* on the crew's page switched off, the card asks first: you can change both numbers, 0 as the cap means no cap, and nothing is built before your Yes.
- **The cards you answer.** At the end a merge card comes only when auto mode does not answer it: the check failed or there is none, or the merge goes into `main`. In between a card asks only when something is stuck: many pieces in trouble, the cap reached, or a result that is still not clean.
- **What it costs.** Six Workers cost about $40 an hour at list prices with Claude Sonnet. The crew's daily limit starts at $150, because the usual $10 would stop it in about 15 minutes. *Settings* changes it.
- **Stopping.** *Stop goal* on the goal stops every unfinished piece and keeps the work; *Continue* goes on.
- **Linked to your team.** In the ⋯ menu of your team's card press *Make a crew* and pick *Swarm crew*. Then tell your Lead "give this goal to the crew". The hand-over goes without a card. The crew's cards, the plan card first, then go to your Lead, not to you ([more](#cards-of-a-team-that-was-given-work)); your task says when a card waits there. There is no merge card in the crew: the finished work comes back to your team as one branch, which your team reviews, checks and asks you to merge. To stop it, take the task back.

### Schedules

A team can open a task by itself: every day at a time, on weekdays, every few hours, all the time (a set pause after the last task ended) or as a cron line. Add one in *Settings > Schedules*, or ask the Lead: "do this every morning". *All the time* needs a daily spend limit. A schedule starts no second task while one of its own is open, and after three failed runs in a row it switches itself off and a card says why.

rig-roll must be running (`rig-roll up`, or on a server). A time it missed because it was off or the computer slept runs once when it is back.

### Research

A Research team answers a question from the web. Tell *New factory* what you want in a sentence ("every morning, the three best offers for a cordless vacuum cleaner"): the builder asks what is missing, such as country and budget, and proposes the team with its schedule. Each task ends in a result you read on the task and find as a file in the `results` folder of the team's folder: a short answer first, then each finding with its link, what the page says and the day it was seen, what could not be confirmed, and what changed since the run before. A second member checks the figures against the pages. There is no merge and no check of code, and the team never buys, orders, signs up or fills in a form.

### What the Lead can do

Whatever you can do to a team on the page, the Lead can do with its tools when you ask it:

- change a seat's model, thinking, prompt or tools
- start a member fresh
- set copies and bounds
- close, reopen or edit tasks
- answer any card
- pause all work and resume it, only when you ask
- change the team's settings
- add, change, switch, remove and run schedules
- manage any member's notes
- read the same picture you see

Each change shows in the team's activity with the Lead's reason.

The Lead of the team that works on rig-roll itself can also make a new team, or a crew for its own: write "make a research team for ~/notes" and it does, then tells you the folder and the page's address. When the idea is not from a message of yours, it asks you on a card first. It never takes a key in the chat; a git address that needs one goes through *New factory*. No other team's Lead can do this.

A few things ask you first on a card, even in auto mode:

- the daily limit, the slow-down point and the pause at an account limit
- auto mode on or off
- removing the whole team
- links to other teams
- updating the team's definition from its folder
- a new team or crew that rig-roll's own Lead thinks of without a message of yours
- Yes on a merge card
- where merged work is sent
- a skill from the internet
- installing web search or mock pages
- the list of what the Lead may do without asking

Switch on any of them but the last four under *The Lead may do without asking* in *Settings > How work runs* to let the Lead do it without the card. Merges still go through the merge card.

### Extra tools

A role gets extra tools only where its spec asks for them: a worker's `x-rig-roll` can list `extras`. On the member's *Tools and skills* page their tools show under *Extras*, `writing` as a skill under *Skills*, and `shell` as `bash` under *Coding*. You can switch each off there, and it stays as you left it after a restart.

| Extra | What the member gets |
|---|---|
| `git` | `git_view` reads the branch's commits, diff and status, and changes nothing. |
| `checks` | `run_checks` runs `go vet ./...` and `go test` in the member's folder, and nothing else. |
| `browser` | `testhub` starts a test copy of rig-roll, and `browser` clicks through its page. |
| `web` | Web search and page reading, with the package pi-web-access. |
| `design` | The impeccable design skill, and the tool `design` for mock pages. |
| `writing` | rig-roll's skill for writing tasks and briefs. It adds no tool. |
| `shell` | Pi's `bash`, to look things up and to check. The member is told not to change the project's files, but a shell has your rights. |

In rig-roll's own team the Builder and the Reviewer have `browser`, `checks`, `git` and `web`, the Analyst has `git` and `web`, and the Lead has `git`, `design`, `writing`, `web` and `shell`. In the Starter team the Lead has `writing`, `web` and `shell`, the Analyst `git` and `web`, the Builder `web`, and the Reviewer `git`, `web` and `shell`.

**Junk code.** Tell the Lead "find the slop" or "clean up this project", on the page or the phone, or put it in a schedule; "only the tests" or "only what changed this month" narrows it. The team lists what can go, a second member tries to prove each finding wrong, and the clean-ups become normal tasks: in auto mode at once, otherwise the ones you pick. A feature, what users see or what other programs may use goes only after your Yes. The how is rig-roll's skill `slop-check`, which every member of a team that works on code has. You can switch it off on the member's *Tools and skills* page. While the Lead has it on, each retro also looks for junk code in what was merged since the last one.

**The test hub and the browser.** `testhub` builds rig-roll from the task's worktree and starts it on a free port, with its own data folder (`.testhub/` in the worktree) and a fake Pi, never your hub or your data. `browser` clicks through that copy's page with your Playwright command line (`playwright-cli`) and saves screenshots in the task's folder, which the member can show you. The browser opens only the test hub. Its own settings block every other address too.

**Web.** pi-web-access is not part of rig-roll. Press *Install* on its row, on a member's *Tools and skills* page, and rig-roll installs it from npm into its own folder, for every team on this computer. A copy you installed in your own Pi is used as it is.

**Mock pages.** The impeccable design skill is the package pi-impeccable, installed the same way from the *Mock pages* row. If impeccable is not installed, the member still starts and says so. The tool `design`:

- writes mock pages only in the team's mocks folder (`.rig-roll/mocks`)
- shows one in a new tab of your browser on 127.0.0.1 with impeccable's live mode (in Docker you click the link the member gives you)
- tells the member which variant you picked

Each mock page has a "Tell the Lead" bar at the bottom. Type an answer and press Send, or press "Pick A" for a choice the Lead marked. It reaches the Lead as your message, and the page then says which choice you picked and that you can close the tab. The mock stops when the member's Pi ends or the team closes. An unused mock stops by itself: 10 minutes after its last use once you picked, 2 hours when you did not.

The Lead may ask to install either package. It is installed only on your Yes.

### Skills from the internet

On a member's *Tools and skills* page, *Add a skill* takes any of these:

- a skills.sh page, or the `npx skills add` command it shows (rig-roll reads it and never runs it)
- `owner/repo/skill`
- a GitHub link
- the text of a SKILL.md

Before you add it, you see where it comes from, its licence, what it costs per turn and the text of every file. You add it for this member and any others you tick.

- Only public repositories on github.com are fetched, and nothing in them is run.
- The files are kept in `~/.rig-roll/skills` at the commit you saw. If they change on your computer, the skill is not loaded and its row says so.
- A member loads only the skills on that page, never others it finds on your computer.
- A skill you remove can be put back with *Undo* until rig-roll stops.
- The Lead can propose a skill. Only your Yes adds it.

### Removing one

Press *Remove* in the ⋯ menu of its line in the bar, or *Remove factory* at the bottom of *Settings > Definition*. A window names what stops: the tasks running now and the links to other factories.

- *Remove factory* keeps the team's files in the project's `.rig-roll` folder. Make a new factory on the same folder, and the team is back with its tasks, chats and notes.
- *Remove and delete files* (tick the box) also deletes that folder: definition, tasks, chats, notes and worktrees. This cannot be undone. The window names the tasks whose uncommitted changes would be lost.
- Your project's own files and its git branches stay in both cases, so committed work that is not merged is still on its branch.
- On the command line: `rig-roll remove ID`, or `rig-roll remove ID --delete-files`.

### The team's definition

The team is an [Open Factory Spec](https://github.com/warpdotdev/open-factory-spec) folder: `factory.yaml` and `workers/<name>/worker.md`.

- **Versions.** rig-roll writes version `"0.2.0"` and reads `"0.2.0"` and `"0.1"`, each checked against its own schemas. A team whose folder says `"0.1"` works as before. *Update the team's definition* in *Settings > Definition* moves it to `"0.2.0"` when the folder it comes from is `"0.2.0"`.
- **Changes.** Edit members' prompts, tools and models on the page, or export the folder with `rig-roll export`.
- **A new role.** It gets into a team only through a template, or by adding a folder `.rig-roll/factory/workers/<name>/` with its `worker.md` to the team's spec. Restart the hub (`rig-roll stop`, then `rig-roll up`) and the team picks it up. Name it in a stage in *Settings > How work runs* to give it work.

### Moving a team to another computer

`export` takes only the team's definition. To take the whole team, with its tasks, chats, notes, decisions and git branches:

    rig-roll save ID team.rig-roll --move                  # on the old computer
    rig-roll restore team.rig-roll --project ~/code/shop   # on the new one
    rig-roll release ID                                    # let it work there

- Saving works while the team works and does not stop it. Without `--move` it is a backup and the team goes on; with it the old team is held and does no work.
- Restore into an empty folder or a clone of the project that has no team. The restored team is held until `release`; `restore --go` lets it work at once, for a server with no person there.
- Release only one copy. Nothing stops two computers from working on the same tasks.
- Sign-ins and API keys are not in the file: the restore names what to sign in to again. The project's git remotes, hooks and settings, links to other teams and uncommitted work in your own checkout are not in it either. What the team wrote is, a secret too, so keep the file private.

### Importing a team

To make a team from a folder you already have, choose *New factory* > *Pick a template or import a folder* and fill in *Or import a factory folder*, or run `rig-roll import DIR --project DIR`. rig-roll reads the versions `"0.2.0"`, `"0.1"` and `v1alpha1`, and lists what it left out. Two things stop an import before anything is made, and the message names each one:

- **Hooks.** rig-roll does not run hooks, and the folder's author may have made them a condition. If the team may work without them, click *Import without these hooks*, or add `--without-hooks` on the command line. The import then converts the folder to what rig-roll uses, and the report names each hook left out.
- **Shared parts** (`extends`, `imports/`, shared workers, runners or model routers). rig-roll does not fetch them, and there is no way round it: in the folder, write each shared part out in full where it is used, delete `imports/` and every `workers/@` folder, and try again.

The folder's cron automations become schedules, switched off, and `rig-roll export` writes a team's schedules back as automations.

A team that is already on version `"0.2.0"` does not start if its folder gets hooks or shared parts later.

## Your phone

You can talk to a team's Lead and answer its cards from your phone, through a Telegram bot of your own. rig-roll asks Telegram for your messages, so it works behind a home router and opens nothing.

Do this on the computer that runs the page, so you can copy the token and paste it. The *Phone* window has the same steps and links.

1. Open BotFather: [in Telegram](https://t.me/BotFather), or without the app [in Telegram Web](https://web.telegram.org/k/#?tgaddr=tg%3A%2F%2Fresolve%3Fdomain%3DBotFather). By hand: type @BotFather in Telegram's search and take the one with the check mark.
2. Press *Start*, send `/newbot`, give the bot a name, then a username that ends in "bot". BotFather answers with a token like `123456789:AAExampleLetters`. Copy it.
3. On the page, click the rig-roll logo and choose *Phone*, paste the token and press *Save*. One step is left: *Phone* says *not paired yet* until you pair.
4. Press *Show a code*. The window then links to your bot with the code in it (`https://t.me/<your bot>?start=<code>`, and the same chat in Telegram Web). Open it and press *Start*: there is nothing to type. You can also find the bot yourself and send the six digits in its chat, as an ordinary message with nothing else in it; Telegram itself has no pair button. A code works once, for 10 minutes, and until 5 wrong tries.

To sign in to Telegram Web, once: on your phone open Telegram, *Settings*, *Devices*, *Link Desktop Device* (or *Add Device*), and scan the code on the screen. If you made the bot on your phone already, open Telegram Web: the token is in your chat with BotFather. Copy it from there.

Pairing counts for your Telegram account, so you can pair on your computer and it then works on your phone.

What you write to the bot reaches a team's Lead, and only the Lead's answer comes back. With one team it goes there. With several, it goes to the first of these that fits:

1. the team whose message you reply to;
2. the team whose name it starts with, before a colon or a comma, in any case: `shop: fix the login` gives the Lead of Shop "fix the login";
3. the team you pinned with `/team 2` or `/team shop`, until you send `/unpin`;
4. the team you are talking with: the one the last message went to or came from, if that was less than 30 minutes ago;
5. otherwise the bot asks *Which team?* with a button for each, and your tap sends the message there. You do not type it again.

A reply takes the start of the message it answers along, marked as a quote, so the Lead knows what you mean. The bot always says which team got a message, and every answer names its team. `/team` lists your teams.

Only your paired phone is answered. Until one is paired, the bot tells whoever writes to it in private how to pair it, or that a code did not work, at most once a minute each; a group gets nothing. Messages sent before pairing are not passed on, so send them again.
Pictures go too: a photo, or a PNG, JPEG, WebP or GIF sent as a file, of up to 20 MB, with what you write under it or with nothing. Pictures sent together arrive as one message; rig-roll waits until none has come for 3 seconds. The Lead sees them as if you had attached them on the page, its chat there shows them, and `/task` with words under a picture makes a task that has it. In a reply to a card only the words count, and a picture without words leaves the card open. Not taken: a HEIC picture (send it as a photo instead), other files, voice messages, videos, animations and stickers. The bot says what did not go and why, also when a picture cannot be downloaded or the Lead's model takes no images (the Lead then gets only the file's path).

A picture is downloaded only once its team is known and is kept in that team's `.rig-roll/uploads`, like a file attached on the page: one that nothing names any more can go after 30 days (*Settings, Tidy*). While the bot waits for your tap on *Which team?*, rig-roll keeps only Telegram's name for the file, until you tap or unpair. Telegram can see every picture you send.

A file that the Lead of any team shows you (its `send_file`) comes to your phone too, with its caption and the team's name, before anything the Lead writes after it. A PNG, JPEG or WebP picture of up to 10 MB shows as a picture, and as a file when Telegram will not take it as one. Other files can be up to 50 MB. A file that cannot go (too big, empty, gone or refused) becomes one line that says so; it is on the page either way. Files from other members stay on the page. Telegram can read the files, so have nothing secret sent while a phone is paired.

The bot's menu lists its commands, which rig-roll answers itself, without a turn of any member:

- `/status`: one line for each team, then one in full (pinned, replied to or just talked with): what runs and in which stage, what waits in line, the cards that wait on you and today's spend. A paused team's line says so, with a *Resume* button. So does the message that tells you a pause began.
- `/stats`: each team's last 7 days: tasks merged, spend, and how often work was sent back by the Reviewer's verdict or for a clash. `/stats shop` (the team's name or its number in `/team`) gives that team in full, also with the time from your request to the merge and the spend by member. Add `today` for today only (`/stats shop today`). The figures are those of the Analytics page.
- `/task Fix the typo on the start page`: a new task, in line like one from the page. It finds its team as a message does (`/task shop: fix the login`). The answer gives its number.
- `/team`, `/unpin` and `/help`.

When a task you added with `/task` ends, a few lines come to your phone: how it ended, one sentence on what is different or why not, and what you need to do, if anything. The whole report is in the same message, closed until you tap it. In the Phone window you can have this for all tasks, or for none. A schedule (Settings > Schedules) has a switch *Send me the result*: the whole result of each task it opens comes to your phone, in several messages when it is long, and it tells you when a run failed or waits for you.

Cards that wait on you, from any team, come to your phone too, with *Yes* and *No* buttons; reply to a card to answer in your own words. In auto mode a card comes only once the Lead passes it on to you, and a [card of a team that was given work](#cards-of-a-team-that-was-given-work) only once your Lead passes it on. An answer does what it does on the page, and a card settled elsewhere says so and loses its buttons; a reply to such a card changes nothing on it and goes to the team's Lead, with the card's question and what became of it. To stop them, clear *Send cards that wait on you* in the Phone window.

The token stays in `chat.json` in rig-roll's home folder, readable by you only. Telegram can read what you and a bot write to each other, so also your tasks, the reports, the results and the Lead's files. Give each rig-roll a bot of its own: two on one bot get in each other's way.

With every team idle a Mac may sleep, and then the bot answers nothing until it wakes (Telegram keeps your messages for 24 hours). To prevent that, turn on *Keep this computer awake for your phone* in the Phone window. It is off until you do. While it is on and a phone is paired, rig-roll runs `caffeinate` all the time, so the Mac does not go to sleep by itself. That uses more power. Where it helps with the lid closed:

- On mains power: tried on one Mac, on Dec 24, 2026. It stopped going to sleep.
- On battery: not tried. `caffeinate`'s manual says its `-s` option works only on mains power, and `-i` holds off only the sleep of an idle Mac. So do not count on an answer.

On Linux and in Docker there is no switch: rig-roll does nothing about sleep there, so you keep the computer awake yourself.

## Models

A new team runs on the latest models of a provider you are signed in to: the Lead on the strong one, every other member on the worker one.

| Provider | Lead | Other members |
|---|---|---|
| Anthropic | latest Opus | latest Sonnet |
| ChatGPT | latest Astra | latest Sol |
| Gemini | latest Carbon | latest Neon |
| Grok | latest Grok | latest Grok |

The New factory window shows each member's model before you launch, and with several sign-ins you choose the provider there. A member stays on the latest: when Pi offers a newer version, it moves to it at its next fresh session, never in the middle of a task, and the team's activity says so. If the provider refuses the new one, it goes back to the one before. A model you pick by hand stays; pick *Latest Opus* and its like to go back. Teams you already have keep their models.

The builder of *New factory* runs on the Lead's model of your provider, or on `--model` when given.

Flags given when rig-roll starts win over this: `--model` for members with no model of their own, `--strong-model` (for Leads) and `--review-model` (for Reviewers). A folder that names a model Pi offers keeps it. Signed in to none of the four, members get `--model`, the remembered strong or review model, or Pi's own default. Every member's model can be changed on the page. rig-roll runs members with its own Pi folder (`~/.rig-roll/pi-agent`) that shares your Pi sign-in.

## What it does not do yet

- In a project folder without git, one task runs at a time. With git, each Builder copy builds its own task (*Settings > Members* sets how many copies; more than the lowest run while *Scaling* is on).
- You write a link's words yourself. No builder agent proposes a link yet.
- Members sealed in a container are still to come.
- A member with shell access has your rights on your machine. The worktree is a place to work, not a sandbox: rig-roll stops the usual mistakes, and a shell (a script, a redirect) can still get round it and change your checkout or a linked team's folder.

## Install

rig-roll runs on macOS and Linux, and in Docker on Windows, macOS and Linux (see *With Docker* below; this is the way for Windows). You build it from a clone (see the quick starts above).

| | macOS | Linux | Docker (Windows, macOS, Linux) |
|---|---|---|---|
| The program | `~/.local/bin/rig-roll` | `~/.local/bin/rig-roll` | in the image |
| rig-roll's own data | `~/.rig-roll` | `~/.rig-roll` | the volume `state` |
| Pi and its sign-in | `~/.pi/agent` | `~/.pi/agent` | the volume `state` (`pi-agent`) |
| Packages you install on the page | `~/.rig-roll/offered` | `~/.rig-roll/offered` | the volume `state`; impeccable's engine in the volume `impeccable` |
| In each project | `<project>/.rig-roll/` (the team and the task worktrees) | same | same; projects are under `/projects` |
| Languages and tools | what the computer has | same | the image, your `.env` and the volume `home` (below) |
| Also needed | git, Go 1.27 or newer, Node 22.19 or newer, Pi 1.11.0 or newer | same | Docker, and git for the clone |

**macOS and Linux.** Install git, Go, Node and Pi, sign in to Pi once (`pi`, then `/login`), then in a clone:

    go build -o ~/.local/bin/rig-roll .     # or: go install .

`go install .` puts the program in `$(go env GOPATH)/bin` instead. Either way the program knows its source folder, so *Build and restart* on the page works.

**Windows.** Use Docker (below): there is no Windows build.

**Ready-made programs.** `scripts/release.sh` builds rig-roll for macOS and Linux, each for Intel and ARM, into `dist/` (with `SHA256SUMS`). Nothing is uploaded. Those programs do not know where their source is, so they have no *Build and restart*, and the page says *How to update*: `git pull` in your clone, `scripts/release.sh`, `rig-roll stop`, put the new program in place of the old one, `rig-roll up`.

**Which build is this?** `rig-roll version`, and *Settings* > *Notifications and hotkeys* for the running server: the release tag, or the commit when there is none, and whether the source had uncommitted changes.

**A computer with no desktop** (a server over SSH). `rig-roll up` prints the address; open it yourself in a browser, for example through a tunnel from your own computer: `ssh -L 4600:127.0.0.1:4600 <server>`, then http://127.0.0.1:4600. The *Show in folder* buttons are hidden when nothing there can show a folder. A server that has `xdg-open` but no screen may still do nothing when rig-roll tries to open a page.

**If rig-roll cannot use your Pi sign-in.** rig-roll links its own Pi folder's sign-in (`~/.rig-roll/pi-agent/auth.json`) to yours. Where that link cannot be made, the page says so; then sign in once for rig-roll alone:

    pi --agent-dir ~/.rig-roll/pi-agent     # then type /login

### Your own rented server (beta)

Beta: tried on a simulated server in Docker, not yet on a rented one.

One command puts rig-roll on an Ubuntu or Debian server, x86-64 or ARM, and puts that server on your page. Your computer needs rig-roll built from a clone (not in Docker), Go, and `ssh` with a key. On the server you sign in as root, or as a user whose `sudo` asks no password, and it should have nothing else on it. Any provider works. These steps use Hetzner.

1. **Rent it.** In Hetzner Cloud, create a server with Ubuntu 24.04 and your SSH key. Pick a size [below](#which-size). Hetzner bills it until you delete it, also while it is switched off.
2. **Set it up**, on your computer:

        rig-roll server setup root@203.0.113.7

   It shows what it will install, and the server's fingerprint if your computer does not know it, and asks once. It takes some minutes and about 3 GB of disk there. If a step fails, it names the step; run the same command again and it goes on. `--name` names the server on your page (else its address does); `--port` and `--key-file` are for `ssh`.
3. **Sign in to a model there**, once. Run this, type `/login` and follow it, then type `/quit`:

        ssh -t root@203.0.113.7 pi --agent-dir /home/rigroll/.rig-roll/pi-agent

   Open the address it shows in your own browser. If the browser then cannot reach the page it is sent to, paste that page's address back into Pi.
4. **First team and task.** On your page, press *New factory* and pick the server under *Where*. Give a folder such as `/home/rigroll/demo`, or a git address. Launch, press *New task*, and say Yes on the cards as at home.

**Getting the work back.** If the project has a git address and you name a branch under [*Send merged work to*](#send-merged-work-to), rig-roll sends merged work there. Otherwise it stays in the project folder on the server. To get it from there the first time, for a folder you have no copy of, clone it on your computer:

    git clone --upload-pack='runuser -u rigroll -- git-upload-pack' root@203.0.113.7:/home/rigroll/demo

Later, in that clone, or in your own clone of the project's repository, fetch and merge:

    git fetch --upload-pack='runuser -u rigroll -- git-upload-pack' root@203.0.113.7:/home/rigroll/demo
    git merge FETCH_HEAD

**A project's own tools.** rig-roll and its members run there as the user `rigroll`, which has no `sudo`. Git, Node 22, Go 1.27, Python 3 with pip, a C compiler, make and Chromium are already there. A member can install what goes into its own home, with `npm install -g`, `pip install`, `go install` or [rustup](https://rustup.rs). Debian packages you add yourself: `ssh root@203.0.113.7 apt-get install -y postgresql`. A project whose own Playwright wants another browser gets it like this, with the project's Playwright version in place of `1.55.0`:

    ssh root@203.0.113.7 'PATH=/opt/rig-roll/node/bin:$PATH PLAYWRIGHT_BROWSERS_PATH=/opt/rig-roll/playwright npx -y playwright@1.55.0 install --with-deps chromium'

#### Which size

Processors matter most: size them by the commands the members run, not by the number of members. Measured on the owner's Mac in Docker: a member at rest takes about 95 to 140 MB (with a real model 190 to 350 MB), and 20 ran at once in 1.9 GB. With each member running a small Go test, a member takes about 410 to 550 MB: 10 fit in 6 GB, but 4 processors were full from 5 members on. The member counts below are worked out from that, not measured on a server.

| Hetzner server | Processors and memory | Price without VAT, December 2026 | Members (estimate) |
|---|---|---|---|
| CPX32 | 4 shared, 8 GB | about €30 a month | about 8, of which 4 can run their tests at once |
| CX43, often sold out | 8 shared, 16 GB | about €16 a month | about 16, of which 8 can run their tests at once |
| CPX62 | 16 shared, 32 GB | €0.178 an hour | 20 |
| CCX53 | 32 dedicated, 128 GB | €0.727 an hour | 20 whose commands are heavy |

**Bigger for a day, then smaller again.** Switch the server off (in Hetzner's console, or `ssh root@203.0.113.7 poweroff`). Under *Rescale*, choose the other size and **keep the disk size**, or you cannot go back to the smaller one. Switch it on: rig-roll starts by itself, the tasks go on and your page connects again. Do the same to go back.

**Looking after it.** `NAME` is the server's name on your page.

- `rig-roll server update NAME` builds rig-roll from your clone and puts it there. Teams, tasks and the model sign-in stay.
- `rig-roll server remove NAME` names the teams there, offers to save each into the folder you are in ([restore](#moving-a-team-to-another-computer) them anywhere), and removes rig-roll only on your Yes. The project folders there go with it. Then delete the server at Hetzner, so it is no longer billed.
- rig-roll comes back by itself after a crash and after a reboot, and its tasks go on. On the server, `journalctl -u rig-roll` shows its log, and `systemctl stop rig-roll` stops it (`rig-roll stop` does not: the service starts it again).

### A server's teams on your own page

The rig-roll on your computer can show the teams of a rig-roll on a server beside your own, and you work with them as with yours. Your browser talks only to your own rig-roll, which passes the calls on.

A server set up with `rig-roll server setup` ([above](#your-own-rented-server-beta)) is on your page already. For one where you installed rig-roll yourself:

1. **On the server**, install rig-roll and sign in to Pi there (see above), then start it. You can make a team there, or later from your computer (below):

        rig-roll up
        rig-roll new --project ~/code/demo

2. **On your computer**, check once that `ssh you@server` works in a terminal (with a key: rig-roll does not sign in with a password).

3. **On the page**, click the rig-roll logo, choose *Servers*, give it a name, and under *SSH* pick a host from your `~/.ssh/config`, or give the server's address and, if your config does not say them, the user, the SSH port and the key file. *Test* says whether it works, or which part failed: the address, the sign-in, or no rig-roll running there. *Connect* saves it.

That is all: from then on rig-roll opens the connection itself, when it starts and again after your computer slept, changed networks or the server restarted. It runs your computer's own `ssh`, so your config, agent and keychain work as in your terminal. It keeps where the key file is, never the key or a passphrase. It never types anything into ssh: when a key needs a passphrase that your agent does not have, the page says the `ssh-add` command to run once.

The first time it reaches a server your ssh does not know, the page shows the server's fingerprint and asks. If the server has another one later, rig-roll does not connect and says so.

*Servers* under the rig-roll logo lists what you saved: *Test*, *Change* or *Forget* each one. Forgetting takes its teams off your page, removes your links with them and changes nothing on the server.

**The two other ways**, under *Address*:

- A server with its own `https://` address (below): give that address.
- A tunnel you open yourself: run `ssh -L 4700:127.0.0.1:4600 you@server` (your own rig-roll has 4600, so take another port), keep it open, and give `http://127.0.0.1:4700`.

The server's teams show under *Remote server* with its name. While the server cannot be reached, its cards stay and say since when; they come back by themselves, and your own teams are not affected. If the two computers run different versions of rig-roll, the page says which one to update.

**Making a team there.** With a server connected, *New factory* asks *Where*: this computer or one of your servers. For a server, the builder, its models, the templates, the folders and the git address are that server's, and the team is made and runs there. A token or deploy key you give goes to that server only and is kept there. If Pi or a model sign-in is missing, the window says which command to run on the server. If the connection drops while the server clones or makes the team, it may still be made: look under *Remote server* before you try again. To remove the team, press *Remove* in the ⋯ menu of its card; the window names the server, and nothing on your computer is removed.

**When a key is needed.** Not through SSH or a tunnel to a server started as above. A server started with `--allow-host` or a wider `--listen` (below) asks for its rig-roll key: give it with the server. Plain http to another computer is refused, because the key would be readable on the way. The key is kept in `~/.rig-roll/servers.json` on your computer, readable by you only, and never reaches the browser.

**Mock pages** of a server's team open on your computer, with the *Tell the Lead* bar, picking and impeccable's live mode. rig-roll opens a tab (in Docker it cannot; use the link), and the Lead's link in the chat shows the address on your computer. It goes through the connection you already have, so the server needs no further open port. If the connection drops, the mock page says so. Both computers need a rig-roll that has this; with an older one on the server, the chat says to update it.

**What you cannot do from your page:** sign in to Pi or install it on the server, link one of your teams to one of its teams, or reach its teams with the phone you paired here. *Show in folder* and *Build and restart* are not offered for its teams.

**If your own rig-roll runs in Docker**, your SSH config and keys are not in the container, so saved SSH does not work, and neither does a tunnel opened on your computer. Give the server's `https://` address.

**Passing work between computers.** Draw a link between one of your teams and a server's team, in either direction, as between two of yours. The files a report names travel with it (at most 20, 5 MB each, 10 MB together). Your computer does all the calling: work that ends while it is off or the server is away waits, and arrives once. *Ask me first* is on by default: a report can hold text from the web, and the team that gets it can run commands on its computer. Two servers' teams cannot be linked.

### On a server that others reach

Over SSH no key is needed. A rig-roll that other computers can reach without SSH answers only with its key, and rig-roll refuses to start that way without one. Make the key, then start with the address you reach it at:

    rig-roll key      # shows the key once; keep it
    rig-roll up --allow-host server.example:4600

rig-roll still listens only on 127.0.0.1 of the server. An https proxy or a tunnel on the server passes requests on to 127.0.0.1:4600, with `Host: server.example:4600`. Only on a network that already encrypts, such as a VPN, let rig-roll listen there itself: add `--listen <the server's address on it>:4600`.

Every request then carries the key in the header `X-Rigroll-Key`; without it the answer is 401. A browser cannot send it, so connect to such a server from the rig-roll on your computer ([above](#a-servers-teams-on-your-own-page)). `rig-roll key` again replaces the key: the old one stops working at once. Members and the command line on the server need nothing new.

**Never send the key over plain http across a network.** rig-roll does not encrypt: put it behind https or an SSH tunnel. Always give `--allow-host` behind a proxy or a tunnel that passes others on: without it, one that rewrites the address to 127.0.0.1 cannot be detected, and rig-roll asks for no key.

### With Docker (Windows, macOS, Linux)

Everything runs inside one container: rig-roll, Pi, Node, git, Go, Python 3, gcc, make and a browser for the members' page checks. You need only **Docker** (Docker Desktop on Windows and macOS, Docker Engine with the compose plugin on Linux) and **git** to clone this repository. On Windows, clone with Git for Windows; the repository keeps LF line endings (`.gitattributes`), which the image needs.

Start it from the clone's folder. In PowerShell:

    $env:RIGROLL_PROJECTS="C:\code"; docker compose up --build -d

In a Unix shell (macOS, Linux):

    RIGROLL_PROJECTS=~/code docker compose up --build -d

On Linux, first run the `printf` line of step 2 in the [quick start](#quick-start-with-docker-windows-macos-linux): it saves `RIGROLL_UID` and `RIGROLL_GID` in `.env`, so the files the team makes in your folder are yours. Every `up` needs them, updates too: without them the image is built for user 1000, which may not be able to write your folder or what the volumes already hold. Then open http://127.0.0.1:4600 in your browser. The port is published on your computer's 127.0.0.1 only, and rig-roll answers only for that address, so it needs no key. Publish it no wider as it is: from inside the container rig-roll cannot see that others reach it (an edited `ports` line, or a plain `docker run -p 4600:4600`), and it would ask them for no key. On a server others reach, set `--allow-host` in `compose.yaml` to the address they use ([On a server](#on-a-server-that-others-reach)); make the first key with `docker compose run --rm rig-roll key`, and replace it later with `docker compose exec rig-roll rig-roll key`. Another port: set `RIGROLL_PORT` (for example `RIGROLL_PORT=4700`) the same way.

**Projects.** Inside the container your projects are under `/projects`. With `RIGROLL_PROJECTS` set, that is a folder of your computer (`C:\code` above): `C:\code\my-app` is `/projects/my-app`, and that is the path you give a new factory. Without it, `/projects` is a Docker volume of its own (named `projects`): faster on Windows and macOS. To put a repository there, give the new factory its git address ([Making one](#making-one)), or clone it from inside, `docker compose exec rig-roll git clone <url> /projects/my-app`. A new factory in Docker must be on a folder under `/projects`; rig-roll refuses any other, except `/rig-roll` in the development way below (a `~` path is a folder inside the container, not on your computer). What your own git sees of a project folder on your computer: the branches and commits the team makes, as usual. The task worktrees, though, are registered with their inside paths (`/projects/…`), so your git lists them as missing: **never run `git worktree prune` on your computer**, or the team loses them.

**Languages and tools.** Members run without root, so they cannot use `apt`. What your projects need goes in a file `.env` beside `compose.yaml` (git and Docker ignore it). For a Rust project:

    RIGROLL_PACKAGES="pkg-config libssl-dev"
    RIGROLL_SETUP='command -v cargo >/dev/null || curl -sSf https://sh.rustup.rs | sh -s -- -y --no-modify-path'

Then run `docker compose up --build -d` again (with the same `RIGROLL_PROJECTS`).

- `RIGROLL_PACKAGES` is a list of Debian 12 packages, installed when the image is built. The second line alone brings Rust; the first adds what many Rust libraries need to build. Debian has a `cargo` package too, but it is old, so Rust comes from [rustup](https://rustup.rs) here.
- `RIGROLL_SETUP` is a shell command run in the container, without root, every time it starts, so write it so that running it again does no harm. The page answers when it has finished (`docker compose logs -f` shows it). If it fails, the log says so and rig-roll starts all the same. Keep it in single quotes.

Members also install tools for themselves, with rustup, `npm install -g`, `pip install` or `go install`. Those, and what `RIGROLL_SETUP` installs, go into the home folder in the container, which is the volume `home`: they are still there after `docker compose down` and `up`, and every member has them on `PATH`. The image's own programs (rig-roll, Pi, Node, Go, Python) come first on `PATH`, so an older copy kept in `home` never takes their place.

**Sign-in.** Sign Pi in once, inside the container (the page shows this command too):

    docker compose exec -it rig-roll pi --agent-dir /home/rigroll/.rig-roll/pi-agent

then type `/login` and follow it. Where Pi offers a *device code* or a code to paste, take that: a sign-in that waits for your browser to come back to a port on your computer cannot reach the container. The sign-in is kept in the volume `state`, never in the image or in this folder. A provider key works instead: set `ANTHROPIC_API_KEY` (or `OPENAI_API_KEY`, `GEMINI_API_KEY`, `OPENROUTER_API_KEY`) in your shell before `docker compose up`, or in a file `.env` beside `compose.yaml` (`ANTHROPIC_API_KEY=…`; git and Docker ignore it).

**Where things live.** rig-roll's data (the teams, their state, the sign-in) is in the volume `state`, Pi's own folder in the volume `pi`, what was installed in the home folder in the volume `home`, the engine impeccable downloads in the volume `impeccable`, the projects in `/projects` as above. They all stay when the container stops or is removed.

**Stop and start.** `docker compose stop` stops it, waiting for the members to stop; `docker compose start` starts it again. `docker compose down` removes the container and keeps the volumes; `docker compose down -v` deletes the volumes too, with the teams, the sign-in, the tools in `home` and the `projects` volume.

**Update.** `git pull`, then `docker compose up --build -d` again (with the same `RIGROLL_PROJECTS`; on Linux, with `RIGROLL_UID` and `RIGROLL_GID` still in `.env`). The new image brings its own rig-roll, Pi, Node and packages, and no volume holds an older one in their place; your tools in `home` stay as they are. The page shows *In Docker* where *Rebuild* would be, with that command. The image reads its version from the clone's `.git`, so build from a git clone: without one (a downloaded zip, or a git worktree) the version is `unknown`.

**What works another way inside.** rig-roll cannot open a browser or a folder on your computer from inside: open the page and the links members give you yourself, and open project files from your folder (*Show in folder* is not offered). Design mocks do reach your browser: the Lead gives you the link (rig-roll's page shows it), and the *Tell the Lead* bar, picking and impeccable's live mode work as they do without Docker. They use the ports 4610 to 4617 of your computer, published on 127.0.0.1 only, two per mock, so four teams can show a mock at the same time. If something else on your computer has one of those ports (a second rig-roll container, say), set another range the same way as the port above, for example `RIGROLL_MOCK_PORTS=4710-4717`. Any other page a member serves inside the container (a test hub) does not reach your browser.

**The development way: working on rig-roll itself.** To let a team work on rig-roll and *Rebuild* it from the page (or by its Lead's `hub_rebuild`), start it with the development file too:

    docker compose -f compose.yaml -f compose.dev.yaml up --build -d

This clone is then mounted at `/rig-roll` (make the factory on `/rig-roll` with the template *rig-roll's own team*). *Rebuild* runs `go build` there, inside the container, keeps the binary on the volume `bin`, and restarts only rig-roll: the container stays, and the members go on where they were. A rebuilt rig-roll is still the one that runs after `docker compose down` and `up`; `up --build` brings the image's own build again.

**Checking the image.** `go run ./scripts/dockertest` builds the image from a fresh clone of the committed HEAD and tries both ways on port 4697: the page from this computer only, a team running a task through build and check, *Rebuild* in the same container, and everything still there after `down` and `up`. It also checks that a package from `.env`, what `RIGROLL_SETUP` installs and what a member installs with cargo, `npm -g` and pip still run after `down` and `up --build`. Those runs use a fake Pi. One more task runs on the image's own Pi, from your message to the merge: a small stand-in model server inside the container plays the models, so nobody signs in and no provider is called. At the end, also after a failure or Ctrl-C, it removes its containers, volumes, clone and images. It builds under image names of its own, so `rig-roll:local` stays as it was, and it leaves the images of earlier runs and Docker's build cache. With `-keep` all it made stays, and it says how to remove it.

**How many members fit.** `go run ./scripts/scaletest 5 10 20` starts a rig-roll of its own in a temporary home for each number, with that many members on the real Pi and a stand-in model, so it needs no sign-in and costs nothing. All members work at the same moment. It prints memory in all and per member, processor use and turn times, and ends with the largest number that fits this computer and what ran out first. To have every member also run a command at once, such as a project's tests, add `-run 'go test ./...' -dir ~/code/app` before the numbers: each member gets its own copy of the folder, and the command runs with your home folder and your rights. A number does not fit when work takes over twice as long as with one member (`-slower`). The script stops before memory runs out (`-keep-free`, by default 1 GB or a tenth of the memory) and leaves no process or folder behind, also after Ctrl+C; only killing it outright (`kill -9`) can. Real members need more memory than it measures, as their conversations grow. It runs on macOS and Linux. In the Docker image it measures against the container's limits; add `--memory 8g --cpus 4` to try smaller ones:

    docker build -t rig-roll:scaletest .
    docker run --rm -it --init -v "$PWD":/src:ro -w /src --entrypoint sh rig-roll:scaletest -c 'go build -buildvcs=false -o /tmp/st ./scripts/scaletest && exec /tmp/st 5 10 20'

Its own test uses one and two members and is not part of `go test ./...`: `RIGROLL_TEST_CAP=0 go test -tags scaletest ./scripts/scaletest`.

## Build

    go test ./... && go vet ./...
    go build -o ~/.local/bin/rig-roll .

`go test` also vets rig-roll for Linux and macOS; `go test -short` skips that, and so does a team member's own run, as the check before a merge does it.

The two commands should take less than two minutes on a machine that does nothing else. On a Mac with 10 processors they take about a minute and a half (91 seconds on 2026-12-24, with 1,308 tests).

A package runs its tests in several copies of its test program side by side (half your processors, at most 8). `RIGROLL_TEST_PROCS=1 go test ./...` runs them one after another, and another number sets the copies. Runs on one machine share its test places: over all runs at once, no more copies run than `RIGROLL_TEST_SLOTS` (the same default, and half of it while a Mac runs on its battery), and the rest wait. A copy holds its place for one batch of tests, about 3 seconds of them, and then gives it back, so a package with few tests does not wait for one with many. The longest tests start first. Their times come from the last run and are kept in your cache folder (`~/Library/Caches/rigroll/test-times/` on a Mac, `~/.cache/rigroll/test-times/` on Linux). A run that rig-roll starts as a check gets the places first, so a task waiting in Merging is not held up by a Builder's own run. Then come your own runs, then team members' runs, and of those first the copies that have had no turn yet. Two kinds of member runs go before a check, in the short lanes: up to half the places, ahead of everyone. A short run takes one at once, so it starts within seconds while a check runs. It is short when the tests of a package it runs (the whole package, or those `-run` picks) took at most 60 seconds together when last run (a test without a time counts as a second, and `-count` multiplies). A longer member run that has waited 2 minutes without any place gets a short lane too, for one copy of it at a time: only one such lane is in use on the computer, so short runs keep the others (with only one lane, they share it). After each batch that lane stays closed to longer runs for half as long as the batch took, so a check beside one takes less than a fifth longer (with 5 places; fewer places, as on battery, cost it more).

Waiting does not use up a member's time limit. `go test` counts the wait in its `-timeout` (10 minutes unless you say), so in a project with these test places rig-roll gives a member's shell `GOFLAGS=-timeout=1h0m0s`, and `run_checks` waits as long; once a copy has its place, its tests get the usual 10 minutes. A `-timeout` of your own counts the wait. A run that fails or is stopped says how long it waited, such as `waited 6m12s for a test place`; a member's run of one test or in one process says it as soon as it gets its place.

Tests also skip the flush to disk on every save (`RIGROLL_NO_SYNC`); a hub that runs for real never does.

A guard keeps the run short as tests are added. `go test -v`, and any run that fails, names every test that took longer than 3 seconds (`RIGROLL_TEST_BUDGET`). A test that takes longer than 25 seconds fails the run (`RIGROLL_TEST_CAP`). Both are in seconds, and 0 switches one off. On GitHub, whose computers are shared, a test over the limit (30 there) is only named, in the run's summary, and the run does not fail: a clock limit there fails by luck. In the second run of a check, rig-roll names a file in `RIGROLL_TEST_OVER`: the guard writes the tests over the limit there and they do not fail the run, so that a busy computer alone fails no check. rig-roll then fails the check only for those the task's own branch adds or changes. The guard does not look at a run of one test alone (`-run`). Every package with tests calls `pitest.Main` from its `TestMain`, and a test fails when one does not.

When you write a test:

- If it has to look at a member in the middle of a turn, hold the turn at a gate (`pitest.NewGate`, then `Until` in the fake Pi's rule) and let it go on with `Next` or `Open`. A `DelayMs` makes every run wait that long, and on a busy machine it can still be too short.
- If it has to stay over 3 seconds, say why in the comment above it.
- Set up what it needs itself: a new computer has no git name, and the sweep and the readings of a running team can land after a value the test set.

`scripts/linux-test.sh` runs the tests in a Linux container with Node and no git name (needs Docker); any arguments go to `go test`.

Before a push to GitHub, run `scripts/linux-test.sh --ci`. It runs the suite as GitHub does, but harder, to bring out tests that fail by luck: each run in a new container with empty caches, on 2 processors, with other load beside the tests, and the vets first as in `.github/workflows/ci.yml`. It does 10 runs, or as many as you say (`--ci 3`), one container at a time, and ends with each test that failed and in how many runs; the logs stay in `/tmp/rigroll-linux-test/`. A run takes about 7 minutes. To repeat one test until it shows itself: `scripts/linux-test.sh --ci 1 -count=50 -run '^TestName$' ./internal/web`.

`--ci` and GitHub do not look for data races: two parts of a program using the same data at the same time without a lock. When a change touches code or tests where things run side by side (goroutines, locks, stand-in servers), also run `RIGROLL_TEST_CAP=0 go test -race -timeout 90m ./...` before the push. It takes about 15 minutes on a Mac with 10 processors, most of it in `internal/factory`, so a change to words or looks does not need it. `RIGROLL_TEST_CAP=0` switches off the limit on a test's time, which these slower runs would pass.

To see new work, build again, then run `rig-roll stop` and `rig-roll up`. The running server keeps using the old program until you restart it. Work done on a branch shows only after it is merged into the branch you build from.

The design is `docs/design.md`, the look is `DESIGN.md`, and the mockups it was agreed on are in `docs/mockup/`.
