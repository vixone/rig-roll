package factory

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// In Docker a server's mock takes a published place as a local mock does, so
// the two share them.
func TestAServersMockAndALocalOneShareDockersPlaces(t *testing.T) {
	skill := fakeImpeccable(t)
	os.WriteFile(filepath.Join(skill, "scripts", "impeccable"), []byte(portLauncher), 0o755)
	_, first := dockerPorts(t)
	pitest.Use(t)
	f, _ := dockerTeam(t)
	port := func(ln net.Listener) int { return ln.Addr().(*net.TCPAddr).Port }
	start := func() string {
		t.Helper()
		out, err := f.Design("lead", "start", "index.html", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	start() // the local mock holds the first place
	site, helper, err := ListenMock(true)
	if err != nil || port(site) != first+2 || port(helper) != first+3 {
		t.Fatal(err, port(site), port(helper))
	}
	// The owner reads this one: no tool's command in it.
	if _, _, err := ListenMock(true); err == nil || !strings.Contains(err.Error(), "by itself") || strings.Contains(err.Error(), "design stop") {
		t.Fatal(err)
	}

	f.Design("lead", "stop", "", "", nil)
	site.Close()
	helper.Close()
	site, helper, err = ListenMock(true) // now a server's holds it
	if err != nil || port(site) != first {
		t.Fatal(err)
	}
	defer site.Close()
	defer helper.Close()
	if out := start(); !strings.Contains(out, "http://127.0.0.1:"+strconv.Itoa(first+2)+"/index.html") {
		t.Fatal(out)
	}
}

func TestATeamsSummaryNamesItsMockButNotItsToken(t *testing.T) {
	fakeImpeccable(t)
	pitest.Use(t)
	f := openTeam(t, designTeam(t))
	t.Cleanup(f.Close)
	if s := f.Summary(); !s.MockRelay || s.Mock != nil {
		t.Fatalf("%+v", s.Mock)
	}
	for _, a := range [][2]string{{"write", "<body>x</body>"}, {"start", ""}} {
		if _, err := f.Design("lead", a[0], "index.html", a[1], nil); err != nil {
			t.Fatal(err)
		}
	}
	s := f.Summary()
	f.design.mu.Lock()
	token := f.design.token
	f.design.mu.Unlock()
	b, _ := json.Marshal(s)
	if s.Mock == nil || s.Mock.Port == 0 || s.Mock.Page != "index.html" || s.Mock.Shows != 1 || token == "" || strings.Contains(string(b), token) {
		t.Fatalf("%+v token %q", s.Mock, token)
	}
	f.Design("lead", "stop", "", "", nil)
	if m := f.Summary().Mock; m != nil {
		t.Fatalf("%+v after stop", m)
	}
}
