# What skills ship with rig-roll

Date: 2026-12-22. Task T-98. Follows decision mission-vuhq.107 (built in,
offered, left out) and mission-vuhq.76 (impeccable for the Lead). Design
only: no code changes with this file.

**Built so far (T-165, 2026-12-23):** a skill can be added from the internet
(§9, "As built"). The owner wanted it before B1 and B2, so it carried over
from B1 what it needs: `--no-skills` always, one `--skill` per skill that is
on, and the reading of unprefixed names in toolsOff (§1).
**(T-181):** `task-writing`, the first built-in skill, and NOTICES.md (§5,
"As built").

The aim: a new user's team works as well as this one from the first run.
Today the team's best helpers come from the owner's own Pi and are missing
on any other computer. This spec counts what the team really uses, looks at
each candidate with its licence and its token cost, and settles what ships,
how, and in which build.

**How tokens are counted here.** Characters divided by 4, which is close for
English text on Anthropic models (within about 15 %). A skill costs tokens in
two ways: its **pointer** (name, description and path, which Pi puts in the
system prompt of every turn) and its **body** (the SKILL.md, read only when
the agent decides to). Pi also adds a fixed skills preamble of about 67
tokens once, when a member has at least one skill. A "turn" below is one model
request (one assistant message in the session log).

## 1. What the team uses

Source: the live team's session logs, `.rig-roll/sessions/*.jsonl` in the
project folder, read only. 277 sessions (T-98's own sessions left out),
from **2026-12-20 15:41 UTC to 2026-12-21 21:33 UTC** (two days). Counted
with a script over every `toolCall`: a skill read is a `read`, `bash` or
`codemode` call whose arguments name `skills/<name>/SKILL*.md`; a tool call
is a call of a tool of `ExtraTools` (internal/factory/limits.go).

| Role (model turns) | Skill reads | Extra tool calls |
|---|---|---|
| Lead (889) | writing-for-agents 5 · impeccable 3 | design 10 · git_view 2 · web 0 |
| Analyst (850) | impeccable 3 (¹) · new-member 1 · playwright-cli 1 | web 0 · (mx_read 13) |
| Builder (4,199) | writing-for-agents 2 (¹) · impeccable 2 (¹) | browser 209 · testhub 22 · run_checks 4 · git_view 0 · web 0 · (mx_read 6) |
| Reviewer (396) | none | browser 29 · testhub 2 · git_view 1 · run_checks 0 · web 0 |

(¹) Read while building rig-roll's support for that skill (T-63, T-79,
T-91), not to use it.

What the counts say:

- **Dates.** All skill reads and extra calls fall on 2026-12-21. The extras
  `browser`, `checks`, `git`, `web` and `design` reached the live members only
  at 20:05–20:07 UTC that day (first session whose prompt lists them), so they
  cover about **1.5 hours**. The Lead's `writing` skill was in its prompt
  from 17:22 (session lead.8).
- **writing-for-agents is the skill the team really reads**: 5 reads by the
  Lead, in 5 of its 18 sessions (lead.8, .13–.16).
- **impeccable**: 3 reads and 10 `design` calls by the Lead, all for one mock
  (topbar, 20:05–20:25).
- **The browser is the extra builders use most**: 209 `browser` and 22
  `testhub` calls. 7 of the 11 builder sessions that had the extra used it;
  1 of 8 reviewer sessions did.
- **Web search: 0 calls** in all four roles in the 1.5 hours it was there.
- **Skills of another product in every prompt.** Every one of the 277
  sessions lists openrig-skills, refocusing and rigs (OpenRig's skills from
  `~/.agents/skills`, which Pi reads for any agent directory). Decision
  mission-vuhq.76 says they were switched off for the team on 2026-12-21,
  but the switch never took: `state.json` holds `toolsOff:
  ["openrig-skills","refocusing","rigs"]`, without the `skill:` prefix that
  `member.go` looks for (`strings.CutPrefix(t, "skill:")`). They cost about
  **457 tokens of pointers + 67 of preamble on every turn of every member**:
  6,334 turns in two days, about 3.3 million input tokens (mostly cache
  reads). None of them was ever read.

## 2. The candidates

"Ship a copy" means the licence lets rig-roll carry the text inside its
binary, on the condition named.

| Candidate | What it does, for which role | Tokens always | Tokens when read | Needs on the computer | Licence, where read | May rig-roll ship a copy? |
|---|---|---|---|---|---|---|
| **writing-for-agents** (Matt Pocock). The owner's copy in `~/.pi/agent/skills/writing-for-agents` is byte for byte `skills/productivity/writing-for-agents` of github.com/mattpocock/skills at commit 6634aff (diff of SKILL.md and SKILL-MECHANICS.md is empty); skills.sh lists it first with 690,341 installs (https://skills.sh/api/search?q=writing-for-agents). | How to write any text an agent reads: pointers, the two loads, branches. Lead (task texts, briefs, prompts). | 69 | 2,720 (+657 for SKILL-MECHANICS.md) | nothing | MIT, Copyright 2026 Matt Pocock: https://github.com/mattpocock/skills/blob/main/LICENSE (and `"license": "MIT"` in its package.json) | Yes, with the copyright and licence text in a notices file. |
| **impeccable** via the Pi package `@herbertgao/pi-impeccable` 0.7.7, which vendors Impeccable 4.13.14 by Paul Bakaus (github.com/pbakaus/impeccable). | Design steering, critique and audit of a web page; rig-roll's `design` tool makes mock pages with it. Lead. | 197 (+ the `design` tool) | 1,979 for SKILL.md; 45 reference files, 488 KB (about 120,000 tokens) read one at a time | Node (`npx impeccable`); network on first use: "The skill's launcher downloads the pinned native engine on first use … requires network access and a writable `~/.impeccable` cache" (package README) | Apache-2.0: `LICENSE` and `NOTICE.md` in `~/.pi/agent/npm/node_modules/@herbertgao/pi-impeccable/`, upstream https://raw.githubusercontent.com/pbakaus/impeccable/main/LICENSE | Yes, with LICENSE, NOTICE and marked changes; but 2.2 MB plus a native engine, maintained by others: offered, not shipped. |
| **pi-web-access** 0.49.0 (Nico Bailon) | Web search, page fetch, stored results. All roles today. | about 110 before `web_enable` (its one line and empty schema); about 1,100 once enabled (4 tool schemas, measured from this session's tool list) | no skill; tool results only | Node and network. No key: "Works immediately with no API keys — Exa MCP provides zero-config search" (README in the package folder); 9 npm dependencies, 5.4 MB | MIT, Copyright 2025 Nico Bailon: `~/.pi/agent/npm/node_modules/pi-web-access/LICENSE`, https://github.com/nicobailon/pi-web-access | Yes, with notice; but it is code with npm dependencies that change weekly: offered, not shipped. |
| **superpowers** 7.1.0 (Jesse Vincent, Prime Radiant), commit 522986d of github.com/obra/superpowers | A whole method for one agent: brainstorm, plan, worktree, subagents, TDD, review, finish. Any role; made for a single agent. | about 2,500: 15 pointers (1,328) plus the `using-superpowers` bootstrap that its Pi extension injects "into every provider request" (`.pi/extensions/superpowers.ts`, about 1,200) | 629 to 4,966 per skill | Node; several skills expect a subagent tool and a task-list tool Pi does not have ("Pi does not ship a standard subagent tool", superpowers.ts); brainstorming's visual companion runs a local server and loads a logo from Prime Radiant's site unless `SUPERPOWERS_DISABLE_TELEMETRY` is set (README) | MIT, Copyright 2025 Jesse Vincent: https://raw.githubusercontent.com/obra/superpowers/main/LICENSE | Yes, with notice; left out on its merits (section 3). |
| **openrig-skills** (OpenRig, mvschwarz) | Index of OpenRig's skills for an agent running inside OpenRig. Not a rig-roll role. | 171 | 2,620 | The `rig` command (`allowed-tools: Bash(rig:*)`) | Apache-2.0: https://raw.githubusercontent.com/mvschwarz/openrig/main/LICENSE (`~/.agents/skills` has no licence file) | Allowed with notice; left out: another product. |
| **refocusing** (OpenRig) | Re-grounds a long session in the product outcome after compaction. | 110 | 864 (+ a 26 KB Python script) | python3 (`scripts/trace-to-root.py`) | Apache-2.0, same link | Allowed with notice; left out: another product. |
| **rigs** (OpenRig) | Installs and runs OpenRig from a Claude Code or Codex session. | 176 | 5,545 | OpenRig, Claude Code or Codex | Apache-2.0, same link | Allowed with notice; left out: another product. |

Pointer sizes are measured from each SKILL.md's frontmatter with Pi's
`<skill>` wrapper and its real path; body sizes from the files.

## 3. Superpowers, skill by skill

The list is `skills/` at commit 522986d of github.com/obra/superpowers
(https://github.com/obra/superpowers/tree/main/skills), 15 skills.

| Skill | Verdict | Reason |
|---|---|---|
| brainstorming | Blueprint does it | The `understand` stage (Analyst) and the `plan-approval` gate ask and show the plan before building. |
| writing-plans | Blueprint does it | The Analyst's hand-over is the plan the builder follows (`understand` stage prompt). |
| executing-plans | Blueprint does it | The `build` stage and the Builder's prompt. |
| subagent-driven-development | Blueprint does it | Stages with one member each, fresh sessions per task, review after build: rig-roll's engine. |
| dispatching-parallel-agents | Blueprint does it | The Lead's task_create for "Parts that can run side by side", copies by scaling (Lead prompt, T-29/T-43). |
| using-git-worktrees | Blueprint does it | rig-roll makes a worktree and branch per task itself (T-28, `work.go`). |
| finishing-a-development-branch | Blueprint does it | The check and the merge card; members are told never to merge. |
| requesting-code-review | Blueprint does it | The `review` stage (Reviewer). |
| receiving-code-review | Blueprint does it | The fix loop back to the Builder with the review as a file in `conversations/T-n/`. |
| test-driven-development | Blueprint does it | Builder and Fixer prompts: "write the failing test first". |
| verification-before-completion | Blueprint does it | The Lead's done-criteria (`brief.go`, "say by number which you met") and rig-roll's own check before merge. |
| systematic-debugging | Blueprint does it | The Debug and fix team: Investigator finds the cause with file and line, Fixer proves it with a failing test. |
| writing-skills | Take the idea, Lead | Folded into our `task-writing` (section 4); the owner's writing-for-agents covers the same ground. |
| diagnosing-superpowers | Leave | Diagnoses superpowers sessions; belongs to that product. |
| using-superpowers | Leave | A bootstrap that makes one agent load the other skills on every request (about 1,200 tokens a turn). |

The frame holds: superpowers teaches one agent to be a whole team. In
rig-roll the blueprint is the team, so every working skill but one is
already a stage, a gate or a prompt line.

## 4. The shipped set

### Built in, ours

Three short skills, written for rig-roll, carried in the binary. Each is at
most a page (about 600 words). The body is written in build B1; this spec
gives its pointer and contents.

| Skill | Roles | Pointer (the description Pi shows) | What the page holds | Evidence |
|---|---|---|---|---|
| `task-writing` | Lead (every team but Solo) | "Writing for agents: use when you write a task, a brief, done-criteria or a member's prompt." | rig-roll's own short version of the levers in writing-for-agents and superpowers' writing-skills: one task one thing, plain words, testable criteria, pointer wording, what not to repeat from the blueprint. Credits the idea in NOTICES.md. | The most-read skill in §1 (Lead, 5 reads); the extra `writing` fails today on every computer but the owner's (`errNoWriting`). |
| `page-check` | Builder and Reviewer, only with extra `browser` | "Seeing a page change: use before you call a page change done, and when the test hub or browser misbehaves." | The "Seeing a page change" section now always in the prompt, plus the tricks builders keep in their notes: eval twice when a result lags, fill instead of type, close and open to switch hubs, name the test binary apart (builder notes N-44, N-73, N-79–N-81). | 209 + 29 browser calls, 24 testhub calls (§1); the always-on section is paid on every turn, yet 4 of 11 builder and 7 of 8 reviewer sessions never used the browser. |
| `mission-store` | Every role but the Lead, only when a mission is in focus | "The mission store: use to look up earlier decisions, findings and work left before you plan, build or ask." | How to read mx_read (show, children, search, history) now in the "The mission store" prompt section. One line stays in the prompt: put what is worth keeping under "For the mission store:". | 19 mx_read calls by Analyst and Builder, 0 by Reviewer (§1); the section is in every turn. The Lead keeps its section: it writes to the store (96 `mx` calls). |

No role gets more than two. Tokens per turn, measured as pointer chars ÷ 4
with Pi's wrapper and a run-folder path of about 80 characters:
task-writing 62, page-check 66, mission-store 65, plus the 67-token preamble
once.

| Team / role | Built-in skills | Tokens the built-in set adds per turn | Net change per turn after B1 (¹) |
|---|---|---|---|
| factory/ Lead | task-writing | 129 | −395 (OpenRig skills gone) |
| factory/ Analyst | mission-store | 132 | −637 |
| factory/ Builder | page-check, mission-store | 198 | −876 |
| factory/ Reviewer | page-check, mission-store | 198 | −876 |
| starter Lead, debug Lead | task-writing | 129 | +129 on a fresh computer (no OpenRig there) |
| starter Analyst, Builder, Reviewer; debug Investigator, Fixer | mission-store when a mission is in focus, else none | 132 or 0 | −245 + 132 = −113 with a mission, 0 without |
| solo Solo | none | 0 | 0 |

(¹) Net = added − OpenRig pointers and preamble (524, only where Pi found
them, as on the owner's computer) − the moved "Seeing a page change"
section (305) − the moved mission section (270, less a 25-token line that
stays). In money for this team: the Builder's 4,199 turns in two days times
876 tokens is about 3.7 million fewer input tokens.

### Offered, others' packages

Installed on the owner's click (build B2), pinned to the version rig-roll
was tested with. The Settings row is in "Tools and skills", under Extras.

| Extra | Package | Row before the install | Row after the install |
|---|---|---|---|
| `web` | `npm:pi-web-access@0.49.0` | **Web search — not installed.** Members with web search can search the web and read pages as text. Free search, no key needed; this computer must be online. pi-web-access 0.49.0 by Nico Bailon, MIT, about 5 MB. [Install] | **Web search — installed** (pi-web-access 0.49.0). Members with web search can search the web and read pages. [Remove] |
| `design` | `npm:@herbertgao/pi-impeccable@0.7.7` | **Mock pages — not installed.** The Lead makes mock pages you pick from in your browser, with the Impeccable design skill. Its first use downloads a small engine. pi-impeccable 0.7.7 (Impeccable by Paul Bakaus), Apache-2.0, about 2 MB. [Install] | **Mock pages — installed** (pi-impeccable 0.7.7). The Lead can make mock pages for you to pick from. [Remove] |

### Left out

superpowers (§3), openrig-skills, refocusing, rigs (another product), and
the owner's own writing-for-agents as a default: `task-writing` replaces it
in the `writing` extra. The owner can still add Pocock's full skill through
"Skills from a repository" (§9).

## 5. How it ships

1. **Where the built-in skills live and how the binary carries them.** A
   new package `internal/skills/` with `skills/<name>/SKILL.md` and
   `//go:embed skills`, as `internal/builder` already embeds
   `skills/new-factory/SKILL.md`. The factory package imports it directly
   (main.go's `templatesFS` sits in package main and cannot be reached from
   `internal/factory`). *Build B1.*
2. **How a member's Pi gets them.** At each member start, `member.go` writes
   the chosen built-ins to `<factory>/.rig-roll/run/skills/<name>/SKILL.md`
   and passes `--skill <that folder>`, as `builder.go` does for the new-
   factory skill. rig-roll always passes `--no-skills` too, so Pi loads only
   the skills rig-roll names: nothing from `~/.agents/skills` (OpenRig) or a
   project's `.agents/skills` leaks in ("Explicit `--skill` paths still
   load", Pi docs `cli.md`). Which built-ins a role gets follows its extras
   and the mission: `writing` → task-writing, `browser` → page-check,
   mission in focus and not the Lead → mission-store. No new key in
   worker.md. The "Seeing a page change" and mission sections leave the
   prompt when the skill replaces them. *Build B1.*
3. **How a team overrides or switches one off per role.** Switch off: the
   existing skill row in Settings ("Tools and skills" → Skills) writes
   `skill:<name>` to the seat's toolsOff, and `member.go` skips that skill.
   Built-in rows say "built in". B1 also fixes the bug of §1: `seat.set`
   and the page store a known skill's name with the `skill:` prefix, and an
   unknown name is refused with a plain error, so a switch cannot silently
   do nothing. Override: Settings has "Edit" on a built-in row; it copies
   the text to `.rig-roll/factory/skills/<name>/SKILL.md`, which then wins
   over the built-in for that team and goes with `rig-roll export`. *Build
   B1.*
4. **How an offered package installs on a click, and what the row says when
   it fails.** The hub runs Pi itself, per computer:
   `pi --agent-dir ~/.rig-roll/offered/<extra> install <pinned source>`, one
   folder per extra so a package never loads for every member (members run
   with `~/.rig-roll/pi-agent`, which stays clean). `findWebAccess` and
   `findImpeccable` look in that folder instead of the owner's Pi (decision
   mission-vuhq.41: rig-roll does not depend on the owner's set-up; the
   owner clicks Install once too). The row shows "Installing…" while Pi
   runs. On failure: **"Web search — not installed. The install failed: <last
   line of Pi's output>. Check that this computer is online, then [Try
   again]."** The Lead may ask for an install (an approve card the owner
   answers, as for other Lead actions, T-56); a new row in the actions table
   with route `POST /api/offered/{extra}/install`. *Build B2.*
5. **How a built-in skill changes with a new rig-roll while a team's edits
   are kept.** The built-in text is never stored in the team: it is written
   from the binary at every member start, so a new rig-roll brings the new
   text at once. A team's edited copy (point 3) keeps beside it
   `.base/SKILL.md`, the built-in text it was copied from. When the binary's
   text differs from `.base`, the row says: **"rig-roll has a new version of
   this skill. Your edited copy is still used. [Show changes] [Use the new
   one]"**. Show changes is the diff from `.base` to the new text; Use the
   new one moves the edited copy to `.rig-roll/factory-backups/` (as T-66's
   definition update does) and goes back to the built-in. *Build B1.*
6. **The notices file.** `NOTICES.md` at the repository root, also embedded
   and shown under Settings → About: the ideas the built-ins take from
   writing-for-agents (MIT, Matt Pocock) and superpowers (MIT, Jesse
   Vincent), the Open Factory Spec schemas (already with
   `internal/ofs/schemas/LICENSE`), and a list of the offered packages with
   their licences, marked "installed on your click, not included".
   `scripts/release.sh` copies it next to the binaries in `dist/`. Note:
   rig-roll has no LICENSE file of its own yet (repository root); that is
   the owner's choice and is not decided here. *NOTICES.md in build B1, the
   offered list added in B2.*

### What a user on a fresh computer sees

| Extra | Today | After B1 | After B2 |
|---|---|---|---|
| `writing` | Missing line: "writing-for-agents is not installed in the owner's Pi on this computer (no SKILL.md in ~/.pi/agent/skills/writing-for-agents). The owner installs it by copying the skill's folder there." | Row "Writing for agents — built in", on. Nothing to install. | Same. |
| `design` | Missing line: "impeccable is not installed in the owner's Pi on this computer (…). The owner installs it in a terminal with: pi install npm:@herbertgao/pi-impeccable" | Same as today. | Row "Mock pages — not installed … [Install]"; after the click "Mock pages — installed (pi-impeccable 0.7.7)". |
| `web` | Missing line: "web search is not installed in the owner's Pi on this computer (no package npm:pi-web-access in ~/.pi/agent/settings.json). The owner installs it in a terminal with: pi install npm:pi-web-access" | Same as today. | Row "Web search — not installed … [Install]"; after the click "Web search — installed (pi-web-access 0.49.0)". |

### As built (T-181)

Where this part and §4 to §6 differ, this part holds.

- `task-writing` is in `internal/skills/skills/task-writing/SKILL.md` and in
  the binary. The extra `writing` gives it on every computer, to any role
  that asks for it; the owner's writing-for-agents is not looked for any
  more, so there is no missing line. The owner can still add it with "Add a
  skill" (§9). The Lead's prompt names `task-writing`.
- Every member start writes it to
  `<project>/.rig-roll/run/skills/task-writing/SKILL.md`, and Pi gets that
  folder with `--skill`.
- Its row on Tools and skills is under Skills, with its description and the
  words "built in", and has the same switch as any skill. Its pointer is
  about 70 tokens a turn, counted as Settings counts an added skill (§4
  estimated 62).
- A seat with the extra that had writing-for-agents switched off starts with
  `task-writing` off. The copy of writing-for-agents its Pi had found before
  T-165 is forgotten when the team is opened; one the owner added stays.
- `NOTICES.md` credits writing-for-agents, superpowers and the Open Factory
  Spec schemas; `scripts/release.sh` copies it to `dist/`.

Not built: `page-check` (its prompt section stays), `mission-store` (the
mission was removed), editing a built-in skill and its "new version" row,
refusing an unknown name in toolsOff, the notices under Settings → About,
the offered packages (B2) and the folder rename (B3).

### As built (T-184)

Where this part and §4 and §5 point 4 differ, this part holds.

- The two packages are `npm:pi-web-access@0.49.0` and
  `npm:@herbertgao/pi-impeccable@0.8.0` (`internal/offered`). Install runs
  `pi --agent-dir ~/.rig-roll/offered/.<extra>.new install <source>`, and the
  folder takes its place as `offered/<extra>` only when the package is there,
  so a failed install leaves nothing behind.
- A copy in the owner's own Pi still counts: rig-roll's copy wins, else his is
  used as it is. Its row says "installed in your Pi" and has no button:
  rig-roll never changes his Pi.
- The rows are under Extras on a member's Tools and skills page, only for a
  member with the extra. Their sizes are what the install takes on disk:
  web search about 70 MB with what it needs, mock pages about 2 MB.
- After an install or Remove, the members with the extra start their Pi again
  when they are next idle; a member at work is not cut.
- A failed install's line is kept until the next try or until rig-roll stops.
- The Lead asks with `extra_install` (extra, reason); it always puts an approve
  card to the owner, in auto mode too. Remove is the owner's alone.
- In Docker the packages are in the volume `state`, and `~/.impeccable`, where
  impeccable's engine goes, is the volume `impeccable`.
- In Docker mocks use fixed ports with the same numbers inside and outside,
  published on the computer's 127.0.0.1 only (`RIGROLL_MOCK_PORTS`, default
  4610-4617; two per mock, shared by all teams). The mock site listens in the
  container as it would outside. impeccable's helper is started on the second
  port and reached through a proxy of rig-roll's that takes only the helper's
  own names and the mock page's Origin. rig-roll opens no tab: the Lead gives
  the link.
- A later rig-roll that fixes a newer version has no update button: Remove,
  then Install.

## 6. Defaults per team

What each role gets out of the box. "Offered" works once the owner clicked
Install; until then its row offers the install.

| Team | Role | Built in | Offered | Extras besides |
|---|---|---|---|---|
| factory/ (rig-roll's own) | Lead | task-writing | design, web | git |
| | Analyst | mission-store | web | git |
| | Builder | page-check, mission-store | web | browser, checks, git |
| | Reviewer | page-check, mission-store | web | browser, checks, git |
| templates/starter | Lead | task-writing | web | — |
| | Analyst | mission-store (²) | web | git |
| | Builder | mission-store (²) | web | — |
| | Reviewer | mission-store (²) | web | git |
| templates/debug | Lead | task-writing | web | — |
| | Investigator | mission-store (²) | web | — |
| | Fixer | mission-store (²) | web | — |
| templates/solo | Solo | none | none | — |

(²) Only while a mission is in focus. No worker.md changes in B1: the
built-ins follow the extras already listed. Web stays where it is today,
though §1 found 0 calls in its first 1.5 hours; re-count after a week of use
before changing a default.

## 7. The folder name

`docs/superpowers/specs/` is superpowers' own convention: superpowers keeps
its designs in `docs/superpowers/specs/` (repository listing of
github.com/obra/superpowers), and rig-roll's first design was written there
on 2026-12-20 (commit 91e6e16). Nothing in rig-roll uses superpowers.

Files in the repository that name the folder:

- `AGENTS.md` line 23
- `README.md` line 90
- `docs/handover-to-factory.md` line 122
- `factory/workers/lead/worker.md` line 39, `analyst/worker.md` line 34,
  `builder/worker.md` line 38, `reviewer/worker.md` line 34
- `internal/factory/brief.go` line 17 (a comment)
- the six specs inside the folder do not name it (grep of
  `docs/superpowers/specs/*.md`)

Outside git, on this computer: the live team's
`.rig-roll/factory/workers/{lead,analyst,builder,reviewer}/worker.md`, the
copy `~/.rig-roll/templates/rig-roll/workers/*/worker.md`, and the notes of
Lead, Analyst and Builder (`.rig-roll/notes/*.json`). 104 old items in
`.rig-roll/items/` name it too; they are history and stay as they are.

**Recommendation: rename to `docs/specs/` in one build (B3).** `git mv`
keeps each file's history; the eight files above change in the same commit;
a test fails if any tracked file still names `docs/superpowers`. The live
team takes the new worker.md files through "Update team definition" (T-66),
and the Lead updates its notes. Merge B3 when no open task writes in the
folder (today T-89, T-96, T-97 and this task do), so no branch conflicts on
the move.

## 8. Builds

| Build | Carries | Merged before it | Tests |
|---|---|---|---|
| **B1 Built-in skills** | §4 built-in set (task-writing, page-check, mission-store texts); §5 points 1, 2, 3, 5 and NOTICES.md (point 6); `--no-skills` always; the `skill:` prefix fix; the two prompt sections moved; §6 defaults (no worker.md change). | T-96 (changes limits.go, mx.go, the mission prompt) and T-89 (factory.go, member start) | `internal/skills`: every built-in has a valid name, a description under 1,024 characters, a body under 600 words, a pointer under 70 tokens. `internal/factory/skills_test.go`: the Lead with `writing` gets `--no-skills` and `--skill …/run/skills/task-writing`; the Analyst does not; a switched-off row drops it; `toolsOff` without the prefix is refused; an edited copy in `.rig-roll/factory/skills/` wins; a changed built-in shows the "new version" row; a skill in a fake `HOME/.agents/skills` is not loaded; the prompt no longer has "Seeing a page change" when page-check is given. Page: the built-in row text. |
| **B2 Offered packages on a click** | §4 offered rows; §5 point 4; NOTICES.md offered list; the "after B2" column of §5. | B1 | A fake `pi install` (fakepi rule) that writes a package folder: Install makes the row "installed" and the member gets `-e` / `--skill` from `~/.rig-roll/offered/<extra>`; a failing install shows its last line and Try again; nothing is read from the owner's `~/.pi`; the actions-table coverage test (T-56) has the new route and Lead tool. |
| **B3 Folder rename** | §7: `docs/superpowers/specs/` → `docs/specs/`, the eight files. | T-89, T-96, T-97, T-98 and any other task that writes a spec | A test that `git ls-files` has nothing under `docs/superpowers/` and no tracked file names it. |
| **B4 Skills from a repository** | §9. Adding a skill is built, first of all (T-165, §9 "As built"); left for later: searching skills.sh and updating an added skill (§9 b and c). | B1 (loading by `--skill` with `--no-skills`, skill rows, edited-copy rules) and B2 (installs per computer, row states, approve cards) | §9 e. |

## 9. Skills from a repository

Why: the built-in and offered skills are a fixed list; this lets a user add
others without a terminal.

### As built (T-165)

Where this part and the parts below differ, this part holds. Searching
skills.sh, npm packages and updating an added skill are not built.

- **The group** (T-192). Settings, Tools and skills: Skills is the first
  group, above the tools, with one sentence on what a skill is and "Add a
  skill" at the right of its heading. Every skill has the same full-width row
  in all three views, by name: the full name, where it comes from (built in,
  its repository, pasted text, found by the member's Pi, or coming with mock
  pages), its switch, and Remove on added ones. A skill just added is scrolled
  to and marked "New", with when the member has it. Remove leaves a line with
  Undo in the row's place. Both marks last while Settings is open.
- **The box.** "Add a skill" opens a one-line field that takes an address (a
  skills.sh page, `owner/repo/skill`, `owner/repo`, a GitHub `tree` or `blob`
  link) or the `npx skills add` command; "Paste a SKILL.md's text instead"
  turns it into a box, and pasting several lines does so by itself. "Look at
  it" shows name, description, source, commit,
  licence, tokens and the text of every file; files that are not text (not
  UTF-8) are named, and characters that do not show or turn text around, a
  NUL too, are named in place. A SKILL.md that is not UTF-8 is refused, so
  the owner always sees all of it. Then Add, for the open member and any others ticked, Back or Cancel.
  A repository with several skills lists them to pick from, each with its
  description, and more than seven can be narrowed by typing; skills in
  dot-folders (`.openclaw/`) count only when nothing else fits or they are
  asked for by path. A branch whose name has a `/` in it is not understood in
  a link.
- **The command** (T-192). `npx`, `bunx`, `pnpm dlx` and `yarn dlx` forms of
  `skills add <source>`, with `--skill`/`-s`, `owner/repo@skill`, quotes and
  `\` line breaks. It is only read for the repository and the skill, never
  run. Refused in plain words: two skills, `*`, `--all`, other options, a
  second source, shell operators, folders of this computer and other hosts.
- **The fetch** (`internal/skills`). The hub runs git, never the browser:
  `git fetch --depth=1` of one commit into a bare folder in the system's temp
  folder, which is always removed. Only https (`GIT_ALLOW_PROTOCOL`) and only
  github.com; skills.sh itself is never asked, its address names the
  repository. git gets none of this computer's settings, logins, hooks or
  prompts. Nothing is checked out: files are read one by one with
  `cat-file`. Limits: 60 seconds, 50 MB for the repository, 100 files, 512 KB
  a file, 2 MB a skill. A skill with a link, a submodule or an unsafe path is
  refused. Nothing of a skill is run, and its files are kept without the
  right to be run.
- **What is added is what was shown.** Add sends the commit and the hash back
  and the hub reads the skill again; other files are refused.
- **Kept per computer** in
  `~/.rig-roll/skills/github.com/<owner>/<repo>/<path>@<commit>/`, or
  `~/.rig-roll/skills/pasted/<name>@<hash>/`. They are written beside it
  first and moved into place whole. There is no `approved.json`: each team's
  `state.json` keeps, in `addedSkills`, the source, commit, hash, licence and
  the members that have it. The hash is SHA-256 over one line per file,
  sorted by path: the file's SHA-256 in hex, two spaces, its path, a line
  feed. Finder's `.DS_Store` does not count.
- **Loading.** At a member's start the files are hashed again; when they
  differ or are gone the skill is not loaded and its row says why. Add and
  Remove take effect at the member's next start and cut no turn. Remove takes
  the skill from the open member; the files stay for other members and teams.
  Undo puts back the same commit, files and switch with no new fetch, until
  rig-roll stops (T-192).
- **The skills a member had** (the ones Pi found by itself until T-165) stay
  on or off as they were. No new one is found: a new member has only its
  extras' skills and the ones added to it. One whose file is gone has no
  row, and its name is free for an added skill.
- **The Lead** proposes with `skill_propose` (member, address, reason). The
  hub fetches first and pins folder, commit and hash into the approve card;
  "Read it first" on the card shows every file. Only the owner answers, in
  auto mode too, and no setting frees it. The Lead can switch a skill off, but
  not remove it.

### a. Sources

**skills.sh** (read 2026-12-21)
- What it is: a directory and leaderboard of skills that live in public
  GitHub repositories, ranked by install counts from the CLI's telemetry
  (https://www.skills.sh/docs/faq).
- Found by: the site, or `GET https://skills.sh/api/search?q=<words>`, which
  answers `{skills: [{id: "owner/repo/skill", source, skillId, name,
  installs}]}` (`src/sources/search.ts` of github.com/vercel-labs/skills;
  tried live with q=writing-for-agents). The answer carries no licence and no
  version.
- Fetched by: the CLI `npx skills add <owner>/<repo> --skill <name>`, which
  clones the git repository; skills.sh hosts no files
  (https://www.skills.sh/docs/cli, https://github.com/vercel-labs/skills
  README).
- Versioned: not on the site. The CLI's `skills-lock.json` (version 2)
  keeps the git `commit` and a `computedHash`, a SHA-256 over the skill's
  files with a documented recipe and test vectors (README, "Lock File
  Content Hash").
- Updated by: `npx skills check` reports updates and local changes; `npx
  skills update` moves to the newest commit (README, `docs/commands.md`).
- Knows Pi: yes, agent id `pi`; it writes to `.agents/skills` in the
  project or `~/.agents/skills` globally, and knows the old `.pi/skills`
  and `~/.pi/agent/skills` (`src/agents/definitions.ts`).
- Also: the CLI sends telemetry unless `DISABLE_TELEMETRY=1`
  (https://www.skills.sh/docs/cli); skills get "routine security audits"
  but the site "cannot guarantee the quality or security of every skill"
  (https://www.skills.sh/docs).

**Pi packages on npm**
- Found by: the Pi package gallery https://pi.dev/packages (npm packages
  with the keyword `pi-package`, Pi docs `packages.md`), or
  `https://registry.npmjs.org/-/v1/search?text=keywords:pi-package` (tried
  live).
- Fetched by: `pi install npm:<name>@<version>` into the agent directory's
  npm folder (Pi docs `packages.md`).
- Versioned: npm versions; "A version pinned to an exact number, such as
  `@1.2.3`, is not checked" (Pi docs `packages.md`); the registry gives a
  sha512 integrity per version.
- Updated by: installing a newer version; Pi shows the package changelog
  after an update (Pi docs `packages.md`).
- Knows Pi: made for it. But a package can carry extensions, which run code
  in every member, not only text; licence is `package.json`'s `license`.

**A plain git repository**
- Found by: no search; the owner pastes an address.
- Fetched by: `git clone` / `git fetch` of one commit; any host. Pi can also
  load a whole repository as a package with `pi install
  git:github.com/<o>/<r>@<ref>` (Pi docs `packages.md`).
- Versioned: the commit SHA. Updated by: `git ls-remote` shows a newer
  commit on the branch. Licence: the repository's LICENSE file.
- Knows Pi: a folder with SKILL.md is what `--skill` loads (Pi docs
  `skills.md`).

**Recommendation: build plain git first, with skills.sh's search as the way
to find a skill.** A skills.sh result is just `owner/repo/skill` on GitHub,
so search and pasted addresses end in the same git fetch. It brings text
only, no code that runs (unlike npm packages, which B2 already covers for
the two offered ones); a commit pins the exact text; it needs only git,
which rig-roll needs already, and no node, npx or telemetry. rig-roll does
not run the `skills` CLI: it would write to `~/.agents/skills`, which every
Pi agent on the computer reads.

### b. Settings page

Settings → "Skills from a repository" (one page for the computer):

- **Find**: a search box (skills.sh) and "or paste an address" (a GitHub
  URL to a skill folder, `owner/repo/skill`, or any git URL with a path).
- **Before adding**, one card shows: the source (repository, path, commit and
  its date), the licence (the name from the repository's LICENSE, or "No
  licence found: the author has not said what you may do with it"), the size
  (files, bytes, pointer tokens per turn and body tokens when read), and the
  whole text of every file, as text. Checkboxes pick the roles of each team
  that get it, with the per-turn cost beside each. [Add] [Cancel].
- **Added skills**, a list: name, source, version (short commit and date),
  roles, an "Update available" mark, [Update] and [Remove]. A skill whose
  files changed on disk says "Changed on this computer; not loaded".

### c. Owner in charge

- **Fixed version.** Adding records the commit and the hash of the files
  (the same recipe as skills.sh's `computedHash`) in `approved.json`. At
  every member start rig-roll hashes the folder again and loads it with
  `--skill` only when the hash matches; otherwise the skill is left out and
  its row says why. Nothing moves the commit except the owner's Update.
- **Updates wait for Yes.** rig-roll checks for a newer commit (on opening
  the page, at most once a day) and only marks "Update available". Update
  shows the diff of the text from the approved commit to the new one, with
  the token change; the new files go to a new folder and `approved.json`
  changes only after the owner's Yes. The Lead can list added skills and
  propose one; adding, updating and choosing roles are owner-only cards
  (`team_card` cannot answer them, as with other approve cards the Lead
  asked for, T-56).
- **Tokens.** The preview and the roles list show the pointer tokens a
  skill adds to each turn per role, so the cost is seen before Yes.

### d. Storage and loading

- **Per computer**: files in `~/.rig-roll/skills/<host>/<owner>/<repo>/<path>@<commit>/`,
  the list in `~/.rig-roll/skills/approved.json` (name, source, commit,
  hash, licence, added when). One download serves every team.
- **Per team**: which roles get which added skill, in the team's config
  (beside its toolsOff), so two teams can choose differently.
- **To a member**: `member.go` adds `--skill <folder>` for each added skill
  its role has and whose hash matches, next to the built-ins, under the
  `--no-skills` of B1, the same path `webextras.go` uses for writing today.
  The skill row in Settings switches it off per seat as for any skill.
- **Offline**: the search box says "Search needs the internet, and this
  computer seems offline. Skills you added still work." The update mark
  says "Could not check for updates: offline. Last checked <date>." Added
  skills load from disk as usual.

### e. Build order

Adding a skill was built first (T-165, above); what is left of B4, search and
updates, comes last. As first planned: B4 is the last build. It needs B1 (`--no-skills` with explicit `--skill`,
skill rows, the edited-copy rules) and B2 (installs per computer under
`~/.rig-roll`, row states, owner-only approve cards) merged first. Tests: a
local git repository as the source (file URL), a test server in place of
skills.sh (a variable for its base address), a changed file that is then
not loaded, an update that loads nothing new before Yes, and the offline
words when search cannot connect.
