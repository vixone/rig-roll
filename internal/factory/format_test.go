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
	"sort"
	"strings"
	"testing"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// oldTeam makes a project whose .rig-roll is as a rig-roll before formats
// left it: today's team of testdata/lanes, a moves.log over two months, and
// the agents' logs. most > 0 keeps only that many items.
func oldTeam(t *testing.T, most int) string {
	t.Helper()
	dir := project(t, reviewed, "analyst:spec", "builder:implement:2:4", "reviewer:review")
	fillOld(t, filepath.Join(dir, ".rig-roll"), most)
	return dir
}

func fillOld(t *testing.T, rr string, most int) {
	t.Helper()
	put := func(name, text string) {
		t.Helper()
		p := filepath.Join(rr, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join("testdata", "lanes")
	names, _ := filepath.Glob(filepath.Join(src, "items", "*.json"))
	var ids []string
	for i, p := range names {
		if most > 0 && i >= most {
			break
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		put("items/"+filepath.Base(p), string(b))
		ids = append(ids, strings.TrimSuffix(filepath.Base(p), ".json"))
	}
	b, err := os.ReadFile(filepath.Join(src, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	put("state.json", string(b))
	var log strings.Builder
	at := time.Date(2026, 11, 28, 20, 0, 0, 0, time.UTC)
	lanes := []string{LaneWaiting, LanePlanning, LaneBuilding, LaneReviewing, LaneBuilding, LaneReviewing, LaneMerging, LaneDone}
	for i := 0; i < 60; i++ {
		from := "old"
		if i%len(lanes) > 0 {
			from = lanes[i%len(lanes)-1]
		}
		l := MoveLine{At: at.Format(time.RFC3339), Task: ids[(i/len(lanes))%len(ids)], From: from, To: lanes[i%len(lanes)], Who: "rig-roll", Why: "made", Gen: i, Refused: i%11 == 10}
		j, _ := json.Marshal(l)
		log.Write(append(j, '\n'))
		if i == 20 {
			log.Write(append(j, '\n')) // the same line twice stays twice
			log.WriteString("{\"at\":\"2026-1\n")
		}
		at = at.Add(97 * time.Minute)
	}
	log.WriteString(`{"at":"cut`) // a last line cut by a crash
	put("moves.log", log.String())
	ev, _ := json.Marshal(Event{Kind: "text", Member: "builder", Copy: "builder-1", Text: "from before", At: "2026-12-03T10:00:00Z"})
	put("agents/builder.events.jsonl", string(ev)+"\n")
	put("agents/builder-1.jsonl", "{\"type\":\"raw\"}\n")
	put("agents/builder-1.stderr.log", "a word\n")
	put("agents/lead.jsonl", "{\"type\":\"lead\"}\n")
	when := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	for _, n := range []string{"builder.events.jsonl", "builder-1.jsonl", "builder-1.stderr.log", "lead.jsonl"} {
		os.Chtimes(filepath.Join(rr, "agents", n), when, when)
	}
	put("notes/builder.json", `[{"id":"N-1","text":"kept","at":"x"}]`)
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
		if rel = filepath.ToSlash(rel); len(b) > 1<<20 && rel != "moves.log" {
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

func toBackUp(old map[string]string) map[string]string {
	out := map[string]string{"state.json": old["state.json"], "moves.log": old["moves.log"]}
	for p, b := range part(old, "items/") {
		out["items/"+p] = b
	}
	return out
}

// sameButFormat says whether two saved files differ only in what the upgrade
// to today's format changes: the number, a task's rank, the lists that left
// state.json, and a work lane of the three old ones (laneupgrade_test.go).
func sameButFormat(t *testing.T, old, now string) bool {
	t.Helper()
	var a, b map[string]any
	if json.Unmarshal([]byte(old), &a) != nil || json.Unmarshal([]byte(now), &b) != nil {
		return false
	}
	if fmt.Sprint(a["format"]) == fmt.Sprint(FileFormat) || fmt.Sprint(b["format"]) != fmt.Sprint(FileFormat) {
		return false
	}
	for _, k := range []string{"queue", "active", "running"} {
		if _, ok := b[k]; ok {
			return false
		}
		delete(a, k)
	}
	for _, k := range []string{"lane", "lanePrev"} {
		if inList([]string{oldPlanning, oldBuilding, oldReviewing}, fmt.Sprint(a[k])) && b[k] != nil {
			delete(a, k)
			delete(b, k)
		}
	}
	for _, k := range []string{"format", "rank"} {
		delete(a, k)
		delete(b, k)
	}
	return reflect.DeepEqual(a, b)
}

// oldLine is the line of a team at format 1 or 2: the running tasks, then
// those in line, as its state.json lists them. Only a task that is still in
// line after the upgrade (in) counts.
func oldLine(t *testing.T, state string, in func(id string) bool) []string {
	t.Helper()
	var st struct {
		Queue, Active []string
		Running       string
	}
	if err := json.Unmarshal([]byte(state), &st); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, id := range append(append([]string{st.Running}, st.Active...), st.Queue...) {
		if id != "" && in(id) && !inList(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// sameLine checks an opened team against its files from before the upgrade:
// each task in the lane it had, and the line in the order it had.
func sameLine(t *testing.T, f *Factory, old map[string]string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for p, b := range part(old, "items/") {
		var it Item
		if json.Unmarshal([]byte(b), &it) != nil || it.Lane == "" {
			continue
		}
		now := f.items[it.ID]
		if now == nil {
			t.Errorf("%s is lost", p)
			continue
		}
		if to, _ := carry(teamLanes(f.def, f.git), &it, it.Lane); now.Lane != to || !f.hasLane(now.Lane) {
			t.Errorf("%s is in %s, was in %s", it.ID, now.Lane, it.Lane)
		}
		if now.State != it.State || it.Run != nil && now.Run.Paused != it.Run.Paused {
			t.Errorf("%s: state %q paused %q, was %q %q", it.ID, now.State, now.Run.Paused, it.State, it.Run.Paused)
		}
	}
	line := idsOf(f.line())
	want := oldLine(t, old["state.json"], func(id string) bool { return inList(line, id) })
	if len(line) < len(want) || strings.Join(line[:len(want)], " ") != strings.Join(want, " ") {
		t.Errorf("the line is %v, was %v", line, want)
	}
	for _, id := range line[len(want):] {
		t.Logf("%s was in no list; it is at the end of the line now", id)
	}
}

// checkUpgraded compares a team's files with what they were at format 1.
func checkUpgraded(t *testing.T, what string, old, now map[string]string) {
	t.Helper()
	for p, b := range old {
		switch {
		case p == "state.json" || strings.HasPrefix(p, "items/"):
			if !sameButFormat(t, b, now[p]) {
				t.Errorf("%s: %s is not the same but for its number", what, p)
			}
		case p == "moves.log", strings.HasPrefix(p, "agents/"):
			if _, ok := now[p]; ok {
				t.Errorf("%s: %s is still there", what, p)
			}
		default:
			if now[p] != b {
				t.Errorf("%s: %s changed", what, p)
			}
		}
	}
	var months string
	for _, m := range []string{"2026-11", "2026-12"} {
		text := now["logs/moves-"+m+".jsonl"]
		if text == "" {
			t.Errorf("%s: no moves of %s", what, m)
		}
		for _, l := range parseMoves([]byte(text)) {
			if !strings.HasPrefix(l.At, m) {
				t.Errorf("%s: a move of %s is in %s", what, l.At, m)
			}
		}
		months += text
	}
	if months != old["moves.log"]+"\n" {
		t.Errorf("%s: the months together are not moves.log", what)
	}
	for from, to := range map[string]string{
		"builder.events.jsonl": "builder.events-2026-12.jsonl", "builder-1.jsonl": "builder-1-2026-12.jsonl",
		"builder-1.stderr.log": "builder-1-2026-12.stderr.log", "lead.jsonl": "lead-2026-12.jsonl"} {
		if now["logs/agents/"+to] != old["agents/"+from] {
			t.Errorf("%s: %s is not %s", what, to, from)
		}
	}
	bs := backupsOf(now)
	if len(bs) != 1 {
		t.Fatalf("%s: %d backups, want one and no mark", what, len(bs))
	}
	for name, b := range bs {
		if !strings.HasPrefix(name, "format-1-") || strings.HasSuffix(name, ".partial") {
			t.Errorf("%s: the backup is called %s", what, name)
		}
		sameTree(t, what+": the backup", b, toBackUp(old))
	}
}

func TestTheUpgradeKeepsEveryFileAndRunsOnce(t *testing.T) {
	rr := t.TempDir()
	fillOld(t, rr, 0)
	old := tree(t, rr)
	first := ""
	u := &upgrade{def: testDef, git: true, dir: rr, at: func(what string) {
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

	again := &upgrade{def: testDef, git: true, dir: rr, at: func(what string) { t.Errorf("a second run writes %s", what) }}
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
		u := &upgrade{def: testDef, git: true, dir: rr, at: func(what string) {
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
	fillOld(t, whole, 6)
	total, _ := runTo(whole, 0)
	if total < 20 {
		t.Fatalf("only %d writes", total)
	}
	for k := 1; k <= total; k++ {
		rr := t.TempDir()
		fillOld(t, rr, 6)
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
	dir := oldTeam(t, 6)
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
	for name, file := range map[string]string{"state.json": "state.json", "one item beside an old state.json": "items/T-1.json"} {
		t.Run(name, func(t *testing.T) {
			dir := oldTeam(t, 0)
			rr := filepath.Join(dir, ".rig-roll")
			b, err := os.ReadFile(filepath.Join(rr, file))
			if err != nil {
				t.Fatal(err)
			}
			// A field whose shape a later format changed is no reason to
			// call the file damaged.
			b = bytes.Replace(b, []byte("{"), []byte(`{"format": 9, "blocks": {"now": "a map"}, "members": 3,`), 1)
			os.WriteFile(filepath.Join(rr, file), b, 0o644)
			old := tree(t, rr)
			exclude, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
			_, err = Open(Options{ID: "test", Name: "Test", Project: dir})
			if err == nil || err.Error() != "This team's files are from a newer rig-roll (format 9; this one reads up to 5). Update rig-roll." {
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

// A team at format 2 keeps its lanes, and its line leaves state.json for the
// tasks. A kill between any two writes gives the same ranks in the end.
func TestTheLineMovesFromTheStateIntoTheTasks(t *testing.T) {
	logged(t)
	fill := func() (string, map[string]string) {
		rr := t.TempDir()
		put := func(name string, v any) {
			b, _ := json.Marshal(v)
			os.MkdirAll(filepath.Dir(filepath.Join(rr, name)), 0o755)
			os.WriteFile(filepath.Join(rr, name), b, 0o644)
		}
		for id, lane := range map[string]string{"T-1": oldBuilding, "T-2": LaneWaiting, "T-3": LaneWaiting, "T-4": LaneMerging,
			"T-5": LaneOwner, "T-6": LaneDone, "T-7": LaneLead, "T-8": LaneStopped} {
			put("items/"+id+".json", map[string]any{"format": 2, "id": id, "kind": "conversation", "lane": lane, "run": map[string]any{"step": "start"}, "own": "kept"})
		}
		put("state.json", map[string]any{"format": 2, "counters": map[string]int{"T": 8}, "active": []string{"T-7", "T-1"},
			"queue": []string{"T-3", "T-8", "T-5", "T-2", "T-1", "T-6"}, "running": ""})
		return rr, tree(t, rr)
	}
	run := func(rr string, stop int) (steps int) {
		defer func() { recover() }()
		if err := (&upgrade{def: testDef, git: true, dir: rr, at: func(string) {
			if steps++; steps == stop {
				panic("killed")
			}
		}}).run(); err != nil {
			t.Error(err)
		}
		return
	}
	check := func(rr string, old map[string]string) {
		t.Helper()
		now := tree(t, rr)
		for p, b := range old {
			if !sameButFormat(t, b, now[p]) {
				t.Errorf("%s: %s", p, now[p])
			}
		}
		want := map[string]float64{"T-7": 1, "T-1": 2, "T-3": 3, "T-5": 5, "T-2": 6} // T-4 was in no list; T-6 and T-8 have no place
		for i := 1; i <= 8; i++ {
			id := fmt.Sprintf("T-%d", i)
			var it Item
			json.Unmarshal([]byte(now["items/"+id+".json"]), &it)
			if it.Rank != want[id] {
				t.Errorf("%s has rank %v, want %v", id, it.Rank, want[id])
			}
		}
	}
	rr, old := fill()
	total := run(rr, 0)
	check(rr, old)
	for k := 1; k <= total && !t.Failed(); k++ {
		rr, old := fill()
		run(rr, k)
		run(rr, 0)
		check(rr, old)
	}
	if total < 10 {
		t.Fatalf("only %d writes", total)
	}
}

// The team opens on its old files with every task, and the Flow page shows
// what it would have shown from the one moves.log.
func TestAnOldTeamOpensWithItsTasksItsChatAndTheSameFlow(t *testing.T) {
	pitest.Use(t)
	dir := oldTeam(t, 0)
	rr := filepath.Join(dir, ".rig-roll")
	old := tree(t, rr)
	before := parseMoves([]byte(old["moves.log"]))
	if err := (&upgrade{def: testDef, git: true, dir: rr}).run(); err != nil {
		t.Fatal(err)
	}
	if after := (&Factory{dir: rr}).readMoves(); !reflect.DeepEqual(after, before) || len(after) < 50 {
		t.Fatalf("%d moves after, %d before", len(after), len(before))
	}
	f := heldOpen(t, dir)
	sameLine(t, f, old)
	f.mu.Lock()
	for p := range part(old, "items/") {
		if id := strings.TrimSuffix(p, ".json"); f.items[id] == nil {
			t.Errorf("%s is lost", id)
		}
	}
	var tasks []flowTask
	for _, it := range f.items {
		if it.Kind == "conversation" {
			tasks = append(tasks, flowTask{id: it.ID, lane: it.Lane, laneAt: it.LaneAt})
		}
	}
	f.mu.Unlock()
	at := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	made := f.readMoves()[:len(before)] // opening adds lines of its own
	for _, period := range []string{FlowToday, FlowWeek, FlowAll} {
		a, b := flowOf(testLanes, period, at, before, tasks), flowOf(testLanes, period, at, made, tasks)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s: %+v, was %+v", period, b, a)
		}
		if period == FlowAll && laneRow(t, b, LaneBuilding).Total == 0 {
			t.Error("no time in Building to compare")
		}
	}
	found := false
	for _, e := range f.Since(0) {
		found = found || e.Text == "from before"
	}
	if !found {
		t.Error("the chat from before the upgrade is not read")
	}
}

// One start both upgrades the files and moves the small route and auto mode
// from state.json to the folder (T-143). A start that is refused moves
// neither.
func TestTheUpgradeAndTheSwitchesMoveInOneStart(t *testing.T) {
	pitest.Use(t)
	dir := oldTeam(t, 6)
	rr := filepath.Join(dir, ".rig-roll")
	state := `{"members": {}, "config": {"noRoute": true, "auto": true}, "counters": {}, "queue": []}`
	os.WriteFile(filepath.Join(rr, "state.json"), []byte(state), 0o644)
	yaml := filepath.Join(DefDir(dir), "factory.yaml")
	old, _ := os.ReadFile(yaml)
	os.WriteFile(filepath.Join(rr, "backups"), []byte("in the way"), 0o644)
	if _, err := Open(Options{ID: "test", Name: "Test", Project: dir}); err == nil {
		t.Fatal("opened without a backup")
	}
	if b, _ := os.ReadFile(yaml); string(b) != string(old) {
		t.Fatal("a refused start changed factory.yaml")
	}
	os.Remove(filepath.Join(rr, "backups"))
	f := heldOpen(t, dir)
	if s := f.Summary(); s.Route || !s.Auto {
		t.Fatalf("small route %v, auto %v", s.Route, s.Auto)
	}
	if d := f.Def(); d.SmallRoute || !d.Auto {
		t.Fatalf("the folder: small route %v, auto %v", d.SmallRoute, d.Auto)
	}
	for name, b := range backupsOf(tree(t, rr)) {
		if b["state.json"] != state {
			t.Errorf("%s: state.json is %s", name, b["state.json"])
		}
	}
}

// Moves written by an older rig-roll after going back join the months that
// are there.
func TestALaterMovesLogJoinsItsMonth(t *testing.T) {
	rr := t.TempDir()
	line := func(at, task string) string {
		j, _ := json.Marshal(mv(at, task, LaneWaiting, LaneBuilding))
		return string(j) + "\n"
	}
	os.MkdirAll(agentLogs(rr), 0o755)
	os.MkdirAll(filepath.Join(rr, "agents"), 0o755)
	os.WriteFile(movesFile(rr, "2026-12"), []byte(line("2026-12-01T00:00:00Z", "T-1")), 0o644)
	os.WriteFile(filepath.Join(rr, "moves.log"), []byte(line("2026-12-02T00:00:00Z", "T-2")), 0o644)
	raw := filepath.Join(rr, "agents", "lead.jsonl")
	os.WriteFile(raw, []byte("later"), 0o644)
	fi, _ := os.Stat(raw)
	month := fi.ModTime().UTC().Format(monthLayout)
	os.WriteFile(filepath.Join(agentLogs(rr), "lead-"+month+".jsonl"), []byte("there"), 0o644)
	if err := (&upgrade{def: testDef, git: true, dir: rr}).run(); err != nil {
		t.Fatal(err)
	}
	tr := tree(t, rr)
	if got := tr["logs/moves-2026-12.jsonl"]; got != line("2026-12-01T00:00:00Z", "T-1")+line("2026-12-02T00:00:00Z", "T-2") {
		t.Errorf("the month: %q", got)
	}
	if tr["logs/agents/lead-"+month+".jsonl"] != "there" || tr["logs/agents/lead-"+month+".2.jsonl"] != "later" {
		t.Errorf("the Lead's logs: %v", part(tr, "logs/agents/"))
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
	git(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "first")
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
	before := parseMoves([]byte(old["moves.log"]))
	if old["moves.log"] == "" {
		before = (&Factory{dir: rr}).readMoves()
	}
	from, err := readFormat(rr)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	def, err := ofs.Load(DefDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := (&upgrade{def: def, git: true, dir: rr}).run(); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	now := tree(t, rr)
	items := 0
	for p, b := range old {
		switch {
		case strings.HasPrefix(p, "items/") && strings.HasSuffix(p, ".json"), p == "state.json":
			items++
			if from < FileFormat && !sameButFormat(t, b, now[p]) {
				t.Errorf("%s is not the same but for its number", p)
			}
		case p == "moves.log", strings.HasPrefix(p, "agents/"):
		default:
			if now[p] != b && !strings.HasPrefix(p, "logs/moves-") {
				t.Errorf("%s changed", p)
			}
		}
	}
	logs := func(tr map[string]string) (all []string) {
		for _, dir := range []string{"agents/", "logs/agents/"} {
			for _, b := range part(tr, dir) {
				all = append(all, b)
			}
		}
		sort.Strings(all)
		return
	}
	if a, b := logs(old), logs(now); !reflect.DeepEqual(a, b) {
		t.Errorf("the agents' logs changed: %d files, were %d", len(b), len(a))
	}
	after, renamed := (&Factory{dir: rr}).readMoves(), 0
	for len(after) > 0 && after[len(after)-1].Why == lanesRenamed {
		after, renamed = after[:len(after)-1], renamed+1
	}
	if !reflect.DeepEqual(after, before) {
		t.Errorf("%d moves after, %d before", len(after), len(before))
	}
	t.Logf("format %d: %d item files and state.json, %d moves and %d agents' logs upgraded in %s", from, items-1, len(before), len(logs(now)), took)

	start = time.Now()
	f := heldOpen(t, dir)
	t.Logf("opened in %s; %d tasks had a lane renamed", time.Since(start), renamed)
	sameLine(t, f, old)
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
	if len(f.items) < items-1 {
		t.Errorf("%d items open, %d files", len(f.items), items-1)
	}
	for p := range part(old, "items/") {
		if id, ok := strings.CutSuffix(p, ".json"); ok && !strings.Contains(p, "/") && f.items[id] == nil {
			t.Errorf("%s is lost", id)
		}
	}
}
