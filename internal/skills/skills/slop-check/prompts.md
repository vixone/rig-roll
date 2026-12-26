# Text a model reads

Prompts, agent and skill files, and prompt strings in the code. Check that a model reads it before you judge it. Keep facts about the product and the machine, limits with their reasons, safety rules, exact steps for fragile work and rules against failures that still happen. A change of prompt text can change behaviour: report it unless you were asked to edit prompts.

## shouted-prompt
- Looks like: capitals (CRITICAL, MUST, NEVER), threats, pep talk, "you are a world-class engineer", "double-check your work" with no check named.
- Check: what does the line ask for that a calm sentence would not?
- Not junk when: one line says which role the model holds and what follows from it, or the words are a list to detect or ban.

## empty-instruction
- Looks like: what a model does anyway ("write clean code"), what nobody can check ("handle errors properly"), a linter's job written as prose, a rule the code already enforces.
- Check: would the output differ without the line?
- Not junk when: it is the project's choice against the usual default, a fact the model cannot find out, or it spares a refused or dangerous action.

## contradicting-rules
- Looks like: two rules that cannot both be followed, in one prompt or across those one agent reads; one thing under two names.
- Check: collect every rule on one topic and read them side by side.
- Not junk when: one side says it wins, or the two words mean different things. When it causes wrong behaviour it is a bug.

## bloated-context
- Looks like: much text loaded every turn that few turns need: a tour of the repository, rare procedures, one rule per past mistake, the same rule twice.
- Check: which turns need it? Could it be read only then?
- Not junk when: it must hold on every turn, the model would not know to look for it, or it warns where the code misleads. Length alone is no reason.

## Sources
- [Anthropic: prompting best practices](https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/claude-prompting-best-practices)
- [Anthropic: effective context engineering for AI agents](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents)
- [Evaluating AGENTS.md (arXiv 2602.11988)](https://arxiv.org/abs/2602.11988)
