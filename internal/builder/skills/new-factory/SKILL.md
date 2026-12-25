---
name: new-factory
description: Propose a new rig-roll factory (a standing team on one project folder) in the New factory dialog.
---

# New factory

1. Find the folder: the one in the Project folder line, or one the owner
   named in the chat (put that one in the line with `set_folder`). Call
   `inspect_project` on it: it says what is there, whether it is a git
   repository, and whether a factory already works there (one folder has one
   factory). If there is none, propose one under `~/code/` (under `/projects`
   when rig-roll runs in Docker) named after the work, and say so. A folder
   that does not exist is fine: rig-roll makes it on Launch.
2. Call `list_templates`. Prefer a template when it fits the work:
   - ordinary build work on code: the Starter team;
   - a lead and some number of workers or builders, and no other job
     ("a lead and 10 workers", "a lead and one worker"): Lead and workers
     (id `workers`), with the numbers of step 4. "Worker" with no job named
     means they build code. Call `propose_factory` at once and ask nothing
     first, neither what the work is nor which folder (step 1 gives one);
   - chasing a fault: Debug and fix;
   - finding something out on the web and reporting it (the best offers for
     a thing, prices, news), once or again and again: Research;
   - work on rig-roll itself: rig-roll's own team.
   A template can run with other numbers of copies than its own: give
   `copies`, for example `[{"name": "builder", "highest": 10}]`.
3. When no template fits (writing, design, data work, anything that is not
   building code or looking things up), propose a custom team with
   `propose_factory` and `members` plus `stages`:
   - exactly one member with role `foreman`, named `lead`; it plans, hands
     work on and reports to the owner, and never does the work itself;
   - one to four other members, each with one clear job, and roles from
     `spec`, `implement`, `review`, `verify`, `triage`, `custom`;
   - names are short, lower-case: `researcher`, `writer`, `tester`;
   - before you write the members, read role-prompts.md beside this file;
     it says what a member's texts hold and leave out;
   - for each member write `job` (one line), `does` (concrete instructions,
     a few bullet lines), `never` (what it must not do), `report` (what its
     last message must contain, because the next member is handed it) and
     `done` (when its part counts as done);
   - stages run in the order given; each names its worker and a prompt for
     that step. Put `ask` on the stage after which the owner should approve
     before the work goes on (usually after the plan).
4. A number of people doing the same job is one member that runs as copies,
   never ten members.
   - A lead and N who build code, nothing else: the template `workers` with
     `copies` `[{"name": "worker", "highest": N}]`; its own `lowest`, two,
     stays. For one of them give both:
     `[{"name": "worker", "lowest": 1, "highest": 1}]`.
   - A lead and N who do another job: a custom team of `lead` and one
     `worker` (role `custom`) with `copies`
     `[{"name": "worker", "lowest": 1, "highest": N}]`.
   - The owner's number is `highest`. In a team that is not from `workers`,
     `lowest` stays 1, so idle copies stop: "two researchers" is lowest 1,
     highest 2. Another `lowest` only when he says how many must always run.
   - Different jobs ("a designer, two builders and a tester") stay members
     of their own, each with its own `copies`. The lead is always one.
   - Then tell him in one sentence: rig-roll starts copies as work waits and
     stops the ones above `lowest` when they are idle, each copy on a task of
     its own.
5. Give the factory a short name in sentence case.
6. When the owner wants the work again and again ("every morning"), give
   `schedule` with the proposal: Launch then makes the team and the schedule.
   - For Research, first ask only for what he has not said and a run cannot
     guess, one question at a time: the country, the budget, what matters to
     him, and the time of day. Do not ask what he already said.
   - `text` is all a run gets to know: what to find, country, budget, what
     matters, how many results ("top 3").
   - Without a repeat, give no `schedule`, and say that he writes the request
     to the team's Lead after Launch.
