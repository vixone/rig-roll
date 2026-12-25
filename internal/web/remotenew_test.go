package web

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/builder"
	"rigroll/internal/gittest"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

// rig runs a rig-roll with a projects folder and a builder.
func rig(t *testing.T, projects string) *env {
	t.Helper()
	pitest.Use(t)
	h, err := hub.New(hub.Options{Home: t.TempDir(), Projects: projects, Templates: map[string]fs.FS{"starter": os.DirFS("../../templates/starter")}, Order: []string{"starter"}})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Hub: h, Token: "secret"}
	ts := httptest.NewUnstartedServer(nil)
	s.Host = ts.Listener.Addr().String()
	ts.Config.Handler = s.Handler()
	ts.Start()
	b, err := builder.New(builder.Options{Hub: h, URL: ts.URL, Token: "bt"})
	if err != nil {
		t.Fatal(err)
	}
	s.Builder, s.BuilderToken = b, "bt"
	t.Cleanup(func() { ts.Close(); b.Close(); h.Close() })
	return &env{t: t, ts: ts, host: s.Host, hub: h, srv: s}
}

// syncBuffer collects the log of both rig-rolls.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestATeamIsMadeOnAServerAndRemovedThere(t *testing.T) {
	const token = "s3cret-token"
	remotes, projects := t.TempDir(), filepath.Join(t.TempDir(), "projects")
	for _, name := range []string{"o/app.git", "o/card.git"} {
		gittest.Bare(t, remotes, name)
	}
	server := rig(t, projects)
	git := gittest.HTTPS(t, remotes, token)
	logged := &syncBuffer{}
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	key := keyed(t, server)
	laptop := rig(t, filepath.Join(t.TempDir(), "laptop-projects"))
	laptop.srv.KeyDir, laptop.srv.RemoteRetry = t.TempDir(), 50*time.Millisecond
	tun := tunnelTo(t, server.ts.URL)
	t.Cleanup(func() { hangUp(laptop.srv) })
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}

	// call is what the laptop's page does, and no answer holds the token.
	call := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		origin := ""
		if method != http.MethodGet {
			origin = laptop.origin()
		}
		resp, b := laptop.do(method, path, origin, body, nil)
		if bytes.Contains(b, []byte(token)) || bytes.Contains(b, []byte(key)) {
			t.Error(path, "answers with a secret:", string(b))
		}
		out := map[string]any{}
		json.Unmarshal(b, &out)
		return resp.StatusCode, out
	}
	// theirs are the ids of the teams the laptop's hub shows for the server.
	theirs := func() (ids []string) {
		t.Helper()
		h, body := laptop.hubView(key)
		if strings.Contains(body, token) {
			t.Error("the token is in /api/hub")
		}
		for _, raw := range h.Servers[0].Factories {
			var f struct{ ID string }
			json.Unmarshal(raw, &f)
			ids = append(ids, f.ID)
		}
		return ids
	}

	if h, _ := laptop.hubView(key); len(h.Servers[0].Templates) != 1 || !strings.Contains(string(h.Servers[0].Templates[0]), `"starter"`) {
		t.Fatalf("templates %s", h.Servers[0].Templates)
	}
	if code, out := call("GET", "/api/s/lab/setup", nil); code != 200 || out["projects"] != projects {
		t.Fatal("setup", code, out)
	}

	// From a folder: the card is there at once, and the page opens.
	folder := server.project()
	if code, out := call("POST", "/api/s/lab/folders", map[string]any{"path": folder}); code != 200 || out["state"] != "exists" {
		t.Fatal("folders", code, out)
	}
	if code, out := call("POST", "/api/s/lab/factories/preview", map[string]string{"template": "starter", "project": folder}); code != 200 || out["seats"] == nil {
		t.Fatal("preview", code, out)
	}
	code, out := call("POST", "/api/s/lab/factories", map[string]string{"name": "Folder", "project": folder, "template": "starter"})
	if code != 200 || !slices.Contains(theirs(), "folder") {
		t.Fatal("folder", code, out, theirs())
	}
	if code, out := call("GET", "/api/s/lab/f/folder", nil); code != 200 {
		t.Fatal("page", code, out)
	}

	// From a git address, and what the server says without access.
	if code, out := call("POST", "/api/s/lab/folders", map[string]any{"git": git + "/o/app.git"}); code != 200 || out["path"] != filepath.Join(projects, "app") {
		t.Fatal("target", code, out)
	}
	code, out = call("POST", "/api/s/lab/factories", map[string]string{"name": "Git", "git": git + "/o/app.git", "template": "starter", "token": "wrong-one"})
	if said, _ := out["error"].(string); code != 400 || !strings.Contains(said, "No access to") || strings.Contains(said, "wrong-one") {
		t.Fatal("refused token", code, out)
	}
	code, out = call("POST", "/api/s/lab/factories", map[string]string{"name": "Git", "git": git + "/o/app.git", "template": "starter", "token": token})
	if code != 200 || out["project"] != filepath.Join(projects, "app") || !slices.Contains(theirs(), "git") {
		t.Fatal("git", code, out, theirs())
	}

	// Through the chat.
	code, out = call("POST", "/api/s/lab/builder/chats", map[string]string{"kind": "factory"})
	chat, _ := out["id"].(string)
	if code != 200 || chat == "" {
		t.Fatal("chat", code, out)
	}
	if code, out := call("POST", "/api/s/lab/builder/chats/"+chat+"/say", map[string]string{"text": "a team", "folder": ""}); code != 200 {
		t.Fatal("say", code, out)
	}
	for i := 0; ; i++ {
		code, out := call("GET", "/api/s/lab/builder/chats/"+chat, nil)
		if code == 200 && out["thinking"] == false {
			break
		}
		if i > 1000 {
			t.Fatal("the builder never answered", code, out)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := server.srv.Builder.ProposeFactory(chat, builder.Proposal{Name: "Card", Template: "starter", Folder: "/nowhere"}); err != nil {
		t.Fatal(err)
	}
	code, out = call("POST", "/api/s/lab/builder/chats/"+chat+"/confirm", map[string]string{"name": "Card", "folder": "", "git": git + "/o/card.git", "token": token})
	if code != 200 || out["result"] != "card" || !slices.Contains(theirs(), "card") {
		t.Fatal("confirm", code, out, theirs())
	}

	// The server has them, the laptop nothing: no folder, team, chat or key.
	if got := server.hub.Entries(); len(got) != 3 {
		t.Fatalf("server %+v", got)
	}
	if got := laptop.hub.Entries(); len(got) != 0 {
		t.Fatalf("laptop %+v", got)
	}
	if _, ok := laptop.srv.Builder.Get(chat); ok {
		t.Error("the laptop's builder has the chat")
	}
	for _, p := range []string{filepath.Join(laptop.hub.Home(), "keys"), filepath.Join(filepath.Dir(projects), "laptop-projects")} {
		if _, err := os.Lstat(p); err == nil {
			t.Error("made on the laptop:", p)
		}
	}
	for _, dir := range []string{laptop.hub.Home(), laptop.srv.KeyDir} {
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if b, _ := os.ReadFile(p); bytes.Contains(b, []byte(token)) {
					t.Error("the token is in", p)
				}
			}
			return nil
		})
	}
	if strings.Contains(logged.String(), token) {
		t.Error("the token was logged")
	}
	for _, call := range []string{"GET /api/setup", "POST /api/folders", "POST /api/factories", "POST /api/builder/chats", "GET /api/builder/chats/" + chat, "POST /api/builder/chats/" + chat + "/say", "POST /api/builder/chats/" + chat + "/confirm"} {
		if !tun.got(call) {
			t.Error(call, "did not reach the server")
		}
	}

	// Removed from the laptop, with and without the files.
	if code, out := call("DELETE", "/api/s/lab/f/folder", nil); code != 200 || out["deleted"] != false {
		t.Fatal("remove", code, out)
	}
	if code, out := call("DELETE", "/api/s/lab/f/git?files=delete", nil); code != 200 || out["deleted"] != true {
		t.Fatal("delete", code, out)
	}
	if got := theirs(); len(got) != 1 || got[0] != "card" {
		t.Fatal("left", got)
	}
	if _, err := os.Stat(filepath.Join(folder, ".rig-roll", "factory", "factory.yaml")); err != nil {
		t.Error("the files that were to stay:", err)
	}
	if _, err := os.Stat(filepath.Join(projects, "app", ".rig-roll", "factory", "factory.yaml")); err == nil {
		t.Error("the files were not deleted")
	}
}

// The calls passed on are a short named list.
func TestOnlyTheNamedCallsForMakingATeamArePassedOn(t *testing.T) {
	for _, c := range []string{"GET setup", "POST folders", "POST factories", "POST builder/chats", "GET builder/chats/x", "POST builder/chats/x/say", "POST builder/chats/x/confirm"} {
		method, path, _ := strings.Cut(c, " ")
		if !relayed(method, path) {
			t.Error(c, "is not passed on")
		}
	}
	for _, c := range []string{"POST setup", "POST setup/login", "POST setup/install", "GET setup/x", "GET factories", "DELETE factories", "POST factories/x", "GET folders", "POST folders/x",
		"GET builder", "GET builder/chats", "POST builder/chats/x", "DELETE builder/chats/x", "GET builder/chats/x/say", "POST builder/chats/x/other", "POST builder/chats/x/say/y",
		"POST builder/tool/propose_factory", "POST builder/chats/../say", "GET hub", "GET app", "POST shutdown", "POST links", "GET servers"} {
		method, path, _ := strings.Cut(c, " ")
		if relayed(method, path) {
			t.Error(c, "is passed on")
		}
	}
}

// A lost answer to a call that makes a team does not mean nothing happened.
func TestALostAnswerSaysTheTeamMayStillBeMade(t *testing.T) {
	server := start(t)
	key := keyed(t, server)
	to, _ := url.Parse(server.ts.URL)
	proxy := httputil.NewSingleHostReverseProxy(to)
	var mode atomic.Value
	mode.Store("")
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			switch mode.Load() {
			case "drop":
				panic(http.ErrAbortHandler)
			case "half":
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Length", "100")
				io.WriteString(w, `{"id":`)
				panic(http.ErrAbortHandler)
			case "504":
				http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
				return
			case "502 json":
				reply(w, 502, map[string]string{"error": "bad gateway"})
				return
			case "page":
				io.WriteString(w, "<html>sign in to the wifi</html>")
				return
			case "413":
				http.Error(w, "too large", http.StatusRequestEntityTooLarge)
				return
			case "slow":
				time.Sleep(time.Second)
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	laptop := start(t)
	laptop.srv.KeyDir = t.TempDir()
	t.Cleanup(func() { hangUp(laptop.srv) })
	if code, msg := laptop.connect("Lab", front.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	ask := func(path string) (int, string) {
		t.Helper()
		resp, b := laptop.do("POST", path, laptop.origin(), []int{}, nil)
		return resp.StatusCode, string(b)
	}
	const maybe = "may still be made there"
	for _, m := range []string{"drop", "half", "504", "502 json", "page"} {
		mode.Store(m)
		for _, p := range []string{"/api/s/lab/factories", "/api/s/lab/builder/chats/x/confirm"} {
			if code, said := ask(p); code != 502 || !strings.Contains(said, maybe) || !strings.Contains(said, "Lab") {
				t.Error(m, p, code, said)
			}
		}
		if code, said := ask("/api/s/lab/folders"); code == 200 || strings.Contains(said, maybe) {
			t.Error(m, "folders", code, said)
		}
	}
	// Refused before rig-roll saw it: nothing was made.
	mode.Store("413")
	if code, said := ask("/api/s/lab/factories"); strings.Contains(said, maybe) {
		t.Error(code, said)
	}
	// A slow answer arrives.
	mode.Store("slow")
	if code, said := ask("/api/s/lab/factories"); code != 400 || !strings.Contains(said, "could not be read") {
		t.Error(code, said)
	}
	// What was never sent made nothing.
	if _, err := farClient.Get("http:" + "//127.0.0.1:1/"); err == nil || !unsent(err) {
		t.Error("a refused dial counts as sent:", err)
	}
}

// nfJS is the New factory window's own functions, over a fake api that notes
// every call.
func nfJS(t *testing.T, names ...string) string {
	t.Helper()
	src := pageScript(t)
	js := `
const calls = [], opened = [], toasts = [];
const S = { modal: 'new', hub: { templates: [{ id: 'starter' }, { id: 'mine' }], servers: [{ id: 'lab', name: 'Lab', state: 'ok', templates: [{ id: 'starter' }] }] },
  app: {}, nf: { where: '', whereName: '', setup: null, name: 'N', from: 'folder', folder: '', git: '', branch: '', token: '', key: '', check: null, browse: null, tpl: 'starter', specDir: '', busy: false, error: '' }, bd: null };
let answer = () => ({});
async function api(method, path, body) { calls.push(method + ' ' + path); return answer(method, path, body); }
function soon(k, f) { f(); }
function render() {} function focusAfterDraw() {} function setFolderLine() {} async function loadHub() {}
function toast(m) { toasts.push(m); }
function openFactory(id) { opened.push(id); }
const document = { getElementById: () => null };
const tick = () => new Promise((r) => setImmediate(r));
`
	for _, n := range names {
		js += fn(t, src, n)
	}
	return js
}

func TestThePageSendsEveryNewFactoryCallToTheChosenServer(t *testing.T) {
	js := nfJS(t, "nfPath", "nfError", "gitKind", "nfGit", "nfForgetGit", "nfClear", "nfCheck", "nfBrowse", "nfLoadSetup", "nfProvider", "seatPreview", "launch", "nfDialog", "bdSend", "bdPoll", "bdConfirm") + `
(async () => {
  Object.assign(S.nf, { where: 'lab', whereName: 'Lab', folder: '/srv/p' });
  answer = (method, path) => path.endsWith('/preview') ? { provider: 'anthropic' } : path.endsWith('/folders') ? { state: 'exists' } : path.endsWith('/factories') ? { id: 'n' }
    : path.endsWith('/confirm') ? { result: 'c' } : path.endsWith('/builder/chats') ? { id: '1', messages: [] } : { id: '1', messages: [] };
  nfCheck(); await nfBrowse(''); await nfLoadSetup(); seatPreview({ template: 'starter' }); await tick(); await launch();
  S.nf.folder = '/srv/p'; S.bd = nfDialog('a team'); await bdSend(); await tick(); S.bd.name = 'C'; await bdConfirm();
  console.log(JSON.stringify({ calls, opened }));
})();
`
	var out struct{ Calls, Opened []string }
	if err := json.Unmarshal([]byte(node(t, js)), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Calls) != 9 {
		t.Error(out.Calls)
	}
	for _, c := range out.Calls {
		method, path, _ := strings.Cut(c, " ")
		rest, ok := strings.CutPrefix(path, "/api/s/lab/")
		if !ok || !relayed(method, rest) {
			t.Error(c, "does not reach the server")
		}
	}
	if !slices.Equal(out.Opened, []string{"lab~n", "lab~c"}) {
		t.Error(out.Opened)
	}
}

func TestThePageForgetsWhatWasTypedWhenWhereChanges(t *testing.T) {
	js := nfJS(t, "nfPath", "nfServer", "nfTemplates", "nfFixTpl", "nfError", "nfClear", "nfDialog", "nfWhere", "nfLoadSetup", "nfWhereRow", "gitKind", "nfCheck") + `
(async () => {
  const out = [];
  const servers = S.hub.servers;
  S.hub.servers = []; out.push(nfWhereRow()); S.hub.servers = servers;
  Object.assign(S.nf, { from: 'git', folder: 'f', git: 'g', branch: 'b', token: 't', key: 'k', specDir: 's', tpl: 'mine', check: {}, browse: {}, error: 'e', provider: 'openai', seats: { provider: 'openai' }, seatsKey: 'k' });
  S.bd = nfDialog('typed'); S.bd.chat = { id: '1' };
  nfWhere('lab'); await tick();
  const n = S.nf;
  out.push([n.whereName, n.from, n.folder, n.git, n.branch, n.token, n.key, n.specDir, n.tpl, n.check, n.browse, n.error, n.provider, n.seats, n.seatsKey].join(','), S.bd.chat, S.bd.draft, S.bd.where, calls.slice());
  // While a team is being made the choice stays.
  n.busy = true; nfWhere(''); out.push(n.where); n.busy = false;
  // A server that is gone is not swapped for this computer.
  S.hub.servers = []; out.push(n.where, nfTemplates().length);
  // An older server answers a git address as an empty line.
  S.hub.servers = servers; n.git = 'g'; answer = () => ({ state: 'empty' }); nfCheck(); await tick();
  out.push(n.check.old, n.check.error);
  out.push(nfError(new Error('No room.'), 'lab'), nfError(Object.assign(new Error('Lab cannot be reached.'), { data: { unreachable: true } }), 'lab'), nfError(new Error('No room.'), ''));
  console.log(JSON.stringify(out));
})();
`
	want := `[null,"Lab,git,,,,,,,starter,,,,,,",null,"typed","lab",["GET /api/s/lab/setup"],"lab","lab",0,true,` +
		`"Lab runs an older rig-roll that cannot start a team from a git address. Update rig-roll on Lab, or use a project folder there.",` +
		`"On Lab: No room.","Lab cannot be reached.","No room."]`
	if got := node(t, js); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
