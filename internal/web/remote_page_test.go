package web

import "testing"

// A server's team is "server~id" in the page: every call of it, also one with
// no team in its address, goes to that server and never to this computer.
func TestThePageSendsAServerTeamsCallsToItsServer(t *testing.T) {
	src := pageScript(t)
	js := `
const S = { view: 'factory', fid: 'lab~team', modal: null };
` + fn(t, src, "farPath") + fn(t, src, "farLocal") + `
const calls = ['/api/f/lab~team', '/api/f/lab~team/say', '/api/f/lab~team/items/T-1?x=~', '/api/f/team/say', '/api/models?refresh=1', '/api/offered/design/install', '/api/hub', '/api/servers/lab', '/api/app'];
const out = calls.map(farPath);
S.modal = 'new'; out.push(farPath('/api/models'));
S.modal = null; S.view = 'home'; out.push(farPath('/api/models'));
S.view = 'factory'; S.fid = 'team'; out.push(farPath('/api/models'));
const local = 'http:/' + '/127.0.0.1:5173/x', far = 'https:/' + '/example.com';
const links = [farLocal(local)];
S.fid = 'lab~team'; links.push(farLocal(local), farLocal('http:/' + '/localhost:3000'), farLocal(far), farLocal('http:/' + '/127.0.0.1.evil.com'));
console.log(out.join(' ') + ' | ' + links.join(' '));
`
	want := "/api/s/lab/f/team /api/s/lab/f/team/say /api/s/lab/f/team/items/T-1?x=~ /api/f/team/say " +
		"/api/s/lab/models?refresh=1 /api/s/lab/offered/design/install /api/hub /api/servers/lab /api/app " +
		"/api/models /api/models /api/models | false true true false false"
	if got := node(t, js); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A server's teams stand beside this computer's under their own ids, and a
// server that does not answer has removed none of them.
func TestThePageMergesAServersTeams(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "mergeServers") + fn(t, src, "goneFrom") + `
const server = (state, factories) => ({ id: 'lab', name: 'Lab', state, factories, waiting: factories.length ? [{ factory: 'team', factoryName: 'Team', item: 'T-1' }] : [], links: factories.length ? [{ id: 'l1', from: 'team', to: 'other' }] : [] });
const answer = (servers) => { const hub = { factories: [{ id: 'team', name: 'Team' }], waiting: [], links: [], servers }; mergeServers(hub); return hub; };
const full = answer([server('ok', [{ id: 'team', name: 'Team' }])]);
const out = [full.factories.map((f) => f.id + (f.server ? '@' + f.server.name : '')), full.waiting.map((w) => w.factory + ' ' + w.factoryName), full.links.map((l) => l.id + ' ' + l.from + '>' + l.to),
  goneFrom(full, answer([server('unreachable', [])])).map((f) => f.id),
  goneFrom(full, answer([server('ok', [])])).map((f) => f.id),
  goneFrom(full, answer(undefined)).map((f) => f.id)];
console.log(JSON.stringify(out));
`
	want := `[["team","lab~team@Lab"],["lab~team Team (Lab)"],["lab~l1 lab~team>lab~other"],[],["lab~team"],["lab~team"]]`
	if got := node(t, js); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Two computers may have a team of the same id: what was read for one, typed
// or attached to it, does not show or go to the other, also when an answer
// comes late. A server that is away leaves what is shown.
func TestThePageKeepsTheTwoComputersApart(t *testing.T) {
	src := pageScript(t)
	js := `
const location = { host: '127.0.0.1:4600' };
const S = { view: 'factory', fid: 'team', lastFid: '', boxes: {}, drafts: {}, atts: {}, models: ['laptop'], diffs: {}, scale: 1, items: {}, open: {}, m: 'lead', fac: null, app: {} };
function render() {} function loadApp() {} function loadBoard() {} function loadScale() {} function loadHub() {} function hubFactory() {} function firstShown() {}
let answers = [];
function api(method, path) { return new Promise((yes, no) => answers.push({ path, yes, no })); }
` + fn(t, src, "serverOf") + fn(t, src, "teamSwitched") + fn(t, src, "loadItem") + fn(t, src, "loadFactory") + `
(async () => {
  const out = [], tick = () => new Promise((r) => setImmediate(r));
  teamSwitched();
  S.drafts.lead = 'for the laptop'; S.models = ['laptop'];
  loadItem('T-1');                       // asked of the laptop's team
  S.fid = 'lab~team'; teamSwitched();
  out.push(S.drafts.lead || '-', S.models);
  answers.shift().yes({ id: 'T-1', title: 'laptop' }); await tick();
  out.push(Object.keys(S.items).length);
  S.drafts.lead = 'for the server';
  S.fid = 'team'; teamSwitched(); out.push(S.drafts.lead);
  S.fid = 'lab~team'; teamSwitched(); out.push(S.drafts.lead);
  loadFactory(); answers.shift().yes({ id: 'team', members: [], items: [], name: 'Far', revealLabel: 'Show in Finder', address: '127.0.0.1:9/f/team' }); await tick();
  out.push(S.fac.id, S.fac.far, S.fac.revealLabel, S.fac.address);
  loadFactory(); answers.shift().no(Object.assign(new Error('away'), { status: 502, data: { unreachable: true } })); await tick();
  out.push(S.fac.name);
  console.log(JSON.stringify(out));
})();
`
	want := `["-",null,0,"for the laptop","for the server","lab~team","lab","","127.0.0.1:4600/f/lab~team","Far"]`
	if got := node(t, js); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
