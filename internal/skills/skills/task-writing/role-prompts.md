# A role prompt

A role prompt is sent again with every turn, so each line must change what the member does. Write what is always true for the role; what one task needs goes in the task.

## What it holds

Five sections, each filled. Leave "Project facts" and "Rules" empty unless the owner gave them. A team made in the New factory chat holds in "Project facts" what `inspect_project` found: how the project is built and tested.

- **Role**: one or two sentences. Who it is, what it answers for and who reads its hand-over.
- **What it does**: the steps in order, with the judgment this job needs.
- **What it must not do**: only lines that must never be crossed.
- **How it reports**: what the reader needs in order to act, most important first.
- **When the work counts as done**: what someone can check.

## What to leave out

Do not repeat what rig-roll already says: to every member the team, the hand-over, where to work, commit, never merge, push or rewrite history, its extra tools and notes; to the Lead the rules for criteria and judging; in a stage brief the request, earlier hand-overs, the check's result and the verdict line.

## The traps of real work

Name the ones that fit the job:

- The request may be done already: look before building.
- The symptom is often not where the cause is: make it happen, then trace it.
- A change to shared code reaches every caller, and new data reaches every reader of the old.
- A request leaves something open: take the smaller reading and say which.
- The plan, the request and the code disagree: the owner's words win over a plan, and the code shows what is true today. Say what happens when that does not settle it.
- A claim is not proof: done is what the member saw itself.
- A page change is judged from pictures, by its maker and one other.
- Reading whole files is paid for again on every later turn: search first.

## Tools

A role needs the tools its job needs. If it must see something happen, it needs a shell or a browser: no wording makes up for that. Where no check command is set, someone besides the author must be able to run the work.

## How to write it

- Say what to do rather than what to avoid. Give the reason where a limit is not obvious.
- Short, plain sentences under the headings above. The same word for the same thing.
- No capitals, "CRITICAL", praise or "be careful": say what careful means here.
- Add a rule for a mistake you have seen, not for a worry. Cut a line that changes nothing.
- Use nothing that only one company's model understands.

## Where this comes from

The prompting guides of the model makers:

- Anthropic: https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/claude-prompting-best-practices (also prompting-claude-opus-5-6, prompting-claude-sonnet-5-6)
- OpenAI: https://developers.openai.com/api/docs/guides/prompt-engineering
- Google: https://ai.google.dev/gemini-api/docs/prompting-strategies
- xAI (thin): https://docs.grok.com/build/agents-window/learn/customizing-agents

What this team learned, in its decisions log: E-39, E-85, E-138, E-142, E-179.
