package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

// hubOn is a hub with a server of its own, as rig-roll serve makes one: the
// server answers from before the teams are opened until after they closed.
func hubOn(t *testing.T, home string) (*hub.Hub, *httptest.Server, func(path string) string) {
	t.Helper()
	ts := httptest.NewUnstartedServer(nil)
	host := ts.Listener.Addr().String()
	h, err := hub.New(hub.Options{Home: home, Templates: map[string]fs.FS{"starter": os.DirFS("../../templates/starter")}, Order: []string{"starter"},
		URL: "http://" + host, AgentKey: []byte("test key")})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Hub: h, Token: "secret", Host: host}
	ts.Config.Handler = s.Handler()
	ts.Start()
	t.Cleanup(func() { ts.Close(); h.Close() })
	e := &env{t: t, ts: ts, host: host, hub: h, srv: s}
	return h, ts, func(path string) string {
		_, b := e.do("GET", path, "", nil, nil)
		return string(b)
	}
}

func shownError(t *testing.T, overview string) string {
	t.Helper()
	var o struct{ Factories []struct{ Error string } }
	if err := json.Unmarshal([]byte(overview), &o); err != nil || len(o.Factories) != 1 {
		t.Fatalf("%v: %s", err, overview)
	}
	return o.Factories[0].Error
}

// Two rig-rolls with the same team: the second one's page says where the
// team is open. When the first closes its teams, with its server still
// answering as in a rebuild's restart, the next one opens the team.
func TestTheSecondHubSaysWhereTheTeamIsOpen(t *testing.T) {
	pitest.Use(t)
	e := start(t)
	project := e.project()
	home := func() string {
		dir := t.TempDir()
		b, _ := json.Marshal([]hub.Entry{{ID: "one", Name: "One", Project: project}})
		os.WriteFile(filepath.Join(dir, "registry.json"), b, 0o644)
		return dir
	}
	first, ts, _ := hubOn(t, t.TempDir())
	if _, err := first.Create(hub.CreateRequest{Name: "One", Project: project, Template: "starter"}); err != nil {
		t.Fatal(err)
	}
	port := ts.URL[strings.LastIndex(ts.URL, ":")+1:]
	second, _, get := hubOn(t, home())
	second.Start()
	if got := shownError(t, get("/api/hub")); got != "This team is open in another rig-roll at port "+port+"." {
		t.Fatalf("the second hub's page says %q", got)
	}
	if first.Factory("one") == nil {
		t.Fatal("the first hub lost the team")
	}

	// The second hub does not delete the files of a team at work in the first.
	why := "This team is open in another rig-roll at port " + port + ", so its files are not deleted."
	if r, err := second.RemovalPreview("one"); err != nil || r.Refused != why {
		t.Fatalf("the preview: %+v %v", r, err)
	}
	var re *hub.RefusedError
	if err := second.RemoveWithFiles("one"); !errors.As(err, &re) || re.Why != why {
		t.Fatalf("deleting the files: %v", err)
	}
	for _, p := range []string{"state.json", "hub.lock"} {
		if _, err := os.Stat(filepath.Join(factory.StateDir(project), p)); err != nil {
			t.Fatal(err)
		}
	}
	if got := shownError(t, get("/api/hub")); !strings.Contains(got, port) {
		t.Fatalf("the second hub forgot the team: %q", got)
	}

	first.Close()
	third, _, get := hubOn(t, home())
	third.Start()
	if got := shownError(t, get("/api/hub")); got != "" {
		t.Fatalf("after the restart: %q", got)
	}
	third.Close()

	// The page also says why a team from a newer rig-roll stays closed.
	p := filepath.Join(filepath.Dir(factory.DefDir(project)), "state.json")
	newer := fmt.Sprintf(`{"format": %d}`, factory.FileFormat+1)
	if err := os.WriteFile(p, []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	fourth, _, get := hubOn(t, home())
	fourth.Start()
	if got := shownError(t, get("/api/hub")); !strings.Contains(got, fmt.Sprintf("from a newer rig-roll (format %d; this one reads up to %d). Update rig-roll.", factory.FileFormat+1, factory.FileFormat)) {
		t.Fatalf("a newer team: %q", got)
	}
	if b, _ := os.ReadFile(p); string(b) != newer {
		t.Fatalf("state.json was written: %s", b)
	}
}
