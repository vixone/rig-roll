package factory

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// readyNow gives a task a new time of becoming ready to merge.
func readyNow(f *Factory, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[id].Run.ready()
	f.saveItem(f.items[id])
}

func ahead(t *testing.T, f *Factory, when string, want map[string]string) {
	t.Helper()
	for id, w := range want {
		if got := aheadOf(f, id); got != w {
			t.Errorf("%s: %s waits for %q, want %q", when, id, got, w)
		}
	}
}

// A task that clashes after another was ready waits for it, though it stands
// higher in the line; one that clashed before goes first. An earlier clashed
// task still goes before both.
func TestAReadyTaskIsNotPassedByALaterClash(t *testing.T) {
	f, _ := heldLine(t, "blocker.txt", "same.txt", "same.txt", "same.txt") // B=T-2 A=T-3 C=T-4
	clashedAgo(f, "T-2", 0)
	ahead(t, f, "B clashed after", map[string]string{"T-3": "", "T-2": "T-3"})
	f.mu.Lock()
	if got := f.mergeAhead(f.items["T-3"]); got != "T-1" {
		t.Errorf("A stands behind %q", got)
	}
	f.mu.Unlock()
	clashedAgo(f, "T-4", time.Minute)
	ahead(t, f, "A behind C", map[string]string{"T-3": "T-4", "T-2": "T-4", "T-4": ""})
	clashedAgo(f, "T-2", 2*time.Minute)
	ahead(t, f, "B clashed before", map[string]string{"T-3": "T-2", "T-2": "", "T-4": "T-2"})
}

// The owner's card on the ready task keeps the merge line as before.
func TestAReadyTaskWithAnOpenCardHoldsByTheLine(t *testing.T) {
	f, _ := heldLine(t, "same.txt", "same.txt")
	clashedAgo(f, "T-2", 0)
	ahead(t, f, "open card", map[string]string{"T-1": "", "T-2": ""})
	f.mu.Lock()
	defer f.mu.Unlock()
	if got := f.mergeWaitWords(f.items["T-2"], f.mergeAhead(f.items["T-2"])); got != "Waiting for the merge of T-1 first." {
		t.Fatalf("T-2 says %q", got)
	}
}

func TestTheReadyOrderSurvivesARestart(t *testing.T) {
	for name, c := range map[string]struct {
		ago  time.Duration
		want map[string]string
	}{
		"B clashed after A was ready":  {0, map[string]string{"T-2": "", "T-3": "T-2"}},
		"B clashed before A was ready": {time.Minute, map[string]string{"T-2": "T-3", "T-3": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			f, dir := heldLine(t, "blocker.txt", "same.txt", "same.txt")
			clashedAgo(f, "T-3", c.ago)
			ahead(t, f, "before", c.want)
			at := item(t, f, "T-2").Run.ReadyAt
			f.Close()
			f = open(t, dir)
			ahead(t, f, "after the restart", c.want)
			if got := item(t, f, "T-2").Run.ReadyAt; got != at || at == "" {
				t.Fatalf("ready at %q, then %q", at, got)
			}
		})
	}
}

// A task that goes back to its Builder counts from when it is ready again.
func TestATaskReadyAgainCountsFromTheNewTime(t *testing.T) {
	f, _ := heldLine(t, "blocker.txt", "same.txt", "same.txt")
	clashedAgo(f, "T-3", 0)
	ahead(t, f, "before", map[string]string{"T-2": "", "T-3": "T-2"})
	at := item(t, f, "T-2").Run.ReadyAt
	if _, err := f.MoveLaneByOwner("T-2", LaneBuilding, HandMove{Seen: LaneMerging, Sure: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "T-2 ready again", func() bool {
		r := item(t, f, "T-2").Run
		return r.Step == "merge" && r.ReadyAt != at
	})
	ahead(t, f, "ready again", map[string]string{"T-2": "T-3", "T-3": ""})
}

// Ready and clashed tasks mixed: each says whom it really waits for and why,
// one that became ready after B clashed stays behind B, and all get merged.
func TestReadyAndClashedTasksAllMergeInOrder(t *testing.T) {
	needsTrial(t)
	dir := project(t, buildOnly, "builder:implement")
	git(t, dir, "checkout", "-q", "-b", "work")
	rules := []pitest.Rule{
		{Match: fixBrief, Reply: "same.txt: kept all.", Write: &pitest.Write{Path: "same.txt", Text: "alpha\nbeta\ngamma\n"}},
		{Match: "Make blocker", Reply: "Built it.", Write: &pitest.Write{Path: "blocker.txt", Text: "b\n"}},
	}
	words := []string{"alpha", "beta", "gamma"}
	for _, w := range words {
		rules = append(rules, pitest.Rule{Match: "Make " + w, Reply: "Built it.", Write: &pitest.Write{Path: "same.txt", Text: w + "\n"}})
	}
	pitest.Use(t, rules...)
	f := open(t, dir)
	f.Say("lead", "Make blocker", "")
	waitFor(t, "T-1's merge card", func() bool { return pending(item(t, f, "T-1")) != nil })
	for _, w := range words {
		f.Say("lead", "Make "+w, "")
	}
	ids := []string{"T-2", "T-3", "T-4"} // A B C
	waitFor(t, "all at the merge", func() bool {
		for _, id := range ids {
			if it := item(t, f, id); it.Run == nil || it.Run.Step != "merge" {
				return false
			}
		}
		return true
	})
	clashedAgo(f, "T-3", 0) // B, after A was ready
	readyNow(f, "T-4")      // C, after B clashed
	f.wakeEngine()
	const clashes = ", and merging both would clash in same.txt."
	want := map[string]string{
		"T-2": "Waiting for the merge of T-1 first.",
		"T-3": "T-2" + readyWait + clashes,
		"T-4": "T-3" + clashWait + clashes,
	}
	waitFor(t, "each says whom it waits for", func() bool {
		for id, w := range want {
			if item(t, f, id).Summary != w {
				return false
			}
		}
		return true
	})
	f.mu.Lock()
	for id, w := range map[string]string{"T-3": "T-2", "T-4": "T-3"} {
		if h := f.heldOf(f.items[id]); h == nil || h.ID != w || !h.Clash || h.Files != "same.txt" {
			t.Errorf("%s held: %+v", id, h)
		}
		if !waitsForMerge(f.items[id].Summary) {
			t.Errorf("%s is not seen as waiting", id)
		}
	}
	f.mu.Unlock()

	var order []string
	merged := map[string]bool{}
	waitFor(t, "all merged", func() bool {
		for _, id := range append([]string{"T-1"}, ids...) {
			it := item(t, f, id)
			if d := pending(it); d != nil && d.Kind == "merge" {
				f.Answer(d.ID, "yes", "")
			}
			if it.Ended == EndMerged && !merged[id] {
				merged[id], order = true, append(order, id)
			}
		}
		return len(order) == 4
	})
	for i, id := range append([]string{"T-1"}, ids...) {
		if order[i] != id {
			t.Fatalf("merged in the order %v", order)
		}
	}
}

// A real clash found after A was ready: A merges first, and B takes A's
// work in before its own merge card, though B stands first in the line.
// B is T-2, A is T-3.
func TestALaterClashTakesTheReadyTasksWorkIn(t *testing.T) {
	needsTrial(t)
	text := func(first, last string) string { return first + "\n2\n3\n4\n5\n6\n7\n8\n" + last + "\n" }
	dir := project(t, buildOnly, "builder:implement")
	git(t, dir, "checkout", "-q", "-b", "work")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text("1", "9")), 0o644)
	git(t, dir, "add", "a.txt")
	git(t, dir, "commit", "-q", "-m", "a")
	fix := pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: "Your last resolution is committed, but work moved on", Reply: "a.txt: kept both.", Write: &pitest.Write{Path: "a.txt", Text: text("owner beta", "alpha beta")}},
		pitest.Rule{Match: fixBrief, Reply: "a.txt: kept both.", Until: fix.File, Write: &pitest.Write{Path: "a.txt", Text: text("owner beta", "beta")}},
		pitest.Rule{Match: "Make blocker", Reply: "Built it.", Write: &pitest.Write{Path: "blocker.txt", Text: "b\n"}},
		pitest.Rule{Match: "Make alpha", Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: text("1", "alpha")}},
		pitest.Rule{Match: "Make beta", Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: text("beta", "beta")}},
	)
	f := open(t, dir)
	f.Say("lead", "Make blocker", "")
	waitFor(t, "T-1's merge card", func() bool { return pending(item(t, f, "T-1")) != nil })
	for i, w := range []string{"beta", "alpha"} {
		f.Say("lead", "Make "+w, "")
		waitFor(t, w+" at the merge", func() bool {
			it := item(t, f, tid(i+2))
			return it.Run != nil && it.Run.Step == "merge"
		})
	}
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text("owner", "9")), 0o644)
	git(t, dir, "commit", "-q", "-am", "owner")
	yes(t, f, "T-1")
	waitFor(t, "B's clash", func() bool { return item(t, f, "T-2").Run.ClashedAt != "" })
	yes(t, f, "T-3")
	mergedOne(t, f, "T-3")
	fix.Open()
	waitFor(t, "B's merge card", func() bool { d := pending(item(t, f, "T-2")); return d != nil && d.Kind == "merge" })
	git(t, dir, "merge-base", "--is-ancestor", item(t, f, "T-3").MergeCommit, item(t, f, "T-2").Branch)
	yes(t, f, "T-2")
	mergedOne(t, f, "T-2")
	if got, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(got) != text("owner beta", "alpha beta") {
		t.Fatalf("a.txt = %q", got)
	}
}
