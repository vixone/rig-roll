package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// heldLine makes a team whose first task (T-1, one.txt) holds the merge
// line with its card while a task per file waits behind it: T-2, T-3, ...
func heldLine(t *testing.T, one string, files ...string) (*Factory, string) {
	t.Helper()
	dir := project(t, buildOnly, "builder:implement")
	git(t, dir, "checkout", "-q", "-b", "work")
	words := []string{"alpha", "beta", "gamma"}
	rules := []pitest.Rule{{Match: "Make blocker", Reply: "Built it.", Write: &pitest.Write{Path: one, Text: "blocker\n"}}}
	for i, file := range files {
		rules = append(rules, pitest.Rule{Match: "Make " + words[i], Reply: "Built it.", Write: &pitest.Write{Path: file, Text: words[i] + "\n"}})
	}
	pitest.Use(t, rules...)
	f := open(t, dir)
	f.Say("lead", "Make blocker", "")
	waitFor(t, "T-1's merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	for i := range files {
		f.Say("lead", "Make "+words[i], "")
	}
	waitFor(t, "every task waiting behind T-1", func() bool {
		for i := range files {
			it := item(t, f, tid(i+2))
			if it.Run == nil || it.Run.Step != "merge" || it.Summary != "Waiting for the merge of T-1 first." {
				return false
			}
		}
		return true
	})
	return f, dir
}

// clashedAgo marks a task as sent back for a clash that long ago.
func clashedAgo(f *Factory, id string, ago time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[id].Run.ClashedAt = clashNow().Add(-ago).UTC().Format(time.RFC3339Nano)
	f.saveItem(f.items[id])
}

func aheadOf(f *Factory, id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clashAhead(f.items[id])
}

// clashClock moves the clashed tasks' clock forward.
func clashClock(t *testing.T, d time.Duration) {
	old := clashNow
	clashNow = func() time.Time { return time.Now().Add(d) }
	t.Cleanup(func() { clashNow = old })
}

func yes(t *testing.T, f *Factory, id string) {
	t.Helper()
	waitFor(t, id+"'s merge card", func() bool { d := pending(item(t, f, id)); return d != nil && d.Kind == "merge" })
	if err := f.Answer(pending(item(t, f, id)).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
}

func mergedOne(t *testing.T, f *Factory, id string) {
	t.Helper()
	waitFor(t, id+" merged", func() bool { return item(t, f, id).Ended == EndMerged })
}

// A real clash: the task that went back gets the next merge. A task of the
// same lines waits and says why, one of other files merges as usual, and a
// newer clash is not needed for the waiting one once the first is merged.
func TestAClashedTaskGetsTheNextMerge(t *testing.T) {
	needsTrial(t)
	text := func(first, last string) string { return first + "\n2\n3\n4\n5\n6\n7\n8\n" + last + "\n" }
	dir := project(t, buildOnly, "builder:implement")
	git(t, dir, "checkout", "-q", "-b", "work")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text("1", "9")), 0o644)
	git(t, dir, "add", "a.txt")
	git(t, dir, "commit", "-q", "-m", "a")
	fix := pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: fixBrief, Reply: "a.txt: kept both.", Until: fix.File, Write: &pitest.Write{Path: "a.txt", Text: text("owner alpha", "9")}},
		pitest.Rule{Match: "Make blocker", Reply: "Built it.", Write: &pitest.Write{Path: "blocker.txt", Text: "b\n"}},
		pitest.Rule{Match: "Make alpha", Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: text("alpha", "9")}},
		pitest.Rule{Match: "Make beta", Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: text("beta", "9")}},
		pitest.Rule{Match: "Make gamma", Reply: "Built it.", Write: &pitest.Write{Path: "g.txt", Text: "g\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make blocker", "")
	waitFor(t, "T-1's merge card", func() bool { return pending(item(t, f, "T-1")) != nil })
	for _, w := range []string{"alpha", "beta", "gamma"} {
		f.Say("lead", "Make "+w, "")
	}
	waitFor(t, "all at the merge", func() bool {
		for _, id := range []string{"T-2", "T-3", "T-4"} {
			if it := item(t, f, id); it.Run == nil || it.Run.Step != "merge" {
				return false
			}
		}
		return true
	})
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text("owner", "9")), 0o644)
	git(t, dir, "commit", "-q", "-am", "owner")
	clashedAgo(f, "T-2", time.Minute) // before the others were ready
	yes(t, f, "T-1")
	words := "T-2 merges first: it clashed, and merging both would clash in a.txt."
	waitFor(t, "T-3 waiting for T-2", func() bool { return item(t, f, "T-3").Summary == words })
	yes(t, f, "T-4") // no file of T-2's
	mergedOne(t, f, "T-4")
	if it := item(t, f, "T-2"); it.Ended != "" || it.Run.ClashedAt == "" {
		t.Fatalf("T-2 is %q, clashed at %q", it.Ended, it.Run.ClashedAt)
	}
	if list := f.QueueList(); !strings.Contains(list, words) {
		t.Fatalf("task_list:\n%s", list)
	}
	if it := item(t, f, "T-3"); pending(it) != nil || it.Checking {
		t.Fatal("the waiting task has a card or a check")
	}
	fix.Open()
	yes(t, f, "T-2")
	mergedOne(t, f, "T-2")
	waitFor(t, "T-3 goes on by itself", func() bool { return item(t, f, "T-3").Run.Conflict != nil })
	got, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(got) != text("owner alpha", "9") {
		t.Fatalf("a.txt = %q", got)
	}
}

// A held task does not hold up an unrelated one queued behind it.
func TestAHeldTaskIsPassedByUnrelatedOnes(t *testing.T) {
	f, _ := heldLine(t, "blocker.txt", "same.txt", "other.txt", "same.txt") // T-2 T-3 T-4
	clashedAgo(f, "T-4", time.Minute)
	if a, b, c := aheadOf(f, "T-2"), aheadOf(f, "T-3"), aheadOf(f, "T-4"); a != "T-4" || b != "" || c != "" {
		t.Fatalf("ahead: %q %q %q", a, b, c)
	}
	yes(t, f, "T-1")
	yes(t, f, "T-3")
	mergedOne(t, f, "T-3")
	yes(t, f, "T-4")
	mergedOne(t, f, "T-4")
	waitFor(t, "T-2 goes on", func() bool { return item(t, f, "T-2").Run.Conflict != nil })
}

// Of two clashed tasks the one that clashed first goes first, and it does
// not wait for the other. A later clash keeps the time.
func TestTheTaskThatClashedFirstGoesFirst(t *testing.T) {
	f, _ := heldLine(t, "blocker.txt", "same.txt", "same.txt")
	clashedAgo(f, "T-2", 5*time.Minute)
	clashedAgo(f, "T-3", 10*time.Minute)
	if a, b := aheadOf(f, "T-2"), aheadOf(f, "T-3"); a != "T-3" || b != "" {
		t.Fatalf("ahead: T-2 behind %q, T-3 behind %q", a, b)
	}
	r := Run{}
	r.clashed()
	first := r.ClashedAt
	clashClock(t, time.Hour)
	r.clashed()
	if r.ClashedAt != first {
		t.Fatal("a later clash started the time again")
	}
}

// Each way the wait ends.
func TestTheWaitForAClashedTaskEnds(t *testing.T) {
	f, _ := heldLine(t, "blocker.txt", "same.txt", "same.txt")
	clashedAgo(f, "T-3", time.Minute)
	for name, change := range map[string]func(x *Item){
		"merged":          func(x *Item) { f.finish(x, EndMerged) },
		"closed":          func(x *Item) { f.finish(x, EndClosed) },
		"stopped":         func(x *Item) { f.shift(x, LaneStopped, "rig-roll", "") },
		"blocked":         func(x *Item) { x.Lane = LaneBlocked; f.derive(x) },
		"in the Backlog":  func(x *Item) { x.Lane = LaneBacklog; f.derive(x) },
		"with the owner":  func(x *Item) { x.Lane = LaneOwner; f.derive(x) },
		"with a question": func(x *Item) { x.Decisions = append(x.Decisions, &Decision{ID: "D-99", Kind: "ask"}) },
		"after an hour":   func(x *Item) { x.Run.ClashedAt = time.Now().Add(-clashHold).UTC().Format(time.RFC3339Nano) },
	} {
		f.mu.Lock()
		x, waiting := f.items["T-3"], f.items["T-2"]
		if got := f.clashAhead(waiting); got != "T-3" {
			t.Errorf("%s: before it, ahead %q", name, got)
		}
		lane, state, ended, run, cards := x.Lane, x.State, x.Ended, *x.Run, x.Decisions
		change(x)
		if got := f.clashAhead(waiting); got != "" {
			t.Errorf("%s: still waits for %q", name, got)
		}
		x.Lane, x.State, x.Ended, *x.Run, x.Decisions = lane, state, ended, run, cards
		f.mu.Unlock()
	}
}

// After 60 minutes the waiting task goes on by itself.
func TestAClashedTaskHoldsForAnHourAtMost(t *testing.T) {
	f, _ := heldLine(t, "blocker.txt", "same.txt", "same.txt")
	clashedAgo(f, "T-3", time.Minute)
	f.mu.Lock()
	f.active = append(f.active, "T-3") // at work: it does not merge here
	f.mu.Unlock()
	yes(t, f, "T-1")
	waitFor(t, "T-2 held", func() bool { return strings.HasPrefix(item(t, f, "T-2").Summary, "T-3"+clashWait) })
	if pending(item(t, f, "T-2")) != nil {
		t.Fatal("a held task has a card")
	}
	clashClock(t, clashHold+time.Minute)
	f.wakeEngine() // as the watchdog does on each pass
	yes(t, f, "T-2")
	mergedOne(t, f, "T-2")
}

// The order and the time survive a restart.
func TestTheOrderOfClashedTasksSurvivesARestart(t *testing.T) {
	f, dir := heldLine(t, "blocker.txt", "same.txt", "same.txt", "same.txt")
	clashedAgo(f, "T-4", 20*time.Minute)
	clashedAgo(f, "T-3", 10*time.Minute)
	at := item(t, f, "T-4").Run.ClashedAt
	f.Close()
	f = open(t, dir)
	if a, b, c := aheadOf(f, "T-2"), aheadOf(f, "T-3"), aheadOf(f, "T-4"); a != "T-4" || b != "T-4" || c != "" {
		t.Fatalf("after the restart: %q %q %q", a, b, c)
	}
	if item(t, f, "T-4").Run.ClashedAt != at {
		t.Fatal("the time changed")
	}
	clashClock(t, 41*time.Minute) // T-4's hour is over, T-3's is not
	if a, b := aheadOf(f, "T-2"), aheadOf(f, "T-4"); a != "T-3" || b != "T-3" {
		t.Fatalf("after T-4's hour: %q %q", a, b)
	}
}

// The owner's own Yes merges a held task at once.
func TestTheOwnersYesMergesAHeldTaskAtOnce(t *testing.T) {
	f, _ := heldLine(t, "same.txt", "same.txt")
	clashedAgo(f, "T-2", time.Minute)
	if got := aheadOf(f, "T-1"); got != "T-2" {
		t.Fatalf("ahead %q", got)
	}
	yes(t, f, "T-1")
	mergedOne(t, f, "T-1")
}

// A Yes not used yet, auto mode's or the Lead's, is taken back: also the
// Lead's on a failed merge card, which would merge without a check.
func TestAHeldTaskLosesAYesGivenBeforeTheMerge(t *testing.T) {
	f, _ := heldLine(t, "blocker.txt", "same.txt", "same.txt")
	clashedAgo(f, "T-3", time.Minute)
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items["T-2"]
	for name, d := range map[string]*Decision{
		"auto":   {By: "auto", Auto: true},
		"lead":   {By: "lead"},
		"failed": {By: "lead", Failed: true},
	} {
		d.ID, d.Kind, d.Answer = "D-9"+name, "merge", "yes"
		it.Decisions = []*Decision{d}
		it.Run.Together = []string{"T-2", "T-4"}
		f.holdBack(it)
		if !d.Used || !d.Withdrawn || it.Run.Together != nil {
			t.Fatalf("%s: used %v, withdrawn %v, together %v", name, d.Used, d.Withdrawn, it.Run.Together)
		}
	}
	it.Decisions = []*Decision{{ID: "D-99", Kind: "merge", Answer: "yes", By: "you"}}
	if got := f.clashAhead(it); got != "" {
		t.Fatalf("the owner's Yes waits for %q", got)
	}
}

// After the hold a task the Lead said Yes to gets a new check and card.
func TestAHeldTaskIsCheckedAgainAfterTheLeadsYes(t *testing.T) {
	f, _ := heldLine(t, "same.txt", "same.txt")
	ran := filepath.Join(t.TempDir(), "ran")
	command := "echo x >> '" + ran + "'"
	f.PatchConfig(ConfigPatch{Check: &command, LeadFree: map[string]bool{ActMerge: true}})
	clashedAgo(f, "T-2", time.Minute)
	old := pending(item(t, f, "T-1")).ID
	if _, err := f.LeadAnswer(old, "yes", "", true); err != nil {
		t.Fatal(err)
	}
	// T-1 lets the clashed T-2 go first: T-2 gets its card.
	waitFor(t, "T-2's merge card", func() bool { return pending(item(t, f, "T-2")) != nil })
	before, _ := os.ReadFile(ran)
	if err := f.Answer(pending(item(t, f, "T-2")).ID, "no", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a new card for T-1", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.ID != old })
	if after, _ := os.ReadFile(ran); len(after) <= len(before) {
		t.Fatalf("no new check: %q then %q", before, after)
	}
	if it := item(t, f, "T-1"); it.Ended != "" {
		t.Fatalf("T-1 is %q", it.Ended)
	}
}

// A held task gets no new check, and the watchdog leaves it alone.
func TestAHeldTaskGetsNoCheckAndNoWatchdog(t *testing.T) {
	f, _ := heldLine(t, "blocker.txt", "same.txt", "same.txt")
	command := "true"
	f.PatchConfig(ConfigPatch{Check: &command})
	clashedAgo(f, "T-3", time.Minute)
	if _, err := f.Recheck("T-2"); err == nil || !strings.HasPrefix(err.Error(), "T-3"+clashWait) {
		t.Fatalf("recheck: %v", err)
	}
	old := mergeNow
	mergeNow = func() time.Time { return time.Now().Add(50 * time.Minute) }
	t.Cleanup(func() { mergeNow = old })
	f.watchMerging()
	it := item(t, f, "T-2")
	if it.Run.HeldAt == "" || it.MergeIdle != "" || it.MergeRepaired != "" {
		t.Fatalf("held at %q, idle %q, repaired %q", it.Run.HeldAt, it.MergeIdle, it.MergeRepaired)
	}
}

const newerBrief = "Your last resolution is committed, but main moved on meanwhile"

// fixingClash is a task whose Builder is at work on a clash with main,
// until the gate lets the fix end.
func fixingClash(t *testing.T, extra ...pitest.Rule) (f *Factory, dir, log string, fix pitest.Gate) {
	t.Helper()
	fix = pitest.NewGate(t)
	f, dir, log, _, _ = conflictRun(t, reviewed, []string{"analyst:spec", "builder:implement", "reviewer:review"}, func(work string) []pitest.Rule {
		slow := fixes(work)
		slow.Until = fix.File
		return append(extra, slow)
	})
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the fix", func() bool { return count(t, log, fixBrief) == 1 })
	return f, dir, log, fix
}

// tried says whether a fix was sent back as not accepted.
func tried(it *Item) bool {
	for _, b := range it.Blocks {
		if strings.Contains(b.Text, "(try ") {
			return true
		}
	}
	return false
}

// Main moved on while the clash was fixed: rig-roll merges the newer main
// itself, and nothing goes back to the Builder.
func TestNewerWorkIsMergedInAfterAClashFix(t *testing.T) {
	f, dir, log, fix := fixingClash(t)
	os.WriteFile(filepath.Join(dir, "other.txt"), []byte("other\n"), 0o644)
	git(t, dir, "add", "other.txt")
	git(t, dir, "commit", "-q", "-m", "other")
	fix.Open()
	waitFor(t, "a new merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	it := item(t, f, "T-1")
	if it.Run.Fixes != 1 || count(t, log, fixBrief) != 1 || tried(it) {
		t.Fatalf("fixes %d, fix briefs %d, tried %v", it.Run.Fixes, count(t, log, fixBrief), tried(it))
	}
	git(t, dir, "merge-base", "--is-ancestor", "main", it.Branch)
	found := false
	for _, b := range it.Blocks {
		found = found || strings.Contains(b.Text, "merged the newer main into the task's branch, with no conflict")
	}
	if !found {
		t.Fatalf("no note: %+v", it.Blocks)
	}
	// The Reviewer is pointed at the resolution, not at the newer merge.
	resolved := git(t, dir, "log", "--merges", "--skip=1", "-1", "--format=%h", it.Branch)
	if count(t, log, "`: "+resolved+")") != 1 {
		t.Fatalf("the review does not name %s", resolved)
	}
}

// A newer conflict goes back to the Builder, and is no failed try.
func TestANewerConflictGoesBackToTheBuilder(t *testing.T) {
	again := "from the owner again\nfrom the team\n"
	f, dir, log, fix := fixingClash(t, pitest.Rule{Match: newerBrief, Reply: "README.md: kept both again.", Write: &pitest.Write{Path: "README.md", Text: again}})
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("from the owner again\n"), 0o644)
	git(t, dir, "commit", "-q", "-am", "owner again")
	fix.Open()
	waitFor(t, "a new merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	it := item(t, f, "T-1")
	if it.Run.Fixes != 1 || count(t, log, newerBrief) != 1 || tried(it) {
		t.Fatalf("fixes %d, newer briefs %d, tried %v", it.Run.Fixes, count(t, log, newerBrief), tried(it))
	}
	if ev := pending(it).Evidence; !strings.Contains(strings.Join(ev, "\n"), "was resolved in: README.md") {
		t.Fatalf("evidence %v", ev)
	}
	yes(t, f, "T-1")
	mergedOne(t, f, "T-1")
	if got, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(got) != again {
		t.Fatalf("README.md = %q", got)
	}
}

// A newer merge a restart left open, with nothing resolved, is undone and
// not committed with its markers.
func TestAnUntouchedNewerMergeIsUndone(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write := func(text, msg string) {
		os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text), 0o644)
		git(t, dir, "add", "a.txt")
		git(t, dir, "commit", "-q", "-m", msg)
	}
	write("1\n", "one")
	head := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", "-b", "task")
	write("task\n", "task")
	git(t, dir, "checkout", "-q", "main")
	write("main\n", "main")
	git(t, dir, "checkout", "-q", "task")
	if files, err := worktree.BeginMerge(dir, "main"); err != nil || len(files) != 1 {
		t.Fatalf("%v %v", files, err)
	}
	// Not ours while head is not yet in the branch: a first fix at work.
	worktree.AbortUntouched(dir, git(t, dir, "rev-parse", "main"))
	if git(t, dir, "status", "--porcelain") == "" {
		t.Fatal("undid a merge that was being fixed")
	}
	worktree.AbortUntouched(dir, head)
	if got := git(t, dir, "status", "--porcelain"); got != "" {
		t.Fatalf("status %q", got)
	}
}
