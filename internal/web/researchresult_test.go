package web

import (
	"strings"
	"testing"
)

// How work runs shows a research team no setting that needs a branch, a check
// or a merge; other teams see them all.
func TestHowWorkRunsOfAResearchTeamHidesWhatDoesNothing(t *testing.T) {
	src := pageScript(t)
	got := node(t, tagJS+fn(t, src, "stageParts")+fn(t, src, "setWork")+fn(t, src, "leadFreeCard")+`
const S = {}, SET_HELP = '', members = () => [], memberLook = () => ({}), stageForm = () => null, patchConfig = () => {};
const setPart = (title, text, ...body) => h('section', null, title, text, body);
const setRow = (o) => h('div', null, o.label, o.help), setSwitch = () => null, cfgText = () => null, cfgStep = () => null;
const sendPart = () => 'Send merged work to';
const leadAsk = [{ key: 'card.merge', say: 'Say Yes on merge cards' }, { key: 'hub.links', say: 'Links to other teams' }];
const shown = (report) => {
  const page = String(setWork({ report, stages: ['search (searcher)'], leadAsk }));
  return ['Check command', 'Small route', 'Send merged work to', 'Retro after', 'and retros', 'merge', 'failed check', 'Auto mode', 'Fresh start at', 'Links to other teams'].filter((w) => page.includes(w)).join(',');
};
console.log(shown(true) + '|' + shown(false));
`)
	want := "Auto mode,Fresh start at,Links to other teams|Check command,Small route,Send merged work to,Retro after,and retros,merge,failed check,Auto mode,Fresh start at,Links to other teams"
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
S.fac = { report: true }; const research = String(retroRow());
S.fac = {}; const code = String(retroRow());
console.log([research.includes('How work runs'), research.includes('merged'), code.includes('every 20 merged tasks; change that in Settings, How work runs.')].join('|'));
`)
	if got != "false|false|true" {
		t.Fatalf("retro note: %s", got)
	}
	for _, want := range []string{
		"(S.fac || {}).report ? 'A task is one thing you ask the team to find out. The team searches the web, checks what it found and ends in a result, kept as a file in the project\\'s results folder.'",
		"f.report ? 'The stages every task goes through, what holds for each task, and what the Lead does without asking you.'",
		"{ class: b.result ? 'ev result' : 'ev' }",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if !strings.Contains(string(page), ".tl .result .prose{font-size:14px;color:var(--ink);margin:3px 0 8px}") {
		t.Error("a result has no style of its own")
	}
}
