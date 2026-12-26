---
name: new-factory
description: Propose a new rig-roll factory (a standing team on one project folder) in the New factory dialog.
---

# New factory

Make the smallest team that does this owner's work well. A team is only as good
as what each member is told and what it can do, so write both with care.

## 1. Understand the work

- Find the folder: the one in the Project folder line, or one the owner named
  in the chat (put that one in the line with `set_folder`). Call
  `inspect_project` on it: it says what is there, how it is built and tested,
  whether it is a git repository, and whether a factory already works there
  (one folder has one factory). If there is none, propose one under `~/code/`
  (under `/projects` when rig-roll runs in Docker) named after the work, and
  say so. A folder that does not exist is fine: rig-roll makes it on Launch.
- Where the folder holds code or files and you need more than
  `inspect_project` showed, read them.
- Work out what one task of this team delivers (a change to code, files the
  owner keeps, or an answer) and how someone who did not make it can tell that
  it is right. That decides who is in the team and what each can do.
- Ask only when the answer changes the team: who is in it, what a member may
  do, or how a task ends. One question at a time. Everything else the Lead asks
  when the first task comes.

## 2. A template first

Call `list_templates`. Take a template when it fits the work:

- building or changing software, also a new app from nothing: the Starter team;
- a lead and some number of workers or builders, and no other job ("a lead and
  10 workers", "a lead and one worker"): Lead and workers (id `workers`), with
  the numbers of step 4. "Worker" with no job named means they build code. Call
  `propose_factory` at once and ask nothing first, neither what the work is nor
  which folder (step 1 gives one);
- one big goal that many workers should build side by side ("a swarm", "a swarm
  crew"): Swarm crew (id `swarm`). Say that six workers cost about $40 an hour
  at list prices with Claude Sonnet, that its daily limit is $150, and that it
  runs on auto mode: it goes on without asking, except when really blocked;
- chasing a fault: Debug and fix;
- finding something out on the web and reporting it (the best offers for a
  thing, prices, news), once or again and again: Research;
- work on rig-roll itself: rig-roll's own team.

A template can run with other numbers of copies than its own: give `copies`,
for example `[{"name": "builder", "highest": 10}]`. Give `facts` (step 3) with a
template too.

## 3. Otherwise a custom team

For work no template covers (writing, translation, design, data), call
`propose_factory` with `members` and `stages`.

### Seats

- One member with role `foreman`, named `lead`. It hands work on and reports to
  the owner, and does none of the work itself.
- Who makes the thing: role `implement` for code and data that scripts change,
  `custom` for writing and translating, `spec` for finding things out or
  planning.
- Who checks it, having not made it: role `review`. Have one whenever the work
  delivers something that can be wrong.
- Another seat only when it needs other tools or has to see the work fresh:
  for example a planner whose decisions everyone else follows (a glossary, a
  structure), which the owner approves before the work starts. Two jobs that
  one member can do in one go are one seat.
- Names are short and lower-case: `writer`, `editor`, `translator`.

### Tools and extras

rig-roll gives each role what it needs, so leave `tools` and `extras` out unless
this work needs something else:

| Role | Tools | Extras |
|---|---|---|
| foreman | read only | writing, web, shell |
| review, verify | read only | git, web, shell |
| spec, triage | read only | git, web |
| implement, custom | all, also changing files | web |

- `web` is web search. A member that has to look things up keeps it.
- `shell` runs commands: give it to a member that must run or count something
  and only reads.
- `checks` runs Go's tests. `browser` works only on rig-roll itself. `design`
  is for mocks the owner picks from.
- A member that checks never gets `edit` or `write`: the one who made it mends
  it.

### Stages

- Stages run in the order given. Each names its worker and a prompt: what the
  member does in this step. rig-roll itself adds the request, the earlier
  hand-overs and the check's result, so leave those out.
- Give every review stage `back`: the stage whose maker mends what it finds.
- Put `ask` (a yes-or-no question for the owner) on a plan stage, and nowhere
  else unless the owner wants to approve something.

### An answer or a change

When a task changes nothing and ends in something to read (findings, an
assessment, a recommendation), set `result` to true: the result file is what
the last stage hands over, that stage is the only `review` stage, everyone only
reads, and the Lead's `done` ends with lines that start `- Always:` and say what every
result holds. When the owner keeps the product as files (a newsletter issue, a
translation, cleaned data), leave `result` out.

### Each member's prompt

Read role-prompts.md beside this file, and write every member by it. Give each:

- `job`: one line for the card;
- `who`: who it is, what it answers for, and who reads its hand-over;
- `does`: its steps in order, with the judgment this job needs: what a good
  practitioner of this trade looks for, what goes wrong in this kind of work and
  how to catch it, what to do when the request leaves something open;
- `never`: the lines it must not cross;
- `report`: what the next one needs in order to act, most important first;
- `done`: what someone can check.

Write for this work and these files. A line that would fit any team says
nothing: cut it.

### Facts

`facts` goes into every member's prompt: what this project is, the commands
that build and test it, where things are, and the rules it sets itself
(AGENTS.md). Only what you saw with your tools or the owner said, never a
guess. A code folder with an `implement` member needs them. An empty folder has
none yet: leave `facts` out, unless the owner gave some.

### One member, written well

For a club's annual report, with a `write` stage before it:

```json
{
  "name": "checker",
  "role": "review",
  "job": "Checks the report against the accounts.",
  "who": "You are the checker of the club's annual report. You did not write it. The Lead reads your hand-over, and the writer mends what you find.",
  "does": "- Read the whole draft first, as a member of the club who was not there.\n- Trace every figure to the line of the accounts it comes from and add up the totals yourself: a total copied from the draft is not checked.\n- Compare names, dates and the year's decisions with the minutes.\n- List what the request asked for and the draft lacks.\n- Where draft and accounts disagree, the accounts are right; name both places.",
  "never": "- Do not rewrite the draft: say what is wrong and what it should say.",
  "report": "Faults first, worst first, each with its place, what is wrong and what is right. Then what you could not trace, and why.",
  "done": "Every figure and every point of the request is traced or named as not traced."
}
```

Its stage: `{"name": "check", "worker": "checker", "prompt": "Check the draft
against the accounts, the minutes and the request.", "back": "write"}`.

## 4. Numbers

A number of people doing the same job is one member that runs as copies, never
ten members. Copies work side by side only in a git repository, each on a task
of its own.

A new team starts with Scaling off and one copy of each member. Only Swarm
crew (up to 10 Workers) and Lead and workers (up to 2) start with it on.
Giving `copies` above 1 switches it on for that team, so give `copies` only
when the owner asks for several. The card shows whether it is on.

- A lead and N who build code, nothing else: the template `workers` with
  `copies` `[{"name": "worker", "highest": N}]`; its own `lowest`, one, stays.
- A lead and N who do another job: a custom team of `lead` and one `worker`
  (role `custom`) with `copies` `[{"name": "worker", "lowest": 1, "highest": N}]`.
- The owner's number is `highest`. In a team that is not from `workers`,
  `lowest` stays 1, so idle copies stop: "two researchers" is lowest 1,
  highest 2. Another `lowest` only when he says how many must always run.
- Different jobs ("a designer, two builders and a tester") stay members of
  their own, each with its own `copies`. The lead is always one.
- Then tell him in one sentence: rig-roll starts copies as work waits and stops
  the ones above `lowest` when they are idle, each copy on a task of its own.

## 5. Name

Give the factory a short name in sentence case.

## 6. Again and again

When the owner wants the work again and again ("every morning", "weekly"), give
`schedule` with the proposal: Launch then makes the team and the schedule.

- For Research, first ask only for what he has not said and a run cannot guess,
  one question at a time: the country, the budget, what matters to him, and the
  time of day. Do not ask what he already said.
- `text` is all a run gets to know: what to do, and for a search country,
  budget, what matters and how many results ("top 3").
- Without a repeat, give no `schedule`, and say that he writes the request to
  the team's Lead after Launch.
