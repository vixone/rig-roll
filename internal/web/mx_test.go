package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

// fakeMx puts a fake mx first on PATH and takes every real one off it, so
// no test reaches a real mission store; present false leaves no mx at all.
func fakeMx(t *testing.T, present bool) {
	t.Helper()
	var keep []string
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(d, "mx")); err == nil {
			continue
		}
		keep = append(keep, d)
	}
	if present {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "mx"), []byte("#!/bin/sh\necho \"ARGS:$*\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		keep = append([]string{dir}, keep...)
	}
	t.Setenv("PATH", strings.Join(keep, string(os.PathListSeparator)))
	t.Setenv("MX_DB", filepath.Join(t.TempDir(), "mx.db"))
	// MX_BIN wins over ~/.local/bin/mx and PATH: the fake, or no file.
	t.Setenv("MX_BIN", filepath.Join(keep[0], "mx"))
	if !present {
		t.Setenv("MX_BIN", filepath.Join(t.TempDir(), "mx"))
	}
}

func TestTheMissionStoreTools(t *testing.T) {
	fakeMx(t, true)
	e := &leadEnv{env: start(t)}
	e.id = e.create("Mission")
	path := "/api/f/" + e.id + "/config"
	if resp, b := e.do("PATCH", path, e.origin(), map[string]any{"mission": "not an id"}, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "like mission-abcd") {
		t.Fatalf("bad id: %d %s", resp.StatusCode, b)
	}
	// Off until a mission is set.
	if c, b := e.call("lead", "mx", map[string]any{"args": []string{"show", "mission-test"}}); c != http.StatusConflict || !strings.Contains(b, "no mission set") {
		t.Fatalf("off: %d %s", c, b)
	}
	if resp, b := e.do("PATCH", path, e.origin(), map[string]any{"mission": "mission-test"}, nil); resp.StatusCode != 200 {
		t.Fatalf("set: %d %s", resp.StatusCode, b)
	}
	var sum struct {
		Mission, MissionState string
		MissionSign           struct{ State, Text, Hint string }
	}
	_, b := e.do("GET", "/api/f/"+e.id, e.origin(), nil, nil)
	json.Unmarshal(b, &sum)
	if sum.Mission != "mission-test" || sum.MissionState != "on" || sum.MissionSign.State != "on" || !strings.HasPrefix(sum.MissionSign.Text, "Mission: ") || sum.MissionSign.Hint == "" {
		t.Fatalf("summary: %s", b)
	}
	if out := e.lead("mx", map[string]any{"args": []string{"create", "[decision] x", "--parent", "mission-test"}}); !strings.Contains(out, "ARGS:create [decision] x --parent mission-test") {
		t.Fatalf("lead: %s", out)
	}
	if c, b := e.call("builder", "mx", map[string]any{"args": []string{"show", "mission-test"}}); c != http.StatusConflict || !strings.Contains(b, "Only the Lead can use mx") {
		t.Fatalf("builder mx: %d %s", c, b)
	}
	if c, b := e.call("builder", "mx_read", map[string]any{"args": []string{"show", "mission-test"}}); c != 200 || !strings.Contains(b, "ARGS:show mission-test") {
		t.Fatalf("builder read: %d %s", c, b)
	}
	for _, w := range []string{"create", "note", "close"} {
		if c, b := e.call("builder", "mx_read", map[string]any{"args": []string{w, "mission-test"}}); c != http.StatusConflict || b != factory.MxReadOnlyText {
			t.Fatalf("builder %s: %d %s", w, c, b)
		}
	}
	// The Lead sets the mission with team_settings too.
	e.lead("team_settings", map[string]any{"action": "set", "mission": "mission-other", "reason": "the owner gave it"})
	if id, _ := e.f().Mission(); id != "mission-other" {
		t.Fatalf("lead set: %q", id)
	}
	fakeMx(t, false)
	if c, b := e.call("lead", "mx", map[string]any{"args": []string{"show", "mission-other"}}); c != http.StatusConflict || !strings.Contains(b, "mx not found") {
		t.Fatalf("no mx: %d %s", c, b)
	}
}

func TestThePageSaysWhetherTheMissionStoreIsOn(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "missionText") + `
console.log([missionText({ mission: 'mission-vuhq', missionState: 'on' }), missionText({ missionState: 'mx not found' }), missionText({ missionState: 'no mission set' })].map((s) => s.split('.')[0].split(' (')[0] + ' (' + s.split('(')[1].split(')')[0] + ')').join(' | '));`
	if got := node(t, js); got != "Mission store: on (mission-vuhq) | Mission store: off (mx not found) | Mission store: off (no mission set)" {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(src, "cfgMission: { mission: v }") || !strings.Contains(src, "id: 'cfg-mission-state'") {
		t.Fatal("the Mission row is missing")
	}
}

// The top bar has no Mission sign (T-104: the owner dropped the mission
// store); the Mission row in Factory config stays until mx goes.
func TestTheTopBarHasNoMissionSign(t *testing.T) {
	src := pageScript(t)
	for _, gone := range []string{"id: 'mission-sign'", "missionStyle", "openMission", "f.missionSign.text", "f.missionSign.hint"} {
		if strings.Contains(src, gone) {
			t.Errorf("the page still has %q", gone)
		}
	}
	for _, want := range []string{"row('Mission in focus', input('cfg-mission'", "cfgMission: { mission: v }", "id: 'cfg-mission-state'"} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	// Draw the top bar for a team with the sign in each of its states.
	vf := fn(t, src, "viewFactory")
	hdr := vf[strings.Index(vf, "h('header'"):strings.Index(vf, "h('div', { 'aria-live'")]
	hdr = strings.TrimRight(strings.TrimSpace(hdr), ",")
	js := treeJS + `
const S = {}, SIGN_FLEX = '', heldWho = '';
function goHome() {} function render() {} function viewSwitch() { return h('span', {}, 'Tasks Board Chat'); }
function ownerSign() { return null; } function scaleShown() { return false; } function signStyle() { return ''; }
function openItem() {} function patchConfig() {} function money(n) { return '$' + n; } function appButton() { return null; } function openSettings() {}
const signs = [
  { state: 'on', text: 'Mission: Small workshop (mission-vuhq)', hint: 'Open Factory config' },
  { state: 'none', text: 'No mission in focus', hint: 'Pick one in Factory config' },
  { state: 'off', text: 'Mission: off (mx not found)', hint: 'Install mx' },
];
const out = signs.map((sign) => {
  const f = { name: 'Test team', auto: false, spend: 0, mission: 'mission-vuhq', missionSign: sign };
  const bar = ` + hdr + `;
  const ids = all(bar, (n) => n.props.id === 'mission-sign').length;
  const words = all(bar, (n) => n.kids.some((k) => typeof k === 'string' && /^(Mission:|No mission)/.test(k))).length;
  return sign.state + '=' + ids + '/' + words + (text(bar).includes('Test team') ? ' drawn' : ' empty');
});
console.log(out.join(' '));
`
	if got := node(t, js); got != "on=0/0 drawn none=0/0 drawn off=0/0 drawn" {
		t.Fatalf("got %q", got)
	}
	js = fn(t, src, "missionText") + `
console.log(missionText({ mission: 'mission-vuhq', missionState: 'on', missionSign: { title: 'A hub' } }));`
	if got := node(t, js); !strings.Contains(got, "Mission in focus: A hub (mission-vuhq).") || !strings.Contains(got, "at its next turn") || strings.Contains(got, "fresh start") {
		t.Fatalf("hint: %q", got)
	}
}
