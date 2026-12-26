package factory

import (
	"fmt"
	"regexp"
)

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

// splitRules ends both; the %s are what to do with what parts share, and what
// a part has to be worth.
const splitRules = `- Use needs only when a part cannot be built or tested without another part's code. %s
- Keep together what is one clear change, parts that edit the same places in the same files, a part that could not be merged alone with the project still working, and parts too small to be worth %s.

`

// The Lead's second session cannot file tasks. It is told so, also against a
// worker.md that says to split.
const splitNotHere = `## No splitting in this session

This is your second session: you cannot file or split tasks here, whatever else your instructions say. The criteria you write cover all that the task asks for, since nothing would file a part you left out.

`

// passText is the second session's whole answer to a task the Lead should
// split: rig-roll then gives the turn to the Lead's own session.
const passText = "THE LEAD TAKES THIS TURN"

var passLine = regexp.MustCompile(`(?m)^\W*` + passText + `\W*$`)

const splitPass = `If the request holds two or more parts that could be built at the same time in files of their own, also after shared groundwork, the Lead has to split it. Then do not size the task and write no criteria: your whole answer is this one line, whatever the turn says to end with:
` + passText + `
A renamed label or a one-line fix is not a part. A request that is one change, or that says not to split it, you answer as asked.

`

// splitBlock is that text for the Lead of a team that can run several tasks
// at once, and "" for any other. The second session gets splitNotHere, and
// splitPass where the Lead splits a task at its start. The caller holds f.mu.
func (f *Factory) splitBlock(aside bool) string {
	splits := len(f.roles) >= 2 && f.slotsBy(f.reachOf) >= 2
	if aside {
		if splits && !f.def.Goals { // a goal is split in a turn of its own
			return splitNotHere + splitPass
		}
		return splitNotHere
	}
	if !splits {
		return ""
	}
	if f.def.Goals {
		return splitGoals + fmt.Sprintf(splitRules, "A thing that many parts share holds them all up while it is built: handle it as the split turn says, so that few parts wait for it.", "a worker of their own")
	}
	return splitTasks + fmt.Sprintf(splitRules, "Shared groundwork goes first, and only the parts built on it need it.", "their own plan, review and check. Something the request asks for that has files of its own is big enough, however quickly it is built; a renamed label or a one-line fix is not")
}
