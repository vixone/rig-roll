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
	"time"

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

// planningTask starts a team whose Analyst does not finish the plan, and
// says a task: it waits until the Analyst's copy is at work on it, in
// Understand.
func planningTask(t *testing.T) (*env, string, *factory.Factory) {
	t.Helper()
	e := start(t)
	plan := pitest.NewGate(t) // never opened
	pitest.Use(t, pitest.Rule{Match: `Stage "understand"`, Reply: "The plan.", Until: plan.File})
	fid := e.create("Board")
	if resp, b := e.do("POST", "/api/f/"+fid+"/say", e.origin(), map[string]any{"member": "lead", "text": "Build the parser", "new": true}, nil); resp.StatusCode != 200 {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	f := e.hub.Factory(fid)
	waitUntil(t, "the Analyst at work on T-1", func() bool {
		for _, task := range f.BusyWith() {
			if task == "T-1" {
				return laneOnBoard(t, e, fid, "T-1") == "understand"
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
	if want := []string{"backlog", "waiting", "blocked", "understand", "build", "review", "lead", "owner", "merging", "done", "stopped"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("lanes %v, want %v", ids, want)
	}
	if len(b.Tasks) != 1 {
		t.Fatalf("tasks %+v", b.Tasks)
	}
	c := b.Tasks[0]
	if b.Lanes[0].Acts != "You or the Lead" || b.Lanes[3].Acts != "The Analyst" || b.Lanes[4].Acts != "The Builder" || b.Lanes[5].Acts != "The Reviewer" {
		t.Fatalf("who acts: %+v", b.Lanes)
	}
	if c.ID != "T-1" || c.Title == "" || c.Why == "" || c.Since == "" || !strings.HasPrefix(c.Owner, "Analyst") {
		t.Fatalf("card %+v", c)
	}
	if !reflect.DeepEqual(c.MayGo, []string{"build", "review", "lead", "owner", "merging", "stopped"}) {
		t.Fatalf("may go %v", c.MayGo)
	}
}

// Rule a on the board: a move that would stop a copy's stage is refused
// with its own sentence (stops) and changes nothing; with sure it goes.
func TestRuleAOnTheBoardAMoveThatStopsAStageAsksFirst(t *testing.T) {
	e, fid, f := planningTask(t)
	code, out := moveOnBoard(e, fid, "T-1", map[string]any{"lane": "lead", "seen": "understand"})
	if code != 409 || out["stops"] != true || !strings.Contains(out["error"].(string), "stops Analyst") || !strings.HasSuffix(out["question"].(string), "Move it to Waiting on the Lead anyway?") {
		t.Fatalf("%d %v", code, out)
	}
	if laneOnBoard(t, e, fid, "T-1") != "understand" {
		t.Fatal("the refused move changed the lane")
	}
	holder := ""
	for copy, task := range f.BusyWith() {
		if task == "T-1" {
			holder = copy
		}
	}
	if holder == "" {
		t.Fatal("the refused move let the copy go")
	}
	code, out = moveOnBoard(e, fid, "T-1", map[string]any{"lane": "lead", "seen": "understand", "sure": true})
	if code != 200 || !strings.Contains(out["result"].(string), "was stopped") {
		t.Fatalf("%d %v", code, out)
	}
	// Only the Analyst's copy: understand has one way on, so the run may
	// have gone on to build already, with the Builder on T-1.
	if f.BusyWith()[holder] == "T-1" {
		t.Fatal("the copy still holds the task")
	}
}

// Rule d on the board: the move names the lane the card showed; when the
// task has moved since, it is refused in plain words and nothing changes.
func TestRuleDOnTheBoardAStaleSeenChangesNothing(t *testing.T) {
	e, fid, f := planningTask(t)
	before, _ := f.Item("T-1")
	code, out := moveOnBoard(e, fid, "T-1", map[string]any{"lane": "lead", "seen": "waiting", "sure": true})
	if code != 409 || out["error"] != "T-1 is now in Understand." || out["stops"] != nil {
		t.Fatalf("%d %v", code, out)
	}
	after, _ := f.Item("T-1")
	if after.Lane != before.Lane || after.Gen != before.Gen || after.LaneAt != before.LaneAt {
		t.Fatalf("the refused move changed the task: %+v", after)
	}
	// Any other refusal is its plain error too.
	code, out = moveOnBoard(e, fid, "T-1", map[string]any{"lane": "done", "seen": "understand", "sure": true})
	if code != 409 || !strings.Contains(out["error"].(string), "cannot go from Understand to Done") {
		t.Fatalf("%d %v", code, out)
	}
}

// Rule l on the board: the move is saved with the task before its line in
// the moves log, and the line names the owner as the mover.
func TestRuleLOnTheBoardTheMoveIsSavedThenLoggedWithTheOwner(t *testing.T) {
	e, fid, f := planningTask(t)
	if code, out := moveOnBoard(e, fid, "T-1", map[string]any{"lane": "stopped", "seen": "understand", "sure": true}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	var saved factory.Item
	b, err := os.ReadFile(filepath.Join(f.Dir(), "items", "T-1.json"))
	if err != nil || json.Unmarshal(b, &saved) != nil || saved.Lane != factory.LaneStopped {
		t.Fatalf("the saved task: %v %s", err, saved.Lane)
	}
	log, _ := os.ReadFile(filepath.Join(f.Dir(), "logs", "moves-"+time.Now().UTC().Format("2006-01")+".jsonl"))
	var last factory.MoveLine
	for _, l := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		var m factory.MoveLine
		if json.Unmarshal([]byte(l), &m) == nil && m.Task == "T-1" && !m.Refused && m.From != m.To {
			last = m
		}
	}
	if last.From != "understand" || last.To != "stopped" || last.Who != "owner" || last.Gen != saved.Gen {
		t.Fatalf("the last line %+v (saved gen %d)", last, saved.Gen)
	}
}

// The write passes the same Host and Origin checks as every other change.
func TestTheBoardMoveNeedsThePagesOrigin(t *testing.T) {
	e, fid, _ := planningTask(t)
	body := map[string]any{"lane": "stopped", "seen": "understand", "sure": true}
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
	if laneOnBoard(t, e, fid, "T-1") != "understand" {
		t.Fatal("a refused request moved the task")
	}
}

// A task goes to the Backlog from the Lead's tools and from the page's
// new-task box; the owner's move on the board brings it out.
func TestATaskIsCreatedInTheBacklogFromTheToolAndThePage(t *testing.T) {
	e := startLead(t)
	if out := e.lead("task_create", map[string]any{"text": "An idea.", "lane": "backlog"}); !strings.Contains(out, "In the Backlog") {
		t.Fatalf("task_create: %s", out)
	}
	e.lead("team_task", map[string]any{"action": "create", "text": "Another idea.", "lane": "backlog", "reason": "later"})
	resp, b := e.do("POST", "/api/f/"+e.id+"/say", e.origin(), map[string]any{"member": "lead", "text": "From the page", "new": true, "later": true}, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "T-3") {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	for _, id := range []string{"T-1", "T-2", "T-3"} {
		if l := laneOnBoard(t, e.env, e.id, id); l != factory.LaneBacklog {
			t.Fatalf("%s is in %q", id, l)
		}
	}
	if out := e.lead("task_list", map[string]any{}); !strings.Contains(out, "Backlog: 3 tasks, the oldest less than a day") || strings.Contains(out, "Another idea") {
		t.Fatalf("task_list: %s", out)
	}
	if out := e.lead("task_list", map[string]any{"backlog": true}); !strings.Contains(out, "Another idea") {
		t.Fatalf("task_list with backlog: %s", out)
	}
	if out := e.lead("team_read", map[string]any{"what": "tasks"}); strings.Contains(out, "Another idea") || !strings.Contains(out, "Backlog: 3 tasks") {
		t.Fatalf("team_read: %s", out)
	}
	if code, out := moveOnBoard(e.env, e.id, "T-3", map[string]any{"lane": "build", "seen": "backlog"}); code != 409 {
		t.Fatalf("to building: %d %v", code, out)
	}
	if code, out := moveOnBoard(e.env, e.id, "T-3", map[string]any{"lane": "waiting", "seen": "backlog"}); code != 200 {
		t.Fatalf("to waiting: %d %v", code, out)
	}
	if l := laneOnBoard(t, e.env, e.id, "T-1"); l != factory.LaneBacklog {
		t.Fatalf("T-1 left the Backlog: %s", l)
	}
}
