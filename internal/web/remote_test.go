package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/update"
)

const (
	farOK = iota
	farHangs
	farGone
)

// farTunnel stands in for the SSH tunnel: another port in front of the
// server's rig-roll. It notes what arrives and can hang or go away.
type farTunnel struct {
	ts   *httptest.Server
	mode atomic.Int32
	mu   sync.Mutex
	seen []string
	hdrs []http.Header
}

func tunnelTo(t *testing.T, address string) *farTunnel {
	t.Helper()
	to, _ := url.Parse(address)
	f := &farTunnel{}
	proxy := httputil.NewSingleHostReverseProxy(to) // it keeps the Host it got
	proxy.ErrorHandler = func(http.ResponseWriter, *http.Request, error) { panic(http.ErrAbortHandler) }
	f.ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch f.mode.Load() {
		case farHangs:
			<-r.Context().Done()
			panic(http.ErrAbortHandler)
		case farGone:
			panic(http.ErrAbortHandler)
		}
		f.mu.Lock()
		f.seen = append(f.seen, r.Method+" "+r.URL.Path)
		f.hdrs = append(f.hdrs, r.Header.Clone())
		f.mu.Unlock()
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(f.ts.Close)
	return f
}

func (f *farTunnel) set(mode int32) {
	f.mode.Store(mode)
	f.ts.CloseClientConnections()
}

func (f *farTunnel) got(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.seen, call)
}

// hangUp stops the watchers, so that the test's servers can close.
func hangUp(s *Server) {
	s.remotes.mu.Lock()
	defer s.remotes.mu.Unlock()
	for _, rm := range s.remotes.list {
		rm.stop()
	}
}

// pair runs a laptop's rig-roll and a server's keyed one behind a tunnel,
// each with a team of the same id.
func pair(t *testing.T) (laptop, server *env, tun *farTunnel, key string) {
	t.Helper()
	server = start(t)
	key = keyed(t, server)
	laptop = start(t)
	laptop.srv.KeyDir, laptop.srv.RemoteRetry = t.TempDir(), 50*time.Millisecond
	tun = tunnelTo(t, server.ts.URL)
	t.Cleanup(func() { hangUp(laptop.srv) })
	if a, b := laptop.create("Team"), server.hubCreate("Team"); a != "team" || b != "team" {
		t.Fatal(a, b)
	}
	return laptop, server, tun, key
}

// hubCreate makes a team on a keyed server, past its guard.
func (e *env) hubCreate(name string) string {
	e.t.Helper()
	b, _ := json.Marshal(map[string]string{"name": name, "project": e.project(), "template": "starter"})
	w := httptest.NewRecorder()
	e.srv.mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/factories", bytes.NewReader(b)))
	var out struct{ ID string }
	if json.Unmarshal(w.Body.Bytes(), &out); w.Code != 200 {
		e.t.Fatal(w.Code, w.Body)
	}
	return out.ID
}

func (e *env) connect(name, address, key string) (int, string) {
	e.t.Helper()
	resp, b := e.do("POST", "/api/servers", e.origin(), map[string]string{"name": name, "url": address, "key": key}, nil)
	var out struct{ Error string }
	json.Unmarshal(b, &out)
	return resp.StatusCode, out.Error
}

type farHub struct {
	Factories []struct{ ID, Name string }
	Servers   []ServerView
}

func (e *env) hubView(key string) (farHub, string) {
	e.t.Helper()
	_, b := e.do("GET", "/api/hub", "", nil, nil)
	if key != "" && bytes.Contains(b, []byte(key)) {
		e.t.Fatal("the key is in /api/hub")
	}
	var h farHub
	if err := json.Unmarshal(b, &h); err != nil {
		e.t.Fatal(err, string(b))
	}
	return h, string(b)
}

func (e *env) waitServer(state string) ServerView {
	e.t.Helper()
	var last ServerView
	for i := 0; i < 1000; i++ {
		if h, _ := e.hubView(""); len(h.Servers) == 1 {
			if last = h.Servers[0]; last.State == state {
				return last
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.t.Fatalf("the server never got %q; last %q %q", state, last.State, last.Error)
	return last
}

// stream opens an event stream and gives its lines.
func (e *env) stream(path string, hdr map[string]string) (<-chan string, func()) {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", e.ts.URL+path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		e.t.Fatal(path, err, resp.Status)
	}
	lines := make(chan string, 1000)
	go func() {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	e.t.Cleanup(cancel)
	return lines, cancel
}

func waitLine(t *testing.T, lines <-chan string, prefix string) string {
	t.Helper()
	after := time.After(25 * time.Second)
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatalf("the stream ended before %q", prefix)
			}
			if strings.HasPrefix(l, prefix) {
				return l
			}
		case <-after:
			t.Fatalf("no line %q", prefix)
		}
	}
}

// Every call of a server's team goes to the server, also one with no team in
// its address, and the laptop's team of the same id stays as it is.
func TestAServersTeamAnswersThroughThisRigRollAndOnlyIt(t *testing.T) {
	laptop, server, tun, key := pair(t)
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	h, _ := laptop.hubView(key)
	if len(h.Factories) != 1 || len(h.Servers) != 1 || h.Servers[0].State != "ok" || h.Servers[0].Name != "Lab" || len(h.Servers[0].Factories) != 1 {
		t.Fatalf("%+v", h)
	}
	// Behind a tunnel on another port the server's own address is learned.
	if got := laptop.srv.findServer("lab").conf().Host; got != server.host {
		t.Fatalf("Host %q, want %q", got, server.host)
	}
	// An upload and its picture.
	png := []byte("\x89PNG\r\n\x1a\nnot much of one")
	req, _ := http.NewRequest("POST", laptop.ts.URL+"/api/s/lab/f/team/uploads?name=a.png", bytes.NewReader(png))
	req.Header.Set("Origin", laptop.origin())
	req.Header.Set("Cookie", "secret=1")
	req.Header.Set("Authorization", "Bearer laptop")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var up struct{ Path string }
	json.NewDecoder(resp.Body).Decode(&up)
	resp.Body.Close()
	if resp.StatusCode != 200 || up.Path == "" || strings.Contains(up.Path, "laptop") {
		t.Fatal(resp.Status, up)
	}
	got, b := laptop.do("GET", "/api/s/lab/f/team/uploads/"+filepath.Base(up.Path), "", nil, nil)
	if got.StatusCode != 200 || !bytes.Equal(b, png) || got.Header.Get("Content-Type") != "image/png" || got.Header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
		t.Fatal(got.Status, got.Header)
	}
	tun.mu.Lock()
	for _, h := range tun.hdrs {
		if h.Get("Cookie") != "" || h.Get("Authorization") != "" {
			t.Error("the browser's headers went on:", h)
		}
	}
	tun.mu.Unlock()

	// A change needs the laptop page's own Origin, as ever.
	if got, _ := laptop.do("POST", "/api/s/lab/f/team/say", "http://evil.example", map[string]string{}, nil); got.StatusCode != 403 {
		t.Error("foreign Origin:", got.Status)
	}
	// The stream, and what the owner says.
	lines, stop := laptop.stream("/api/s/lab/f/team/events", nil)
	hubLines, hubStop := laptop.stream("/api/events", nil)
	waitLine(t, hubLines, "data:")
	if got, b := laptop.do("POST", "/api/s/lab/f/team/say", laptop.origin(), map[string]any{"member": "lead", "text": "hello over there"}, nil); got.StatusCode != 200 {
		t.Fatal(got.Status, string(b))
	}
	id := waitLine(t, lines, "id: ")
	waitLine(t, hubLines, "data:") // the server's change wakes the laptop's page
	stop()
	hubStop()
	_, stop = laptop.stream("/api/s/lab/f/team/events", map[string]string{"Last-Event-ID": strings.TrimPrefix(id, "id: ")})
	stop()
	tun.mu.Lock()
	if last := tun.hdrs[len(tun.hdrs)-1].Get("Last-Event-ID"); last == "" {
		t.Error("Last-Event-ID did not go on")
	}
	tun.mu.Unlock()

	// Every route of a team, and the ones without a team in their address.
	routes := [][2]string{}
	for _, r := range allRoutes(t, "team") {
		p := r[1]
		own := strings.HasPrefix(p, "/api/f/team") || p == "/api/models" || strings.HasPrefix(p, "/api/offered/")
		// A crew is made only on this computer.
		if own && !strings.HasSuffix(p, "/events") && !strings.HasSuffix(p, "/reveal") && !strings.HasSuffix(p, "/crew") { // reveal opens a window
			routes = append(routes, r)
		}
	}
	// Removing the team comes last.
	slices.SortStableFunc(routes, func(a, b [2]string) int {
		if a[0] == "DELETE" && a[1] == "/api/f/team" {
			return 1
		}
		if b[0] == "DELETE" && b[1] == "/api/f/team" {
			return -1
		}
		return 0
	})
	if len(routes) < 40 {
		t.Fatal("only", len(routes), "routes")
	}
	for _, r := range routes {
		// A body no handler can read, so that few of them do anything.
		got, b := laptop.do(r[0], "/api/s/lab"+strings.TrimPrefix(r[1], "/api"), laptop.origin(), []int{}, nil)
		if bytes.Contains(b, []byte(key)) {
			t.Error(r, "answers with the key")
		}
		if got.StatusCode == http.StatusBadGateway && strings.Contains(string(b), "unreachable") {
			t.Error(r, string(b))
		}
		if !tun.got(r[0] + " " + r[1]) {
			t.Error(r, "did not reach the server")
		}
	}
	if laptop.hub.Factory("team") == nil {
		t.Fatal("the laptop's team is gone")
	}
	if server.hub.Factory("team") != nil {
		t.Fatal("the server's team was not removed")
	}
	// The removal shows at once.
	if h, _ := laptop.hubView(key); len(h.Servers[0].Factories) != 0 || len(h.Factories) != 1 {
		t.Fatalf("%+v", h)
	}

	// Nothing else of the server is passed on.
	for _, p := range []string{"hub", "app", "setup", "shutdown", "links/x", "servers", "s/lab/f/team", "agent/x", "f/%2e%2e/shutdown", "f/team%2F..%2F..%2Fshutdown", "f", "f/team/crew"} {
		got, _ := laptop.do("POST", "/api/s/lab/"+p, laptop.origin(), []int{}, nil)
		if got.StatusCode == 200 || tun.got("POST /api/"+p) {
			t.Error(p, "was passed on:", got.Status)
		}
	}
}

// A server that hangs or goes away keeps its cards, says since when and
// comes back by itself; the laptop's own answers as fast as before.
func TestAServerThatCannotBeReached(t *testing.T) {
	laptop, _, tun, key := pair(t)
	laptop.srv.RemoteSilence = 500 * time.Millisecond
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	for _, mode := range []int32{farHangs, farGone} {
		laptop.waitServer("ok")
		tun.set(mode)
		lost := laptop.waitServer("unreachable")
		if lost.Since == nil || len(lost.Factories) != 1 || !strings.Contains(lost.Error, "Nothing answers at") {
			t.Fatalf("%+v", lost)
		}
		for _, p := range []string{"/api/hub", "/api/f/team", "/"} {
			at := time.Now()
			if got, _ := laptop.do("GET", p, "", nil, nil); got.StatusCode != 200 || time.Since(at) > time.Second {
				t.Error(p, got.Status, time.Since(at))
			}
		}
		at := time.Now()
		got, b := laptop.do("GET", "/api/s/lab/f/team", "", nil, nil)
		if got.StatusCode != 502 || !strings.Contains(string(b), `"unreachable":true`) || !strings.Contains(string(b), "Lab cannot be reached") || time.Since(at) > time.Second {
			t.Error(got.Status, string(b), time.Since(at))
		}
		lines, _ := laptop.stream("/api/s/lab/f/team/events", nil)
		select {
		case l, ok := <-lines:
			t.Fatal("the held stream said or ended:", l, ok)
		case <-time.After(300 * time.Millisecond):
		}
		tun.set(farOK)
		select {
		case _, ok := <-lines:
			if ok {
				t.Fatal("the held stream said something")
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the held stream did not end when the server came back")
		}
	}
}

// An event stream opened while the server hangs, before it counts as
// unreachable, ends when the call fails. A browser asks again after that,
// and never after a 502.
func TestAStreamOpenedAsTheServerHangsEndsSoThatTheBrowserAsksAgain(t *testing.T) {
	laptop, _, tun, key := pair(t)
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	laptop.waitServer("ok")
	tun.mode.Store(farHangs) // what is open stays open
	drop := time.AfterFunc(300*time.Millisecond, tun.ts.CloseClientConnections)
	defer drop.Stop()
	got, b := laptop.do("GET", "/api/s/lab/f/team/events", "", nil, nil)
	if got.StatusCode != 200 || got.Header.Get("Content-Type") != "text/event-stream" || len(b) != 0 {
		t.Error(got.Status, got.Header.Get("Content-Type"), string(b))
	}
}

func TestAServersKey(t *testing.T) {
	laptop, server, tun, key := pair(t)
	for wrong, want := range map[string]string{"": "asks for its key", "rigroll_wrong": "does not accept the key"} {
		if code, msg := laptop.connect("Lab", tun.ts.URL, wrong); code != 400 || !strings.Contains(msg, want) {
			t.Error(wrong, code, msg)
		}
	}
	if code, msg := laptop.connect("Lab", tun.ts.URL, " "+key+"\n"); code != 200 {
		t.Fatal(code, msg)
	}
	file := filepath.Join(laptop.srv.KeyDir, "servers.json")
	st, err := os.Stat(file)
	if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatal(err, st.Mode())
	}
	// A new key on the server: said in plain words, never a 401 to the page.
	if _, _, err := NewKey(server.srv.KeyDir); err != nil {
		t.Fatal(err)
	}
	lost := laptop.waitServer("key")
	if !strings.Contains(lost.Error, "does not accept the key") || strings.Contains(lost.Error, key) {
		t.Error(lost.Error)
	}
	got, b := laptop.do("GET", "/api/s/lab/f/team", "", nil, nil)
	if got.StatusCode != 502 || !strings.Contains(string(b), "does not accept the key") {
		t.Error(got.Status, string(b))
	}
}

// A restart remembers the server, also one that cannot be reached, and
// disconnecting changes nothing on it.
func TestConnectedServersAreKeptUntilDisconnected(t *testing.T) {
	laptop, server, tun, key := pair(t)
	if code, msg := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, msg)
	}
	if code, msg := laptop.connect("lab", "http://127.0.0.1:9", ""); code == 200 || !strings.Contains(msg, "already") {
		t.Error("the same name twice:", code, msg)
	}
	if code, msg := laptop.connect("Again", tun.ts.URL, key); code == 200 || !strings.Contains(msg, "already") {
		t.Error("the same address twice:", code, msg)
	}
	restart := func() *env {
		s := &Server{Hub: laptop.hub, KeyDir: laptop.srv.KeyDir, RemoteRetry: 50 * time.Millisecond}
		ts := httptest.NewUnstartedServer(nil)
		s.Host = ts.Listener.Addr().String()
		ts.Config.Handler = s.Handler()
		ts.Start()
		t.Cleanup(ts.Close)
		t.Cleanup(func() { hangUp(s) })
		return &env{t: t, ts: ts, host: s.Host, hub: laptop.hub, srv: s}
	}
	hangUp(laptop.srv)
	tun.set(farGone)
	again := restart()
	if v := again.waitServer("unreachable"); v.Name != "Lab" || v.Since == nil || len(v.Factories) != 0 {
		t.Fatalf("%+v", v)
	}
	tun.set(farOK)
	again.waitServer("ok")
	if got, _ := again.do("DELETE", "/api/servers/lab", again.origin(), nil, nil); got.StatusCode != 200 {
		t.Fatal(got.Status)
	}
	if h, _ := again.hubView(key); len(h.Servers) != 0 {
		t.Fatalf("%+v", h)
	}
	if b, _ := os.ReadFile(filepath.Join(laptop.srv.KeyDir, "servers.json")); bytes.Contains(b, []byte(key)) {
		t.Error("the key is still kept:", string(b))
	}
	if server.hub.Factory("team") == nil {
		t.Error("disconnecting changed the server")
	}
}

func TestServerAddresses(t *testing.T) {
	for address, want := range map[string]string{
		"https://rig.example.com":   "",
		"https://rig.example.com/":  "",
		"http://127.0.0.1:4700":     "",
		"http://localhost:4700":     "",
		"http://[::1]:4700":         "",
		"http://rig.example.com":    "plain http",
		"http://192.168.1.7:4600":   "plain http",
		"http://127.0.0.1.evil.com": "plain http",
		"rig.example.com":           "Give the address as",
		"ssh://rig.example.com":     "Give the address as",
		"https://a:b@example.com":   "only the address",
		"https://example.com/x":     "only the address",
	} {
		_, err := serverAddress(address)
		if (err == nil) != (want == "") || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", address, err, want)
		}
	}
	e := start(t)
	e.srv.KeyDir = t.TempDir()
	port := e.host[strings.LastIndex(e.host, ":"):]
	for _, own := range []string{"http://" + e.host, "http://localhost" + port} {
		if code, msg := e.connect("Me", own, ""); code != 400 || !strings.Contains(msg, "itself") {
			t.Error(own, code, msg)
		}
	}
	// The words the address behind a tunnel is learned from (web.go).
	req, _ := http.NewRequest("GET", e.ts.URL+"/api/hub", nil)
	req.Host = "127.0.0.1:9"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var said struct{ Error string }
	json.NewDecoder(resp.Body).Decode(&said)
	if m := onlyAt.FindStringSubmatch(said.Error); m == nil || m[1] != e.host {
		t.Error(said.Error)
	}
}

type oldBuild struct{ fakeUpdater }

func (*oldBuild) Status() update.Status {
	return update.Status{State: "idle", Running: update.Build{Revision: "bbb", Time: "2026-12-25T10:00:00Z"}}
}

// What a server answers cannot run as script at the laptop's address, a
// redirect takes the key nowhere, and an older server is named.
func TestAServersAnswersCannotRunAndAreNotFollowed(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	t.Cleanup(other.Close)
	answers := map[string][2]string{
		"/api/f/html":     {"text/html", "<script>alert(1)</script>"},
		"/api/f/svg":      {"image/svg+xml", "<svg onload='alert(1)'/>"},
		"/api/f/untyped":  {"", "<script>alert(1)</script>"},
		"/api/f/xhtml":    {"application/xhtml+xml", "<html/>"},
		"/api/f/missing":  {"text/plain", "404 page not found"},
		"/api/f/redirect": {"", ""},
	}
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/hub":
			reply(w, 200, map[string]any{"factories": []any{}})
		case "/api/events":
			fl, _ := sse(w)
			fl.Flush()
			<-r.Context().Done()
		case "/api/app":
			reply(w, 200, map[string]any{"running": map[string]string{"revision": "aaa", "time": "2026-12-20T10:00:00Z"}})
		case "/api/f/down/events": // as a proxy says while rig-roll restarts
			http.Error(w, "bad gateway", http.StatusBadGateway)
		case "/api/f/redirect":
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		default:
			a := answers[r.URL.Path]
			w.Header()["Content-Type"] = []string{a[0]}
			if r.URL.Path == "/api/f/missing" {
				w.WriteHeader(404)
			}
			io.WriteString(w, a[1])
		}
	}))
	t.Cleanup(far.Close)
	e := start(t)
	e.srv.KeyDir, e.srv.Update = t.TempDir(), &oldBuild{}
	t.Cleanup(func() { hangUp(e.srv) })
	if code, msg := e.connect("Lab", far.URL, "rigroll_k"); code != 200 {
		t.Fatal(code, msg)
	}
	if note := e.waitServer("ok").Note; !strings.Contains(note, "Lab runs an older rig-roll") {
		t.Error(note)
	}
	for p := range answers {
		got, b := e.do("GET", "/api/s/lab"+strings.TrimPrefix(p, "/api"), "", nil, nil)
		if got.StatusCode == 200 || got.Header.Get("Content-Type") != "application/json" || bytes.Contains(b, []byte("alert")) || got.Header.Get("Location") != "" {
			t.Error(p, got.Status, got.Header, string(b))
		}
	}
	if _, b := e.do("GET", "/api/s/lab/f/missing", "", nil, nil); !strings.Contains(string(b), "Update rig-roll on Lab") {
		t.Error(string(b))
	}
	if got, b := e.do("GET", "/api/s/lab/f/down/events", "", nil, nil); got.StatusCode != 200 || got.Header.Get("Content-Type") != "text/event-stream" || len(b) != 0 {
		t.Error("the browser would stop asking:", got.Status, got.Header, string(b))
	}
	if elsewhere.Load() != 0 {
		t.Error("a redirect was followed")
	}
}
