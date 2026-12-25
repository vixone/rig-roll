package factory

import "fmt"

// What a Lead is told about splitting work to go faster. rig-roll adds it,
// and not a worker.md, so that teams that exist already get it too.

const splitTasks = `## Splitting work to go faster

Before you file work, and at the start of each task, count the parts of the request that could be built at the same time in files of their own: features, packages, pages.

- With two or more, file them all at once with task_create, before you answer. At the start of a task, that is every part but one, each about this task. This task keeps that one: its criteria cover only it and say so, because its worker reads the whole request.
- Make each part complete: what to build, how to tell it works, and which real files or folders are its own. Start its text with "One part of T-n; do not split it." (filed from chat: "One part of a larger request; do not split it."), and never split a task that says so.
`

// A goal is split with goal_split and its own rules, never into tasks.
const splitGoals = `## Splitting work to go faster

Split each goal so that as much of it as possible is built at the same time: one goal_split call with as many pieces as can run at once. Never file a goal's parts with task_create.

`

// splitRules ends both; %s is what a part has to be worth.
const splitRules = `- Use needs only when a part cannot be built or tested without another part's code. Shared groundwork goes first, and only the parts built on it need it.
- Keep together what is one clear change, parts that edit the same places in the same files, a part that could not be merged alone with the project still working, and parts too small to be worth %s.

`

// The Lead's second session cannot file tasks. It is told so, also against a
// worker.md that says to split.
const splitNotHere = `## No splitting in this session

This is your second session: you cannot file or split tasks here, whatever else your instructions say. The criteria you write cover all that the task asks for, since nothing would file a part you left out.

`

// splitBlock is that text for the Lead of a team that can run several tasks
// at once, and "" for any other; the second session gets splitNotHere instead.
// The caller holds f.mu.
func (f *Factory) splitBlock(aside bool) string {
	if aside {
		return splitNotHere
	}
	if len(f.roles) < 2 || f.slots() < 2 {
		return ""
	}
	if f.def.Goals {
		return splitGoals + fmt.Sprintf(splitRules, "a worker of their own")
	}
	return splitTasks + fmt.Sprintf(splitRules, "their own plan, review and check. Something the request asks for that has files of its own is big enough, however quickly it is built; a renamed label or a one-line fix is not")
}
