package web

import (
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/builder"
	"rigroll/internal/gittest"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

func TestNewFactoryFromAGitAddressOnThePage(t *testing.T) {
	remotes, projects := t.TempDir(), filepath.Join(t.TempDir(), "projects")
	gittest.Bare(t, remotes, "o/app.git")
	pitest.Use(t)
	gittest.SSH(t, remotes)
	h, err := hub.New(hub.Options{Home: t.TempDir(), Projects: projects, Templates: map[string]fs.FS{"starter": os.DirFS("../../templates/starter")}, Order: []string{"starter"}})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Hub: h, Token: "secret"}
	ts := httptest.NewUnstartedServer(nil)
	s.Host = ts.Listener.Addr().String()
	ts.Config.Handler = s.Handler()
	ts.Start()
	e := &env{t: t, ts: ts, host: s.Host, hub: h, srv: s}
	t.Cleanup(func() { ts.Close(); h.Close() })
	post := func(path string, body map[string]string) (int, map[string]any) {
		t.Helper()
		resp, b := e.do("POST", path, e.origin(), body, nil)
		out := map[string]any{}
		json.Unmarshal(b, &out)
		return resp.StatusCode, out
	}

	// The window asks where the clone goes, before Launch.
	dir := filepath.Join(projects, "app")
	if _, out := post("/api/folders", map[string]string{"git": "git@host:o/app.git"}); out["state"] != "new" || out["path"] != dir {
		t.Fatalf("target: %v", out)
	}
	if _, out := post("/api/folders", map[string]string{"git": "http" + "://me:s3cret@host/app"}); out["state"] != "bad" || strings.Contains(out["error"].(string), "s3cret") {
		t.Fatalf("bad address: %v", out)
	}
	code, out := post("/api/factories", map[string]string{"name": "App", "git": "git@host:o/none.git"})
	if code != 400 || !strings.Contains(out["error"].(string), "There is no repository") {
		t.Fatalf("a wrong address: %d %v", code, out)
	}
	code, out = post("/api/factories", map[string]string{"name": "App", "git": "git@host:o/app.git", "branch": "dev"})
	if code != 200 || out["project"] != dir {
		t.Fatalf("create: %d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "dev.txt")); err != nil {
		t.Fatal(err)
	}
	if _, out := post("/api/folders", map[string]string{"git": "git@host:o/app.git"}); out["state"] != "bad" {
		t.Fatalf("taken target: %v", out)
	}

	// The builder's card launches from an address too.
	b, err := builder.New(builder.Options{Hub: h, URL: "http" + "://127.0.0.1:1", Token: "bt"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	c, err := b.Open("factory")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ProposeFactory(c.ID, builder.Proposal{Name: "Card", Template: "starter", Folder: "/nowhere/else"}); err != nil {
		t.Fatal(err)
	}
	s.Builder = b
	gittest.Bare(t, remotes, "o/card.git")
	code, out = post("/api/builder/chats/"+c.ID+"/confirm", map[string]string{"name": "Card", "folder": "", "git": "git@host:o/card.git"})
	if code != 200 {
		t.Fatalf("confirm: %d %v", code, out)
	}
	if got := h.Entries(); len(got) != 2 || got[1].Project != filepath.Join(projects, "card") {
		t.Fatalf("entries %+v", got)
	}
}

func TestThePageSendsTheSecretThatGoesWithTheAddress(t *testing.T) {
	src := pageScript(t)
	got := node(t, fn(t, src, "gitKind")+fn(t, src, "nfGit")+`
const S = { nf: { from: 'folder', git: '', branch: ' dev ', token: ' tok ', key: ' key ' } };
console.log(JSON.stringify(nfGit()));
S.nf.from = 'git';
for (const git of ['https:' + '//host/app ', 'git@host:o/app', 'ssh:' + '//git@host/app', '/srv/app']) {
  S.nf.git = git; const g = nfGit(); console.log([g.branch, g.token, g.deployKey].join(','));
}`)
	want := "null\ndev,tok,\ndev,,key\ndev,,key\ndev,,"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
