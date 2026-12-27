package web

import "testing"

// While no member works and rig-roll checks or merges, the home page's card,
// the Factories window and the top bar say so, with how long it has been.
// Without that the three are as before.
func TestThePageSaysATeamsCheck(t *testing.T) {
	src := pageScript(t)
	code := treeJS
	for _, name := range []string{"checkMin", "teamLine", "tickChecks", "busySign", "factoryCard", "cardQuiet", "viewSwitcher", "statusSign"} {
		code += fn(t, src, name)
	}
	js := code + `
let NOW = Date.parse('2026-12-23T12:00:00Z'), drawn = 0, opened = '';
Date.now = () => NOW;
const ago = (sec) => new Date(NOW - sec * 1000).toISOString();
const SIGN = '';
const statusOf = () => 'Working', homeAll = () => [TEAM], hubFactory = () => TEAM, memberLook = () => ({ color: '', tint: '', list: 'Tasks' }), homePath = (p) => p;
const render = () => drawn++, showItem = (id) => { opened = id; };
let TEAM = { id: 'a', name: 'A', project: '/p', open: 1, done: 0, status: 'working', members: [], activity: 'rig-roll is checking T-84. 1 task waits for it.', pill: 'Checking T-84', pillItem: 'T-84' };
const S = { view: 'home', switcher: false, swFid: 'a', fid: 'a', hub: { factories: [TEAM] }, fac: null };
const words = (n) => text(n).replace(/\s+/g, ' ').trim();
const by = (node, test) => all(node, test).map(words).join('|');
function show() {
  const card = factoryCard(TEAM, 0, {}), sw = viewSwitcher(), sign = busySign(TEAM);
  console.log(by(card, (n) => n.props.class === 'fstate'), '/', by(card, (n) => n.props.class === 'fact2'));
  console.log(by(sw, (n) => n.props.class === 'sb-end'), '/', by(sw, (n) => n.props.id === 'sw-busy') || '-');
  console.log(sign ? words(sign) + ' / ' + sign.props.title : 'no sign');
  return sign;
}
show(); tickChecks();
console.log('drawn', drawn);
for (const [kind, sec] of [['checking', 250], ['merging', 61], ['waiting', 120], ['checking', 30], ['waiting', 30]]) {
  TEAM.busy = { kind, since: ago(sec) };
  console.log(teamLine(TEAM).slice(TEAM.activity.length + 1));
}
TEAM.busy = { kind: 'checking', since: ago(250) };
show().props.onclick();
console.log(opened);
tickChecks(); S.view = 'factory'; S.fac = TEAM; S.hub = null; tickChecks();
console.log('drawn', drawn);
`
	line := "rig-roll is checking T-84. 1 task waits for it."
	want := "At work / " + line + "\nWorking / -\nno sign\ndrawn 0\n" +
		"Running for 4 min.\nMerging for 1 min.\nWaiting for 2 min.\nJust started.\nWaiting for less than a minute.\n" +
		"Checking T-84 / " + line + " Running for 4 min.\n" +
		"Checking T-84 / " + line + " Running for 4 min.\n" +
		"Checking T-84 / " + line + " Running for 4 min.\n" +
		"T-84\ndrawn 2"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
