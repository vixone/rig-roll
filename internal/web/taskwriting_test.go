package web

import "testing"

// A skill rig-roll carries says "Built in" on its row, in every view, and
// its switch is like any other.
func TestABuiltInSkillsRowSaysSo(t *testing.T) {
	got := node(t, skillJS(t)+`
const patchMember = (name, patch) => calls.push('PATCH ' + name + ' ' + JSON.stringify(patch));
const mem = Object.assign({}, BUILDER, { tools: [], toolsOff: [], addedSkills: [], skills: ['rigs', 'task-writing'], builtinSkills: { 'task-writing': 'Writing for agents: use when you write a task.' } });
const group = () => byId(setTools(mem), 'skills-group');
for (const view of ['names', 'desc', 'params']) {
  S.toolView = view;
  console.log(view + ' ' + all(group(), (n) => String(n.props.class).split(' ').includes('skill-from')).map(text).join() + ' | ' + text(group()));
}
find(group(), (n) => n.props.role === 'switch' && n.props['aria-label'] === 'task-writing').props.onclick();
console.log(calls.join());
`)
	want := `names Found by Builder's Pi,Built in | SkillsAdd a skillA skill is a page of instructions Builder reads when a task calls for it.rigsFound by Builder's Pitask-writingBuilt in
desc Found by Builder's Pi,Built in | SkillsAdd a skillA skill is a page of instructions Builder reads when a task calls for it.rigsFound by Builder's PiA skill Pi loads for this member.task-writingBuilt inWriting for agents: use when you write a task.
params Found by Builder's Pi,Built in | SkillsAdd a skillA skill is a page of instructions Builder reads when a task calls for it.rigsFound by Builder's PiA skill Pi loads for this member.task-writingBuilt inWriting for agents: use when you write a task.
PATCH builder {"toolsOff":["skill:task-writing"]}`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
