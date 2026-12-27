package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
)

// putArchived writes a done task into the team's archive, as a sweep would
// have left it.
func putArchived(t *testing.T, f *factory.Factory, id, title, said string) {
	t.Helper()
	dir := filepath.Join(f.Dir(), "items", "archive")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-40 * 24 * time.Hour).UTC().Format(time.RFC3339)
	b, err := json.Marshal(factory.Item{ID: id, Kind: "conversation", Member: "lead", Title: title, State: "done", Lane: factory.LaneDone, LaneAt: at,
		Created: at, Updated: at, Ended: factory.EndMerged, Blocks: []factory.Block{{Who: "you", Text: said}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Archived tasks are not in the team's list; the archive route, its search,
// their id and the Lead's task_list find them, and none can be reopened.
func TestTheArchiveByRouteAndTool(t *testing.T) {
	e := startLead(t)
	putArchived(t, e.f(), "T-801", "Add the pear chart", "Pears, please.")
	putArchived(t, e.f(), "T-802", "Fix the login", "It says <b>no</b>.")
	find := func(words string) string {
		resp, b := e.do("GET", "/api/f/"+e.id+"/archive?words="+words, "", nil, nil)
		var out struct {
			Items []factory.ItemSummary
			Total int
		}
		if err := json.Unmarshal(b, &out); err != nil || resp.StatusCode != 200 || out.Items == nil || out.Total != len(out.Items) {
			t.Fatalf("%d %s", resp.StatusCode, b)
		}
		var ids []string
		for _, it := range out.Items {
			if !it.Archived || it.State != "done" {
				t.Fatalf("%+v", it)
			}
			ids = append(ids, it.ID)
		}
		return strings.Join(ids, " ")
	}
	if all, pears, id, none := find(""), find("PEARS+chart"), find("t-802"), find("plums"); !strings.Contains(all, "T-801") || !strings.Contains(all, "T-802") || pears != "T-801" || id != "T-802" || none != "" {
		t.Fatalf("%q %q %q %q", all, pears, id, none)
	}
	if resp, b := e.do("GET", "/api/f/"+e.id, "", nil, nil); resp.StatusCode != 200 || strings.Contains(string(b), "T-801") {
		t.Fatalf("the team's page lists it: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("GET", "/api/f/"+e.id+"/items/T-801", "", nil, nil); resp.StatusCode != 200 || !strings.Contains(string(b), "Pears, please.") {
		t.Fatalf("by its id: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do("POST", "/api/f/"+e.id+"/items/T-801/state", e.origin(), map[string]string{"state": "open"}, nil); resp.StatusCode < 400 {
		t.Fatalf("reopened: %d %s", resp.StatusCode, b)
	}
	if said := e.lead("task_list", map[string]any{"archived": true, "words": "pear"}); !strings.Contains(said, `- T-801 "Add the pear chart"`) || strings.Contains(said, "T-802") {
		t.Fatalf("task_list: %s", said)
	}
	if said := e.lead("task_list", map[string]any{}); strings.Contains(said, "T-801") {
		t.Fatalf("task_list without archived: %s", said)
	}
}

// The preview and the result tell a move to the archive from a removal.
func TestTheLeadReadsMovesAsMoves(t *testing.T) {
	got := tidyPreviewText(factory.TidyPlan{Size: 1000, Remove: []factory.TidyEntry{
		{Group: "archive", What: "items/T-1.json", Why: "T-1 was merged 31 days ago"}, {Group: "files", What: "uploads/a", Why: "old", Size: 1000}}})
	if got != "The next tidy-up removes 1 (1 KB):\n- uploads/a: old (1 KB)\nIt moves 1 to the archive, items/archive/, where each can still be read:\n- items/T-1.json: T-1 was merged 31 days ago" {
		t.Fatal(got)
	}
	move, gone := factory.TidyLine{Group: "archive", Result: "moved"}, factory.TidyLine{Group: "files", Size: 1000, Result: "removed"}
	const each = " Each is a line in .rig-roll/logs/tidy-<month>.jsonl."
	for want, lines := range map[string][]factory.TidyLine{
		"Moved 2 to the archive." + each:                      {move, move},
		"Removed 1 (1 KB) and moved 1 to the archive." + each: {move, gone},
	} {
		if got := tidyDoneText(lines); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}

// olderJS is the sidebar's list with "Show older" and a server that has two
// older tasks.
func olderJS(t *testing.T, steps string) string {
	src := pageScript(t)
	return node(t, sideJS(t, src)+fn(t, src, "facPath")+fn(t, src, "loadOlder")+fn(t, src, "openOlder")+fn(t, src, "showOlder")+fn(t, src, "olderPart")+fn(t, src, "doneForGood")+fn(t, src, "stateButton")+`
const lists = { lead: [{ id: 'T-3', member: 'lead', state: 'waiting' }, { id: 'T-4', member: 'lead', state: 'done', phase: 'done' }] };
const S = { fid: 'f', m: 'lead', mode: 'tasks', unfold: {}, jump: '', hub: null };
const document = { getElementById: () => null };
Object.defineProperty(S, 'fac', { value: { older: 2, get items() { return lists.lead; } } });
const itemsOf = (m) => lists[m] || [], members = () => [], lead = () => 'lead', curOpenId = () => '', render = () => {}, promptKeep = () => false, openItem = () => {}, newConversation = () => {};
const calls = [], focused = [], toast = (m) => calls.push('toast ' + m), focusAfterDraw = (id) => focused.push(id), soon = (k, f) => f();
let fails = false;
const old = [{ id: 'T-91', state: 'done', archived: true }, { id: 'C-9', state: 'done', archived: true }];
async function api(m, p) { calls.push(m + ' ' + p); if (fails) throw new Error('no'); const q = decodeURIComponent(p.split('words=')[1]); const items = old.filter((x) => x.id.includes(q)); return { items: items.slice(0, 1), total: items.length }; }
const tick = () => new Promise((r) => setTimeout(r, 0));
const older = () => rowsOf(by(draw(), 'older'));
(async () => {
`+steps+`
})();
`)
}

// "Show older" is at the end of the Done group alone, once it is open, and
// only when the archive holds something; its search asks the server.
func TestShowOlderUnderDone(t *testing.T) {
	got := olderJS(t, `
console.log(!!by(draw(), 'older-btn'), words(by(press('done'), 'older-btn')));
S.fac.older = 0; console.log(!!by(draw(), 'older-btn')); S.fac.older = 2;
by(draw(), 'older-btn').props.onclick(); console.log(words(by(draw(), 'older')), focused.join());
await tick(); console.log(older(), '/', words(by(draw(), 'older-btn')), '/', words(by(draw(), 'older')).includes('and 1 more: search to find one.'));
by(draw(), 'older-q').props.oninput({ target: { value: 'C-9' } }); await tick(); console.log(older());
by(draw(), 'older-q').props.oninput({ target: { value: '<b>' } }); await tick(); console.log(words(by(draw(), 'older')));
S.fac.older = 3; draw(); draw(); await tick(); // a sweep moved one more: read once again
fails = true; by(draw(), 'older-q').props.oninput({ target: { value: 'x' } }); await tick(); console.log(words(by(draw(), 'older')));
by(draw(), 'older-btn').props.onclick(); console.log(!!by(draw(), 'older-q'));
fails = false; lists.lead = []; S.unfold = {}; showOlder(); console.log(S.unfold.done, !!by(draw(), 'older-q'), words(draw()).includes('No task was done in the last 30 days.'));
// The jump box, when it finds nothing in the list, offers the older ones.
S.jump = 'plum'; by(draw(), 'jump-older').props.onclick(); console.log(S.jump === '', S.unfold.done, S.older.q);
console.log(calls.join(' | '));
console.log(stateButton({ state: 'done', archived: true }) === '', stateButton({ state: 'done' }));
`)
	want := `false Show older · 2
false
Hide older · 2Loading… older-q
T-91 / Hide older · 2 / true
C-9
Hide older · 2No older task holds “<b>”.
Hide older · 3Could not load them. Try again
false
true true true
true true plum
GET /api/f/f/archive?words= | GET /api/f/f/archive?words=C-9 | GET /api/f/f/archive?words=%3Cb%3E | GET /api/f/f/archive?words=%3Cb%3E | GET /api/f/f/archive?words=x | toast no | GET /api/f/f/archive?words= | GET /api/f/f/archive?words=plum
true Reopen`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// The board's Done lane, open, leads there.
func TestTheBoardsDoneLaneShowsOlder(t *testing.T) {
	js := boardJS(t) + `
let went = 0; function showOlder() { went++; }
const btn = () => find(boardView({ name: 'lead' }, {}), (n) => n.props.id === 'board-older');
S.boardUnfold = { done: true, stopped: true }; console.log(!!btn());
S.fac = { older: 7 }; console.log(text(btn())); btn().props.onclick(); console.log(went);
S.boardUnfold = { stopped: true }; console.log(!!btn());
`
	if got := node(t, js); got != "false\nShow older · 7\n1\nfalse" {
		t.Fatal(got)
	}
}
