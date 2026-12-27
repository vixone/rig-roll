package web

import "testing"

// A tool that loads when needed is not declared to the model until then, and
// still shows on the Tools and skills page as the member's, marked.
func TestTheToolsPageMarksToolsThatLoadWhenNeeded(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "setTools") + fn(t, src, "skillsGroup") + fn(t, src, "rowCard") + fn(t, src, "toolsButton") + fn(t, src, "setSwitch") + fn(t, src, "offeredRow") + `
function memberLook() { return { color: 'c' }; } function patchMember() {}
function icon() { return ''; } const I = {}, SET_HELP = '';
const TOOLS = [];
const S = { toolView: 'names', fac: { name: 'F' } };
const tool = (name, more) => Object.assign({ name, source: 'rigroll', active: false, description: 'd', parameters: '{"properties":{}}' }, more);
const out = setTools({ name: 'lead', displayName: 'Lead', toolsOff: [], tools: [tool('wake_me', { active: true }), tool('team_seat', { later: true }), tool('never_declared')] });
console.log([/team_seat/.test(out), out.split('Loads when needed').length - 1, /never_declared/.test(out)].join('|'));
`
	if got := node(t, js); got != "true|1|false" {
		t.Fatalf("got %s", got)
	}
}
