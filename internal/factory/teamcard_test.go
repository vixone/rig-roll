package factory

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// cardTeam is a held team with these tasks, put in as they are.
func cardTeam(t *testing.T, items ...*Item) *Factory {
	t.Helper()
	f := heldOpen(t, project(t, linear, "analyst:spec", "builder:implement:1:3"))
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, it := range items {
		f.items[it.ID] = it
	}
	return f
}

// inLane is a task in a lane, there since so long.
func inLane(id, lane string, ago time.Duration) *Item {
	it := &Item{ID: id, Kind: "conversation", Member: "lead", Title: "Task " + id, State: "open", Lane: lane,
		LaneAt: rfc(time.Now().Add(-ago)), Updated: now(), Run: &Run{Stage: "build"}}
	if lane == LaneDone {
		it.State, it.Ended = "done", "merged"
	}
	return it
}

func asks(it *Item, id, kind string, failed bool, ago time.Duration) *Item {
	it.Decisions = append(it.Decisions, &Decision{ID: id, Kind: kind, Failed: failed, Question: "Well?", Asked: rfc(time.Now().Add(-ago))})
	return it
}

func rows(c *CardView) (out []string) {
	for _, r := range c.Tasks {
		out = append(out, strings.TrimSpace(r.ID+" "+r.Ask+" "+r.Copy))
	}
	return out
}

func TestTheTeamCardListsWhatWaitsFirstAndThreeAtMost(t *testing.T) {
	waits := asks(inLane("T-9", LaneOwner, time.Minute), "D-2", "merge", false, time.Hour)
	failed := asks(inLane("T-7", LaneOwner, time.Minute), "D-1", "merge", true, 2*time.Hour)
	f := cardTeam(t, waits, failed,
		inLane("T-2", "build", 6*time.Minute), inLane("T-3", "build", time.Minute), inLane("T-4", "review", time.Minute),
		inLane("T-5", LaneBacklog, time.Minute), inLane("T-6", LaneDone, time.Minute))
	f.mu.Lock()
	f.busy["builder-1"] = "T-4"
	f.mu.Unlock()
	c := f.TeamCard()
	want := []string{"T-7 Merge failed", "T-9 Merge", "T-4  Builder-1"}
	if got := rows(c); !reflect.DeepEqual(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	// Two more of the three under way; the waiting two are not counted as under way.
	if c.More != 2 || c.Under != 3 || !c.Any {
		t.Fatalf("more %d under %d any %v", c.More, c.Under, c.Any)
	}
	if c.Tasks[0].Since != failed.Decisions[0].Asked || c.Tasks[2].Since != f.items["T-4"].LaneAt || c.Tasks[2].Member != "builder" || c.Tasks[2].Title != "Task T-4" {
		t.Fatalf("%+v", c.Tasks)
	}
}

func TestTheTeamCardSaysWhatWasDoneLast(t *testing.T) {
	if c := cardTeam(t).TeamCard(); c.Any || c.Last != nil || c.Tasks == nil || len(c.Tasks) != 0 {
		t.Fatalf("no task yet: %+v", c)
	}
	old := inLane("T-1", LaneDone, 48*time.Hour)
	newer := inLane("T-2", LaneDone, 24*time.Hour)
	stopped := inLane("T-3", LaneStopped, time.Minute)
	stopped.State = "done"
	c := cardTeam(t, old, newer, stopped).TeamCard()
	if !c.Any || c.Last == nil || c.Last.Title != "Task T-2" || c.Last.At != newer.LaneAt {
		t.Fatalf("last: %+v %+v", c, c.Last)
	}
	// Only a stopped task: there was one, and none was done.
	if c := cardTeam(t, stopped).TeamCard(); !c.Any || c.Last != nil {
		t.Fatalf("stopped only: %+v", c)
	}
	// A task in the archive is the last one done when memory has none.
	f := cardTeam(t)
	gone := inLane("T-4", LaneDone, 40*24*time.Hour)
	b, _ := json.Marshal(gone)
	os.MkdirAll(archiveDir(f.dir), 0o755)
	os.WriteFile(filepath.Join(archiveDir(f.dir), "T-4.json"), b, 0o644)
	f.mu.Lock()
	f.archN = 1
	f.mu.Unlock()
	if c := f.TeamCard(); c.Last == nil || c.Last.Title != "Task T-4" {
		t.Fatalf("from the archive: %+v", c)
	}
}

// The card counts as the team's page does, run on the same tasks.
func TestTheTeamCardCountsAsTheTeamPageDoes(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	goal := inLane("T-1", LaneBlocked, time.Minute)
	goal.Goal = &Goal{Pieces: []Piece{{Key: "a", Title: "A", Task: "T-2"}}}
	piece := inLane("T-2", "build", time.Minute)
	piece.PartOf = "T-1"
	bare := inLane("T-3", LaneBlocked, time.Minute) // a goal with no piece filed yet
	bare.Goal = &Goal{Pieces: []Piece{{Key: "a", Title: "A"}}}
	doneOld := inLane("T-4", LaneDone, time.Minute)
	doneOld.Updated = rfc(time.Now().Add(-48 * time.Hour))
	notMerged := inLane("T-5", LaneDone, time.Minute)
	notMerged.Ended = "not-merged"
	donePiece := inLane("T-6", LaneDone, time.Minute)
	donePiece.PartOf = "T-1"
	f := cardTeam(t, goal, piece, bare, doneOld, notMerged, donePiece,
		inLane("T-7", LaneDone, time.Minute), inLane("T-8", LaneDone, time.Minute),
		inLane("T-10", LaneHanded, time.Minute), inLane("T-11", LaneMerging, time.Minute), inLane("T-12", LaneLead, time.Minute),
		inLane("T-13", LaneWaiting, time.Minute), inLane("T-14", LaneBacklog, time.Minute), inLane("T-15", LaneStopped, time.Minute),
		asks(inLane("T-16", LaneOwner, time.Minute), "D-1", "merge", false, time.Minute),
		asks(inLane("T-17", "build", time.Minute), "D-2", "ask", false, time.Minute))
	f.mu.Lock()
	f.st.Pause = &Pause{At: now(), By: "you"}
	f.mu.Unlock()
	items, _ := json.Marshal(f.Items())
	b, err := os.ReadFile("../web/page.html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	fun := func(name string) string {
		m := regexp.MustCompile(`(?ms)^function ` + name + `\(.*?(\}$)`).FindString(page)
		if m == "" {
			t.Fatal("no function", name)
		}
		return m + "\n"
	}
	ended := regexp.MustCompile(`ended = (itemsOf\(lead\(\)\)\.filter\(.*\));\n`).FindStringSubmatch(page)
	if ended == nil {
		t.Fatal("teamPane no longer says which tasks it counts as done")
	}
	js := fun("underRow") + fun("doneToday") + `
const all = ` + string(items) + `, git = ` + map[bool]string{true: "true", false: "false"}[f.Summary().Git] + `;
const h = (tag, attrs) => attrs, setMode = () => {}, lead = () => 'lead', itemsOf = (m) => all.filter((it) => it.member === m);
console.log(parseInt(underRow({ items: all, pause: {} }).title, 10), doneToday(` + ended[1] + `));
`
	script := filepath.Join(t.TempDir(), "t.js")
	os.WriteFile(script, []byte(js), 0o644)
	out, err := exec.Command("node", script).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	c := f.TeamCard()
	// Under way: T-1 (its pieces are tasks), T-10, T-11, T-12 and T-17. Done
	// today, merged: T-7 and T-8.
	if got := strings.TrimSpace(string(out)); got != "5 2" || c.Under != 5 || c.Done != 2 {
		t.Fatalf("the page says %q, the card %d under way and %d done", got, c.Under, c.Done)
	}
}
