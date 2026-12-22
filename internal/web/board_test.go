package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

type boardRead struct {
	Lanes []struct{ ID, Name, Acts string }
	Tasks []struct {
		ID, Title, Lane, Why, Owner, Since string
		MayGo                              []string
		ForYou                             bool
	}
}

func readBoard(t *testing.T, e *env, fid string) boardRead {
	t.Helper()
	resp, b := e.do("GET", "/api/f/"+fid+"/board", "", nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("board: %d %s", resp.StatusCode, b)
	}
	var out boardRead
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func laneOnBoard(t *testing.T, e *env, fid, id string) string {
	t.Helper()
	for _, c := range readBoard(t, e, fid).Tasks {
		if c.ID == id {
			return c.Lane
		}
	}
	return ""
}

// planningTask starts a team whose Analyst takes long over the plan, and
// says a task: it waits until the Analyst's copy is at work on it, in
// Planning.
func planningTask(t *testing.T, more ...pitest.Rule) (*env, string, *factory.Factory) {
	t.Helper()
	e := start(t)
	pitest.Use(t, append([]pitest.Rule{{Match: `Stage "understand"`, Reply: "The plan.", DelayMs: 15000}}, more...)...)
	fid := e.create("Board")
	if resp, b := e.do("POST", "/api/f/"+fid+"/say", e.origin(), map[string]any{"member": "lead", "text": "Build the parser", "new": true}, nil); resp.StatusCode != 200 {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	f := e.hub.Factory(fid)
	waitUntil(t, "the Analyst at work on T-1", func() bool {
		for _, task := range f.BusyWith() {
			if task == "T-1" {
				return laneOnBoard(t, e, fid, "T-1") == factory.LanePlanning
			}
		}
		return false
	})
	return e, fid, f
}

func moveOnBoard(e *env, fid, id string, body map[string]any) (int, map[string]any) {
	resp, b := e.do("POST", "/api/f/"+fid+"/items/"+id+"/lane", e.origin(), body, nil)
	var out map[string]any
	json.Unmarshal(b, &out)
	return resp.StatusCode, out
}

// The read gives the lanes in lanes.go's order with their names, and each
// task's lane, why, owner, time and the lanes the table allows.
func TestTheBoardReadHasTheLanesInOrder(t *testing.T) {
	e, fid, _ := planningTask(t)
	b := readBoard(t, e, fid)
	var ids []string
	for _, l := range b.Lanes {
		ids = append(ids, l.ID)
	}
	if !reflect.DeepEqual(ids, factory.Lanes) {
		t.Fatalf("lanes %v, want %v", ids, factory.Lanes)
	}
	if len(b.Tasks) != 1 {
		t.Fatalf("tasks %+v", b.Tasks)
	}
	c := b.Tasks[0]
	if b.Lanes[2].Acts != "The Analyst" || b.Lanes[3].Acts != "The Builder" || b.Lanes[4].Acts != "The Reviewer" {
		t.Fatalf("who acts: %+v", b.Lanes)
	}
	if c.ID != "T-1" || c.Title == "" || c.Why == "" || c.Since == "" || !strings.HasPrefix(c.Owner, "Analyst") {
		t.Fatalf("card %+v", c)
	}
	if !reflect.DeepEqual(c.MayGo, []string{"building", "reviewing", "lead", "owner", "merging", "stopped"}) {
		t.Fatalf("may go %v", c.MayGo)
	}
}

// Rule a on the board: a move that would stop a copy's stage is refused
// with its own sentence (stops) and changes nothing; with sure it goes.
func TestRuleAOnTheBoardAMoveThatStopsAStageAsksFirst(t *testing.T) {
	// The Lead takes its time to route the task on after the move: else,
	// on a slow machine, the next stage could take a copy for T-1 again
	// before the test looks.
	e, fid, f := planningTask(t, pitest.Rule{Match: "Choose where the run goes next", Reply: "NEXT: end", DelayMs: 15000})
	code, out := moveOnBoard(e, fid, "T-1", map[string]any{"lane": "lead", "seen": "planning"})
	if code != 409 || out["stops"] != true || !strings.Contains(out["error"].(string), "stops Analyst") || !strings.HasSuffix(out["question"].(string), "Move it to Waiting on the Lead anyway?") {
		t.Fatalf("%d %v", code, out)
	}
	if laneOnBoard(t, e, fid, "T-1") != factory.LanePlanning {
		t.Fatal("the refused move changed the lane")
	}
	busy := false
	for _, task := range f.BusyWith() {
		busy = busy || task == "T-1"
	}
	if !busy {
		t.Fatal("the refused move let the copy go")
	}
	code, out = moveOnBoard(e, fid, "T-1", map[string]any{"lane": "lead", "seen": "planning", "sure": true})
	if code != 200 || !strings.Contains(out["result"].(string), "was stopped") {
		t.Fatalf("%d %v", code, out)
	}
	for _, task := range f.BusyWith() {
		if task == "T-1" {
			t.Fatal("the copy still holds the task")
		}
	}
}

// Rule d on the board: the move names the lane the card showed; when the
// task has moved since, it is refused in plain words and nothing changes.
func TestRuleDOnTheBoardAStaleSeenChangesNothing(t *testing.T) {
	e, fid, f := planningTask(t)
	before, _ := f.Item("T-1")
	code, out := moveOnBoard(e, fid, "T-1", map[string]any{"lane": "lead", "seen": "waiting", "sure": true})
	if code != 409 || out["error"] != "T-1 is now in Planning." || out["stops"] != nil {
		t.Fatalf("%d %v", code, out)
	}
	after, _ := f.Item("T-1")
	if after.Lane != before.Lane || after.Gen != before.Gen || after.LaneAt != before.LaneAt {
		t.Fatalf("the refused move changed the task: %+v", after)
	}
	// Any other refusal is its plain error too.
	code, out = moveOnBoard(e, fid, "T-1", map[string]any{"lane": "done", "seen": "planning", "sure": true})
	if code != 409 || !strings.Contains(out["error"].(string), "cannot go from Planning to Done") {
		t.Fatalf("%d %v", code, out)
	}
}

// Rule l on the board: the move is saved with the task before its line in
// moves.log, and the line names the owner as the mover.
func TestRuleLOnTheBoardTheMoveIsSavedThenLoggedWithTheOwner(t *testing.T) {
	e, fid, f := planningTask(t)
	if code, out := moveOnBoard(e, fid, "T-1", map[string]any{"lane": "stopped", "seen": "planning", "sure": true}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	var saved factory.Item
	b, err := os.ReadFile(filepath.Join(f.Dir(), "items", "T-1.json"))
	if err != nil || json.Unmarshal(b, &saved) != nil || saved.Lane != factory.LaneStopped {
		t.Fatalf("the saved task: %v %s", err, saved.Lane)
	}
	log, _ := os.ReadFile(filepath.Join(f.Dir(), "moves.log"))
	var last factory.MoveLine
	for _, l := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		var m factory.MoveLine
		if json.Unmarshal([]byte(l), &m) == nil && m.Task == "T-1" && !m.Refused && m.From != m.To {
			last = m
		}
	}
	if last.From != "planning" || last.To != "stopped" || last.Who != "owner" || last.Gen != saved.Gen {
		t.Fatalf("the last line %+v (saved gen %d)", last, saved.Gen)
	}
}

// The write passes the same Host and Origin checks as every other change.
func TestTheBoardMoveNeedsThePagesOrigin(t *testing.T) {
	e, fid, _ := planningTask(t)
	body := map[string]any{"lane": "stopped", "seen": "planning", "sure": true}
	for _, origin := range []string{"", "http://evil.example", "null"} {
		if resp, _ := e.do("POST", "/api/f/"+fid+"/items/T-1/lane", origin, body, nil); resp.StatusCode != 403 {
			t.Errorf("Origin %q: %d, want 403", origin, resp.StatusCode)
		}
	}
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/f/"+fid+"/items/T-1/lane", bytes.NewReader(raw))
	req.Host = "evil.example"
	req.Header.Set("Origin", "http://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("another Host: %d, want 403", resp.StatusCode)
	}
	if laneOnBoard(t, e, fid, "T-1") != factory.LanePlanning {
		t.Fatal("a refused request moved the task")
	}
}
