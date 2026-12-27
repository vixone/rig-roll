package web

import "testing"

// While no member works and rig-roll checks or merges, the factory's line in
// the bar and the header say so, with how long it has been. Without that the
// two are as before.
func TestThePageSaysATeamsCheck(t *testing.T) {
	src := pageScript(t)
	code := treeJS
	for _, name := range []string{"checkMin", "teamLine", "tickChecks", "busySign", "facWord", "facTitle"} {
		code += fn(t, src, name)
	}
	js := code + `
let NOW = Date.parse('2026-12-23T12:00:00Z'), drawn = 0, opened = '';
Date.now = () => NOW;
const ago = (sec) => new Date(NOW - sec * 1000).toISOString();
const SIGN = '';
const waitsIn = () => 0, homePath = (p) => p;
const render = () => drawn++, showItem = (id) => { opened = id; };
let TEAM = { id: 'a', name: 'A', project: '/p', open: 1, done: 0, status: 'working', members: [], activity: 'rig-roll is checking T-84. 1 task waits for it.', pill: 'Checking T-84', pillItem: 'T-84' };
const S = { view: 'home', fid: 'a', hub: { factories: [TEAM] }, fac: null };
const words = (n) => text(n).replace(/\s+/g, ' ').trim();
function show() {
  const sign = busySign(TEAM);
  console.log(facWord(TEAM)[0], '/', facTitle(TEAM).split('\n')[1]);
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
S.view = 'factory'; S.fac = TEAM; S.hub = null; tickChecks();
console.log('drawn', drawn);
`
	line := "rig-roll is checking T-84. 1 task waits for it."
	want := "at work / " + line + "\nno sign\ndrawn 0\n" +
		"Running for 4 min.\nMerging for 1 min.\nWaiting for 2 min.\nJust started.\nWaiting for less than a minute.\n" +
		"checking / " + line + " Running for 4 min.\n" +
		"Checking T-84 / " + line + " Running for 4 min.\n" +
		"T-84\ndrawn 1"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
