package web

import (
	"strings"
	"testing"
)

// The team column has no box of a working member's last steps: only the
// member rows, a member's own parts and the day's count stand in it. A
// member's chat and a task show the steps.
func TestTheTeamColumnHasNoLiveBox(t *testing.T) {
	for _, gone := range []string{"liveBox", "liveSeat", "live-box", "steps-live", "tm-box"} {
		if strings.Contains(string(page), gone) {
			t.Errorf("the page still has %s", gone)
		}
	}
	src := pageScript(t)
	js := treeJS + fn(t, src, "teamPane") + fn(t, src, "doneToday") + `
const builder = { name: 'builder', displayName: 'Builder', copies: [{ name: 'builder-1', displayName: 'Builder-1', status: 'working', task: 'T-1' }] };
const S = { m: 'lead', fac: {}, feeds: { builder: [{ k: 'tool', tool: 'bash', text: 'go test', copy: 'builder-1' }] } };
const members = () => [builder], lead = () => 'lead', itemsOf = () => [], openSettings = () => {}, curOpenId = () => 'T-1';
const seatRow = (m) => h('li', null, m.displayName), seatParts = () => h('section', { class: 'tm-parts' });
const see = (mode, mem) => { S.mode = mode; const p = teamPane(mem); return p.kids.map((k) => k.props.class).join() + (text(p).includes('go test') ? ' with steps' : ''); };
console.log([see('chat', { lead: true }), see('tasks', { lead: true }), see('tasks', builder)].join(' | '));
`
	want := "tm-who,tm-parts,tm-foot | tm-who,tm-foot | tm-who,tm-parts,tm-foot"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
