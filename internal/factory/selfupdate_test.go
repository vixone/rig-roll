package factory

import (
	"strings"
	"testing"
)

// T-125: a task waiting for its merge holds auto mode's self-update, and a
// check counts as busy whatever the task's words say.
func TestATaskWaitingForItsMergeIsNotQuiet(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:2")
	slowBuild(t, 300)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	first, second := otherMerge(t, f, "T-1", "T-2")
	waitFor(t, "the builders idle", func() bool { return len(f.Busy()) == 0 })
	if !f.MergeWaiting() || f.Quiet() {
		t.Fatalf("%s waits for its merge: merge waiting %v, quiet %v", second, f.MergeWaiting(), f.Quiet())
	}
	// The first card answered No: the second task reaches its own card,
	// which waits on the owner only.
	if err := f.Answer(pending(item(t, f, first)).ID, "no", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second merge card", func() bool { d := pending(item(t, f, second)); return d != nil && d.Kind == "merge" })
	waitFor(t, "quiet", func() bool { return f.Quiet() })
	if f.MergeWaiting() {
		t.Fatal("a card on the owner counts as a merge waiting")
	}
}

func TestBusyCountsAMergeCheckWhateverTheWords(t *testing.T) {
	f := &Factory{items: map[string]*Item{
		"T-1": {ID: "T-1", Title: "Alpha", Kind: "conversation", Summary: "Waiting for the merge of T-2 first.", Run: &Run{Step: "merge"}},
		"T-2": {ID: "T-2", Title: "Beta", Kind: "conversation", Merging: true, Run: &Run{Step: "merge"}},
	}}
	f.st.Active = []string{"T-1", "T-2"}
	f.checkJobs.Add(1)
	got := strings.Join(f.Busy(), "; ")
	if got != `a check is running; T-2 "Beta" is merging` {
		t.Fatalf("busy %q", got)
	}
	if !f.MergeWaiting() {
		t.Fatal("no merge waiting")
	}
	f.checkJobs.Add(-1)
	f.items["T-2"].Merging = false
	if !f.MergeWaiting() {
		t.Fatal("T-1 waits for its merge step")
	}
}
