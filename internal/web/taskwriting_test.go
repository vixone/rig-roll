package web

import "testing"

// A skill rig-roll carries says "built in" on its row, in every view, and
// its switch is like any other.
func TestABuiltInSkillsRowSaysSo(t *testing.T) {
	got := node(t, skillJS(t)+`
const patchMember = (name, patch) => calls.push('PATCH ' + name + ' ' + JSON.stringify(patch));
const mem = Object.assign({}, BUILDER, { tools: [], toolsOff: [], addedSkills: [], skills: ['rigs', 'task-writing'], builtinSkills: { 'task-writing': 'Writing for agents: use when you write a task.' } });
const group = () => byId(setTools(mem), 'skills-group');
for (const view of ['names', 'desc', 'params']) {
  S.toolView = view;
  console.log(view + ' ' + all(group(), (n) => n.props.class === 'builtin-mark').map(text).join() + ' | ' + text(group()));
}
find(group(), (n) => n.props.role === 'switch' && n.props['aria-label'] === 'task-writing').props.onclick();
console.log(calls.join());
`)
	want := `names built in | Skillsrigstask-writingbuilt inAdd a skill
desc built in | SkillsrigsA skill Pi loads for this member.task-writingbuilt inWriting for agents: use when you write a task.Add a skill
params built in | SkillsrigsA skill Pi loads for this member.skill, no parameterstask-writingbuilt inWriting for agents: use when you write a task.skill, no parametersAdd a skill
PATCH builder {"toolsOff":["skill:task-writing"]}`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
