package web

import "testing"

// The form goes as rig-roll takes it: SSH details or an address, a port that
// is no number as one that is refused, and the yes to a fingerprint.
func TestThePageSendsAServersSSHDetails(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "serverBody") + `
const sv = { id: '', via: 'ssh', name: 'Lab', key: '', url: 'x', host: 'lab', user: 'me', port: ' 2222 ', keyFile: '~/k', serverPort: '', accept: '' };
console.log(JSON.stringify([serverBody(sv),
  serverBody(Object.assign({}, sv, { id: 'lab', via: 'address', key: 'k' })),
  serverBody(Object.assign({}, sv, { port: '22 -oX', serverPort: '1e3', accept: 'ED25519 SHA256:a' })).ssh.port,
  serverBody(Object.assign({}, sv, { serverPort: '1e3' })).ssh.serverPort]));
`
	want := `[{"name":"Lab","key":"","ssh":{"host":"lab","user":"me","port":2222,"keyFile":"~/k","serverPort":0}},{"name":"Lab","key":"k","id":"lab","url":"x"},-1,-1]`
	if got := node(t, js); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
