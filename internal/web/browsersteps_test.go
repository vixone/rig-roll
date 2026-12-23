package web

import (
	"io/fs"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

// A member's steps reach the browser: with no test hub the first one fails
// and the second is named as not run.
func TestBrowserStepsReachTheFactory(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	pitest.Use(t)
	// rig-roll's own team, whose builder has a browser.
	h, err := hub.New(hub.Options{Home: t.TempDir(), Templates: map[string]fs.FS{"rig-roll": os.DirFS("../../factory")}, Order: []string{"rig-roll"},
		URL: "http://127.0.0.1:1", AgentKey: []byte("test key")})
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
	resp, b := e.do("POST", "/api/factories", e.origin(), map[string]string{"name": "Steps", "project": e.project(), "template": "rig-roll"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do("POST", "/api/agent/browser", "", map[string]any{"action": "steps", "steps": []map[string]any{{"action": "open"}, {"action": "resize", "width": 400, "height": 900}}},
		map[string]string{"Authorization": "Bearer " + h.AgentToken("steps", "builder"), "X-Rigroll-Factory": "steps", "X-Rigroll-Member": "builder"})
	if resp.StatusCode != 200 || !strings.Contains(string(b), "Stopped at step 1 of 2") || !strings.Contains(string(b), "Not run: 2. resize 400×900") {
		t.Fatalf("steps: %d %s", resp.StatusCode, b)
	}
}
