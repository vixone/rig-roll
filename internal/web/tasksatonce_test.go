package web

import (
	"regexp"
	"strings"
	"testing"
)

// "Tasks started at once" goes through the config route and the Lead's
// team_settings, with its reason in the activity.
func TestTasksStartedAtOnceByRouteAndTool(t *testing.T) {
	e := startLead(t)
	path := "/api/f/" + e.id + "/config"
	set := func(v any) (int, string) {
		resp, b := e.do("PATCH", path, e.origin(), map[string]any{"tasksAtOnce": v}, nil)
		return resp.StatusCode, string(b)
	}
	want := func(n int) {
		t.Helper()
		if got := e.f().Summary().TasksAtOnce; got != n {
			t.Fatalf("the limit is %d, want %d", got, n)
		}
	}
	if c, b := set(3); c != 200 {
		t.Fatalf("%d %s", c, b)
	}
	want(3)
	for _, bad := range []any{0, -2, 1.5, "many"} {
		if c, b := set(bad); c != 400 || !strings.Contains(b, "Tasks started at once is a whole number, 1 or more") {
			t.Fatalf("%v: %d %s", bad, c, b)
		}
	}
	want(3)
	if c, b := set(""); c != 200 {
		t.Fatalf("%d %s", c, b)
	}
	want(0)

	e.lead("team_settings", map[string]any{"action": "set", "tasksAtOnce": 2, "reason": "the disk is nearly full"})
	want(2)
	e.activity("tasks started at once 2")
	e.activity("the disk is nearly full")
	if b := e.lead("team_read", map[string]any{"what": "settings"}); !strings.Contains(strings.ReplaceAll(b, " ", ""), `"tasksAtOnce":2`) {
		t.Fatalf("team_read: %s", b)
	}
	e.refused("team_settings", map[string]any{"action": "set", "tasksAtOnce": 0, "reason": "try"}, "is a whole number, 1 or more")
	e.lead("team_settings", map[string]any{"action": "set", "tasksAtOnce": "auto", "reason": "there is room again"})
	want(0)
	e.activity("tasks started at once: rig-roll decides")
}

// The field on Scaling shows the number, or stays empty with "auto" in it.
// A change sends the number, and an emptied field sends "" for rig-roll to
// decide. The page refuses what is not a whole number from 1 and sends
// nothing.
func TestTheTasksStartedAtOnceField(t *testing.T) {
	src := pageScript(t)
	scale := fn(t, src, "setScale")
	call := regexp.MustCompile(`cfgStep\(\{ id: 'cfg-atonce', [^\n]*?tasksAtOnce: n \}\) \}\)`).FindString(scale)
	if call == "" {
		t.Fatal("Scaling has no Tasks started at once field")
	}
	js := `
const sent = [], said = [], waits = []; let field = null;
const S = {}, document = { getElementById: () => null };
function render() {} function h() { return null; }
function toast(m) { said.push(m); }
function soon(key, fn) { if (key.startsWith('step-')) waits.push(fn()); }
async function patchConfig(p) { sent.push(JSON.stringify(p)); return true; }
function numField(o) { field = o; return null; }
` + fn(t, src, "cfgStep") + `
const type = async (saved, typed) => {
  const f = { tasksAtOnce: saved }; S.cfgAtOnce = null;
  ` + call + `;
  const shown = '[' + field.value + '] ' + field.placeholder;
  if (typed !== null) { field.onCommit(typed); await Promise.all(waits.splice(0)); }
  return shown;
};
(async () => {
  const shown = [];
  for (const [saved, typed] of [[0, '4'], [4, null], [4, ' '], [4, '4'], [4, 'two'], [4, '-1'], [4, '0'], [4, '1.5']]) shown.push(await type(saved, typed));
  console.log(shown.slice(0, 2).join(', ') + '|' + sent.join('') + '|' + said.length + ' ' + said[0]);
})();
`
	if got, want := node(t, js), `[] auto, [4] auto|{"tasksAtOnce":4}{"tasksAtOnce":""}|4 Tasks started at once takes a whole number, 1 or more, or nothing for rig-roll to decide. Kept 4.`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, want := range []string{"label: 'Tasks started at once', forId: 'cfg-atonce'", "Empty means rig-roll decides"} {
		if !strings.Contains(scale, want) {
			t.Errorf("Scaling lacks %q", want)
		}
	}
}
