package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/update"
)

// hostDo sends a request with the given Host and Origin headers.
func (e *env) hostDo(method, path, host, origin string, body any) (*http.Response, []byte) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, rd)
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

// In a container the server listens on every address inside and the
// browser reaches it through a published port: its Host is the allowed
// host, not the inside address. Both are served; nothing else is.
func TestTheAllowedHostIsServedAndNoOtherIs(t *testing.T) {
	e := start(t)
	e.srv.AllowHost = "127.0.0.1:4600"
	for _, host := range []string{"127.0.0.1:4600", e.host} {
		if resp, b := e.hostDo("GET", "/api/hub", host, "", nil); resp.StatusCode != 200 {
			t.Errorf("Host %q: status %d %s, want 200", host, resp.StatusCode, b)
		}
	}
	for _, host := range []string{"evil.example", "localhost:4600", "127.0.0.1:4601", "0.0.0.0:4600", "127.0.0.1", "192.168.1.20:4600"} {
		resp, b := e.hostDo("GET", "/", host, "", nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("Host %q: status %d, want 403", host, resp.StatusCode)
		}
		if !strings.Contains(string(b), "only answers at 127.0.0.1:4600") {
			t.Errorf("Host %q: the error does not name the allowed host: %s", host, b)
		}
	}
	body := func(name string) map[string]string {
		return map[string]string{"name": name, "project": e.project(), "template": "starter"}
	}
	for _, origin := range []string{"", "http://evil.example", "http://localhost:4600", "http://127.0.0.1:4601", "null", "http://0.0.0.0:4600"} {
		if resp, _ := e.hostDo("POST", "/api/factories", "127.0.0.1:4600", origin, body("X")); resp.StatusCode != http.StatusForbidden {
			t.Errorf("Origin %q: status %d, want 403", origin, resp.StatusCode)
		}
	}
	if len(e.hub.Entries()) != 0 {
		t.Fatal("a refused request made a factory")
	}
	// The browser's page, through the published port.
	resp, b := e.hostDo("POST", "/api/factories", "127.0.0.1:4600", "http://127.0.0.1:4600", body("Outside"))
	if resp.StatusCode != 200 {
		t.Fatalf("the allowed Origin: %d %s", resp.StatusCode, b)
	}
	var out struct{ ID string }
	json.Unmarshal(b, &out)
	// The command line inside the container calls on the inside address.
	if resp, b := e.hostDo("POST", "/api/factories", e.host, e.origin(), body("Inside")); resp.StatusCode != 200 {
		t.Fatalf("the inside Origin: %d %s", resp.StatusCode, b)
	}
	// The address the page shows is the one the browser uses.
	_, b = e.hostDo("GET", "/api/f/"+out.ID, "127.0.0.1:4600", "", nil)
	var v FactoryView
	json.Unmarshal(b, &v)
	if v.Address != "127.0.0.1:4600/f/"+out.ID {
		t.Errorf("address %q", v.Address)
	}
}

// Without an allowed host the server answers only at its own address, and
// says that address, as before.
func TestWithoutAnAllowedHostOnlyTheServersOwnIsServed(t *testing.T) {
	e := start(t)
	resp, b := e.hostDo("GET", "/", "127.0.0.1:4600", "", nil)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(b), "only answers at "+e.host+".") {
		t.Errorf("status %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.hostDo("POST", "/api/factories", e.host, "http://127.0.0.1:4600", map[string]string{"name": "X", "project": e.project(), "template": "starter"}); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a foreign Origin: %d", resp.StatusCode)
	}
}

// In the image a user runs without rig-roll's source, Rebuild cannot work:
// the page's Rebuild and the Lead's hub_rebuild both say so in plain words,
// and /api/app tells the page it runs in a container.
func TestAContainerWithoutSourceSaysHowToUpdate(t *testing.T) {
	e := start(t)
	u := update.New("/usr/local/bin/rig-roll", "", nil)
	u.Container = true
	e.srv.Update, e.srv.Container = u, true
	id := e.create("Team")
	want := "This container has no rig-roll source to build from. Update by rebuilding the image: git pull, then docker compose up --build."
	code, msg := e.tool(id, "lead", "hub_rebuild", map[string]any{})
	if code != http.StatusConflict || msg != want {
		t.Fatalf("hub_rebuild: %d %q", code, msg)
	}
	resp, b := e.do("POST", "/api/app/rebuild", e.origin(), nil, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), want) {
		t.Fatalf("rebuild: %d %s", resp.StatusCode, b)
	}
	_, b = e.do("GET", "/api/app", "", nil, nil)
	var a AppStatus
	json.Unmarshal(b, &a)
	if !a.Container || a.Source != "" || a.Error != want {
		t.Fatalf("app: %s", b)
	}
	// Outside a container the page is not told it is in one.
	e.srv.Container = false
	_, b = e.do("GET", "/api/app", "", nil, nil)
	if strings.Contains(string(b), `"container"`) {
		t.Fatalf("app outside: %s", b)
	}
}

// dockerJS is the top bar's build button and the file row, cut from the
// page, with what they call stubbed.
func dockerJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	consts := regexp.MustCompile(`(?m)^const DOCKER_[A-Z]+ = .*$`).FindAllString(src, -1)
	if len(consts) != 3 {
		t.Fatalf("the page has %d DOCKER_ texts, want 3", len(consts))
	}
	return treeJS + strings.Join(consts, "\n") + "\n" + fn(t, src, "imageButton") + fn(t, src, "appButton") + fn(t, src, "appPanel") + fn(t, src, "fileRow") + `
function render() {} function toast() {} function loadApp() {} function rebuild() {} function cancelRebuild() {}
function rebuildStep() { return 'Building…'; } function stepSecs() { return 0; } function rebuildWaits() { return ''; }
function rebuildSteps() { return null; } function workingCount() { return 0; } function short(x) { return x || ''; }
const ids = (n) => all(n, (x) => x.props && x.props.id).map((x) => x.props.id).join(',');
const S = { revealed: {}, fid: 'f', fac: { revealLabel: '' } };
`
}

// Inside a container the page says what works another way: Update means
// rebuilding the image (when there is no source), Show in folder does not
// work, and no browser is opened for you. Outside, the usual controls show.
func TestThePageSaysWhatWorksAnotherWayInDocker(t *testing.T) {
	js := dockerJS(t) + `
const out = [];
// A user's container: no source.
S.app = { container: true, state: 'idle', newer: -1, error: 'This container has no rig-roll source to build from.' };
out.push('image ' + ids(appButton()) + ' | ' + appButton().kids[0].props.title);
S.appOpen = true;
out.push('open ' + ids(appButton()) + ' | ' + text(all(appButton(), (n) => n.props.id === 'docker-update')[0]));
S.appOpen = false;
out.push('row ' + text(fileRow('/projects/a/x.md')));
// The development way: a container with rig-roll's checkout keeps Rebuild.
S.app = { container: true, source: '/rig-roll', state: 'idle', newer: 0, running: {} };
S.appOpen = true;
out.push('dev ' + ids(appButton()) + ' | ' + text(all(appButton(), (n) => n.props.id === 'docker-browser')[0]));
// Outside Docker: Rebuild, Show in folder, and no Docker words.
S.app = { state: 'idle', newer: 0, running: {} };
out.push('mac ' + ids(appButton()));
S.fac.revealLabel = 'Show in Finder';
out.push('row ' + text(fileRow('/p/x.md')));
S.fac.revealLabel = ''; out.push('nodesk ' + JSON.stringify(text(fileRow('/p/x.md'))));
console.log(out.join('\n'));
`
	got := node(t, js)
	want := strings.Join([]string{
		"image app-image | Update by rebuilding the image: git pull, then docker compose up --build",
		"open app-image,docker-update,docker-browser | Update by rebuilding the image: git pull, then docker compose up --build.",
		"row /projects/a/x.mdShow in folder does not work inside Docker. Open the project folder on your computer.",
		"dev app-button,docker-browser,app-rebuild | rig-roll runs inside Docker, so it cannot open a browser for you. Open the addresses members give you in your own browser: design mocks open there, other pages served inside the container do not.",
		"mac app-button,app-rebuild",
		"row /p/x.mdShow in Finder",
		`nodesk "/p/x.md"`,
	}, "\n")
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
