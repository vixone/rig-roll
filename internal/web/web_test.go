package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/gittest"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

var git = gittest.Run

var wait = pitest.Wait

type env struct {
	t    *testing.T
	ts   *httptest.Server
	host string
	hub  *hub.Hub
	srv  *Server
	log  string // the fake Pi's log of what members were sent
}

// listen is a test server that has its address and does not answer yet.
func listen() *httptest.Server { return httptest.NewUnstartedServer(nil) }

// serveOn starts s on ts, which closes when the test ends. A test registers
// what must close after the server before it calls this.
func serveOn(t *testing.T, ts *httptest.Server, s *Server) *env {
	s.Host = ts.Listener.Addr().String()
	ts.Config.Handler = s.Handler()
	ts.Start()
	t.Cleanup(ts.Close)
	return &env{t: t, ts: ts, host: s.Host, hub: s.Hub, srv: s}
}

func serve(t *testing.T, s *Server) *env { return serveOn(t, listen(), s) }

// start runs a server with the starter template and one factory on a
// fresh git project.
func start(t *testing.T) *env { return startTemplate(t, "starter", "../../templates/starter") }

// startTemplate is start with the template name, read from dir.
func startTemplate(t *testing.T, name, dir string) *env {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	pitest.Use(t)
	h, err := hub.New(hub.Options{Home: t.TempDir(), Templates: map[string]fs.FS{name: os.DirFS(dir)}, Order: []string{name},
		URL: "http://127.0.0.1:1", AgentKey: []byte("test key")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return serve(t, &Server{Hub: h, Token: "secret"})
}

func (e *env) project() string {
	dir := e.t.TempDir()
	gittest.Repo(e.t, dir)
	return dir
}

func (e *env) do(method, path, origin string, body any, hdr map[string]string) (*http.Response, []byte) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, rd)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func (e *env) origin() string { return "http://" + e.host }

func (e *env) create(name string) string {
	e.t.Helper()
	resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": name, "project": e.project(), "template": "starter"}, nil)
	if resp.StatusCode != 200 {
		e.t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	var out struct{ ID string }
	json.Unmarshal(b, &out)
	return out.ID
}

func TestAnotherHostIsRefused(t *testing.T) {
	e := start(t)
	// 127.0.0.1:4600 is served only when it is the allowed host.
	for _, host := range []string{"evil.example", "localhost:" + strings.Split(e.host, ":")[1], "127.0.0.1", "127.0.0.1:4600"} {
		resp, b := e.hostDo("GET", "/", host, "", nil)
		if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(b), "only answers at "+e.host+".") {
			t.Errorf("Host %q: status %d %s, want 403 naming the server's own address", host, resp.StatusCode, b)
		}
	}
}

func TestChangeWithoutOwnOriginIsRefused(t *testing.T) {
	e := start(t)
	body := map[string]string{"name": "X", "project": e.project(), "template": "starter"}
	for _, origin := range []string{"", "http://evil.example", "http://localhost:4600", "http://127.0.0.1:4600", "null"} {
		resp, b := e.do("POST", "/api/factories", origin, body, nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("Origin %q: status %d, want 403", origin, resp.StatusCode)
		}
		if !strings.Contains(string(b), "error") {
			t.Errorf("Origin %q: no JSON error: %s", origin, b)
		}
	}
	if len(e.hub.Entries()) != 0 {
		t.Fatal("a refused request made a factory")
	}
	if resp, _ := e.do("PATCH", "/api/f/x/config", "http://evil.example", map[string]string{}, nil); resp.StatusCode != 403 {
		t.Errorf("PATCH with a foreign Origin: %d", resp.StatusCode)
	}
	// The page's own origin passes.
	if resp, b := e.do("POST", "/api/factories", e.origin(), body, nil); resp.StatusCode != 200 {
		t.Fatalf("own origin: %d %s", resp.StatusCode, b)
	}
}

func TestShutdownNeedsTheToken(t *testing.T) {
	e := start(t)
	if resp, _ := e.do("POST", "/api/shutdown", "", nil, nil); resp.StatusCode != 403 {
		t.Errorf("without token: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", "/api/shutdown", "", nil, map[string]string{"X-Rigroll-Token": "wrong"}); resp.StatusCode != 403 {
		t.Errorf("wrong token: %d", resp.StatusCode)
	}
}

func TestPageHasTheContentPolicy(t *testing.T) {
	e := start(t)
	for _, p := range []string{"/", "/f/anything"} {
		resp, b := e.do("GET", p, "", nil, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d", p, resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Security-Policy"); got != csp {
			t.Errorf("%s: csp %q", p, got)
		}
		if !bytes.Contains(b, []byte("<title>rig-roll</title>")) {
			t.Errorf("%s: not the page", p)
		}
	}
	// Nothing in the page is loaded from another host.
	clean := bytes.ReplaceAll(page, []byte("'http://www.w3.org/2000/svg'"), nil)                 // a namespace name, not a load
	for _, link := range []string{"'https://t.me/'", "'https://web.telegram.org/k/#?tgaddr='"} { // links the owner follows, not loads
		clean = bytes.ReplaceAll(clean, []byte(link), nil)
	}
	for _, bad := range []string{"http://", "https://", "//fonts.", "innerHTML"} {
		if bytes.Contains(clean, []byte(bad)) {
			t.Errorf("the page contains %q", bad)
		}
	}
	resp, _ := e.do("GET", "/fonts/geist-latin-400-normal.woff2", "", nil, nil)
	if resp.StatusCode != 200 {
		t.Errorf("font: %d", resp.StatusCode)
	}
}

func TestCreateListsTheFactoryOnce(t *testing.T) {
	e := start(t)
	dir := e.project()
	body := map[string]string{"name": "Notes", "project": dir, "template": "starter"}
	if resp, b := e.do("POST", "/api/factories", e.origin(), body, nil); resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("POST", "/api/factories", e.origin(), body, nil); resp.StatusCode == 200 || !strings.Contains(string(b), "One folder has one factory") {
		t.Fatalf("second factory on the same folder: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": "X", "project": filepath.Join(dir, "README.md")}, nil); resp.StatusCode != 400 || !strings.Contains(string(b), "is a file") {
		t.Fatalf("a file as the folder: %d %s", resp.StatusCode, b)
	}
	_, b := e.do("GET", "/api/hub", "", nil, nil)
	var o hub.Overview
	json.Unmarshal(b, &o)
	if len(o.Factories) != 1 || o.Factories[0].ID != "notes" || len(o.Factories[0].Members) != 4 {
		t.Fatalf("hub: %s", b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".rig-roll", "factory", "factory.yaml")); err != nil {
		t.Fatal(err)
	}
}

type sseEvent struct {
	id   string
	data map[string]any
}

// readSSE reads events until n have arrived or the time is up.
func readSSE(t *testing.T, e *env, path, last string, n int) []sseEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.ts.URL+path, nil)
	if last != "" {
		req.Header.Set("Last-Event-ID", last)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out []sseEvent
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	var cur sseEvent
	for len(out) < n && sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "id: "):
			cur.id = line[4:]
		case strings.HasPrefix(line, "data: "):
			json.Unmarshal([]byte(line[6:]), &cur.data)
		case line == "" && cur.data != nil:
			out = append(out, cur)
			cur = sseEvent{}
		}
	}
	return out
}

func TestEventsResumeAfterLastEventID(t *testing.T) {
	e := start(t)
	id := e.create("Notes")
	for i := 0; i < 2; i++ {
		resp, b := e.do("POST", "/api/f/"+id+"/say", e.origin(), map[string]string{"member": "builder", "text": "hello " + strconv.Itoa(i)}, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("say: %d %s", resp.StatusCode, b)
		}
		f := e.hub.Factory(id)
		wait(t, "the answer to hello "+strconv.Itoa(i), func() bool {
			return slices.ContainsFunc(f.Since(0), func(ev factory.Event) bool {
				return ev.Kind == "text" && strings.Contains(ev.Text, "hello "+strconv.Itoa(i))
			})
		})
	}
	all := e.hub.Factory(id).Since(0)
	if len(all) < 4 {
		t.Fatalf("only %d events", len(all))
	}
	first := readSSE(t, e, "/api/f/"+id+"/events", "", len(all))
	if len(first) != len(all) {
		t.Fatalf("got %d events, want %d", len(first), len(all))
	}
	// Resume from the middle: only the later events come.
	mid := first[len(first)/2]
	rest := readSSE(t, e, "/api/f/"+id+"/events", mid.id, len(all)-len(first)/2-1)
	if len(rest) != len(all)-len(first)/2-1 {
		t.Fatalf("resumed with %d events, want %d", len(rest), len(all)-len(first)/2-1)
	}
	if rest[0].id != first[len(first)/2+1].id {
		t.Fatalf("resumed at %s, want %s", rest[0].id, first[len(first)/2+1].id)
	}
	// An id from an earlier server life starts again from the beginning, after a reset.
	again := readSSE(t, e, "/api/f/"+id+"/events", "oldepoch-3", len(all)+1)
	if len(again) != len(all)+1 || again[0].data["kind"] != "reset" {
		t.Fatalf("after a restart: %d events, first %v", len(again), again[0].data)
	}
}

func TestRebuildIsOriginCheckedAndSaysWhenItCannotBuild(t *testing.T) {
	e := start(t)
	if resp, _ := e.do("POST", "/api/app/rebuild", "http://evil.example", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("rebuild from another origin: %d", resp.StatusCode)
	}
	if resp, _ := e.do("POST", "/api/app/rebuild", "", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("rebuild without an origin: %d", resp.StatusCode)
	}
	resp, b := e.do("GET", "/api/app", "", nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "cannot build itself") {
		t.Fatalf("status: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do("POST", "/api/app/rebuild", e.origin(), nil, nil); resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("rebuild without an updater: %d", resp.StatusCode)
	}
}

func TestContinueIsOriginCheckedAndSaysWhatIsWrong(t *testing.T) {
	e := start(t)
	id := e.create("Cont")
	path := "/api/f/" + id + "/items/T-9/continue"
	if resp, _ := e.do("POST", path, "http://evil.example", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Origin: %d", resp.StatusCode)
	}
	resp, b := e.do("POST", path, e.origin(), nil, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "There is no item T-9.") {
		t.Fatalf("unknown task: %d %s", resp.StatusCode, b)
	}
}

// /say with about still reaches the Lead (its tools and older pages may
// send it), and no longer names a copy: the box under an open task is gone
// (T-134), so nothing picks who gets a reply in a task.
func TestSayInATaskStillWorks(t *testing.T) {
	e := start(t)
	id := e.create("Notes")
	resp, b := e.do("POST", "/api/f/"+id+"/say", e.origin(), map[string]any{"member": "lead", "text": "Build the parser", "new": true}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	var made struct{ Item string }
	json.Unmarshal(b, &made)
	if made.Item == "" {
		t.Fatalf("no item made: %s", b)
	}
	resp, b = e.do("POST", "/api/f/"+id+"/say", e.origin(), map[string]any{"member": "lead", "text": "and the printer", "about": made.Item}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("say in a task: %d %s", resp.StatusCode, b)
	}
}

// A spec folder that could never start is refused with the sentence the
// new-team window shows (launch() puts the 400's error in nf.error).
func TestCreateRefusesASpecThatCannotStart(t *testing.T) {
	e := start(t)
	dir := e.project()
	spec := t.TempDir()
	os.WriteFile(filepath.Join(spec, "factory.yaml"), []byte("schemaVersion: \"0.1\"\nname: Spec\nrepositories:\n  - owner: any\n    name: any\nworkerDefaults:\n  model: included\n"), 0o644)
	os.MkdirAll(filepath.Join(spec, "workers", "lead"), 0o755)
	os.WriteFile(filepath.Join(spec, "workers", "lead", "worker.md"), []byte("---\nworkerRole: foreman\n---\n## Role\n\nYou lead.\n"), 0o644)
	resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": "Warp", "project": dir, "specDir": spec}, nil)
	var got struct{ Error string }
	json.Unmarshal(b, &got)
	if resp.StatusCode != 400 || got.Error != "The factory has no blueprint with a start, so rig-roll does not know who goes first." {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".rig-roll")); !os.IsNotExist(err) {
		t.Fatal("the project was written to")
	}
}
