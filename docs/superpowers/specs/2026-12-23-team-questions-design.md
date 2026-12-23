# Linked teams: asking and answering (T-191)

Date: Dec 23. Status: **waiting for the owner's approval.** Nothing here is
built. It adds to section 8.3 of the hub design and builds on T-189 (a Lead
can end linked work that needs nothing) and T-190 (the other team's folder is
read only).

## 1. Why

A link passes finished work on, one way. In the trial with two teams (Shop API
and Shop docs, a link each way, finding E-159):

- The API team was told to ask the docs team a question. It had no way to. Its
  Builder asked the owner to do it, a Yes came back, and the Lead reported
  "their answer is YES". The docs team was never asked.
- The API team changed its 404 answer because of work from the docs team. The
  docs team was not told, because work is never sent back to where it came
  from. Its page is now wrong.

## 2. Asking: the tool

`team_ask`, for the Lead only:

| Field | Meaning |
|---|---|
| `team` | A team this one has a link **to**. A wrong name is refused, with the list of teams it can ask. |
| `question` or `request` | Which of the two it is. |
| `text` | What is asked, in the Lead's words. The other team gets exactly this. |
| `about` | The task the answer comes back to. Needed: an answer has to land somewhere. From a chat with no task, the Lead files one first. |
| `card` | Optional: a member's open question on that task, passed on (below). |

- A **question** wants words back and changes nothing over there.
- A **request** wants work done over there, and a report back.

The call returns at once ("Asked. The answer comes with a later turn"). No
turn ever waits inside a call, so two Leads asking each other cannot lock up.
Only Leads talk across teams, only along a link's arrow, and asking never
makes a link. The link's prompt goes with the question or request, as it does
with finished work.

**A member's question.** A Builder that needs another team asks with
`ask_owner` as today. The Lead can pass that card on with `card`. The card
stays open and says who it is with. The answer fills it and starts the
Builder's next turn, as answers do today (T-136). The owner can still answer
it himself first; then it is the owner's answer. A team's answer that comes
after that is added to the task as a note.

## 3. Waiting

The asking task waits much as a stage waits for a question today (T-136):

- A turn of the run that asked (the Lead's first look, a stage, the report)
  does not count. No member starts and nothing moves on. When the answer
  comes, that turn runs again with the answer in it.
- No next step and no merge card while an answer is open.
- An ask from a chat turn changes no step; the answer comes to the Lead as a
  message about the task.
- The task stays In progress. Its line says who it waits for and why it takes
  long, if it does: "Waiting for Shop docs (their T-7): their Lead is
  answering", "… their Lead is busy", "… they reached today's spend limit",
  "… waiting for their owner".
- The task carries a line with their task's number.
- For a question, a copy that already holds the task keeps it (a question is
  quick). For a request it lets go, so it can work on something else; a
  waiting task does not count against the tasks the team works on at once.
  When the reply comes, the task joins the line again.

## 4. The answer

**A question** opens a task on their board, "Question from Shop API T-12: …".
It needs no member, so it does not wait in their line: it goes to their
Lead's queue. It is one Lead turn with no branch, no Builder and no merge
card. It ends with one of two lines:

    ANSWER: <the answer, and what was checked>
    CANNOT ANSWER: <why>

(Not "NO:", which would read as the answer to a yes-or-no question.) A turn
that ends with neither is asked once more. The asking team's folder is read
only there, as for any linked work (T-190). A link's Into setting does not
apply: nothing waits in their line, so a question is answered over a Backlog
link too.

**The question turn can only read.** Its text comes from another team, so
rig-roll enforces this; it is not left to the Lead.

- Allowed: `read`, `grep`, `find`, `ls`, `log_search`, `team_read`,
  `task_list`, `note_list`, `note_search`.
- Every other tool is refused: the shell, editing, the web and browser,
  messages, filing or changing tasks, answering cards, settings, links, notes
  to keep, `team_ask` and `ask_owner`. The hook T-190 adds does the refusing,
  widened to every tool for this one turn.
- Nothing is steered into the turn. The owner's messages wait for its end.
- It can still read any file the Lead can read, and the asking team sees what
  the answer quotes.

If only the owner can say, the Lead answers CANNOT ANSWER and says so, and the
asking Lead takes it to the owner. So a team's answer is never an owner's Yes
passed off as the team's.

**A request** opens a normal linked task, with their gates, their check and
their merge card. When it ends, rig-roll sends their report back:

| Their task | What comes back |
|---|---|
| Merged, or done with no commits | Their report: the answer. |
| "Nothing to do" (T-189) | No, with their reason. |
| Merge card answered No, or closed by their owner | No, with that fact. |

A request over a link set to put work in the Backlog is refused at once: no
answer would come.

The reply is data on the asking task, never a new task.

## 5. When the owner is asked first

The link's **Ask me first** switch, as for finished work:

- **On:** a card on the asking task shows the exact text: "Ask Shop docs
  this?" (or "Send Shop docs this request?"). Yes sends it. No keeps it here,
  and the Lead is told it was not sent. Your own words go along as a note.
  Who may answer this card stays as for link cards today: the owner, unless
  he lets the Lead answer them.
- **Off:** it goes at once, with a line in the task and the team's activity.

The answer comes back without a card: it changes nothing by itself, and what
the Lead builds from it still passes the usual merge card.

## 6. How an answer is marked as the other team's

- Only rig-roll can record a team's answer, and only from the other Lead's own
  turn (a question) or report (a request). No tool writes one.
- `card_answer`, `team_card` and auto mode refuse to answer a card that is
  with a team. Only the owner can, and it shows as his.
- To the member it reads "Shop docs' Lead answered your question", never "The
  owner" or "The Lead".
- rig-roll adds its own line to the report and the merge card, for each team
  asked: **answered** (with their task's number), **no answer** (with why) or
  **not sent**.
- When the task or the report names a linked team that was never asked,
  rig-roll adds "Shop docs was not asked in this task."

A Lead can still write a wrong sentence in its report. rig-roll's line, which
it cannot write, stands next to it and says what really happened. The Lead's
and members' instructions say: a question for a linked team goes to the Lead
and `team_ask`, and no team's answer is reported that did not come from it.

## 7. When it does not go well

| What happens | What rig-roll does |
|---|---|
| Their team is not running | Starts it once, as for finished work. If it cannot: refused at once, with the reason. |
| Their Lead or line is busy | Waits, and says so on the task. |
| They are over their daily limit | Waits, and says so. |
| They say they cannot answer, or do not do the request | The Lead gets the reason and decides. A passed card goes back to who held it, with the reason. |
| No clear answer after the second try | As above, with their last words. |
| Their owner stops their question task | No answer, with that fact. |
| Silent for 1 hour (question) or 24 hours (request) | A card: "Shop docs has not answered. Keep waiting?" Yes waits as long again. No stops waiting. In auto mode the Lead may answer it. |
| The link is removed | Stops waiting, and says so. |
| The asking task is closed or stopped for good | Their question task is closed. Their request task goes on (it is their work now), with a line that nobody waits. |
| Their answer comes after we stopped waiting | Added to the task as a note, if it is still open. |
| rig-roll restarts | What was asked is saved on both sides; the wait goes on. An answer for a team that is not up is delivered when it starts. |

## 8. Work that comes back, and why it cannot loop

**The rule to add.** When work that came over a link ends merged (in a team
without git: done, and not "nothing to do"), and there is a link back to the
team that sent it, that team gets it once, as a **follow-up**, with that
link's prompt, its Ask me first switch and its Into setting (over a link set
to Backlog it is kept there and starts nothing). Only the direct sender; no
link back means nothing is sent.

**What a follow-up carries.** The chain of the task it comes from, plus that
team. Shop docs passes work to Shop API (chain: docs); the follow-up back
carries docs, API. Its finished work goes along the team's other links like
any finished work, except to a team in its chain, and never as a follow-up.

**The rule that stops a loop: a reply is never replied to.**

- A follow-up never gets a follow-up. An answer to a question or a request is
  not work, and never gets one either. A request task sends its report back
  once and no follow-up besides; the team's other links pass its work on as
  usual. A question task passes nothing on.
- The rule of today stays: finished work is never passed to a team it has
  already been through (the chain).
- A request never goes to a team already in the chain. A question may: its
  turn only reads.
- A task the Lead files keeps the chain. This covers a task filed during a
  turn about linked, request or follow-up work, or naming such a task in
  `about`. It may send a follow-up only if the first task may. It never sends
  a report back; only the request task does. (Today such a task starts with no
  chain, so plain links can already send it back to where the work came from.)
- A task and the tasks filed from it can ask or request at most 3 times
  together.

So work cannot go round between teams: each time it is passed on it reaches a
team new to the chain, and a task brings at most one follow-up back. How many
tasks a Lead files in its own team stays its own matter, as today, and the
daily limit caps the money.

Known limit: a task filed from a chat about no task has no chain, and linked
work written into a task that already exists does not change that task's
chain.

A follow-up that needs nothing costs one Lead turn and ends there (T-189).

## 9. The two cases from the trial

### The rate-limits question

Link: Shop API → Shop docs, Ask me first on.

1. The owner files in Shop API: "Ask Shop docs whether API.md should also
   describe rate limits, and tell me their answer."
2. The API Lead's first turn calls `team_ask` with the question. No Builder
   starts.
3. The owner gets a card with the exact question, and says Yes.
4. Shop docs gets "Question from Shop API T-12". Their Lead reads what it
   needs and ends with `ANSWER: …`. Their task is done.
5. rig-roll records the answer on T-12 and gives the API Lead its first turn
   again, with the answer.
6. The Lead has nothing to build and says what they answered. T-12 ends with
   no member, branch or merge card (T-189's way of ending, which this opens
   to a task that has a team's answer), and passes nothing on. The report
   carries rig-roll's line
   "Asked Shop docs (their T-7): answered."

Had the owner said No at step 3, the task would say "Shop docs: not sent" and
could not show an answer from them.

### The changed 404 answer

Links: Shop docs → Shop API and Shop API → Shop docs.

1. A docs task is merged. The docs → API link passes it on: API task T-20.
2. The API team changes its 404 answer and merges T-20.
3. Today: "Not sent to Shop docs: the work came from there." With this design:
   T-20 came straight from Shop docs, ended merged, and there is a link back,
   so Shop docs gets a follow-up (after the owner's Yes, if that link asks).
4. Shop docs fixes its page and merges.
5. Nothing is sent to Shop API: it is already in the chain, and a follow-up
   never gets a follow-up. It stops here.

If the page needed no change, step 4 is one Lead turn ("nothing to do"), and
Shop API's task says so.

## 10. What it costs

Estimates, not measured.

| | Turns | Tokens | Money |
|---|---|---|---|
| Question | about 3 Lead turns: the one that asks, theirs, and the first one run again (the last two are new) | 0.2 to 1 million, mostly read from cache | about 0.15 to 0.40 USD on Opus, under 0.10 on Haiku |
| Request | a normal task over there, and one turn run again here | as a task | about 5.72 USD per merged task |
| Follow-up with nothing to do | 1 Lead turn | under 0.3 million | about 0.05 to 0.20 USD on Opus |
| The tool itself | none | about 250 tokens on every Lead request | very little |

Basis:

- The tool's 250 tokens: about 1,000 characters of name, description and five
  fields, at about 4 characters a token. `ask_owner` and `task_create` are
  about 800 and 1,200 characters today.
- A merged task costs 5.72 USD on this team, 2.19 of it the Lead (E-126).
- A short Lead turn with no tool call cost 0.05 USD (E-141). A turn that
  reads files costs more, hence the range.
- The whole trial on Haiku, five tasks passed on, cost 0.92 USD (E-159).
- 150,000 tokens read from cache cost 0.03 USD on Opus (token-cost design,
  section 4.8).

Note: with a link each way, **every** merged handover now causes a follow-up,
also when the sender has nothing to change. That is the price of not relying
on a Lead to remember to tell them.

## 11. Choices left to you

| # | Choice | Recommended | Other way |
|---|---|---|---|
| 1 | Who can a Lead ask? | Teams along the arrow. The arrow then means "may send to". | Either way over one link. |
| 2 | Follow-up | Sent by itself when merged. | The other Lead decides whether to tell them: cheaper, can be forgotten. |
| 3 | The answer coming back | No card. | A card before the answer is used. |
| 4 | A question on their board | A task you can see. | A hidden turn: less on the board, nothing to read later. |
| 5 | Limits | 1 hour, 24 hours, 3 per task. | No limits, or your own numbers. |

## 12. Build, in parts

Each can be one task, after T-189 and T-190 are merged. Part 1 goes first; 2
to 4 change the same hand-over code (`internal/hub/handover.go`), so run them
one after another.

1. **Question and answer:** `team_ask` (question), its row in the Lead's
   actions table, the Ask me first card, the wait, the read-only question turn,
   ending a task that only asked, and the marking of section 6. The saved files
   change, so the file format goes up.
2. **When it does not go well:** section 7 and passing a member's card.
3. **Requests:** `team_ask` (request), the reply, releasing the copy, the
   chain rule (filed tasks too) and the cap.
4. **Follow-up:** section 8.

Each part updates section 8.3 and the README for what it builds.

## 13. What changes in section 8.3 when built

- "It is one-way" holds for finished work and links; answers, reports and one
  follow-up travel back.
- "A handover … is not delivered to a factory already in that chain" gains the
  follow-up to the direct sender, and tasks filed from linked work keep the
  chain.
- New: `team_ask`, question tasks, the replies and the rules of sections 5 to
  8. A link itself stores nothing new.
- T-189: its "nothing to do" also ends a request (as No) and a follow-up; a
  request's reply has to be sent before it stops the links.
- T-190: the other team's folder is read only for questions, requests and
  follow-ups too. Its hook before a tool call also holds the question turn to
  reading.

## 14. Calls the agent made

- Only Leads talk across teams; a question opens no link.
- "CANNOT ANSWER:" instead of "NO:".
- The question turn only reads, so it cannot ask the owner either.
- A task the Lead files keeps the chain, and shares the cap of 3.
- A request over a Backlog link is refused, not moved to Waiting against the
  link's setting.
- The "was not asked" line, against the trial's failure.

Not checked: the costs are not measured, and nothing was tried against a
running team.
