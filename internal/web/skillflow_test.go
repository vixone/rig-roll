package web

import (
	"encoding/json"
	"net/http"
	"testing"

	"rigroll/internal/skills"
)

// After Add the new row is marked and says when the member has it; a Remove
// leaves a line with Undo where the row was.
func TestANewSkillIsMarkedAndARemoveCanBeUndone(t *testing.T) {
	got := node(t, skillJS(t)+`
const mem = Object.assign({}, BUILDER, { tools: [], toolsOff: [], skills: [], addedSkills: [] });
const tidy = { name: 'tidy', description: 'd', source: 'github.com/ann/tools/skills/tidy', licence: 'MIT', tokens: 1 };
const group = () => byId(setTools(mem), 'skills-group');
const rowOf = (name) => byId(group(), 'skill-row-' + name);
(async () => {
  openSkill(BUILDER);
  Object.assign(S.sk, { text: 'ann/tools', skill: SKILL, ticks: { reviewer: true, lead: true } });
  console.log('LABEL ' + text(byId(viewSkill(), 'sk-add')));
  await addSkill();
  mem.addedSkills = [tidy];
  console.log('NEW ' + text(all(rowOf('tidy'), (n) => n.props.class === 'skill-new')[0]) + ' | ' + text(all(rowOf('tidy'), (n) => n.props.class === 'skill-when')[0]) + ' | ' + rowOf('tidy').props.tabindex);
  find(rowOf('tidy'), (n) => n.tag === 'button' && text(n) === 'Remove').props.onclick();
  await new Promise(setImmediate);
  console.log('SENT ' + calls[calls.length - 1] + ' ' + S.focusNext);
  mem.addedSkills = [];
  const gone = () => all(group(), (n) => n.props.class === 'skill-gone');
  console.log('GONE ' + gone().map(text).join());
  byId(group(), 'skill-undo-tidy').props.onclick();
  await new Promise(setImmediate);
  console.log('UNDO ' + calls[calls.length - 1] + ' ' + S.revealNext + ' ' + toasts.length);
  mem.addedSkills = [tidy];
  console.log('BACK ' + gone().length + ' ' + all(group(), (n) => n.props.class === 'skill-new').length);
})();
`)
	want := `LABEL Add to 3 members
NEW New | Builder, Reviewer and Lead have it from their next start; a copy at work finishes without it. | -1
SENT DELETE /api/f/f/members/builder/skills/tidy skill-undo-tidy
GONE tidy is removed from Builder. It goes at its next start.Undo
UNDO POST /api/f/f/members/builder/skills/tidy/undo skill-row-tidy 0
BACK 0 0`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The window: one line, a SKILL.md one step away, and a list of several that
// says what each does, narrows when long and offers only a pick.
func TestTheSkillWindowsSteps(t *testing.T) {
	got := node(t, skillJS(t)+`
(async () => {
  openSkill(BUILDER);
  const field = () => byId(viewSkill(), 'sk-text');
  console.log('OPEN ' + field().tag + ' ' + field().props.type + ' | ' + text(byId(viewSkill(), 'sk-mode')));
  let stopped = 0;
  const paste = (t) => field().props.onpaste({ clipboardData: { getData: () => t }, preventDefault: () => { stopped++; }, target: {} });
  paste('ann/tools\n');
  paste('npx skills add ann/tools \\\n  --skill tidy');
  console.log('COMMAND ' + stopped + ' ' + field().tag + ' ' + S.sk.text.replace(/ +/g, ' '));
  paste('---\nname: tidy\n---\n\nText');
  console.log('PASTED ' + field().tag + ' ' + JSON.stringify(S.sk.text) + ' | ' + text(byId(viewSkill(), 'sk-mode')));
  byId(viewSkill(), 'sk-mode').props.onclick();
  console.log('BACK ' + field().tag + ' ' + JSON.stringify(S.sk.text));
  field().props.oninput({ target: { value: 'ann/tools' } });
  const choices = 'abcdefgh'.split('').map((n) => ({ name: n, path: 'skills/' + n, description: n === 'c' ? 'Draws charts.' : 'Does ' + n + '.' }));
  answer = async () => ({ repo: 'ann/tools', choices });
  await lookSkill();
  const picks = () => all(viewSkill(), (n) => /sk-pick/.test(n.props.class || ''));
  const buttons = () => ['sk-look', 'sk-add', 'sk-mode', 'sk-back', 'sk-cancel'].filter((id) => byId(viewSkill(), id)).join();
  console.log('LIST ' + picks().length + ' ' + text(picks()[2]) + ' ' + S.focusNext + ' | ' + buttons());
  byId(viewSkill(), 'sk-filter').props.oninput({ target: { value: 'CHART' } });
  console.log('NARROW ' + picks().map((p) => p.props.id).join());
  byId(viewSkill(), 'sk-filter').props.oninput({ target: { value: 'zz' } });
  console.log('NONE ' + picks().length + ' ' + /No skill matches\./.test(text(viewSkill())));
  S.sk.filter = '';
  answer = async () => { throw new Error('no'); };
  await picks()[2].props.onclick();
  console.log('FAILED ' + S.focusNext + ' ' + text(byId(viewSkill(), 'sk-error')));
  answer = async () => ({ skill: SKILL, source: 'x' });
  await picks()[3].props.onclick();
  byId(viewSkill(), 'sk-back').props.onclick();
  console.log('PICKED ' + S.focusNext);
  byId(viewSkill(), 'sk-back').props.onclick();
  console.log('FIELD ' + S.focusNext + ' ' + field().props.value + ' ' + buttons());
})();
`)
	want := `OPEN input text | Paste a SKILL.md's text instead
COMMAND 1 input npx skills add ann/tools --skill tidy
PASTED textarea "---\nname: tidy\n---\n\nText" | Paste an address instead
BACK input ""
LIST 8 cDraws charts. sk-filter | sk-back,sk-cancel
NARROW sk-pick-2
NONE 0 true
FAILED sk-pick-2 no
PICKED sk-pick-3
FIELD sk-text ann/tools sk-look,sk-mode,sk-cancel`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Undo over the page's own address, and only from it.
func TestUndoPutsARemovedSkillBack(t *testing.T) {
	skillSource(t, "tidy")
	e := start(t)
	id := e.create("Skills")
	f := e.hub.Factory(id)
	_, out := e.look(id, map[string]any{"from": "npx skills add https://github.com/ann/tools --skill tidy", "member": "builder"})
	if out.Skill == nil {
		t.Fatalf("the command: %+v", out)
	}
	body := map[string]any{"from": "npx skills add ann/tools --skill tidy", "path": out.Skill.Path, "commit": out.Skill.Commit, "hash": out.Skill.Hash, "members": []string{"builder"}}
	if resp, b := e.do("POST", "/api/f/"+id+"/skills", e.origin(), body, nil); resp.StatusCode != 200 {
		t.Fatalf("add: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("DELETE", "/api/f/"+id+"/members/builder/skills/tidy", e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("remove: %d %s", resp.StatusCode, b)
	}
	undo := "/api/f/" + id + "/members/builder/skills/tidy/undo"
	if resp, b := e.do("POST", undo, "http://evil.example", nil, nil); resp.StatusCode != http.StatusForbidden || added(f, "builder") != "" {
		t.Fatalf("another page put a skill back: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("POST", undo, e.origin(), nil, nil); resp.StatusCode != 200 || added(f, "builder") != "tidy" {
		t.Fatalf("undo: %d %s %q", resp.StatusCode, b, added(f, "builder"))
	}
	resp, b := e.do("POST", undo, e.origin(), nil, nil)
	var said struct{ Error string }
	json.Unmarshal(b, &said)
	if resp.StatusCode != http.StatusBadRequest || said.Error != "There is nothing to undo: rig-roll keeps a removed skill only until it stops. Add tidy again." {
		t.Fatalf("a second undo: %d %s", resp.StatusCode, b)
	}
	// Several say what they do.
	skillSource(t, "tidy", "loud")
	if _, out := e.look(id, map[string]any{"from": "ann/tools", "member": "reviewer"}); len(out.Choices) != 2 || out.Choices[0] != (skills.Choice{Name: "loud", Path: "skills/loud", Description: "Keep it <b>small</b>."}) {
		t.Fatalf("choices: %+v", out.Choices)
	}
}
