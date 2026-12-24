# T-188: the four walks of the README

Walked on Dec 23 at commit `a673a3c` (updates: from `60b7d21`). Later commits change only README wording and this file.
The outputs below are copied from the walk logs, with progress lines and file lists cut.

## What differs from what a user types

All walks: a local bare repository stands in for GitHub (no `gh`, no SSH key); the model is the stand-in server of `scripts/dockertest/standin` with a `models.json` in rig-roll's Pi folder; the sign-in uses a made-up key; the page was driven with playwright-cli.

- Docker: its own compose project, image name, port 4697, mock ports 4680-4687 and HOME, set by environment and an override file that adds `--model standin/stand-in` and mounts the stand-in. The typed commands are unchanged.
- Native: a fresh `debian:stable-slim` arm64 container, a non-root user. Besides git, Go 1.27.5 and Node 22.24.0 it got `curl`, `xz-utils` and `ca-certificates` to download them. `--init` on the container. The hub was restarted once as `rig-roll up --model standin/stand-in`. The page was driven from a second container on the same network.
- Updates: the new commit reached the local bare repository by `git fetch` (standing in for your push). In Docker the stand-in was started again in the recreated container; natively the hub was restarted with `--model` again before answering T-2's card.

**Not walked:** macOS without Docker on a clean Mac (not possible here), Windows, and Docker on a Linux host (so the `.env` line for Linux was only checked with `docker compose config`, which showed the two numbers as build arguments).

## 1. Docker, from an empty start

```
$ git clone /tmp/t188/new/rig-roll.git
Cloning into 'rig-roll'...
done.
$ git log --oneline -1
a673a3c T-188: README: on Linux the user and group numbers go in .env, so every up and update builds with them
$ mkdir -p ~/code
$ RIGROLL_PROJECTS=~/code docker compose up --build -d
 Image t188-walk:test Built
 Container t188-walk-rig-roll-1 Creating
 Container t188-walk-rig-roll-1 Created
 Container t188-walk-rig-roll-1 Starting
 Container t188-walk-rig-roll-1 Started
$ docker compose exec rig-roll rig-roll version
a673a3c
```

Sign in: `docker compose exec -it rig-roll pi --agent-dir /home/rigroll/.rig-roll/pi-agent`, then `/login` > *Sign in with an API key* > *Anthropic* > a made-up key, then `/quit`. Pi said:

```
Saved API key for Anthropic. Credentials saved to /home/rigroll/.rig-roll/pi-agent/auth.json
```

Then on the page: **New factory** > **Pick a template or import a folder** > project folder `/projects/demo`, name `Demo`, **Starter team** > **Launch factory**; **New task**, "Build the parser", **Send**; **Yes** on the plan card; **Yes** on the merge card. The page then says:

```
Merged rig-roll/T-1-build-the-parser into master in your checkout. Nothing was pushed.
```

```
$ git -C ~/code/demo log --oneline --graph
*   85e0942 Merge branch 'rig-roll/T-1-build-the-parser'
|\
| * bf25309 Add the parser (stand-in)
|/
* 0634c95 Start the project
$ cat ~/code/demo/parser.txt
parser, by the stand-in model
$ docker compose exec rig-roll rig-roll list
ID    NAME  STATE  PROJECT         DOING
demo  Demo  Idle   /projects/demo  Last: T-1 "Build the parser", done.
```

## 2. Native, from an empty start

```
$ git clone /walk/new/rig-roll.git
Cloning into 'rig-roll'...
done.
$ cd rig-roll
$ git log --oneline -1
a673a3c T-188: README: on Linux the user and group numbers go in .env, so every up and update builds with them
$ pi --version
/walk/run.sh: line 2: pi: command not found
$ npm install -g --ignore-scripts --prefix "$HOME/.local" @earendil-works/pi-coding-agent
added 121 packages in 31s
9 packages are looking for funding
$ export PATH="$HOME/.local/bin:$PATH"
$ go build -o ~/.local/bin/rig-roll .
$ git config --global user.name "Your Name"
$ git config --global user.email you@example.com
$ echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.profile
$ pi --version
1.11.0
$ rig-roll version
a673a3c
```

Sign in: `pi`, then `/login` > *Sign in with an API key* > *Anthropic* > a made-up key, then `/quit`. Pi said:

```
Saved API key for Anthropic. Credentials saved to /home/me/.pi/agent/auth.json
```

```
$ rig-roll up
rig-roll is running at http://127.0.0.1:4600
```

The page showed *Set up*; **Yes, use my Pi login**, which made:

```
lrwxrwxrwx 1 me me  28 Dec 23 23:26 auth.json -> /home/me/.pi/agent/auth.json
```

Then, for the stand-in only:

```
$ rig-roll up --model standin/stand-in
rig-roll is running at http://127.0.0.1:4600
```

Then on the page: **New factory** > **Pick a template or import a folder** > project folder `~/code/demo`, name `Demo`, **Starter team** > **Launch factory**; **New task**, "Build the parser", **Send**; **Yes** on the plan card; **Yes** on the merge card. The page then says:

```
Merged rig-roll/T-1-build-the-parser into master in your checkout. Nothing was pushed.
```

```
$ git -C ~/code/demo log --oneline --graph
*   5a12aa0 Merge branch 'rig-roll/T-1-build-the-parser'
|\
| * 661c8a0 Add the parser (stand-in)
|/
* 598dbff Start the project
$ cat ~/code/demo/parser.txt
parser, by the stand-in model
$ rig-roll list
ID    NAME  STATE  PROJECT             DOING
demo  Demo  Idle   /home/me/code/demo  Last: T-1 "Build the parser", done.
```

## 3. Docker update, `60b7d21` to `a673a3c`

Set up first at `60b7d21` with the same steps as walk 1: T-1 merged, T-2 "Add a second line" left waiting on its plan card. `state.sh` is a walk helper: `rig-roll list`, each task's id, title and state, and the sign-in file's SHA-256.

```
$ git clone /tmp/t188/old/rig-roll.git
Cloning into 'rig-roll'...
done.
$ git log --oneline -1
60b7d21 Merge branch 'rig-roll/T-186-install-rig-roll-shows-its-version' into hub
```

```
--- before the update
$ docker compose exec rig-roll rig-roll version
60b7d21
$ docker compose exec rig-roll sh /standin/state.sh /projects/demo /home/rigroll/.rig-roll/pi-agent
ID    NAME  STATE                        PROJECT         DOING
demo  Demo  Waiting on you · 1 decision  /projects/demo  T-2: "Add a second line" needs your answer: Show the owner the plan in a few lines and ask whether to build it.
T-1|Build the parser|done
T-2|Add a second line|waiting
72aa465f5b09d9a5d357a96c9069c85bbffc11ec6a37ccf5c7f1211568dd8471  /home/rigroll/.rig-roll/pi-agent/auth.json
--- the update
$ git pull
From /tmp/t188/old/rig-roll
   60b7d21..a673a3c  main       -> origin/main
$ RIGROLL_PROJECTS=~/code docker compose up --build -d
 Image t188-walk:test Building
 Image t188-walk:test Built
 Container t188-walk-rig-roll-1 Recreate
 Container t188-walk-rig-roll-1 Recreated
 Container t188-walk-rig-roll-1 Starting
 Container t188-walk-rig-roll-1 Started
--- after the update
$ docker compose exec rig-roll rig-roll version
a673a3c
$ docker compose exec rig-roll sh /standin/state.sh /projects/demo /home/rigroll/.rig-roll/pi-agent
ID    NAME  STATE                        PROJECT         DOING
demo  Demo  Waiting on you · 1 decision  /projects/demo  T-2: "Add a second line" needs your answer: Show the owner the plan in a few lines and ask whether to build it.
T-1|Build the parser|done
T-2|Add a second line|waiting
72aa465f5b09d9a5d357a96c9069c85bbffc11ec6a37ccf5c7f1211568dd8471  /home/rigroll/.rig-roll/pi-agent/auth.json
```

Then **Yes** on T-2's card:

```
$ docker compose exec rig-roll sh /standin/state.sh /projects/demo /home/rigroll/.rig-roll/pi-agent
ID    NAME  STATE  PROJECT         DOING
demo  Demo  Idle   /projects/demo  Last: T-2 "Add a second line", done.
T-1|Build the parser|done
T-2|Add a second line|done
72aa465f5b09d9a5d357a96c9069c85bbffc11ec6a37ccf5c7f1211568dd8471  /home/rigroll/.rig-roll/pi-agent/auth.json
```

## 4. Native update, `60b7d21` to `a673a3c`

Set up first at `60b7d21` as a second user with the steps of walk 2, T-1 merged and T-2 waiting.

```
$ git clone /walk2/rig-roll.git
Cloning into 'rig-roll'...
done.
$ cd rig-roll
$ git log --oneline -1
60b7d21 Merge branch 'rig-roll/T-186-install-rig-roll-shows-its-version' into hub
```

```
--- before the update
$ rig-roll version
60b7d21
$ sh /walk/standin/state.sh ~/code/demo ~/.rig-roll/pi-agent
ID    NAME  STATE                        PROJECT             DOING
demo  Demo  Waiting on you · 1 decision  /home/up/code/demo  T-2: "Add a second line" needs your answer: Show the owner the plan in a few lines and ask whether to build i
T-1|Build the parser|done
T-2|Add a second line|waiting
72aa465f5b09d9a5d357a96c9069c85bbffc11ec6a37ccf5c7f1211568dd8471  /home/up/.rig-roll/pi-agent/auth.json
--- the update, as the README types it
$ git pull
From /walk2/rig-roll
   60b7d21..a673a3c  main       -> origin/main
Updating 60b7d21..a673a3c
Fast-forward
 71 files changed, 3616 insertions(+), 374 deletions(-)
$ go build -o ~/.local/bin/rig-roll .
$ rig-roll stop
rig-roll stopped.
$ rig-roll up
rig-roll is running at http://127.0.0.1:4600
--- after the update
$ rig-roll version
a673a3c
$ sh /walk/standin/state.sh ~/code/demo ~/.rig-roll/pi-agent
ID    NAME  STATE                        PROJECT             DOING
demo  Demo  Waiting on you · 1 decision  /home/up/code/demo  T-2: "Add a second line" needs your answer: Show the owner the plan in a few lines and ask whether to build i
T-1|Build the parser|done
T-2|Add a second line|waiting
72aa465f5b09d9a5d357a96c9069c85bbffc11ec6a37ccf5c7f1211568dd8471  /home/up/.rig-roll/pi-agent/auth.json
```

Then **Yes** on T-2's card:

```
--- T-2 answered Yes after the update (hub restarted with --model)
$ sh /walk/standin/state.sh ~/code/demo ~/.rig-roll/pi-agent
ID    NAME  STATE  PROJECT             DOING
demo  Demo  Idle   /home/up/code/demo  Last: T-2 "Add a second line", done.
T-1|Build the parser|done
T-2|Add a second line|done
72aa465f5b09d9a5d357a96c9069c85bbffc11ec6a37ccf5c7f1211568dd8471  /home/up/.rig-roll/pi-agent/auth.json
```

## Where the README was wrong or silent, now fixed

1. No clone step, nothing about a private repository, and "Nothing is published yet".
2. No steps from a start page to a first team and a first task.
3. No command to install Pi.
4. `~/.local/bin` may not be on `PATH`.
5. Members need a git name and email outside Docker.
6. Where Pi's sign-in is taken over: *Yes, use my Pi login*.
7. How to update a native install from a clone.
8. That ports 4610-4617 must be free too was only said far down.
9. Go 1.27 was not listed as needed.
10. Linux with Docker: the user and group numbers were asked for "the first time" only, so an update built the image for user 1000. They now go in `.env`.
