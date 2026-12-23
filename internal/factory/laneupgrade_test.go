package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// format3 writes a team at format 3: each task a lane, the lane it was
// stopped in, and its run's step and stage.
func format3(t *testing.T, rr string, tasks map[string][4]string) {
	t.Helper()
	put := func(name string, v any) {
		b, _ := json.Marshal(v)
		os.MkdirAll(filepath.Dir(filepath.Join(rr, name)), 0o755)
		if err := os.WriteFile(filepath.Join(rr, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for id, x := range tasks {
		it := map[string]any{"format": 3, "id": id, "kind": "conversation", "title": id, "state": "open", "lane": x[0], "gen": 7, "own": "kept",
			"laneAt": "2026-12-20T08:00:00Z", "rank": idNum(id), "summary": "As it was.",
			"run": map[string]any{"step": x[2], "stage": x[3], "request": "Do it", "own": "kept too", "workItem": "S-1"}}
		if x[1] != "" {
			it["lanePrev"] = x[1]
		}
		if x[0] == LaneOwner {
			it["decisions"] = []any{map[string]any{"id": "D-1", "kind": "limit", "question": "Again?", "gen": 7}}
		}
		put("items/"+id+".json", it)
	}
	put("state.json", map[string]any{"format": 3, "counters": map[string]int{"T": 20, "D": 1}})
}

func readTask(t *testing.T, rr, id string) (it Item, raw map[string]any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(rr, "items", id+".json"))
	if err != nil || json.Unmarshal(b, &it) != nil || json.Unmarshal(b, &raw) != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return
}

// Each old name becomes the lane of the task's stage, else that of the first
// stage of its kind; a kill between any two writes ends the same, with one
// line for each move.
func TestTheOldLanesBecomeTheStages(t *testing.T) {
	logged(t)
	def := defOf("lead", "spec:a:spec", "api:b:implement", "ui:c:implement", "docs:d:custom", "check:e:verify", "sum:lead:foreman")
	was := map[string][4]string{ // lane, lanePrev, step, stage
		"T-1":  {"planning", "", "work", "spec"},
		"T-2":  {"building", "building", "work", "ui"},
		"T-3":  {"building", "", "work", "docs"},
		"T-4":  {"reviewing", "", "work", "check"},
		"T-5":  {"building", "", "work", "old-build"}, // a stage that is gone
		"T-6":  {"stopped", "reviewing", "work", "check"},
		"T-7":  {"stopped", "building", "work", "old-build"},
		"T-8":  {"lead", "", "work", "sum"}, // a stage the Lead works
		"T-9":  {"lead", "", "route", "spec"},
		"T-10": {"owner", "planning", "work", "spec"},
		"T-11": {"building", "", "restart", ""},
		"T-12": {"merging", "", "merge", "check"},
	}
	want := map[string][4]string{
		"T-1": {"spec", "", "work", "spec"}, "T-2": {"ui", "ui", "work", "ui"}, "T-3": {"docs", "", "work", "docs"},
		"T-4": {"check", "", "work", "check"}, "T-5": {"api", "", "work", "api"}, "T-6": {"stopped", "check", "work", "check"},
		"T-7": {"stopped", "api", "work", "api"}, "T-8": {"sum", "", "work", "sum"}, "T-9": {"lead", "", "route", "spec"},
		"T-10": {"owner", "spec", "work", "spec"}, "T-11": {"api", "", "restart", ""}, "T-12": {"merging", "", "merge", "check"},
	}
	run := func(rr string, stop int) (steps int) {
		defer func() { recover() }()
		if err := (&upgrade{dir: rr, def: def, git: true, at: func(string) {
			if steps++; steps == stop {
				panic("killed")
			}
		}}).run(); err != nil {
			t.Error(err)
		}
		return
	}
	check := func(rr string) {
		t.Helper()
		for id, w := range want {
			it, raw := readTask(t, rr, id)
			if got := [4]string{it.Lane, it.LanePrev, it.Run.Step, it.Run.Stage}; got != w {
				t.Errorf("%s: %v, want %v", id, got, w)
			}
			if it.Gen != 7 || it.LaneAt != "2026-12-20T08:00:00Z" || it.Rank != float64(idNum(id)) {
				t.Errorf("%s: gen %d, there since %s, rank %v", id, it.Gen, it.LaneAt, it.Rank)
			}
			if raw["own"] != "kept" || raw["run"].(map[string]any)["own"] != "kept too" {
				t.Errorf("%s lost a field this rig-roll does not know: %v", id, raw)
			}
		}
		lines := map[string]MoveLine{}
		for _, l := range (&Factory{dir: rr}).readMoves() {
			if _, twice := lines[l.Task]; twice {
				t.Errorf("%s has two lines", l.Task)
			}
			lines[l.Task] = l
		}
		for id, w := range want {
			l, ok := lines[id]
			if ok != (was[id][0] != w[0]) {
				t.Errorf("%s: a line in the moves log: %v", id, ok)
			}
			if ok && (l.From != was[id][0] || l.To != w[0] || l.Who != "rig-roll" || l.Why != "Lanes are named by the stages now." || l.Gen != 7) {
				t.Errorf("%s: %+v", id, l)
			}
		}
	}
	rr := t.TempDir()
	format3(t, rr, was)
	total := run(rr, 0)
	check(rr)
	if total < 20 {
		t.Fatalf("only %d writes", total)
	}
	for k := 1; k <= total && !t.Failed(); k++ {
		rr := t.TempDir()
		format3(t, rr, was)
		run(rr, k)
		run(rr, 0)
		check(rr)
	}
}

// A task whose stage is gone, with no other of its kind, goes to the owner
// with a card that says so; Yes takes it to the start of the blueprint. A
// card asked before the upgrade can still be answered.
func TestATaskWhoseStageIsGoneGoesToTheOwner(t *testing.T) {
	pitest.Use(t)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	rr := filepath.Join(dir, ".rig-roll")
	format3(t, rr, map[string][4]string{"T-1": {"reviewing", "", "work", "review"}, "T-2": {"owner", "", "work", "build"}, "T-3": {"stopped", "reviewing", "work", "review"}})
	f := heldOpen(t, dir)
	it := item(t, f, "T-1")
	c := runCard(it)
	if it.Lane != LaneOwner || c == nil || !strings.Contains(c.Question, "Moved to the team's own lanes; its stage is gone.") || it.Run.Step != "route" || it.Run.Stage != "" {
		t.Fatalf("in %s at %s %q, card %+v", it.Lane, it.Run.Step, it.Run.Stage, c)
	}
	if !movesHave(t, f, stageGone) {
		t.Error("no line in the moves log")
	}
	if err := f.Answer(c.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.step("T-1"); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if it := item(t, f, "T-1"); it.Lane != LanePlanning || it.Run.Stage != "understand" {
		t.Errorf("Yes took it to %s", it.Lane)
	}
	if it := item(t, f, "T-3"); it.Lane != LaneStopped || it.LanePrev != LaneOwner || it.Run.Step != "route" {
		t.Errorf("the stopped one: %s from %s at %s", it.Lane, it.LanePrev, it.Run.Step)
	}
	if err := f.Answer("D-1", "yes", ""); err != nil {
		t.Fatalf("a card from before: %v", err)
	}
	if l := laneOfTask(f, "T-2"); l != LaneBuilding {
		t.Errorf("after it, T-2 is in %s", l)
	}
}

// Without git there is no merging lane to be left in.
func TestTheUpgradeWithoutGitLeavesNoTaskInMerging(t *testing.T) {
	logged(t)
	rr := t.TempDir()
	format3(t, rr, map[string][4]string{"T-1": {"merging", "", "merge", "build"}})
	if err := (&upgrade{dir: rr, def: testDef}).run(); err != nil {
		t.Fatal(err)
	}
	if it, _ := readTask(t, rr, "T-1"); it.Lane != LaneLead || it.Run.Step != "merge" {
		t.Fatalf("in %s at %s", it.Lane, it.Run.Step)
	}
}

// The old names in the moves logs stay as they are and count for the first
// stage of their kind.
func TestOldMovesCountForTheTeamsOwnLanes(t *testing.T) {
	lanes := teamLanes(defOf("lead", "find:a:triage", "fix:b:implement", "look:c:review"), true)
	moves := todaysLanes(lanes, []MoveLine{
		mv("2026-12-20T00:00:00Z", "T-1", "waiting", "planning"), mv("2026-12-20T01:00:00Z", "T-1", "planning", "building"),
		mv("2026-12-20T02:00:00Z", "T-1", "building", "reviewing"), mv("2026-12-20T03:00:00Z", "T-1", "reviewing", "building"),
		mv("2026-12-20T04:00:00Z", "T-1", "building", "fix"), // the upgrade's own line is no move
		mv("2026-12-20T05:00:00Z", "T-1", "fix", "done")})
	p := flowOf(lanes, FlowAll, flowAt(t, "2026-12-20T06:00:00Z"), moves, nil)
	if r := laneRow(t, p, "fix"); r.Stays != 2 || r.Total != 3*3600 || r.Name != "Fix" {
		t.Errorf("%+v", r)
	}
	if r := laneRow(t, p, "find"); r.Total != 3600 {
		t.Errorf("%+v", r)
	}
	if b := p.SentBack[0]; b.Count != 1 || b.FromName != "Look" || b.ToName != "Fix" {
		t.Errorf("%+v", p.SentBack)
	}
	// A stage that has an old name keeps its moves.
	own := teamLanes(defOf("lead", "first:a:implement", "building:b:implement"), true)
	if m := todaysLanes(own, []MoveLine{mv("2026-12-20T00:00:00Z", "T-1", "waiting", "building")}); m[0].To != "building" {
		t.Errorf("%+v", m[0])
	}
}
