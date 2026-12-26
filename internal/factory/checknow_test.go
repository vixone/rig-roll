package factory

import (
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// checkNowSays is the team's status, word and line, and the kind of what
// rig-roll is at.
func checkNowSays(f *Factory) (status, word, line, kind string) {
	s := f.Summary()
	if s.Busy != nil {
		kind = s.Busy.Kind
	}
	return s.Status, s.Pill, s.Activity, kind
}

func wantSays(t *testing.T, f *Factory, status, word, line, kind string) {
	t.Helper()
	if s, w, l, k := checkNowSays(f); s != status || w != word || l != line || k != kind {
		t.Errorf("the team says %q %q %q %q, want %q %q %q %q", s, w, l, k, status, word, line, kind)
	}
}

// handTasks puts tasks on a team that runs nothing.
func handTasks(f *Factory, items ...*Item) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, it := range items {
		it.Kind = "conversation"
		if it.State == "" {
			it.State = "open"
		}
		if it.Lane == "" {
			it.Lane = LaneBuilding
		}
		f.items[it.ID] = it
	}
}

// An ordinary task whose check runs while every seat is idle: the team's
// word and line say so, then that the owner is asked. A check that waits for
// its turn reads differently.
func TestAnIdleTeamSaysItsCheck(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	var told atomic.Int32
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, OnChange: func(*Factory) { told.Add(1) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	command, held := heldCheck(t)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.checkMu.Lock(true) // the check folder is taken
	f.Say("lead", "Add a file", "")
	waitFor(t, "the check to wait", func() bool { _, _, _, k := checkNowSays(f); return k == "waiting" })
	wantSays(t, f, "working", "Check waits: T-1", "The check of T-1 waits for its turn. No task waits for it.", "waiting")
	waited := f.Summary().Busy.Since
	f.checkMu.Unlock()
	waitFor(t, "the check to run", func() bool { _, _, _, k := checkNowSays(f); return k == "checking" })
	wantSays(t, f, "working", "Checking T-1", "rig-roll is checking T-1. No task waits for it.", "checking")
	s := f.Summary()
	for _, since := range []string{waited, s.Busy.Since} {
		if _, err := time.Parse(time.RFC3339, since); err != nil {
			t.Errorf("since %q: %v", since, err)
		}
	}
	if s.PillItem != "T-1" || s.PillMember == "" {
		t.Errorf("the word opens %q %q", s.PillMember, s.PillItem)
	}
	// The page hears of each step of a check, without any other change.
	for _, step := range []func(*checkRun){f.startCheck, func(r *checkRun) { f.joinCheck(r, []string{"T-1"}) }, func(r *checkRun) { f.dropCheck(r, nil) }} {
		r := &checkRun{gens: map[string]int{}}
		was := told.Load()
		step(r)
		waitFor(t, "the page to be told", func() bool { return told.Load() > was })
	}
	was := told.Load()
	f.markCheck(nil)
	waitFor(t, "the page to be told of a check that waits", func() bool { return told.Load() > was })
	if err := os.Remove(held); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	wantSays(t, f, "waiting", "Waiting on you · 1 decision", f.Summary().Activity, "")
}

// A shared check of a goal's pieces names them, and counts each piece that
// waits for it once: one that needs it, also through another, and one whose
// check waits. A task in the Backlog does not wait.
func TestThePiecesThatWaitForACheckAreCounted(t *testing.T) {
	f := heldOpen(t, project(t, linear, "analyst:spec", "builder:implement"))
	handTasks(f,
		&Item{ID: "T-1", Goal: &Goal{}},
		&Item{ID: "T-2", PartOf: "T-1", Member: "builder"},
		&Item{ID: "T-3", PartOf: "T-1"},
		&Item{ID: "T-4", PartOf: "T-1", Needs: []string{"T-2"}},
		&Item{ID: "T-5", PartOf: "T-1", Needs: []string{"T-4", "T-2"}},
		&Item{ID: "T-6", PartOf: "T-1", Needs: []string{"T-2"}, Lane: LaneBacklog},
	)
	one := f.markCheck([]string{"T-2"})
	f.startCheck(one)
	wantSays(t, f, "working", "Checking T-2", "rig-roll is checking T-2. 2 pieces wait for it.", "checking")
	other := f.markCheck([]string{"T-3"})
	wantSays(t, f, "working", "Checking T-2", "rig-roll is checking T-2. 3 pieces wait for it.", "checking")
	f.dropCheck(other, nil)
	f.mu.Lock()
	f.pieces = append(f.pieces, &waitingPiece{it: f.items["T-3"]})
	f.mu.Unlock()
	wantSays(t, f, "working", "Checking T-2", "rig-roll is checking T-2. 3 pieces wait for it.", "checking")
	handTasks(f, &Item{ID: "T-7", Needs: []string{"T-2"}})
	wantSays(t, f, "working", "Checking T-2", "rig-roll is checking T-2. 4 tasks wait for it.", "checking")
	f.joinCheck(one, []string{"T-3"})
	wantSays(t, f, "working", "Checking T-2 and 1 more", "rig-roll is checking T-2 and 1 more. 3 tasks wait for it.", "checking")

	// A task moved since its check began is not being checked.
	f.mu.Lock()
	f.items["T-2"].Gen++
	f.items["T-3"].Gen++
	f.mu.Unlock()
	wantSays(t, f, "idle", "Idle", f.Summary().Activity, "")
}

// A merge says so too, and a task behind it in the merge line waits for it.
// A running check goes before a merge, and a merge before a waiting check.
func TestAnIdleTeamSaysItsMerge(t *testing.T) {
	f := heldOpen(t, project(t, linear, "analyst:spec", "builder:implement"))
	handTasks(f,
		&Item{ID: "T-1", Lane: LaneMerging, Run: &Run{Step: "merge", Base: "main"}},
		&Item{ID: "T-2", Lane: LaneMerging, Run: &Run{Step: "merge", Base: "main"}},
		&Item{ID: "T-3"},
	)
	f.mu.Lock()
	f.setMerging(f.items["T-1"], true)
	f.mu.Unlock()
	wantSays(t, f, "working", "Merging T-1", "rig-roll is merging T-1. 1 task waits for it.", "merging")
	if _, err := time.Parse(time.RFC3339, f.Summary().Busy.Since); err != nil {
		t.Error(err)
	}
	r := f.markCheck([]string{"T-3"})
	wantSays(t, f, "working", "Merging T-1", "rig-roll is merging T-1. 2 tasks wait for it.", "merging")
	f.startCheck(r)
	wantSays(t, f, "working", "Checking T-3", "rig-roll is checking T-3. No task waits for it.", "checking")
	f.dropCheck(r, nil)
	f.mu.Lock()
	f.setMerging(f.items["T-1"], false)
	f.mu.Unlock()
	if _, _, _, k := checkNowSays(f); k != "" {
		t.Errorf("after the merge the team is %q", k)
	}
}

// While a member works, a check beside it changes neither the word nor the
// line.
func TestAWorkingTeamsWordsStayWithACheck(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	gate := filepath.Join(t.TempDir(), "gate")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: gate})
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "the builder at work", func() bool {
		s := f.Summary()
		return atWorkOn(f, "T-1").Stage == "build" && len(s.LeadQueue) == 0 && slices.ContainsFunc(s.Members, func(m MemberInfo) bool {
			return m.Name == "builder" && m.Status == "working"
		})
	})
	before := f.Summary()
	handTasks(f, &Item{ID: "T-9"})
	r := f.markCheck([]string{"T-9"})
	f.startCheck(r)
	wantSays(t, f, before.Status, before.Pill, before.Activity, "")
	f.dropCheck(r, nil)
	os.WriteFile(gate, nil, 0o644)
}
