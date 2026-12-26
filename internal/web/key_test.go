package web

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
)

// keyed makes e's server one that others can reach, and returns its key.
func keyed(t *testing.T, e *env) string {
	t.Helper()
	dir := t.TempDir()
	key, replaced, err := NewKey(dir)
	if err != nil || replaced {
		t.Fatal(replaced, err)
	}
	e.srv.KeyDir, e.srv.Exposed = dir, true
	return key
}

// every route the server registers, scanned from the source so that a route
// added later is covered too.
func allRoutes(t *testing.T, id string) (routes [][2]string) {
	t.Helper()
	files, _ := filepath.Glob("*.go")
	route := regexp.MustCompile(`\bHandle(?:Func)?\("([A-Z]+) ([^"]+)"`)
	param := regexp.MustCompile(`\{[^}]*\}`)
	for _, p := range files {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(p)
		for _, m := range route.FindAllStringSubmatch(string(b), -1) {
			path := strings.ReplaceAll(m[2], "{$}", "")
			path = strings.ReplaceAll(path, "/api/f/{id}", "/api/f/"+id)
			path = strings.ReplaceAll(path, "/f/{id}", "/f/"+id)
			routes = append(routes, [2]string{m[1], param.ReplaceAllString(path, "x")})
		}
	}
	if len(routes) < 60 {
		t.Fatalf("found only %d routes: %v", len(routes), routes)
	}
	return routes
}

func TestAKeyedServerAnswersEveryRouteOnlyWithItsKey(t *testing.T) {
	e := start(t)
	id := e.create("Secretteam")
	key := keyed(t, e)
	routes := allRoutes(t, id)
	routes = append(routes, [2]string{"HEAD", "/"}, [2]string{"GET", "/nothing"}, [2]string{"GET", "/api/agent/../hub"})
	for _, r := range routes {
		for _, got := range []string{"", "rigroll_wrong"} {
			e.srv.guesses = guesses{} // no slowing here
			resp, b := e.do(r[0], r[1], e.origin(), nil, map[string]string{keyHeader: got})
			if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") != factory.Challenge {
				t.Errorf("%s %s with key %q: %d %s", r[0], r[1], got, resp.StatusCode, b)
			}
			if r[0] != "HEAD" && strings.TrimSpace(string(b)) != `{"error":"This rig-roll answers only with its key."}` {
				t.Errorf("%s %s: %s", r[0], r[1], b)
			}
		}
	}
	// Another Host or Origin learns nothing without the key either.
	if resp, b := e.hostDo("GET", "/api/hub", "evil.example", "", nil); resp.StatusCode != 401 || bytes.Contains(b, []byte(e.host)) {
		t.Errorf("another Host: %d %s", resp.StatusCode, b)
	}
	// With the key the page, the fonts and the API answer.
	names, _ := fs.Glob(fonts, "fonts/*.woff2")
	for _, path := range []string{"/", "/f/" + id, "/" + names[0], "/favicon.svg", "/api/hub", "/api/f/" + id} {
		if resp, b := e.do("GET", path, "", nil, map[string]string{keyHeader: key}); resp.StatusCode != 200 {
			t.Errorf("GET %s with the key: %d %s", path, resp.StatusCode, b)
		}
	}
	// And every route gets past the guard: a stand-in for the routes, so
	// that nothing is installed or removed here.
	m := http.NewServeMux()
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	e.srv.mux = m
	for _, r := range allRoutes(t, id) {
		if resp, b := e.do(r[0], r[1], e.origin(), nil, map[string]string{keyHeader: key}); resp.StatusCode != 299 {
			t.Errorf("%s %s with the key: %d %s", r[0], r[1], resp.StatusCode, b)
		}
	}
}

// From this computer a member, the builder and the command line pass with
// their own tokens; from another computer only the key does.
func TestTokensPassOnlyFromThisComputer(t *testing.T) {
	e := start(t)
	id := e.create("Local")
	keyed(t, e)
	e.srv.BuilderToken = "btok"
	member := map[string]string{"Authorization": "Bearer " + e.hub.AgentToken(id, "builder-1"), "X-Rigroll-Factory": id, "X-Rigroll-Member": "builder-1"}
	for _, c := range []struct {
		name, method, path string
		hdr                map[string]string
		here               int
	}{
		{"member", "POST", "/api/agent/guard", member, 200},
		{"member elsewhere", "GET", "/api/hub", member, 401},
		{"wrong member token", "POST", "/api/agent/guard", map[string]string{"Authorization": "Bearer no", "X-Rigroll-Factory": id, "X-Rigroll-Member": "builder-1"}, 401},
		{"builder", "POST", "/api/builder/tool/list_templates", map[string]string{"Authorization": "Bearer btok"}, 503}, // past the guard; no builder here
		{"builder elsewhere", "GET", "/api/hub", map[string]string{"Authorization": "Bearer btok"}, 401},
		{"command line", "GET", "/api/hub", map[string]string{"X-Rigroll-Token": "secret"}, 200},
		{"wrong command line token", "GET", "/api/hub", map[string]string{"X-Rigroll-Token": "no"}, 401},
	} {
		for _, from := range []struct {
			remote, local string
			here          bool
		}{
			{"127.0.0.1:5000", "127.0.0.1:4600", true},
			{"[::1]:5000", "[::1]:4600", true},
			{"192.168.1.5:5000", "192.168.1.5:4600", true},
			{"203.0.113.9:5000", "192.168.1.5:4600", false},
		} {
			req := httptest.NewRequest(c.method, "http://"+e.host+c.path, strings.NewReader(`{"tool":"bash","command":"ls"}`))
			req.RemoteAddr = from.remote
			local := net.TCPAddrFromAddrPort(netip.MustParseAddrPort(from.local))
			req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, net.Addr(local)))
			for k, v := range c.hdr {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			e.srv.guard(w, req)
			want := c.here
			if !from.here {
				want = 401
			}
			if w.Code != want {
				t.Errorf("%s from %s: %d %s, want %d", c.name, from.remote, w.Code, w.Body, want)
			}
		}
	}
}

func TestANewKeyEndsTheOldOnesStreams(t *testing.T) {
	e := start(t)
	id := e.create("Streams")
	old := keyed(t, e)
	var ended []chan struct{}
	for _, path := range []string{"/api/events", "/api/f/" + id + "/events"} {
		req, _ := http.NewRequest("GET", e.ts.URL+path, nil)
		req.Header.Set(keyHeader, old)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatal(path, resp, err)
		}
		defer resp.Body.Close()
		done := make(chan struct{})
		ended = append(ended, done)
		go func() { io.Copy(io.Discard, resp.Body); close(done) }()
	}
	time.Sleep(2 * keyPoll)
	for _, done := range ended {
		select {
		case <-done:
			t.Fatal("a stream ended with its key still good")
		default:
		}
	}
	next, replaced, err := NewKey(e.srv.KeyDir)
	if err != nil || !replaced || next == old {
		t.Fatal(next, replaced, err)
	}
	for _, done := range ended {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("an event stream stayed open after the key was replaced")
		}
	}
	for key, want := range map[string]int{old: 401, next: 200} {
		if resp, b := e.do("GET", "/api/hub", "", nil, map[string]string{keyHeader: key}); resp.StatusCode != want {
			t.Errorf("%d %s, want %d", resp.StatusCode, b, want)
		}
	}
}

func TestOnlyAHashOfTheKeyIsKept(t *testing.T) {
	dir := t.TempDir()
	key, _, err := NewKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, "rigroll_") || len(key) != len("rigroll_")+64 {
		t.Fatalf("key %q", key)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) != 1 || filepath.Base(files[0]) != "key.json" {
		t.Fatal(files)
	}
	b, _ := os.ReadFile(files[0])
	if strings.Contains(string(b), strings.TrimPrefix(key, "rigroll_")) {
		t.Fatalf("the key is on disk: %s", b)
	}
	if fi, _ := os.Stat(files[0]); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatal(fi.Mode())
	}
	// A missing or damaged file lets nobody in.
	for _, bad := range []string{"", "{}", `{"sha256":""}`, `{"sha256":"zz"}`, "not json"} {
		os.WriteFile(files[0], []byte(bad), 0o600)
		if HasKey(dir) {
			t.Errorf("%q counts as a key", bad)
		}
		e := &Server{Exposed: true, KeyDir: dir}
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set(keyHeader, key)
		w := httptest.NewRecorder()
		e.guard(w, req)
		if w.Code != 401 {
			t.Errorf("%q: %d", bad, w.Code)
		}
	}
}

func TestWrongKeysAreSlowedAndTheRightOneIsNot(t *testing.T) {
	var g guesses
	now := time.Now()
	for i := 1; i <= 5; i++ {
		if d := g.wait(now); d != 0 {
			t.Fatalf("wrong key %d waits %v", i, d)
		}
	}
	// Guesses sent together queue, one a second, at most 30 seconds.
	for i := 1; i <= 100; i++ {
		if d, want := g.wait(now), min(time.Duration(i)*time.Second, 30*time.Second); d != want {
			t.Fatalf("wrong key %d waits %v, want %v", 5+i, d, want)
		}
	}
	if d := g.wait(now.Add(16 * time.Minute)); d != 0 {
		t.Fatalf("after quiet time: %v", d)
	}

	e := start(t)
	key := keyed(t, e)
	ask := func(k string) (int, time.Duration) {
		at := time.Now()
		resp, _ := e.do("GET", "/api/hub", "", nil, map[string]string{keyHeader: k})
		return resp.StatusCode, time.Since(at)
	}
	// No key at all is not a guess.
	for range 8 {
		ask("")
	}
	for range 5 {
		ask("no")
	}
	if e.srv.guesses.wrong != 5 {
		t.Fatalf("%d guesses counted", e.srv.guesses.wrong)
	}
	// The sixth wrong key is held for some seconds, so that "the right one
	// does not wait for it" is an order, not a time on a busy computer.
	e.srv.guesses.mu.Lock()
	e.srv.guesses.next = time.Now().Add(3 * time.Second)
	e.srv.guesses.mu.Unlock()
	slow := make(chan time.Duration, 1)
	go func() { _, d := ask("no"); slow <- d }()
	wait(t, "the sixth wrong key is in", func() bool {
		e.srv.guesses.mu.Lock()
		defer e.srv.guesses.mu.Unlock()
		return e.srv.guesses.wrong == 6
	})
	if code, d := ask(key); code != 200 || len(slow) != 0 {
		t.Errorf("the right key: %d after %v, the wrong one answered first: %v", code, d, len(slow) != 0)
	}
	if d := <-slow; d < 900*time.Millisecond {
		t.Errorf("the sixth wrong key was answered after %v", d)
	}
}
