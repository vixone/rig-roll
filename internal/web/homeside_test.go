package web

import (
	"regexp"
	"strings"
	"testing"
)

// The sidebar of All factories finds a factory, picks what the wall shows
// with the number of each, starts a factory from a template, and holds the
// phone and the servers.
func TestTheHomeSidebar(t *testing.T) {
	src := pageScript(t)
	show := regexp.MustCompile(`(?m)^const HOME_SHOW = .*$`).FindString(src)
	js := treeJS + show + "\n" + fn(t, src, "homeSide") + `
const logo = () => null, location = { host: '127.0.0.1:4600' }, phoneButton = () => h('button', null, 'Phone'), look = () => ({ color: 'c' });
let servers = [], draws = 0, made = '';
const hubServers = () => servers, render = () => draws++, openConnect = () => {}, openNewFactory = (id) => { made = id; };
const S = { homeQuery: '', homeFilter: 'all', hub: { templates: [{ id: 'starter', name: 'Starter team', blurb: 'Four roles', roles: ['lead', 'builder'] }] } };
const wall = [{ status: 'waiting' }, { status: 'working' }, { status: 'working' }, { status: 'idle' }];
const side = () => homeSide(wall);
const views = () => all(side(), (n) => n.props['aria-label'] === 'Show')[0].kids;
console.log(views().map((b) => text(b) + (b.props['aria-pressed'] === 'true' ? '*' : '')).join(', '));
views()[2].props.onclick(); console.log(S.homeFilter, draws, views().map((b) => b.props['aria-pressed']).join());
all(side(), (n) => n.props.id === 'home-find')[0].props.oninput({ target: { value: 'notes' } }); console.log(S.homeQuery, draws);
all(side(), (n) => n.props['aria-label'] === 'New factory from Starter team')[0].props.onclick(); console.log(made);
const foot = () => text(all(side(), (n) => n.props.class === 'sb-foot')[0]);
console.log(foot()); servers = [{ state: 'ok' }, { state: 'ok' }]; console.log(foot()); servers[1].state = 'down'; console.log(foot());
`
	want := strings.Join([]string{
		"All factories4*, Waiting on you1, Working2, Idle1",
		"working 1 false,false,true,false",
		"notes 2",
		"starter",
		"PhoneConnect a server",
		"PhoneServers2",
		"PhoneServers1 not reached",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// What waits on the owner in every factory stands over the wall, five lines
// and then all of them; a line opens its task, and a question is text.
func TestTheWaitingListOverTheWall(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "homeWaits") + `
const S = {}, opened = [], render = () => {}, hubLead = () => 'lead', openFactory = (f, m, i) => opened.push([f, m, i].join(' '));
const waits = [1, 2, 3, 4, 5, 6, 7].map((n) => ({ factory: 'f' + n, factoryName: 'F ' + n, item: 'T-' + n, kind: 'merge', question: '<b>Merge ' + n + '?</b>' }));
const lines = () => all(homeWaits(waits), (n) => n.props.class === 'hwait');
console.log(homeWaits([]), lines().length, text(lines()[0]));
lines()[1].props.onclick(); console.log(opened.join());
const more = all(homeWaits(waits), (n) => n.props.id === 'all-waits')[0]; console.log(text(more));
more.props.onclick(); console.log(lines().length, all(homeWaits(waits), (n) => n.props.id === 'all-waits').length);
`
	want := strings.Join([]string{
		"null 5 T-1<b>Merge 1?</b>F 1 · mergeAnswer",
		"f2 lead T-2",
		"Show all 7",
		"7 0",
	}, "\n")
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
