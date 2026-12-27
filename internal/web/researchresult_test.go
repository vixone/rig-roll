package web

import (
	"testing"
)

// How work runs shows a research team no setting that needs a branch, a check
// or a merge; other teams see them all.
func TestHowWorkRunsOfAResearchTeamHidesWhatDoesNothing(t *testing.T) {
	src := pageScript(t)
	got := node(t, tagJS+fn(t, src, "setWork")+fn(t, src, "leadFreeCard")+`
const S = {}, SET_HELP = '', members = () => [], memberLook = () => ({}), stageForm = () => null, patchConfig = () => {};
const setPart = (title, text, ...body) => h('section', null, title, text, body);
const setRow = (o) => h('div', null, o.label, o.help), setSwitch = () => null, cfgText = () => null, cfgStep = () => null;
const sendPart = () => 'Send merged work to';
const leadAsk = [{ key: 'card.merge', say: 'Say Yes on merge cards' }, { key: 'hub.links', say: 'Links to other teams' }];
const shown = (report) => {
  const page = String(setWork({ report, stageList: [{ name: 'search', worker: 'searcher', gates: '' }], leadAsk }));
  return ['Check command', 'Small route', 'Send merged work to', 'Retro after', 'Retros', 'merge', 'failed check', 'Auto mode', 'Sessions', 'Fresh start at', 'Links to other teams'].filter((w) => page.includes(w)).join(',');
};
console.log(shown(true) + '|' + shown(false));
`)
	want := "Auto mode,Links to other teams|Check command,Small route,Send merged work to,Retro after,Retros,merge,failed check,Auto mode,Links to other teams"
	if got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

// A research team's New task says what happens, its retro note points to no
// hidden setting, and its result is text of the task's own, not a grey note.
func TestThePageSpeaksOfAResearchTeamsResult(t *testing.T) {
	src := pageScript(t)
	got := node(t, tagJS+fn(t, src, "retroRow")+`
const S = {}, retroNow = () => {};
S.fac = { report: true, retroEvery: 20 }; const research = String(retroRow());
S.fac = { retroEvery: 20 }; const code = String(retroRow());
console.log([research.includes('How work runs'), research.includes('merged'), code.includes('every 20 merged tasks; change that in Settings, How work runs.')].join('|'));
`)
	if got != "false|false|true" {
		t.Fatalf("retro note: %s", got)
	}
}
