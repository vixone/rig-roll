package web

import (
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

// The field shows the number or stays empty, and Save sends a number, or
// the text as typed for the server to judge.
func TestTheTasksStartedAtOnceField(t *testing.T) {
	src := pageScript(t)
	js := `
const sent = [], kids = [];
function h(tag, props, ...k) { const n = { tag, props }; kids.push(n); return n; }
function patchConfig(p) { sent.push(JSON.stringify(p)); }
function numOr(n) { return n; }
const S = {};
` + fn(t, src, "atOnceOf") + fn(t, src, "cfgInput") + `
const save = (saved, typed) => {
  kids.length = 0;
  cfgInput('cfg-atonce', saved, 'cfgAtOnce', 'rig-roll decides');
  const field = kids.find((n) => n.tag === 'input'), button = kids.find((n) => n.tag === 'button');
  if (typed !== null) field.props.oninput({ target: { value: typed } });
  button.props.onclick();
  return field.props.value;
};
const shown = [save('', '4'), save('4', null), save('4', ' '), save('4', 'two'), save('4', '-1'), save('4', '0')];
console.log(shown.join(',') + '|' + sent.join(''));
`
	if got, want := node(t, js), `,4,4,4,4,4|{"tasksAtOnce":4}{"tasksAtOnce":4}{"tasksAtOnce":""}{"tasksAtOnce":"two"}{"tasksAtOnce":"-1"}{"tasksAtOnce":0}`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, want := range []string{
		"row('Tasks started at once', input('cfg-atonce', f.tasksAtOnce ? String(f.tasksAtOnce) : '', 'cfgAtOnce', 'rig-roll decides'), 'cfg-atonce')",
		"Empty means rig-roll decides",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}
