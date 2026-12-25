package web

// Making a crew for a team over HTTP (T-267).

import (
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

func TestMakingACrewOverHTTP(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	pitest.Use(t)
	projects := filepath.Join(t.TempDir(), "projects")
	h, err := hub.New(hub.Options{Home: t.TempDir(), Projects: projects, Templates: map[string]fs.FS{"workers": os.DirFS("../../templates/workers")}, Order: []string{"workers"}})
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
	if resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": "App", "project": e.project(), "template": "workers"}, nil); resp.StatusCode != 200 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}

	var plan hub.CrewPlan
	resp, b := e.do("GET", "/api/f/app/crew?name=App+crew", "", nil, nil)
	json.Unmarshal(b, &plan)
	if resp.StatusCode != 200 || plan.Folder != filepath.Join(projects, "app-crew") || plan.Refused != "" {
		t.Fatalf("preview: %d %s", resp.StatusCode, b)
	}
	req := map[string]string{"name": "App crew", "template": "workers", "prompt": "Build what you are given."}
	if resp, _ := e.do("POST", "/api/f/app/crew", "http://evil.example", req, nil); resp.StatusCode != 403 {
		t.Fatalf("another origin: %d", resp.StatusCode)
	}
	if resp, b := e.do("POST", "/api/f/app/crew", e.origin(), map[string]string{"template": "workers", "prompt": "Build."}, nil); resp.StatusCode != 400 || !strings.Contains(string(b), "name") {
		t.Fatalf("no name: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do("GET", "/api/f/none/crew", "", nil, nil); resp.StatusCode != 404 {
		t.Fatalf("no team: %d", resp.StatusCode)
	}
	resp, b = e.do("POST", "/api/f/app/crew", e.origin(), req, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"id":"app-crew"`) || len(h.Links()) != 1 {
		t.Fatalf("make: %d %s", resp.StatusCode, b)
	}
	if relayed("GET", "f/app/crew") || relayed("POST", "f/app/crew") {
		t.Fatal("a server's team gets a crew through this computer")
	}
}

// Work is handed over by name, so the window never offers a taken one.
func TestACrewIsOfferedAFreeName(t *testing.T) {
	got := node(t, fn(t, pageScript(t), "crewName")+`
const S = { cw: { fid: 'a', name: null } };
const crewTeams = () => [{ id: 'a', name: 'App' }, { id: 'b', name: 'app Crew' }, { id: 'c', name: 'App crew 2' }];
console.log(crewName()); S.cw.name = 'Mine'; console.log(crewName());
`)
	if strings.TrimSpace(got) != "App crew 3\nMine" {
		t.Errorf("names: %q", got)
	}
}
