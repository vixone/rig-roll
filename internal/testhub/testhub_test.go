package testhub

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

func TestTheBrowserOpensOnlyTheTestHub(t *testing.T) {
	allowed := []string{"http://127.0.0.1:5123"}
	for _, ok := range []string{"http://127.0.0.1:5123/", "http://127.0.0.1:5123/#/f/x"} {
		if err := CheckURL(ok, allowed); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"https://example.com", "http://127.0.0.1:4600/", "http://localhost:4600", "file:///etc/passwd", "javascript:alert(1)", "http://127.0.0.1.evil.com:5123/", "127.0.0.1:5123"} {
		if err := CheckURL(bad, allowed); err == nil {
			t.Errorf("%s was let through", bad)
		}
	}
	// What the owner adds is let through, but only on this computer.
	if err := CheckURL("http://localhost:3000/x", append(allowed, "http://localhost:3000")); err != nil {
		t.Error(err)
	}
	if err := CheckURL("http://example.com/", append(allowed, "http://example.com")); err == nil {
		t.Error("another host was let through because the list named it")
	}
}

func TestBrowserArgs(t *testing.T) {
	allowed := []string{"http://127.0.0.1:5123"}
	args := func(c Call) ([]string, error) { return Args("rr-x", "/c.json", "/shots", c, allowed) }
	a, err := args(Call{Action: "open"})
	if err != nil || strings.Join(a, " ") != "-s=rr-x open http://127.0.0.1:5123/ --config=/c.json" {
		t.Fatalf("open: %v %v", a, err)
	}
	if _, err := args(Call{Action: "fill", Target: "e5", Text: "- a list line"}); err != nil {
		t.Fatalf("a list line was refused: %v", err)
	}
	a, err = args(Call{Action: "screenshot", Name: "settings"})
	if err != nil || a[len(a)-1] != "--filename="+filepath.Join("/shots", "settings.png") {
		t.Fatalf("screenshot: %v %v", a, err)
	}
	for _, bad := range []Call{
		{Action: "goto", URL: "https://example.com"},
		{Action: "attach"},
		{Action: "run-code", Code: "x"},
		{Action: "click", Target: "--config=/x"},
		{Action: "screenshot", Name: "../../etc/x"},
		{Action: "eval", Code: "() => location.href = 'https://example.com'"},
		{Action: "eval", Code: "() => window.open('http://x')"},
		{Action: "click"},
		{Action: "fill", Target: "e5", Text: "--config=/x"},
	} {
		if a, err := args(bad); err == nil {
			t.Errorf("%+v was let through: %v", bad, a)
		}
	}
	if _, err := Args("rr-x", "/c.json", "/shots", Call{Action: "open"}, nil); err == nil {
		t.Error("the browser opened with no test hub")
	}
}

func TestTheConfigHoldsTheBrowserToTheAllowedOrigins(t *testing.T) {
	p := filepath.Join(t.TempDir(), "browser.json")
	if err := WriteConfig(p, "out", []string{"http://127.0.0.1:5123"}); err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Browser struct{ Isolated bool }
		Network struct{ AllowedOrigins []string }
	}
	b, _ := os.ReadFile(p)
	json.Unmarshal(b, &cfg)
	if !cfg.Browser.Isolated || len(cfg.Network.AllowedOrigins) != 1 || cfg.Network.AllowedOrigins[0] != "http://127.0.0.1:5123" {
		t.Fatalf("config: %s", b)
	}
}

// The test hub is built from a worktree and starts on a free port with its
// own data folder, never the owner's.
//
// Over the guard's 3 s line: it copies the source, builds rig-roll from the
// copy and starts it.
func TestTheTestHubStartsOnAFreePortWithItsOwnData(t *testing.T) {
	if testing.Short() {
		t.Skip("builds rig-roll")
	}
	repo, _ := filepath.Abs("../..")
	work := t.TempDir()
	// A copy of the source: embedded files cannot come through links.
	for _, e := range []string{"go.mod", "go.sum", "main.go", "clone_cli.go", "server_cli.go", "internal", "templates", "factory"} {
		if out, err := exec.Command("cp", "-R", filepath.Join(repo, e), filepath.Join(work, e)).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	owner := t.TempDir()
	t.Setenv("RIGROLL_HOME", owner)
	if _, err := Start(work, LayoutOf(work).Home); err == nil {
		t.Fatal("the test hub started on the owner's data folder")
	}
	h, err := Start(work, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Stop()
	if !strings.HasPrefix(h.URL, "http://127.0.0.1:") || strings.HasSuffix(h.URL, ":4600") {
		t.Fatalf("url %s", h.URL)
	}
	if _, err := os.Stat(filepath.Join(work, Folder, "home", "server.json")); err != nil {
		t.Fatal("the test hub's own data folder has no server.json")
	}
	if _, err := os.Stat(filepath.Join(owner, "server.json")); err == nil {
		t.Fatal("the test hub wrote into the owner's data folder")
	}
	resp, err := http.Get(h.URL + "/api/hub")
	if err != nil {
		t.Fatal(err)
	}
	var hub struct {
		Factories []struct{ Name string } `json:"factories"`
	}
	json.NewDecoder(resp.Body).Decode(&hub)
	resp.Body.Close()
	b, _ := json.Marshal(hub)
	if !strings.Contains(string(b), "Test team") {
		t.Fatalf("the test hub has no test team: %s", b)
	}
	// A new test hub starts with seed tasks and notes.
	var fid struct {
		Factories []struct{ ID string } `json:"factories"`
	}
	json.Unmarshal(b, &fid)
	resp, err = http.Get(h.URL + "/api/hub")
	if err == nil {
		json.NewDecoder(resp.Body).Decode(&fid)
		resp.Body.Close()
	}
	if len(fid.Factories) == 0 {
		t.Fatal("no factory id")
	}
	body := func(path string) string {
		resp, err := http.Get(h.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf strings.Builder
		io.Copy(&buf, resp.Body)
		return buf.String()
	}
	if got := body("/api/f/" + fid.Factories[0].ID); !strings.Contains(got, seedTasks[0]) || !strings.Contains(got, seedTasks[3]) {
		t.Errorf("the seed tasks are missing: %.400s", got)
	}
	if got, err := os.ReadFile(filepath.Join(h.Project, ".rig-roll", "notes", "builder.json")); err != nil || !strings.Contains(string(got), "go vet") {
		t.Errorf("the seed notes are missing: %v %s", err, got)
	}
	checkLanes(t, h.URL)
	// The stages that stay running do not hold up the stop.
	at := time.Now()
	h.Stop()
	if h.Alive() {
		t.Fatal("the test hub did not stop")
	}
	if d := time.Since(at); d > 20*time.Second {
		t.Errorf("the test hub took %s to stop", d)
	}
	// Started again, it keeps its tasks and its stages run on.
	if h, err = Start(work, owner); err != nil {
		t.Fatal(err)
	}
	defer h.Stop()
	a, err := seedAPIAt(h.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.wait(time.Now().Add(seedTimeout), laneSeeds...); err != nil {
		t.Errorf("after a restart: %v", err)
	}
	checkLanes(t, h.URL)
}

// checkLanes looks for a task in each lane past the plan approval: one
// being built, one being reviewed, one with an open merge card and one done
// with its criteria marked.
func checkLanes(t *testing.T, url string) {
	t.Helper()
	a, err := seedAPIAt(url)
	if err != nil {
		t.Fatal(err)
	}
	b, err := a.board()
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range seedTasks {
		if c := b[title]; c.Lane != "owner" || !c.ForYou {
			t.Errorf("%q does not wait at its plan card: %+v", title, c)
		}
	}
	in := map[string]string{}
	for _, c := range b {
		if c.Lane != "owner" {
			in[c.Lane] = c.ID
		}
	}
	if len(b) != 8 || len(in) != 4 {
		t.Fatalf("the board: %+v", b)
	}
	type item struct {
		Decisions []struct{ Kind, Answer string }
		Run       struct{ Criteria []struct{ Text, Mark string } }
	}
	read := func(lane string) (it item) {
		if in[lane] == "" {
			t.Fatalf("no task in %s: %+v", lane, b)
		}
		if err := a.call("GET", a.team+"/items/"+in[lane], nil, &it); err != nil {
			t.Fatal(err)
		}
		return it
	}
	read("build")
	read("review")
	if ds := read("merging").Decisions; len(ds) != 1 || ds[0].Kind != "merge" || ds[0].Answer != "" {
		t.Errorf("no open merge card: %+v", ds)
	}
	cs := read("done").Run.Criteria
	if len(cs) != 2 || cs[0].Mark != "met" || cs[1].Mark != "met" {
		t.Errorf("the done task's criteria: %+v", cs)
	}
}

// The seed tasks go in as the owner's page would send them: to the Lead, as
// new tasks, with the page's Origin.
func TestSeedTasksGoToTheLeadWithThePagesOrigin(t *testing.T) {
	var got []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/hub" {
			w.Write([]byte(`{"factories":[{"id":"f1"}]}`))
			return
		}
		var in struct {
			Member, Text string
			New          bool
		}
		json.NewDecoder(r.Body).Decode(&in)
		if r.URL.Path != "/api/f/f1/say" || r.Header.Get("Origin") != srv.URL || in.Member != "lead" || !in.New {
			w.WriteHeader(403)
			return
		}
		got = append(got, in.Text)
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	if err := seedTasksAt(srv.URL); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(seedTasks) {
		t.Fatalf("tasks %v", got)
	}
	dir := t.TempDir()
	if err := writeNotes(dir); err != nil {
		t.Fatal(err)
	}
	var ns []struct{ ID, Text string }
	b, _ := os.ReadFile(filepath.Join(dir, ".rig-roll", "notes", "builder.json"))
	if json.Unmarshal(b, &ns) != nil || len(ns) != 3 || ns[0].ID != "N-1" {
		t.Fatalf("notes %s", b)
	}
}
