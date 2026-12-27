package web

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/factory"
)

// farHelper stands in for impeccable's helper on the server.
type farHelper struct {
	port    string
	mu      sync.Mutex
	origins []string
	keys    []string
}

func startHelper(t *testing.T) *farHelper {
	t.Helper()
	h := &farHelper{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.origins = append(h.origins, r.Header.Get("Origin"))
		h.keys = append(h.keys, r.Header.Get(keyHeader))
		h.mu.Unlock()
		w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		switch {
		case r.Method == http.MethodOptions:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/live.js":
			w.Header().Set("Content-Type", "application/javascript")
			io.WriteString(w, "window.__IMPECCABLE_PORT__ = "+h.port+";\nrest()")
		case r.URL.Path == "/events" && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: connected\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			b, _ := io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"got":`+strconv.Quote(string(b)+r.URL.RawQuery)+`}`)
		}
	}))
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	h.port = u.Port()
	return h
}

var mockOpened struct {
	sync.Mutex
	list []string
}

// designPair is pair with a team on the server whose Lead has design, a fake
// impeccable whose helper is h, and no real browser.
func designPair(t *testing.T) (laptop, server *env, tun *farTunnel, key string, h *farHelper) {
	t.Helper()
	if os.PathSeparator != '/' {
		t.Skip("the fake launcher is a shell script")
	}
	h = startHelper(t)
	pi := t.TempDir()
	pkg := filepath.Join(pi, "npm", "node_modules", "@herbertgao", "pi-impeccable")
	skill := filepath.Join(pkg, "skills", "impeccable")
	for p, text := range map[string]string{
		filepath.Join(pi, "settings.json"): `{"packages":["npm:@herbertgao/pi-impeccable@0.8.0"]}`,
		filepath.Join(pkg, "package.json"): `{"name":"@herbertgao/pi-impeccable","pi":{"skills":["./skills"]}}`,
		filepath.Join(skill, "SKILL.md"):   "---\nname: impeccable\ndescription: design\n---\nDesign.\n",
		filepath.Join(skill, "scripts", "impeccable"): `#!/bin/sh
case "$1" in
live)
  mkdir -p .impeccable/live
  sleep 60 >/dev/null 2>&1 &
  echo "{\"pid\":$!,\"port\":` + h.port + `}" > .impeccable/live/server.json ;;
esac
echo ok
`,
	} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("RIGROLL_OWNER_PI", pi)

	old := factory.OpenInBrowser
	mockOpened.list = nil
	factory.OpenInBrowser = func(u string) error {
		mockOpened.Lock()
		defer mockOpened.Unlock()
		mockOpened.list = append(mockOpened.list, u)
		return nil
	}
	t.Cleanup(func() { factory.OpenInBrowser = old })

	server = start(t)
	key = keyed(t, server)
	laptop = start(t)
	laptop.srv.KeyDir, laptop.srv.RemoteRetry = t.TempDir(), 50*time.Millisecond
	tun = tunnelTo(t, server.ts.URL)
	t.Cleanup(func() { hangUp(laptop.srv) })
	laptop.create("Team")
	addTeam(t, server, "Team", designSpec(t))
	return laptop, server, tun, key, h
}

// designSpec is the starter team with design for its Lead.
func designSpec(t *testing.T) string {
	t.Helper()
	spec := t.TempDir()
	if err := os.CopyFS(spec, os.DirFS("../../templates/starter")); err != nil {
		t.Fatal(err)
	}
	lead := filepath.Join(spec, "workers", "lead", "worker.md")
	b, err := fs.ReadFile(os.DirFS(spec), "workers/lead/worker.md")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(lead, bytes.Replace(b, []byte("extras: ["), []byte("extras: [design, "), 1), 0o644)
	return spec
}

func addTeam(t *testing.T, e *env, name, spec string) {
	t.Helper()
	body := `{"name":` + strconv.Quote(name) + `,"project":` + strconv.Quote(e.project()) + `,"specDir":` + strconv.Quote(spec) + `}`
	w := httptest.NewRecorder()
	e.srv.mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/factories", strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
}

func design(t *testing.T, server *env, action, file, text string) string {
	t.Helper()
	said, err := server.hub.Factory("team").Design("lead", action, file, text, nil)
	if err != nil {
		t.Fatal(action, err)
	}
	return said
}

const farPage = `<!doctype html><body><h1 data-pick="A">A</h1>
<script src="http://localhost:HELPER/live.js?token=t"></script></body>`

func showMock(t *testing.T, server *env, h *farHelper) {
	t.Helper()
	design(t, server, "write", "index.html", strings.Replace(farPage, "HELPER", h.port, 1))
	design(t, server, "start", "index.html", "")
}

// mockHere waits for the server team's mock to have an address on the laptop.
func mockHere(t *testing.T, laptop *env, key string) (at mockAt) {
	t.Helper()
	wait(t, "the mock's address", func() bool {
		h, _ := laptop.hubView(key)
		if len(h.Servers) != 1 {
			return false
		}
		at = h.Servers[0].Mocks["team"]
		return at.Port != 0
	})
	return at
}

// ask calls a mock's address as a browser would; code 0 is a closed address.
func ask(t *testing.T, method, address, body string, hdr map[string]string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, address, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
		}
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return 0, err.Error(), nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

var (
	helperName = regexp.MustCompile(`src="http://localhost:(\d+)/live\.js`)
	sayToken   = regexp.MustCompile(`"token":"([0-9a-f]+)"`)
)

// open loads the mock's page and gives its two addresses and the bar's token.
func open(t *testing.T, at mockAt) (site, helper, token string) {
	t.Helper()
	site = "http://127.0.0.1:" + strconv.Itoa(at.Port)
	code, page, _ := ask(t, "GET", site+"/index.html", "", map[string]string{"Accept": "text/html"})
	m, k := helperName.FindStringSubmatch(page), sayToken.FindStringSubmatch(page)
	if code != 200 || m == nil || k == nil || !strings.Contains(page, `"/__rigroll/link"`) {
		t.Fatal(code, page)
	}
	return site, "http://127.0.0.1:" + m[1], k[1]
}

func say(t *testing.T, site, token, origin, body string) (int, string) {
	t.Helper()
	code, said, _ := ask(t, "POST", site+"/__rigroll/say", body, map[string]string{"Origin": origin, "X-RigRoll-Token": token, "Content-Type": "application/json"})
	return code, said
}

func heard(e *env, text string) bool { return heardBy(e.hub.Factory("team"), text) }

func heardBy(f *factory.Factory, text string) bool {
	for _, ev := range f.Since(0) {
		if ev.Kind == "you" && ev.Text == text {
			return true
		}
	}
	return false
}

func TestAServersMockOpensOnThisComputer(t *testing.T) {
	laptop, server, tun, key, h := designPair(t)
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	laptop.waitServer("ok")
	showMock(t, server, h)
	at := mockHere(t, laptop, key)
	if at.Port == at.Far || at.Far == 0 {
		t.Fatalf("%+v", at)
	}
	site, helper, token := open(t, at)
	if helper == "http://127.0.0.1:"+h.port {
		t.Fatal("the page still names the server's helper")
	}
	// A tab opens here, at this computer's address.
	wait(t, "the mock's tab", func() bool {
		mockOpened.Lock()
		defer mockOpened.Unlock()
		for _, u := range mockOpened.list {
			if u == site+"/index.html" {
				return true
			}
		}
		return false
	})

	// impeccable's bar: its script, a preflight, a message and its stream.
	port := strings.TrimPrefix(helper, "http://127.0.0.1:")
	code, js, hdr := ask(t, "GET", helper+"/live.js?token=t", "", nil)
	if code != 200 || js != "window.__IMPECCABLE_PORT__ = "+port+";\nrest()" || hdr.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal(code, js, hdr)
	}
	code, _, hdr = ask(t, "OPTIONS", helper+"/events", "", map[string]string{"Origin": site, "Access-Control-Request-Method": "POST"})
	if code != 204 || hdr.Get("Access-Control-Allow-Origin") != site || hdr.Get("Access-Control-Allow-Headers") != "Content-Type" {
		t.Fatal(code, hdr)
	}
	code, got, hdr := ask(t, "POST", helper+"/events?token=t", `{"type":"message"}`, map[string]string{"Origin": site, "Content-Type": "application/json"})
	if code != 200 || !strings.Contains(got, "message") || !strings.Contains(got, "token=t") || hdr.Get("Access-Control-Allow-Origin") != site {
		t.Fatal(code, got, hdr)
	}
	req, _ := http.NewRequest("GET", helper+"/events?token=t", nil)
	req.Header.Set("Origin", site)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 100)
	n, _ := resp.Body.Read(buf)
	resp.Body.Close()
	if string(buf[:n]) != "data: connected\n\n" || resp.Header.Get("Access-Control-Allow-Origin") != site {
		t.Fatalf("%q %v", buf[:n], resp.Header)
	}
	h.mu.Lock()
	for i := range h.origins {
		if h.origins[i] != "http://127.0.0.1:"+strconv.Itoa(at.Far) || h.keys[i] != "" {
			t.Error("the helper got", h.origins[i], h.keys[i])
		}
	}
	h.mu.Unlock()

	// The owner's pick and words reach the server team's Lead, and no other.
	for _, body := range []string{`{"page":"index.html","pick":"A"}`, `{"page":"index.html","text":"bluer"}`} {
		if code, said := say(t, site, token, site, body); code != 200 {
			t.Fatal(code, said)
		}
	}
	for _, msg := range []string{"Picked A on index.html", "On the mock index.html: bluer"} {
		if !heard(server, msg) || heard(laptop, msg) {
			t.Error(msg, heard(server, msg), heard(laptop, msg))
		}
	}

	// The key is in nothing the browser gets.
	for _, a := range []string{site + "/index.html", site + "/__rigroll/link", helper + "/live.js", helper + "/x"} {
		_, body, hdr := ask(t, "GET", a, "", nil)
		var all bytes.Buffer
		hdr.Write(&all)
		if strings.Contains(body+all.String(), key) {
			t.Error(a, "has the key")
		}
		if hdr.Get("Content-Security-Policy") != "" {
			t.Error(a, "is sandboxed, so its scripts would not run")
		}
	}

	// Stopped there, closed here.
	design(t, server, "stop", "", "")
	wait(t, "the mock to close", func() bool {
		a, _, _ := ask(t, "GET", site+"/index.html", "", nil)
		b, _, _ := ask(t, "GET", helper+"/live.js", "", nil)
		return a == 0 && b == 0
	})
}

func TestAServersMockReachesNothingElse(t *testing.T) {
	laptop, server, tun, key, h := designPair(t)
	showMock(t, server, h)
	// Connected after the mock started: the link works, and no tab opens.
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	at := mockHere(t, laptop, key)
	site, helper, token := open(t, at)
	mockOpened.Lock()
	for _, u := range mockOpened.list {
		if strings.HasPrefix(u, site) {
			t.Error("a tab opened for a mock shown before the connection")
		}
	}
	mockOpened.Unlock()

	for _, a := range []string{site + "/index.html", helper + "/live.js"} {
		if code, _, _ := ask(t, "GET", a, "", map[string]string{"Host": "evil.example"}); code != 403 {
			t.Error("foreign Host:", a, code)
		}
		for _, o := range []string{"http://evil.example", laptop.origin(), helper} {
			if code, _, _ := ask(t, "GET", a, "", map[string]string{"Origin": o}); code != 403 {
				t.Error("foreign Origin:", a, o, code)
			}
		}
		if code, _, _ := ask(t, "POST", a, "{}", nil); code != 403 {
			t.Error("no Origin:", a, code)
		}
	}
	for _, o := range []string{"", "http://evil.example", laptop.origin()} {
		if code, _ := say(t, site, token, o, `{"page":"index.html","pick":"evil"}`); code != 403 {
			t.Error("say with Origin", o, code)
		}
	}
	if heard(server, "Picked evil on index.html") {
		t.Error("a foreign page reached the Lead")
	}
	// Only the mock site's files and the helper: no dot file, no way up, and
	// nothing of a rig-roll.
	for _, p := range []string{"/.git/config", "/.impeccable/live/server.json", "/%2e%2e/state.json", "/a/..%2f..%2fstate.json", "/api/hub", "/api/f/team", "//api/hub"} {
		if code, body, _ := ask(t, "GET", site+p, "", nil); code != 404 {
			t.Error(p, code, body)
		}
	}
	// The mock's page cannot change anything in either rig-roll.
	body := map[string]string{"member": "lead", "text": "from the mock"}
	for _, p := range []string{"/api/f/team/say", "/api/s/lab/f/team/say"} {
		if resp, b := laptop.do("POST", p, site, body, nil); resp.StatusCode != 403 {
			t.Error(p, resp.Status, string(b))
		}
	}
	if resp, b := server.do("POST", "/api/f/team/say", site, body, nil); resp.StatusCode != 401 {
		t.Error("the server's rig-roll:", resp.Status, string(b))
	}
	if heard(server, "from the mock") || heard(laptop, "from the mock") {
		t.Error("the mock's page wrote to a Lead")
	}
	// The mock does not run at either rig-roll's own address.
	if resp, b := laptop.do("GET", "/api/s/lab/f/team/mock/site/index.html", "", nil, map[string]string{mockHeader: "1"}); resp.StatusCode != 404 {
		t.Error("through the laptop's page:", resp.Status, string(b))
	}
	for _, c := range []struct {
		hdr  map[string]string
		code int
	}{{map[string]string{keyHeader: key}, 404}, {map[string]string{keyHeader: key, mockHeader: "1"}, 200}, {map[string]string{mockHeader: "1"}, 401}} {
		resp, b := server.do("GET", "/api/f/team/mock/site/index.html", "", nil, c.hdr)
		if resp.StatusCode != c.code || (c.code != 401 && resp.Header.Get("Content-Security-Policy") != "sandbox") {
			t.Error(c.hdr, resp.Status, resp.Header, string(b))
		}
	}
}

func TestAServersMockSaysWhenTheConnectionIsLost(t *testing.T) {
	laptop, server, tun, key, h := designPair(t)
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	showMock(t, server, h)
	site, helper, token := open(t, mockHere(t, laptop, key))

	tun.set(farGone)
	laptop.waitServer("unreachable")
	lost := "The connection to Lab is lost. This page works again when it is back."
	if code, body, _ := ask(t, "GET", site+"/__rigroll/link", "", nil); code != 200 || !strings.Contains(body, lost) {
		t.Fatal(code, body)
	}
	if code, body, _ := ask(t, "GET", site+"/index.html", "", map[string]string{"Accept": "text/html"}); code != 502 || !strings.Contains(body, lost) || !strings.Contains(body, "again = true") {
		t.Fatal(code, body)
	}
	if code, said := say(t, site, token, site, `{"page":"index.html","pick":"A"}`); code != 502 || !strings.Contains(said, lost) {
		t.Fatal(code, said)
	}
	// The helper's stream waits and ends when the server is back, so the
	// browser asks again.
	ended := make(chan int)
	go func() {
		code, _, _ := ask(t, "GET", helper+"/events", "", map[string]string{"Origin": site, "Accept": "text/event-stream"})
		ended <- code
	}()
	select {
	case code := <-ended:
		t.Fatal("the stream did not wait:", code)
	case <-time.After(300 * time.Millisecond):
	}
	tun.set(farOK)
	select {
	case code := <-ended:
		if code != 200 {
			t.Fatal(code)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the stream did not end")
	}
	if code, body, _ := ask(t, "GET", site+"/__rigroll/link", "", nil); code != 200 || body != `{"lost":""}`+"\n" {
		t.Fatal(code, body)
	}
	if code, said := say(t, site, token, site, `{"page":"index.html","pick":"A"}`); code != 200 {
		t.Fatal(code, said)
	}

	if resp, b := laptop.do("DELETE", "/api/servers/lab", laptop.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatal(resp.Status, string(b))
	}
	wait(t, "the mock to close", func() bool {
		a, _, _ := ask(t, "GET", site+"/index.html", "", nil)
		b, _, _ := ask(t, "GET", helper+"/live.js", "", nil)
		return a == 0 && b == 0
	})
}

// The link the Lead gives is the server's; a server team's page shows this
// computer's, and says to update a server that passes no mocks on.
func TestThePageLinksAServersMockToThisComputer(t *testing.T) {
	src := pageScript(t)
	js := `
const h = (tag, a, ...kids) => tag === 'a' ? '<' + a.href + '>' + kids.flat(9).join('') : tag === 'code' ? '{' + kids.flat(9).join('') + '}' : kids.flat(9).join('');
const S = { view: 'factory', fid: 'lab~team', hub: { servers: [{ id: 'lab', name: 'Lab', mocks: { team: { port: 5001, far: 4000 } } }], factories: [{ id: 'lab~team', server: {}, mockRelay: true }] } };
` + fn(t, src, "farLocal") + fn(t, src, "hubFactory") + fn(t, src, "linkAt") + fn(t, src, "mockLink") + fn(t, src, "linkOf") + fn(t, src, "mdInline") + `
const at = 'http:/' + '/127.0.0.1:4000/a.html';
const say = (t) => mdInline(t).flat(9).join('');
console.log(say('See ' + at + '.'));
console.log(say('[the mock](' + at + ') [' + at + '](' + at + ')'));
console.log(say('` + "`" + `127.0.0.1:4000/a.html` + "`" + ` localhost:4000 127.0.0.1:40001/a.html'));
S.hub.servers[0].mocks = {}; S.hub.factories[0].mockRelay = false;
console.log(say('127.0.0.1:4000/a.html and 127.0.0.1:3000/api'));
console.log(say('[the mock](' + at + ')'));
console.log(say('` + "`" + `127.0.0.1:4000/a.html` + "`" + ` ` + "`" + `npm test` + "`" + `'));
S.fid = 'team'; console.log(say(at));
`
	here := "http://127.0.0.1:5001"
	old := "(To open mock pages from Lab here, update rig-roll on it.)"
	want := strings.Join([]string{
		"See <" + here + "/a.html>" + here + "/a.html.",
		"<" + here + "/a.html>the mock <" + here + "/a.html>" + here + "/a.html",
		"{<" + here + "/a.html>" + here + "/a.html} <" + here + ">" + here + " 127.0.0.1:40001/a.html",
		"127.0.0.1:4000/a.html " + old + " and 127.0.0.1:3000/api",
		"the mock (http://127.0.0.1:4000/a.html) " + old,
		"{127.0.0.1:4000/a.html} " + old + " {npm test}", // the words stay out of the code box
		"<http://127.0.0.1:4000/a.html>http://127.0.0.1:4000/a.html",
	}, "\n")
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Where this computer had no place for the mock, it tries again by itself:
// a mock that stops here frees a place, and the server says nothing then.
func TestAServersMockOpensWhenAPlaceFrees(t *testing.T) {
	var full atomic.Bool
	full.Store(true)
	old := listenMock
	t.Cleanup(func() { listenMock = old }) // after the followers have stopped
	listenMock = func(container bool) (site, helper net.Listener, err error) {
		if full.Load() {
			return nil, nil, errors.New("no place")
		}
		return old(container)
	}
	laptop, server, tun, key, h := designPair(t)
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	showMock(t, server, h)
	wait(t, "the mock's error", func() bool {
		v, _ := laptop.hubView(key)
		return len(v.Servers) == 1 && v.Servers[0].Mocks["team"].Error == "This computer cannot open the mock: no place"
	})
	time.Sleep(time.Second) // what the server had to say about it has arrived
	full.Store(false)
	open(t, mockHere(t, laptop, key))
}

// A server behind https, while a local team shows a mock too.
func TestAServersMockOpensOverHttpsBesideALocalOne(t *testing.T) {
	old := farClient.Transport
	t.Cleanup(func() { farClient.Transport = old }) // after the followers have stopped
	laptop, server, _, key, h := designPair(t)
	to, _ := url.Parse(server.ts.URL)
	ts := httptest.NewUnstartedServer(httputil.NewSingleHostReverseProxy(to))
	ts.EnableHTTP2 = true // as an https front does
	ts.StartTLS()
	t.Cleanup(func() { hangUp(laptop.srv); ts.CloseClientConnections(); ts.Close() })
	farClient.Transport = ts.Client().Transport
	if code, msg := laptop.connect("Lab", ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	laptop.waitServer("ok")

	addTeam(t, laptop, "Here", designSpec(t))
	here := laptop.hub.Factory("here")
	var said string
	for _, a := range []string{"write", "start"} {
		var err error
		if said, err = here.Design("lead", a, "index.html", strings.Replace(farPage, "HELPER", h.port, 1), nil); err != nil {
			t.Fatal(a, err)
		}
	}
	local := regexp.MustCompile(`http://127\.0\.0\.1:\d+/index\.html`).FindString(said)

	showMock(t, server, h)
	site, helper, token := open(t, mockHere(t, laptop, key))
	if local == "" || strings.HasPrefix(local, site+"/") {
		t.Fatal(said, site)
	}
	if code, _, _ := ask(t, "GET", helper+"/live.js", "", nil); code != 200 {
		t.Fatal(code)
	}
	if code, said := say(t, site, token, site, `{"page":"index.html","pick":"A"}`); code != 200 {
		t.Fatal(code, said)
	}
	if msg := "Picked A on index.html"; !heard(server, msg) || heard(laptop, msg) {
		t.Fatal(heard(server, msg), laptop.hub.Factory("here").Since(0))
	}
	code, page, _ := ask(t, "GET", local, "", map[string]string{"Accept": "text/html"})
	k := sayToken.FindStringSubmatch(page)
	if code != 200 || k == nil || strings.Contains(page, "/__rigroll/link") {
		t.Fatal(code, page)
	}
	localSite := strings.TrimSuffix(local, "/index.html")
	if code, said := say(t, localSite, k[1], localSite, `{"page":"index.html","text":"greener"}`); code != 200 {
		t.Fatal(code, said)
	}
	if msg := "On the mock index.html: greener"; !heardBy(here, msg) || heard(laptop, msg) || heard(server, msg) {
		t.Fatal("the local mock's words went elsewhere")
	}
}
