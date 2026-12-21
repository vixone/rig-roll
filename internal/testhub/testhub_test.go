package testhub

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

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
func TestTheTestHubStartsOnAFreePortWithItsOwnData(t *testing.T) {
	if testing.Short() {
		t.Skip("builds rig-roll")
	}
	repo, _ := filepath.Abs("../..")
	work := t.TempDir()
	// A copy of the source: embedded files cannot come through links.
	for _, e := range []string{"go.mod", "go.sum", "main.go", "internal", "templates", "factory"} {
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
	h.Stop()
	if h.Alive() {
		t.Fatal("the test hub did not stop")
	}
}
