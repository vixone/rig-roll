# rig-roll

Run a team of agents on a project, watch each one work, and talk to any of them while it does.

    cd your-project
    rig-roll up "what you want done"

A page opens with one column per agent. Each column shows what that agent says and does as it happens, and a box under it sends your words to that agent: while it works they steer it, after it is done they ask it for more. The team keeps working in the background when you close the page or the terminal.

The server listens only on 127.0.0.1 and never loads anything from another host.

    rig-roll open    # the page again
    rig-roll stop    # stop the team

## The team is a folder

The first `up` writes a starter team of three to `factory/`: an analyst, a builder and a reviewer, each handing its last message to the next. It follows the Open Factory Spec: `factory.yaml` names the stages, and `workers/<name>/worker.md` is what each agent is told. Change them, add a stage, remove one. `--team DIR` uses another folder.

Agents run on [Pi](https://pi.dev), with your sign-in. `--provider` and `--model` choose what they run on.

## What it does not do yet

- The agents work in your project folder itself, with everything Pi can do. Nothing is sealed off and nothing checks their work except the reviewer.
- One agent works at a time, in the order of the stages. Conditions, gates and nested stages in `factory.yaml` are not followed.
- Seats cannot be added or removed while the team runs.
- Everything each agent said is kept in `.rig-roll/agents/`, but a stopped team cannot be picked up again.

## Build

    go build -o rig-roll . && cp rig-roll ~/.local/bin/

