# Fewer tokens per task: a cap on tool results, notes that wait, and a trial of Sonnet as the Builder

Date: 2026-12-23 · Status: approved by the owner on 2026-12-23; nothing built yet · Mission: mission-vuhq (map mission-uu2h)

Nothing here is built yet. Sections 4 and 5 are two builds for rig-roll's
own team, section 6 is a trial that needs no build, and section 7 says how
each of the three is measured. The owner decided all three on 2026-12-23,
in two rounds of questions. This spec settles how they work, and he
approved it the same day with the calls of section 10.

Line numbers are those of commit 3c14466 on `hub` (Dec 23). Later merges
move them by a few lines.

## 1. Why

rig-roll's team spent 273.05 USD on Dec 21 and 243.43 USD on Dec 22 (API
prices, local days). The owner wants a lower cost per task, and defaults
for the beta that follow from what was measured. He decided:

1. One tool result is cut at 12,000 characters for every seat. The member
   sees the full length and how to get the rest.
2. A note to the Lead that asks nothing waits for the Lead's next real
   turn.
3. Sonnet 5.6 gets a trial as the Builder's model on about 20 normal
   tasks. The trial runs before the cap is built. The notes that wait
   are built at once (the owner, later on 2026-12-23).

He also decided what stays as it is: no MCP, plain files, and the cache
misses after idle gaps.

## 2. What was measured

The figures come from the session files in `.rig-roll/sessions/` and the
items in `.rig-roll/items/`, read on Dec 23 between 09:17Z and 11:00Z.
The 5.6 models had then run for 15 hours.

- The Builder's mean cost per merged normal task is 2.96 USD on Opus 5.5
  (88 tasks) and 5.54 USD on Opus 5.6 (the 31 tasks of section 6), at the
  same prices. On those 31 tasks the Builder is 74% of the members' cost.
- The 5.6 models print far more per call. On Opus 5.6, 30% of the
  Builder's bash results are over 12,000 characters, against 1.6% on 5.5.
  A Builder session's first 15 tool results hold a median of 222,357
  characters on 5.6 and 55,340 on 5.5.
- On the 5.6 models, 9.9 million characters lie over a cap of 12,000:
  bash 54%, read 38%, grep 4%, rig-roll's own tools 4%.
- Of the Builder's bash characters over the cap, 79% come from commands
  that print a file (cat 46%, sed 33%), 8% from commands that run
  something, 7% from searches and listings, 5% from git.
- 72 of the Reviewer's 99 reads over the cap are a task's `diff.patch`.
- 150 of the Lead's 162 note turns are the line "T-x and T-y both change
  ...", together 16.67 USD. In 113 of them the Lead called no tool. Such a
  turn cost 0.14 USD until T-131 merged, 0.08 after it, and 0.05 since the
  fixes of Dec 23, 07:51Z.

## 3. Goals

- One tool result adds at most 12,000 characters to a context, and the
  member can see that something is missing and where it is.
- What a member has to see whole stays whole.
- The Lead has no turn whose only answer is "noted".
- The trial's rule is fixed before the trial starts.
- Each change has a measure that can show it failed.

Not in this spec: a reading rule in the members' prompts (it comes only if
the cap leaves too much), these figures on the Analytics page, and the
beta's defaults (mission-uu2h.16, after the trial).

RTK, a program that shortens what shell commands print, was looked at and
dropped (mission-uu2h.27 to .29 and .32). It returns a file printed with
`cat` unchanged and has no form for `sed`. Run on the Builder's recorded
commands, version 1.4.0 would have saved 0.6% of the Builder's spend and
1.8% at most. On top of the cap that is 0.25%, and 1.0% at most, because
two thirds of RTK's saving lies in results the cap cuts anyway. The owner
dropped it on 2026-12-23.

## 4. The cap on a tool result

### 4.1 Where it sits

rig-roll's extension, `internal/factory/rigroll-tools.ts`, gets a handler
for Pi's `tool_result` event. Pi calls the handler after each tool call
and puts what it returns into the context (Pi 1.11.0,
`docs/extensions.md:1040-1072`). Every member's Pi loads this extension,
so one handler covers every seat. The extension listens to two events
today (lines 706 and 718) and not to this one.

### 4.2 Which results it cuts

The handler counts the characters of a result's text. Over the cap, it
replaces the text with a shorter one that ends in a notice. It leaves
these alone:

- A result with a picture: a browser shot, or a read of an image.
- A result of a tool that rig-roll registers itself, such as `git_view`,
  `team_read`, `note_list`, `log_search` and `run_checks`. Each has its
  own rule for length (`run_checks` keeps its last 12,000 characters,
  line 672). Together they are 4% of what lies over the cap.
- A `read` of a file under `.rig-roll/conversations/`. These are a task's
  papers: the brief, the hand-overs, the check's output and `diff.patch`.
  The Reviewer has to see the whole change.
- A `read` of a `SKILL.md`. A skill that arrives cut changes how a member
  works, and nobody sees it. No skill in use today is over the cap.
- A result of a call that another tool made (Pi sets `parentToolCallId`).
  It goes to that tool, not into the context.

### 4.3 What it keeps

- Of a bash result: the first 8,000 and the last 4,000 characters. A
  printed file is read from its start; a test run or a build says how it
  ended in its last lines.
- Of any other result (read, grep, find, ls, the web tools): the first
  12,000 characters.

A cut falls on a line end. A line longer than the part to keep is cut
inside the line.

### 4.4 Where the rest is

- For a `read`: in the file that was read. Nothing is saved.
- For a bash result that Pi has already cut (over 50 KB or 2,000 lines):
  in the file Pi saved, named in `details.fullOutputPath`.
- For any other cut result: the handler writes the whole text to
  `rigroll-result-<tool call id>.txt` in the system's temporary folder.

rig-roll does not delete these files. Pi leaves its own full outputs in
the same folder; 16 of them lie there now, 2 MB, the oldest from Dec 20.
The system clears that folder by its own rule, and how soon it does is
not verified. In the 15 hours measured, the handler would have written
498 results there, 11 MB in all, none over 51 KB.

### 4.5 The notice

A cut result ends with a notice in square brackets. It says how much was
kept of how much, which part, where the whole text is, and how to get a
part of it. A bash result also has a short line where the cut is, so the
member sees the gap. Two examples, wrapped here:

```
[rig-roll kept the first 8,000 and the last 4,000 of 51,312 characters.
The whole output is in /var/folders/.../rigroll-result-toolu_01ab.txt.
Search it with grep -n, or print the lines you need with sed -n
'120,180p'. Do not print it whole.]

[rig-roll kept lines 1 to 212 of 1,540 (12,000 of 49,975 characters).
Read on with offset=213 and a limit, or search the file with grep.]
```

### 4.6 What the handler records

It adds `rigroll: { full, kept, file }` to the result's `details`: the
characters before and after the cut, and the saved file or "". Pi writes
`details` into the session file with each result, so every cut can be
counted later from the session files. The handler returns the result's
`structuredContent` unchanged, because Pi drops it when a handler
replaces the content alone (`dist/core/extensions/runner.js:915-965`).

### 4.7 The setting

`resultCap` in the factory's settings: characters, 12,000 unless set, 0
for no cap. It gets one row in Settings, Factory config, under "Fresh
start at", named "Longest tool result", and a field in the Lead's
`settings` tool.
rig-roll passes it to a member's Pi as `RIGROLL_RESULT_CAP` when it starts
that Pi (`memberEnv`, `internal/factory/member.go:125`). A change
therefore reaches a working member with its next task or fresh start, and
the Lead with its next fresh start or the next restart of rig-roll.

### 4.8 What it can save, and how it can fail

The upper bound is 13.6% of what the seats on 5.6 models spent (36.30 of
267.44 USD at 10:53Z): Builder 18.1%, Analyst 15.1%, Reviewer 2.3%, Lead
1.4%. On the 5.5 models the same cap would have saved at most 3.0%. The
bound prices each character over the cap once as a cache write and once
as a cache read for every later request of the session. Leaving the
task's papers whole costs 2.1 points of it.

The bound assumes that a member never fetches what was cut. Each fetch is
one more request, and a request reads the whole context again: 150,000
tokens cost 0.03 USD on Opus. A member that reads a cut file on to its
end in pieces of 12,000 characters pays more than it did without the cap.
The notice steers to a search or a range of lines, section 7 measures
whether members follow it, and the setting turns the cap off if they do
not.

## 5. Notes that wait for the Lead's next turn

### 5.1 Which lines wait

A line starts a turn when the Lead may have to act on it: it reports the
result of something the Lead asked for, or a failure. A line waits when
rig-roll or the owner has already dealt with what it reports.

| Line | Sent from | From now on |
|---|---|---|
| "T-x and T-y both change ..." | `internal/factory/clash.go:122` | waits |
| "The owner answered D-x themselves: ... You do not need to answer it." | `internal/factory/items.go:1164` | waits |
| "The owner said Yes to ..." and a card's other results | `internal/factory/leadacts.go:189` | starts a turn |
| "rig-roll was rebuilt and restarted ..." | `internal/hub/rebuild.go:94` | starts a turn |
| A rebuild or an update that did not start, or failed | `internal/web/rebuild.go:187`, `:189`, `:228` | starts a turn |
| "The owner cancelled the rebuild of rig-roll you set for later." | `internal/web/web.go:1121` | starts a turn |
| "... could not start fresh: ..." | `internal/factory/leadacts.go:273` | starts a turn |
| An answer to a question the Lead asked | `internal/factory/items.go:1158` | starts a turn |

Every line that goes through `TellLead` (`internal/factory/side.go:503`)
still starts a turn, so `TellLead` does not change. Only the first two
call sites do. The second line has not been sent once so far.

### 5.2 How a line that waits reaches the Lead

- It goes into a list in `state.json`, `heldNotes`: the text, the tasks
  it names and the time.
- `leadLoop` already puts three things in front of a turn's own words,
  each told once: the team line, the cards line and the notes line
  (`internal/factory/leadq.go:332-345`). The held lines become the fourth,
  under one heading: "For your information, nothing here needs an answer
  or a tool call:". They go with the Lead's next turn of any kind, and the
  list is emptied.
- A line is dropped untold when every task it names has ended by then.
- The list is kept in the state, so it survives a restart of rig-roll and
  a fresh start of the Lead.

The page shows the line as it does today, in the task's conversation and
in the Lead's feed at the moment it arises. It no longer shows as a
waiting turn in the Lead's queue.

### 5.3 What is lost

The clash line also woke the Lead. In 37 of the 150 clash turns the Lead
used the turn for other work, once to find `core.bare = true` after five
failed merges. Whether something else would have woken it soon after is
not known. The owner accepted this on 2026-12-23. The saving is small:
the 11 clash turns in the first two and a half hours after the Dec 23
fixes cost 0.59 USD.

## 6. The trial of Sonnet as the Builder

It needs no build. The owner set the Builder's model to
`anthropic/claude-sonnet-5-6` at 11:12:10Z on Dec 23. Running sessions
change model at once, so a task in build at a switch counts for neither
group. T-155 was in build at this switch, and T-133 when the seat went
from Opus 5.5 to 5.6 on Dec 22.

- The Sonnet group is the next 20 normal tasks that merge with every build
  on Sonnet. T-170 is the first one started.
- The Opus group is closed. It is the 31 normal tasks that merged with
  every request of the Builder on Opus 5.6. Their Builder cost per task is
  5.54 USD in the mean and 3.99 USD in the median.
- The rule compares the Builder's mean cost per task, Sonnet over Opus. A
  ratio under 0.48 means Sonnet is cheaper, over 1.46 that it costs more.
- A ratio from 0.48 to 0.68 means the Builder got cheaper together with the
  two changes of retro 2 described below, and the trial cannot show the
  model's own share. The owner then keeps Sonnet on his own judgment or has
  ten tasks built on Opus with both changes.
- From 0.68 to 1.46 the trial runs for ten more Sonnet tasks. With 30 the
  limits are 0.50, 0.71 and 1.41, and a ratio still between 0.71 and 1.41
  means the trial found no difference it can show.
- The limits 0.68 and 1.46 were computed before the switch from 27 tasks,
  T-133 among them. The closed group gives 0.69 and 1.42 for 20 tasks. The
  rule keeps the limits the owner agreed to.
- The owner lowered the limit for "cheaper" from 0.68 to 0.48 on Dec 23,
  during the trial. He had seen the first five Sonnet tasks at a ratio of
  0.18 when he did so. The change makes "cheaper" harder to reach.
- Reported beside it: the members' cost per task, requests per task, times
  in build (`result.visits.build`) and minutes per task. For the two
  changes the result also gives the characters the Builder's bash commands
  print per task and its requests right after a browser call per task, for
  the Sonnet tasks built without the changes and with them.
- The owner judges in use whether Sonnet's merged work is as good. His
  word overrides the rule.
- While it runs, the Analyst and the Reviewer stay on Sonnet 5.6, the Lead
  stays on Opus 5.6, and the cap does not go live. The notes that wait
  may, because they change the Lead's turns and leave the Builder's
  sessions alone.

With 20 tasks and the limit of 0.68, a halved Builder cost showed in 91 of
100 runs, a saving of a third in 52, a saving of a fifth in 21. The trial
has five weaknesses the owner knows: 26 of the 31 Opus tasks started before
the Dec 23 fixes and 21 before the ponytail rule (E-125); the writer and
the reviewer are now the same model; the 20 tasks were not filed when the
trial was agreed; Sonnet's record as the Builder was one hour on Dec 20;
and two changes of retro 2 (E-138) lower the Builder's cost during the
trial, and no Opus task had them.

The first change is the Builder's reading rule, "Read the part you need,
not the whole file" (N-174, 12:31Z on Dec 23). The second is T-176, which
lets one browser call take several steps. It merged at 12:55Z, and the team
gets it when rig-roll next restarts itself, once no member, check or merge
works. The Lead offered to take the rule out and to hold T-176 until the
trial ends. The owner kept both and made the rule of the trial stricter.
T-170 to T-174 were built without either change. The reading rule reached
the Builder with T-176's own build, and the builds of T-175, T-177 and
T-178 began before T-176 merged.

Measured on the 31 Opus tasks, the text the Builder's bash commands print
carries 45% of its cost, and the requests right after a browser call are
42% of its requests and 21% of its cost. Retro 2 wants that text to fall
from about 370,000 to under 200,000 characters per merged task, and those
requests, the Builder's and the Reviewer's together, from 54 to under 25.
If the Builder reaches both, its cost falls to 0.70 of itself with no
change of model. The reading rule alone gives 0.79 and T-176 alone 0.88.
The limits for "cheaper" are the earlier ones times 0.70.

The stricter limit guards against one error. If the two models cost the
same and both changes reach their goals, 20 tasks fall under 0.68 in 43 of
100 runs and under 0.48 in 5. It has a price. A halved cost shows under
0.48 in 91 of 100 runs if the changes reach their goals and in 43 if they
change nothing, and a saving of a third in 53 and in 8. The upper limit
stays at 1.46, and the changes can hide a higher cost too. A Builder that
costs half more goes over 1.46 in 55 of 100 runs without the changes and in
8 with them. Scaled like the lower limit, "costs more" would begin at 1.03,
so the result says beside a ratio from 1.03 to 1.46 that Sonnet may cost
more.

The cap's build is filed when the 20th Sonnet task has merged, or after
three days. The owner decided on 2026-12-23 that the build of the notes
that wait is filed at once, while the trial runs. The only way it can
reach a Builder's cost is that the Lead hears of a clash later. The three
days count from the switch, so they end at 11:12Z on Dec 26. A trial cut
short is read with the limits for its size in the table below. Under 10
tasks it says nothing.

| Sonnet tasks | Cheaper under | Cheaper with the two changes, up to | Costs more over |
|---|---|---|---|
| 10 | 0.41 | 0.59 | 1.57 |
| 15 | 0.46 | 0.65 | 1.50 |
| 20 | 0.48 | 0.68 | 1.46 |
| 30 | 0.50 | 0.71 | 1.41 |

## 7. How each is measured

Scripts kept with the map (mission-uu2h) read the session files and the
items, as they did for section 2. The product gets no new store and no new
page for this. The mark of section 4.6 is the only addition.

The cap cannot be judged by cost per task. With 20 tasks before and 20
after, the ratio of the Builder's mean cost lies between 0.66 and 1.51
when nothing has changed, and the cap's whole upper bound for the Builder
is 18%. It is judged on what it cut and what came back, over the first 20
normal tasks that merge after it went live:

1. Results cut and characters cut, by seat and tool.
2. Fetched again: the cut results that a later call of the same session
   follows up, by printing from the saved file or from the file the cut
   call printed or read; and the characters those calls brought in.
3. The net saving in USD: the characters cut less the characters fetched
   again, priced as in the bound, less one read of the context for each
   extra request.
4. Beside it: the characters in a Builder session's first 15 results
   (222,357 before), requests per task, times in build, and cost per task.

The rule, fixed now: the cap stays if the Builder's net saving is above
zero. If it is not, the owner sets the cap to 0 and a reading rule is
designed in its place. As in the trial, his judgment of the merged work
overrides the rule.

For the notes that wait: the Lead's note turns per day and their cost (150
clash turns and 16.67 USD up to Dec 23, 10:28Z), and how many held lines
were told and how many dropped.

## 8. Builds

Two tasks for rig-roll's own team. A is filed at once, and B when section
6 allows. Neither needs the other. Both add a field in
`internal/factory/factory.go`, one to `State` and one to `Config`.

A. Notes that wait (section 5). Go only: the list in `State`, the two
   call sites, the fourth line in `leadLoop`. Tests: a clash starts no
   turn of the Lead; its next turn begins with the line; a line whose
   tasks have ended is not told; the list survives a restart.
B. The cap (section 4). The handler in the extension, with tests in
   `internal/factory/extension_test.go`, which already runs the extension
   in node against a stand-in for Pi; the setting, its row, the Lead's
   field and the variable. Tests: each case of 4.2 to 4.4, a cap of 0, and
   the mark in `details`.

## 9. Left to the builder

- The exact words of the notices and of the heading, within what 4.5 and
  5.2 say they must tell.
- How the handler knows rig-roll's own tools. The extension's own
  `registerTool` wrapper (line 66) can keep their names.
- A check in a real Pi session that the mark reaches the session file, and
  that a result Pi had already cut still names Pi's file after the second
  cut.

## 10. Calls the agent made

The owner did not decide these in his two rounds of answers. The agent
made them while writing this spec, and the owner approved all seven on
2026-12-23.

- The cap skips rig-roll's own tools, a task's papers and skills.
- A bash result keeps its head and its tail, 8,000 and 4,000 characters.
- The whole text of a cut result goes to the system's temporary folder,
  and rig-roll never deletes it there.
- The cap is a setting with a row in Settings. The owner decided only the
  number.
- The line about a cancelled rebuild still starts a turn. It has not been
  sent once so far.
- The three days count from the switch, and a trial cut short is read with
  wider limits.
- The cap stays if its net saving for the Builder is above zero.

One more call came later that day, with the stricter limit of section 6.
The owner agreed to 0.48 for 20 tasks. The agent lowered the limits for 10,
15 and 30 tasks in the same proportion, named what a ratio between the new
limit and the old one means, and added the line on a ratio from 1.03 to
1.46. These three reach hub only with his Yes to the merge that carries
them.

## For the decisions log:

- Decision: one tool result is cut at 12,000 characters for every seat, in
  rig-roll's extension. The member sees the full length and how to get
  the rest. Owner, 2026-12-23.
- Decision: a note to the Lead that asks nothing waits for the Lead's next
  real turn. The clash line and "The owner answered D-x themselves" wait;
  card results, rebuild notes, a failed fresh start and answers to the
  Lead's own questions still start a turn. Owner, 2026-12-23.
- Decision: Sonnet 5.6 is tried as the Builder on the next 20 merged
  normal tasks, against the Opus 5.6 tasks. By the Builder's mean cost per
  task, a ratio under 0.68 means cheaper and over 1.46 dearer; in between,
  ten more tasks. The owner's judgment of the merged work overrides the
  rule. Owner, 2026-12-23.
- Decision: the seats stay on the 5.6 models, and the trial runs before
  the cap is built. The cap's build is filed when the 20th Sonnet task has
  merged, or after three days. The notes that wait are built at once,
  because they change the Lead's turns and leave the Builder's sessions
  alone. Owner, 2026-12-23.
- Decision: the Lead stays on Opus 5.6 until a full day on the build with
  the Dec 23 fixes is measured. Owner, 2026-12-23.
- Decision: no MCP, plain files stay, and cache misses after idle gaps are
  left alone. Owner, 2026-12-23.
- Decision: RTK is dropped. It stays out of rig-roll and out of the Sonnet
  trial, because on top of the cap it would save 1.0% of the Builder's
  spend at most. The Pi package pi-rtk-optimizer is never loaded, because
  it keeps only the head of a long bash or grep result and tells the
  member nothing. Owner, 2026-12-23.
- Finding: on the 5.6 models a task costs 1.6 to 1.9 times as much as on
  5.5 at the same prices, because they print whole files. 30% of the
  Builder's bash results are over 12,000 characters, against 1.6%.
- Finding: 150 of the Lead's 162 note turns were the clash line (16.67
  USD), and in 113 of them the Lead called no tool.
- Finding: with 20 tasks a side, cost per task cannot show a change under
  about a third. The ratio of means lies between 0.68 and 1.46 when
  nothing differs.
- Finding: RTK 1.4.0, run on the Builder's recorded commands, saves 0.6%
  of the Builder's spend and 1.8% at most, against a bound of 18.1% for
  the cap. On top of the cap it saves 0.25%, and 1.0% at most. It returns
  a file printed with cat unchanged, has no form for sed, and leaves a
  call with a heredoc or a redirect to a file alone.

Added on Dec 23, after the Lead had recorded the entries above as E-139 to
E-151:

- Decision: the Builder's reading rule (N-174) and T-176 stay live during
  the Sonnet trial. The trial calls Sonnet cheaper only under a ratio of
  0.48, in place of the 0.68 of E-143. From 0.48 to 0.68 the Builder got
  cheaper together with the two changes, and the owner then keeps Sonnet on
  his own judgment or has ten tasks built on Opus with both changes. Owner,
  2026-12-23.
- Finding: on the 31 Opus 5.6 tasks, the text the Builder's bash commands
  print carries 45% of its cost, and 42% of its requests come right after a
  browser call, for 21% of its cost. At the goals of retro 2 the reading
  rule and T-176 take 30% off the Builder's cost with no change of model.
