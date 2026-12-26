package factory

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rigroll/internal/gittest"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// oldTeam makes a project whose .rig-roll is as v0.1.0 left it, at format 5.
func oldTeam(t *testing.T) string {
	t.Helper()
	dir := project(t, reviewed, "analyst:spec", "builder:implement:2:4", "reviewer:review")
	fillOld(t, filepath.Join(dir, ".rig-roll"))
	return dir
}

// fillOld writes a team's files at format 5: tasks in several lanes and one
// in the archive, state.json, a month of moves and an agent's log.
func fillOld(t *testing.T, rr string) {
	t.Helper()
	put := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		p := filepath.Join(rr, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	task := func(name, id, state, lane, step, stage string, rank int) {
		ended := ""
		if lane == LaneDone {
			ended = EndMerged
		}
		put(name+id+".json", map[string]any{"format": OldestFormat, "id": id, "kind": "conversation", "member": "lead",
			"title": "Task " + id, "state": state, "lane": lane, "rank": rank, "ended": ended, "created": "2026-12-20T10:00:00Z", "own": "kept",
			"run": map[string]any{"step": step, "stage": stage, "request": "Do " + id, "visits": map[string]int{}}})
	}
	task("items/", "T-1", "open", LaneWaiting, "start", "", 3)
	task("items/", "T-2", "open", LaneWaiting, "start", "", 4)
	task("items/", "T-3", "open", LaneLead, "report", LaneReviewing, 1)
	task("items/", "T-4", "open", LaneBuilding, "work", LaneBuilding, 2)
	task("items/", "T-5", "open", LaneReviewing, "work", LaneReviewing, 5)
	task("items/", "T-6", "done", LaneDone, "done", LaneReviewing, 0)
	task("items/", "T-7", "done", LaneDone, "done", LaneReviewing, 0)
	task("items/", "T-8", "done", LaneDone, "done", LaneReviewing, 0)
	task("items/archive/", "T-9", "done", LaneDone, "done", LaneReviewing, 0)
	put("state.json", map[string]any{"format": OldestFormat, "counters": map[string]int{"T": 9}, "members": map[string]any{}, "switchesInFolder": true})
	put("logs/moves-2026-12.jsonl", mv("2026-12-20T10:00:00Z", "T-4", LaneWaiting, LaneBuilding))
	put("logs/agents/builder.events-2026-12.jsonl", Event{Kind: "text", Member: "builder", Copy: "builder-1", Text: "from before", At: "2026-12-03T10:00:00Z"})
	put("notes/builder.json", []map[string]string{{"id": "N-1", "text": "kept", "at": "x"}})
}

// tree is every file under a folder, by its path in it. The definition and
// the members' worktrees are left out.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			if rel == "factory" || rel == "work" || rel == "tasks" || rel == "check" {
				return fs.SkipDir
			}
			return nil
		}
		b, err := os.ReadFile(p)
		if rel = filepath.ToSlash(rel); len(b) > 1<<20 {
			// A real team's logs are too large to hold.
			sum := sha256.Sum256(b)
			b = []byte(fmt.Sprintf("%d bytes, %x", len(b), sum))
		}
		out[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	for p, b := range want {
		if g, ok := got[p]; !ok {
			t.Errorf("%s: %s is gone", what, p)
		} else if g != b {
			t.Errorf("%s: %s changed", what, p)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("%s: %s is new", what, p)
		}
	}
}

// part is the files under a folder of a tree, by their path in it.
func part(tr map[string]string, prefix string) map[string]string {
	out := map[string]string{}
	for p, b := range tr {
		if rest, ok := strings.CutPrefix(p, prefix); ok {
			out[rest] = b
		}
	}
	return out
}

// backupsOf is the content of a team's backups, by the backup's name.
func backupsOf(tr map[string]string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for p, b := range part(tr, "backups/") {
		name, rest, _ := strings.Cut(p, "/")
		if out[name] == nil {
			out[name] = map[string]string{}
		}
		out[name][rest] = b
	}
	return out
}

// toBackUp is what of a team's files the backup holds.
func toBackUp(old map[string]string) map[string]string {
	out := map[string]string{}
	for p, b := range old {
		if p == "state.json" || strings.HasPrefix(p, "logs/moves-") || upgraded(p) {
			out[p] = b
		}
	}
	return out
}

// upgraded says whether a file of a team's folder is an item file the upgrade
// gives its number: the archive's keep theirs.
func upgraded(p string) bool {
	name, ok := strings.CutPrefix(p, "items/")
	return ok && !strings.Contains(name, "/") && strings.HasSuffix(name, ".json")
}

// sameButFormat says whether two saved files differ only in the number the
// upgrade raises.
func sameButFormat(t *testing.T, old, now string) bool {
	t.Helper()
	var a, b map[string]any
	if json.Unmarshal([]byte(old), &a) != nil || json.Unmarshal([]byte(now), &b) != nil {
		return false
	}
	if fmt.Sprint(a["format"]) == fmt.Sprint(FileFormat) || fmt.Sprint(b["format"]) != fmt.Sprint(FileFormat) {
		return false
	}
	delete(a, "format")
	delete(b, "format")
	return reflect.DeepEqual(a, b)
}

// sameLanes checks an opened team against its files from before the upgrade:
// each task in the lane and the place in line it had.
func sameLanes(t *testing.T, f *Factory, old map[string]string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for p, b := range old {
		var it Item
		if !upgraded(p) || json.Unmarshal([]byte(b), &it) != nil || it.ID == "" {
			continue
		}
		now := f.find(it.ID)
		if now == nil {
			t.Errorf("%s is lost", p)
			continue
		}
		if !isTask(&it) {
			continue
		}
		if now.Lane != it.Lane || !f.hasLane(now.Lane) || it.Rank != 0 && !parked(it.Lane) && now.Rank != it.Rank {
			t.Errorf("%s is in %s at %v, was in %s at %v", it.ID, now.Lane, now.Rank, it.Lane, it.Rank)
		}
		if now.State != it.State || it.Run != nil && now.Run != nil && now.Run.Paused != it.Run.Paused {
			t.Errorf("%s: state %q, was %q", it.ID, now.State, it.State)
		}
	}
}

// checkUpgraded compares a team's files with what they were at format 5.
func checkUpgraded(t *testing.T, what string, old, now map[string]string) {
	t.Helper()
	for p, b := range old {
		if p == "state.json" || upgraded(p) {
			if !sameButFormat(t, b, now[p]) {
				t.Errorf("%s: %s is not the same but for its number", what, p)
			}
		} else if now[p] != b {
			t.Errorf("%s: %s changed", what, p)
		}
	}
	bs := backupsOf(now)
	if len(bs) != 1 {
		t.Fatalf("%s: %d backups, want one and no mark", what, len(bs))
	}
	for name, b := range bs {
		if !strings.HasPrefix(name, "format-5-") || strings.HasSuffix(name, ".partial") {
			t.Errorf("%s: the backup is called %s", what, name)
		}
		sameTree(t, what+": the backup", b, toBackUp(old))
	}
}

func TestTheUpgradeKeepsEveryFileAndRunsOnce(t *testing.T) {
	rr := t.TempDir()
	fillOld(t, rr)
	old := tree(t, rr)
	first := ""
	u := &upgrade{dir: rr, at: func(what string) {
		if !strings.HasPrefix(what, "backup") && first == "" {
			first = what
			// Nothing was touched before the backup was whole.
			for name, b := range backupsOf(tree(t, rr)) {
				if name != "upgrading" {
					sameTree(t, "the backup before "+what, b, toBackUp(old))
				}
			}
			for p, b := range old {
				if now, _ := os.ReadFile(filepath.Join(rr, p)); string(now) != b {
					t.Errorf("%s changed before the backup was made", p)
				}
			}
		}
	}}
	if err := u.run(); err != nil {
		t.Fatal(err)
	}
	if first == "" {
		t.Fatal("nothing was upgraded")
	}
	now := tree(t, rr)
	checkUpgraded(t, "upgraded", old, now)

	again := &upgrade{dir: rr, at: func(what string) { t.Errorf("a second run writes %s", what) }}
	if err := again.run(); err != nil {
		t.Fatal(err)
	}
	sameTree(t, "a second run", tree(t, rr), now)
}

// A kill between any two writes: the next run finishes the upgrade, with the
// one backup of the files as they were.
func TestAKillBetweenAnyTwoFilesIsFinishedByTheNextStart(t *testing.T) {
	logged(t)
	type killed struct{}
	runTo := func(rr string, stop int) (steps int, last string) {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(killed); !ok {
					panic(r)
				}
			}
		}()
		u := &upgrade{dir: rr, at: func(what string) {
			steps++
			last = what
			if steps == stop {
				panic(killed{})
			}
		}}
		if err := u.run(); err != nil {
			t.Fatal(err)
		}
		return
	}
	whole := t.TempDir()
	fillOld(t, whole)
	total, _ := runTo(whole, 0)
	if total < 20 {
		t.Fatalf("only %d writes", total)
	}
	for k := 1; k <= total; k++ {
		rr := t.TempDir()
		fillOld(t, rr)
		old := tree(t, rr)
		_, at := runTo(rr, k)
		// A second kill, one write into the next run.
		runTo(rr, 2)
		runTo(rr, 0)
		checkUpgraded(t, fmt.Sprintf("killed before write %d (%s)", k, at), old, tree(t, rr))
		if t.Failed() {
			return
		}
	}
}

func TestAFailedBackupLeavesTheFilesAndTheTeamClosed(t *testing.T) {
	pitest.Use(t)
	dir := oldTeam(t)
	rr := filepath.Join(dir, ".rig-roll")
	os.WriteFile(filepath.Join(rr, "backups"), []byte("in the way"), 0o644)
	old := tree(t, rr)
	_, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err == nil || !strings.Contains(err.Error(), "the backup before it could not be made, so nothing was changed") {
		t.Fatalf("opened: %v", err)
	}
	sameTree(t, "after a failed backup", tree(t, rr), old)

	// With the way free it opens, and the lock of the first try is gone.
	os.Remove(filepath.Join(rr, "backups"))
	heldOpen(t, dir)
}

func TestATeamFromANewerRigRollDoesNotOpen(t *testing.T) {
	pitest.Use(t)
	for name, file := range map[string]string{"state.json": "state.json", "one item beside an older state.json": "items/T-1.json"} {
		t.Run(name, func(t *testing.T) {
			dir := oldTeam(t)
			rr := filepath.Join(dir, ".rig-roll")
			b, err := os.ReadFile(filepath.Join(rr, file))
			if err != nil {
				t.Fatal(err)
			}
			// A field whose shape a later format changed is no reason to
			// call the file damaged.
			b = bytes.Replace(b, []byte(`"format":5`), []byte(`"format":9,"blocks":{"now":"a map"},"members":3`), 1)
			os.WriteFile(filepath.Join(rr, file), b, 0o644)
			old := tree(t, rr)
			exclude, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
			_, err = Open(Options{ID: "test", Name: "Test", Project: dir})
			if err == nil || err.Error() != "This team's files are from a newer rig-roll (format 9; this one reads up to 6). Update rig-roll." {
				t.Fatalf("opened: %v", err)
			}
			sameTree(t, "a refused team", tree(t, rr), old)
			if now, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude")); string(now) != string(exclude) {
				t.Error("the project's git exclude file changed")
			}
			if _, err := os.Stat(filepath.Join(rr, "work")); err == nil {
				t.Error("the work folder was made")
			}
		})
	}
}

func TestANewTeamGetsTheFormatAndNoBackup(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	id := newTask(f, "One")
	for _, p := range []string{"state.json", "items/" + id + ".json"} {
		b, err := os.ReadFile(filepath.Join(dir, ".rig-roll", p))
		if err != nil {
			t.Fatal(err)
		}
		if n, err := formatOf(b); err != nil || n != FileFormat || !bytes.Contains(b, []byte(`"format"`)) {
			t.Errorf("%s has format %d (%v)", p, n, err)
		}
	}
	gone(t, filepath.Join(dir, ".rig-roll", "backups"))
}

// The team opens on its format 5 files with every task, its moves, its chat
// and its archive.
func TestAFormat5TeamOpensWithItsTasksItsChatAndItsArchive(t *testing.T) {
	pitest.Use(t)
	dir := oldTeam(t)
	rr := filepath.Join(dir, ".rig-roll")
	old := tree(t, rr)
	before := (&Factory{dir: rr}).readMoves()
	f := heldOpen(t, dir)
	sameLanes(t, f, old)
	if made := f.readMoves(); len(before) == 0 || !reflect.DeepEqual(made[:len(before)], before) {
		t.Errorf("the moves: %+v, was %+v", made, before)
	}
	if list, n := f.Archived("", 10); n != 1 || list[0].ID != "T-9" || list[0].Title != "Task T-9" {
		t.Errorf("the archive: %d, %+v", n, list)
	}
	found := false
	for _, e := range f.Since(0) {
		found = found || e.Text == "from before"
	}
	if !found {
		t.Error("the chat from before the upgrade is not read")
	}
}

// TestUpgradeACopyOfARealTeam upgrades and opens a copy of the .rig-roll
// folder RIGROLL_REAL_COPY names, which it only reads:
//
//	RIGROLL_REAL_COPY=/path/to/.rig-roll go test -run TestUpgradeACopyOfARealTeam -v ./internal/factory
func TestUpgradeACopyOfARealTeam(t *testing.T) {
	src := os.Getenv("RIGROLL_REAL_COPY")
	if src == "" {
		t.Skip("RIGROLL_REAL_COPY names no folder")
	}
	pitest.Use(t)
	dir := t.TempDir()
	gittest.Repo(t, dir)
	rr := filepath.Join(dir, ".rig-roll")
	os.MkdirAll(rr, 0o755)
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		switch e.Name() {
		case "tasks", "work", "check", "run", "hub.lock":
			continue // their git links lead to the real project
		}
		cp := exec.Command("cp", "-Rp", filepath.Join(src, e.Name()), rr)
		cp.Env = worktree.Env()
		if out, err := cp.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	old := tree(t, rr)
	before := (&Factory{dir: rr}).readMoves()
	from, err := readFormat(rr)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := (&upgrade{dir: rr}).run(); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	now := tree(t, rr)
	items := 0
	for p, b := range old {
		switch {
		case p == "state.json" || upgraded(p):
			items++
			if from < FileFormat && !sameButFormat(t, b, now[p]) {
				t.Errorf("%s is not the same but for its number", p)
			}
		default:
			if now[p] != b {
				t.Errorf("%s changed", p)
			}
		}
	}
	if after := (&Factory{dir: rr}).readMoves(); !reflect.DeepEqual(after, before) {
		t.Errorf("%d moves after, %d before", len(after), len(before))
	}
	t.Logf("format %d: %d item files and state.json and %d moves upgraded in %s", from, items-1, len(before), took)

	start = time.Now()
	f := heldOpen(t, dir)
	t.Logf("opened in %s", time.Since(start))
	sameLanes(t, f, old)
	f.mu.Lock()
	defer f.mu.Unlock()
	count := map[string]int{}
	for id, it := range f.items {
		if isTask(it) {
			count[it.Lane]++
			if !f.hasLane(it.Lane) {
				t.Errorf("%s is in %q, which the team does not have", id, it.Lane)
			}
		}
	}
	t.Logf("%d items; tasks by lane: %v", len(f.items), count)
}
