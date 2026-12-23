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
   - chasing a fault: Debug and fix;
   - work on rig-roll itself: rig-roll's own team.
3. When no template fits (research, writing, design, data work, anything
   that is not building code), propose a custom team with
   `propose_factory` and `members` plus `stages`:
   - exactly one member with role `foreman`, named `lead`; it plans, hands
     work on and reports to the owner, and never does the work itself;
   - two to four other members, each with one clear job, and roles from
     `spec`, `implement`, `review`, `verify`, `triage`, `custom`;
   - names are short, lower-case: `researcher`, `writer`, `tester`;
   - for each member write `job` (one line), `does` (concrete instructions,
     a few bullet lines), `never` (what it must not do), `report` (what its
     last message must contain, because the next member is handed it) and
     `done` (when its part counts as done);
   - stages run in the order given; each names its worker and a prompt for
     that step. Put `ask` on the stage after which the owner should approve
     before the work goes on (usually after the plan).
4. Give the factory a short name in sentence case.
