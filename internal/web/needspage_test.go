package web

import (
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// The Edit form has a Needs field; Save sends its ids as a list, and a
// refusal keeps the form and its words. A title-only edit sends no needs.
func TestTheEditFormHasNeeds(t *testing.T) {
	src := pageScript(t)
	js := treeJS + fn(t, src, "canEditTask") + fn(t, src, "editItem") + fn(t, src, "needIds") + fn(t, src, "saveEdit") + fn(t, src, "editForm") + `
const it = { id: 'T-3', kind: 'conversation', state: 'open', title: 'Waits', lane: 'blocked', needs: ['T-1', 'T-2'], run: { step: 'start', paused: 'blocked', request: 'Do it' } };
const S = { fid: 'f', edit: null, items: { 'T-3': it }, fac: { items: [] } };
const calls = [], toasts = []; let refuse = '';
async function api(m, p, b) { calls.push(m + ' ' + p + ' ' + JSON.stringify(b)); if (refuse) throw new Error(refuse); }
function toast(m) { toasts.push(m); } function render() {} function focusAfterDraw() {} async function loadItem() {} async function loadFactory() {}
(async () => {
  console.log([it, { ...it, active: 'running' }, { ...it, branch: 'b' }, { ...it, run: { step: 'work' } }, { ...it, run: { step: 'start', log: [{}] } }].map((x) => canEditTask(x, [])).join(' '));
  editItem(it);
  const field = () => all(editForm(), (n) => n.props.id === 'edit-needs')[0];
  console.log(field().props.value + ' | ' + text(all(editForm(), (n) => n.props.for === 'edit-needs')[0]));
  field().props.oninput({ target: { value: ' T-1; t-9,, T-12 ' } });
  refuse = 'There is no task T-9 to wait for.';
  await saveEdit();
  console.log(calls.pop() + ' | ' + toasts.join() + ' | ' + field().props.value.trim());
  refuse = ''; field().props.oninput({ target: { value: '' } });
  await saveEdit();
  console.log(calls.pop() + ' ' + S.edit);
  editItem(it); refuse = 'T-3 has already started.'; it.branch = 'b';
  await saveEdit();
  console.log(String(S.edit)); refuse = '';
  editItem(it, true);
  await saveEdit();
  console.log(calls.pop());
})();
`
	want := `true false false false false
T-1, T-2 | Needs: tasks that must be merged before this one starts
POST /api/f/f/items/T-3/edit {"title":"Waits","text":"Do it","needs":["T-1","t-9","T-12"]} | There is no task T-9 to wait for. | T-1; t-9,, T-12
POST /api/f/f/items/T-3/edit {"title":"Waits","text":"Do it","needs":[]} null
null
POST /api/f/f/items/T-3/edit {"title":"Waits"}`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A card shows one pill for each needed task with its lane; the plain
// "Blocked" line, which says the same, is left out.
func TestABoardCardShowsWhatItNeeds(t *testing.T) {
	js := boardJS(t) + `
const card = (why, needs) => boardCard({ id: 'T-3', title: 'Waits', lane: 'blocked', owner: 'rig-roll', why, needs, mayGo: [] }, NOW);
const show = (c) => all(c, (n) => n.props.class === 'bneeds').map((p) => p.kids.map((k) => (k.props.class || '-') + ':' + text(k)).join(', ')).join() + ' | ' + all(c, (n) => n.props.class === 'bwhy').map(text).join();
console.log(show(card('Blocked: it needs T-2 merged first.', [{ id: 'T-1', place: 'Done', met: true }, { id: 'T-2', place: 'Building' }])));
console.log(show(card('T-2 was stopped. Blocked: it needs T-2 merged first.', [{ id: 'T-2', place: 'Stopped', lost: true }])));
console.log(show(card('Queued.', undefined)));
`
	want := "met:Needs T-1 (Done), -:Needs T-2 (Building) | \nlost:Needs T-2 (Stopped) | T-2 was stopped. Blocked: it needs T-2 merged first.\n | Queued."
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(fn(t, pageScript(t), "centrePane"), "needPills(needs)") {
		t.Error("the open task does not show what it needs")
	}
}

// needs passes through task_create, task_edit, team_task and the page's
// edit route; left out, an edit leaves them.
func TestNeedsPassThroughTheToolsAndTheRoute(t *testing.T) {
	e := start(t)
	pitest.Use(t, pitest.Rule{Match: "", Reply: "Slow.", DelayMs: 20000})
	fid := e.create("Needs")
	f := e.hub.Factory(fid)
	e.do("POST", "/api/f/"+fid+"/say", e.origin(), map[string]any{"member": "lead", "text": "First", "new": true}, nil)
	needs := func(id, want, lane string) {
		t.Helper()
		it, ok := f.Item(id)
		if !ok || strings.Join(it.Needs, " ") != want || it.Lane != lane {
			t.Fatalf("%s: %+v, want needs %q in %s", id, it, want, lane)
		}
	}
	tool := func(name string, body map[string]any) {
		t.Helper()
		if code, out := e.tool(fid, "lead", name, body); code != 200 {
			t.Fatalf("%s: %d %s", name, code, out)
		}
	}
	tool("task_create", map[string]any{"text": "Second", "needs": []string{"T-1"}})
	needs("T-2", "T-1", factory.LaneBlocked)
	tool("team_task", map[string]any{"action": "create", "reason": "asked", "text": "Third", "needs": []string{"T-1", "T-2"}})
	needs("T-3", "T-1 T-2", factory.LaneBlocked)
	tool("task_edit", map[string]any{"id": "T-3", "needs": []string{"T-2"}})
	needs("T-3", "T-2", factory.LaneBlocked)
	tool("team_task", map[string]any{"action": "edit", "reason": "asked", "id": "T-3", "needs": []string{"T-1"}})
	needs("T-3", "T-1", factory.LaneBlocked)
	edit := func(body map[string]any) (int, string) {
		resp, b := e.do("POST", "/api/f/"+fid+"/items/T-3/edit", e.origin(), body, nil)
		return resp.StatusCode, string(b)
	}
	if code, out := edit(map[string]any{"title": "Third", "text": "New"}); code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	needs("T-3", "T-1", factory.LaneBlocked)
	if code, out := edit(map[string]any{"title": "Third", "text": "New", "needs": []string{"T-1", "T-2"}}); code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	needs("T-3", "T-1 T-2", factory.LaneBlocked)
	if code, out := edit(map[string]any{"title": "Third", "text": "New", "needs": []string{"T-77"}}); code != 409 || !strings.Contains(out, "There is no task T-77 to wait for.") {
		t.Fatalf("%d %s", code, out)
	}
	if code, out := edit(map[string]any{"title": "Third", "text": "New", "needs": []string{}}); code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	if it, _ := f.Item("T-3"); len(it.Needs) != 0 || it.Lane == factory.LaneBlocked {
		t.Fatalf("cleared: %v in %s", it.Needs, it.Lane)
	}
}
