package web

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/update"
)

func TestTheAppStatusHasTheVersion(t *testing.T) {
	e := start(t)
	u := update.New("/x/rig-roll", filepath.Join(t.TempDir(), "main.go"), nil)
	u.Running = update.Build{Revision: "d175b5e0123456789", Modified: true}
	e.srv.Update = u
	_, b := e.do("GET", "/api/app", "", nil, nil)
	var a AppStatus
	json.Unmarshal(b, &a)
	if a.Version != "d175b5e with uncommitted changes" || a.ReadyMade || !strings.Contains(string(b), `"version"`) {
		t.Fatalf("app: %s", b)
	}
}

// Settings and the Rebuild panel show the server's version, and a ready-made
// program has "How to update" where Rebuild would be.
func TestThePageShowsTheVersionAndHowToUpdate(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "setKeys") + fn(t, src, "appPop") + fn(t, src, "howtoButton") + fn(t, src, "appBusy") + fn(t, src, "appButton") + fn(t, src, "appPanel") + `
function render() {} function loadApp() {} function rebuild() {} function cancelRebuild() {} function imageButton() {}
function rebuildStep() { return ''; } function stepSecs() { return 0; } function rebuildWaits() { return ''; }
function rebuildSteps() { return null; } function short(x) { return x || ''; }
function pref() { return true; } function setPref() {} function keyRows() { return null; }
const Notification = { permission: 'default' }; const window = { Notification };
const ids = (n) => all(n, (x) => x.props && x.props.id).map((x) => x.props.id).join(',');
const byId = (n, id) => text(all(n, (x) => x.props.id === id)[0]);
const S = {};
const out = [];
S.app = { version: 'v0.1.0-beta.1', state: 'idle', newer: 0, running: {} };
out.push(byId(setKeys(), 'app-version'));
S.appOpen = true;
out.push(ids(appButton()) + ' | ' + text(appButton()).includes('Runningv0.1.0-beta.1'));
S.app = { version: 'd175b5e', readyMade: true, state: 'idle', newer: -1, error: 'This is a ready-made program.' };
S.appOpen = false; out.push(ids(appButton()) + ' | ' + text(appButton()));
S.appOpen = true; out.push(ids(appButton()) + ' | ' + byId(appButton(), 'ready-update'));
// A ready-made program pointed at a checkout (RIGROLL_SOURCE) keeps Rebuild.
S.app.source = '/src'; out.push(ids(appButton()));
S.app = null; out.push(byId(setKeys(), 'app-version'));
console.log(out.join('\n'));
`
	got := node(t, js)
	want := strings.Join([]string{
		"rig-roll versionv0.1.0-beta.1",
		"app-button,app-rebuild | true",
		"app-howto | How to update",
		"app-howto,ready-update | This is a ready-made program.",
		"app-button,app-rebuild",
		"rig-roll version…",
	}, "\n")
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
