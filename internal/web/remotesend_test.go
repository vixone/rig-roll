package web

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"rigroll/internal/gittest"
)

// joinLab connects a laptop's rig-roll to the keyed server, behind a tunnel,
// as "Lab".
func joinLab(t *testing.T, server *env) (laptop *env, tun *farTunnel, key string) {
	t.Helper()
	key = keyed(t, server)
	laptop = rig(t, filepath.Join(t.TempDir(), "laptop-projects"))
	laptop.srv.KeyDir, laptop.srv.RemoteRetry = t.TempDir(), 50*time.Millisecond
	tun = tunnelTo(t, server.ts.URL)
	t.Cleanup(func() { hangUp(laptop.srv) })
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	return
}

func TestATeamMadeOnAServerSendsItsMergedWork(t *testing.T) {
	const token = "s3cret-token"
	remotes, projects := t.TempDir(), filepath.Join(t.TempDir(), "projects")
	gittest.Bare(t, remotes, "o/app.git")
	server := rig(t, projects)
	address := gittest.HTTPS(t, remotes, token) + "/o/app.git"
	laptop, _, _ := joinLab(t, server)

	// The server says it can send, so the page does not take it for an older one.
	_, b := laptop.do("POST", "/api/s/lab/folders", laptop.origin(), map[string]any{"git": address}, nil)
	var folders struct{ Send bool }
	if json.Unmarshal(b, &folders); !folders.Send {
		t.Fatalf("folders %s", b)
	}
	resp, b := laptop.do("POST", "/api/s/lab/factories", laptop.origin(), map[string]string{
		"name": "Git", "git": address, "template": "starter", "token": token, "sendTo": "team-work"}, nil)
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, string(b))
	}
	if got := server.srv.Hub.Factory("git").SendTo(); got.Branch != "team-work" || got.Cannot != "" {
		t.Errorf("on the server %+v", got)
	}
	resp, b = laptop.do(http.MethodGet, "/api/s/lab/f/git/send", "", nil, nil)
	var got struct{ Branch string }
	if json.Unmarshal(b, &got); resp.StatusCode != 200 || got.Branch != "team-work" {
		t.Error("from the laptop", resp.StatusCode, string(b))
	}
}

func TestThePageDoesNotLetAnOlderServerDropSendMergedWorkTo(t *testing.T) {
	js := nfJS(t, "nfPath", "nfError", "gitKind", "nfGit", "nfForgetGit", "nfClear", "nfProvider", "nfNoSend", "launch", "bdConfirm") + `
(async () => {
  const out = [];
  const nf = S.nf;
  let folders = { state: 'new' }; // an older rig-roll says nothing of sending
  answer = (method, path) => path.endsWith('/folders') ? folders : path.endsWith('/factories') ? { id: 'n' } : { result: 'c' };
  const typed = (where) => Object.assign(nf, { where, whereName: where && 'Lab', from: 'git', git: 'https://x.example/a.git', sendTo: 'team-work', name: 'N', error: '' });
  typed('lab'); await launch(); out.push(calls.splice(0), nf.error, nf.busy, nf.sendTo);
  typed('lab'); S.bd = { kind: 'factory', chat: { id: '1' }, name: 'C', where: 'lab' }; await bdConfirm(); out.push(calls.splice(0), S.bd.error, S.bd.busy, nf.busy);
  folders = { state: 'new', send: true };
  typed('lab'); await launch(); out.push(calls.splice(0));
  // Off, or on this computer: nothing to ask.
  typed('lab'); nf.sendTo = ' '; await launch(); out.push(calls.splice(0));
  typed(''); await launch(); out.push(calls.splice(0));
  console.log(JSON.stringify(out));
})();
`
	const older = `"Lab runs an older rig-roll that cannot send merged work to the git address. Update rig-roll on Lab, or leave \"Send merged work to\" empty."`
	want := `[["POST /api/s/lab/folders"],` + older + `,false,"team-work",` +
		`["POST /api/s/lab/folders"],` + older + `,false,false,` +
		`["POST /api/s/lab/folders","POST /api/s/lab/factories"],` +
		`["POST /api/s/lab/factories"],["POST /api/factories"]]`
	if got := node(t, js); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
