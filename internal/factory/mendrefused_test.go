package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Tasks that ended "refused" before T-130, whose branch reached the base
// another way, read as merged when the team opens (owner, Dec 22).
func TestOldRefusedTasksWhoseBranchIsInTheBaseReadAsMerged(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	file := func(name string) {
		os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644)
		git(t, dir, "add", name)
		git(t, dir, "commit", "-q", "-m", name)
	}
	// T-2's branch reached main through T-1's merge.
	git(t, dir, "checkout", "-q", "-b", "b2", "main")
	file("two.txt")
	git(t, dir, "checkout", "-q", "-b", "b1", "main")
	file("one.txt")
	git(t, dir, "merge", "-q", "--no-ff", "--no-edit", "b2")
	git(t, dir, "checkout", "-q", "main")
	git(t, dir, "merge", "-q", "--no-ff", "--no-edit", "b1")
	// T-3's branch was merged by hand, by no task.
	git(t, dir, "checkout", "-q", "-b", "b3", "main")
	file("three.txt")
	git(t, dir, "checkout", "-q", "main")
	git(t, dir, "merge", "-q", "--no-ff", "--no-edit", "b3")
	// T-4's branch is not in main; T-5's branch is gone.
	git(t, dir, "checkout", "-q", "-b", "b4", "main")
	file("four.txt")
	git(t, dir, "checkout", "-q", "main")

	items := filepath.Join(dir, ".rig-roll", "items")
	os.MkdirAll(items, 0o755)
	put := func(id, branch, ended, summary string) {
		it := &Item{ID: id, Kind: "conversation", Title: id, State: "done", Branch: branch, Ended: ended, Summary: summary,
			Created: "2026-12-22T10:00:00Z", Lane: LaneDone, LaneAt: "2026-12-22T1" + id[2:] + ":00:00Z",
			Blocks: []Block{{Who: "rig-roll", To: "you", Text: "a line", At: "2026-12-22T10:00:00Z"}},
			Run:    &Run{Step: "done", Base: "main"}, Result: &Result{}}
		b, _ := json.Marshal(it)
		os.WriteFile(filepath.Join(items, id+".json"), b, 0o644)
	}
	refused := func(b string) string { return "Merge refused; the branch " + b + " is kept." }
	put("T-1", "b1", EndMerged, "Merged into main.")
	put("T-2", "b2", EndRefused, refused("b2"))
	put("T-3", "b3", EndRefused, refused("b3"))
	put("T-4", "b4", EndRefused, refused("b4"))
	put("T-5", "b5", EndRefused, refused("b5"))

	f := open(t, dir)
	want := map[string][2]string{
		"T-2": {EndMerged, "Merged into main (by T-1)."},
		"T-3": {EndMerged, "Merged into main."},
		"T-4": {EndRefused, refused("b4")},
		"T-5": {EndRefused, refused("b5")},
	}
	for id, w := range want {
		it := item(t, f, id)
		if it.Ended != w[0] || it.Summary != w[1] || it.Lane != LaneDone || len(it.Blocks) != 1 {
			t.Errorf("%s: ended %q summary %q lane %q blocks %d", id, it.Ended, it.Summary, it.Lane, len(it.Blocks))
		}
		if merged := w[0] == EndMerged; it.Result == nil || it.Result.Merged != merged {
			t.Errorf("%s: result %+v", id, it.Result)
		}
	}
	f.Close()

	// A second open changes nothing more.
	read := func() map[string]string {
		out := map[string]string{}
		for _, id := range []string{"T-1", "T-2", "T-3", "T-4", "T-5"} {
			b, _ := os.ReadFile(filepath.Join(items, id+".json"))
			out[id] = string(b)
		}
		return out
	}
	before := read()
	g := open(t, dir)
	g.Close()
	after := read()
	for id := range before {
		if before[id] != after[id] {
			t.Errorf("%s changed on the second open:\n%s\n%s", id, before[id], after[id])
		}
	}
}
