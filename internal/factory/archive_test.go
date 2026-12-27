package factory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// The tests of the archive (task-architecture design, §3.5 and the rows I1
// to I3 and I10 to I12 of §4.2).

// workItem gives a task a finished work item with a file.
func workItem(f *Factory, id, parent, member string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := &Item{ID: id, Kind: "work", Parent: parent, Member: member, Title: "Work on " + parent, State: "done", Created: now()}
	f.items[id] = it
	f.saveItem(it)
}

func putItem(f *Factory, it *Item) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[it.ID] = it
	f.saveItem(it)
}

// files are the item files of a team, each "items/T-1.json" or
// "items/archive/T-1.json".
func files(t *testing.T, f *Factory) []string {
	t.Helper()
	var out []string
	for _, dir := range []string{"items", "items/archive"} {
		found, err := filepath.Glob(filepath.Join(f.Dir(), dir, "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range found {
			out = append(out, dir+"/"+filepath.Base(p))
		}
	}
	return out
}

func inMemory(f *Factory) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for id := range f.items {
		out = append(out, id)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// agedTeam is a team with a merged task and its two work items, an old
// conversation from before tasks with one, a stopped task and an open one,
// each with a session of 1, 2, 4 and 8 USD.
func agedTeam(t *testing.T) (f *Factory, dir, merged, stopped, opened string) {
	t.Helper()
	f, dir = team(t)
	merged, _, _ = built(t, f, "The blue button")
	workItem(f, "S-71", merged, "builder")
	workItem(f, "R-71", merged, "builder")
	end(t, f, merged, EndMerged)
	f.mu.Lock()
	f.items[merged].Result = &Result{Ended: now(), Merged: true, Seconds: 60, Cost: 1}
	f.saveItem(f.items[merged])
	f.mu.Unlock()
	putItem(f, conv("C-7", "done", "An old talk about pears.", nil))
	workItem(f, "S-72", "C-7", "builder")
	stopped, _, _ = built(t, f, "Stopped")
	end(t, f, stopped, EndStopped)
	opened, _, _ = built(t, f, "Open")
	f.mu.Lock()
	for i, id := range []string{merged, "C-7", stopped, opened} {
		s := "test-builder-" + id
		f.st.Sessions[s] = &SessionState{ID: s}
		if f.st.Members["builder"].SessionCost == nil {
			f.st.Members["builder"].SessionCost = map[string]float64{}
		}
		f.st.Members["builder"].SessionCost[s] = float64(int(1) << i)
		f.mu.Unlock()
		session(t, f, s, time.Now().Add(-time.Duration(i+1)*time.Hour), float64(int(1)<<i))
		f.mu.Lock()
	}
	f.saveState()
	f.mu.Unlock()
	tidy(t, f) // the folders and the branch
	return f, dir, merged, stopped, opened
}

// I1 to I3: a task and an old conversation go 30 days after they were done,
// with their work items, and are not loaded again.
func TestI1I2I3DoneTasksGoToTheArchiveAfter30Days(t *testing.T) {
	f, dir, merged, stopped, opened := agedTeam(t)
	putItem(f, &Item{ID: "C-8", Kind: "team", Member: "lead", Title: "A team change", State: "done", Created: now()})
	start := time.Now()
	at(t, start.Add(days(29)))
	want(t, tidy(t, f))
	at(t, start.Add(days(31)))
	p, err := f.TidyPlan()
	if err != nil {
		t.Fatal(err)
	}
	var moves []string
	for _, r := range p.Remove {
		if r.Group == "archive" {
			moves = append(moves, r.What)
		}
	}
	if got := strings.Join(moves, " "); got != "items/R-71.json items/S-71.json items/"+merged+".json items/S-72.json items/C-7.json" &&
		got != "items/S-72.json items/C-7.json items/R-71.json items/S-71.json items/"+merged+".json" {
		t.Fatalf("the plan, each task after its work items: %s", got)
	}
	went := tidy(t, f)
	for _, m := range moves {
		if !slices.Contains(went, m) {
			t.Fatalf("%s did not go: %v", m, went)
		}
	}
	all := []string{"items/archive/" + merged + ".json", "items/archive/S-71.json", "items/archive/R-71.json", "items/archive/C-7.json", "items/archive/S-72.json",
		"items/" + stopped + ".json", "items/" + opened + ".json", "items/C-8.json",
		"items/C-1.json"} // the card about the stopped task's branch
	want(t, files(t, f), all...)
	for _, l := range tidyLog(t, f) {
		if (l.Group == "archive") != (l.Result == "moved") {
			t.Fatalf("the log says %+v", l)
		}
	}
	f.Close()
	f = heldOpen(t, dir)
	mem := []string{stopped, opened, "C-8", "C-1"}
	sort.Strings(mem)
	if got := inMemory(f); got != strings.Join(mem, " ") {
		t.Fatalf("loaded: %s", got)
	}
	// A stopped task counts as done here, as it always did.
	if s := f.Summary(); s.Done != 3 || s.Older != 2 || s.Open != 1 {
		t.Fatalf("done %d, older %d, open %d", s.Done, s.Older, s.Open)
	}
	want(t, tidy(t, f))
	want(t, files(t, f), all...)
}

// A task that is due stays while something still points at it.
func TestATaskSomethingWaitsForIsNotArchived(t *testing.T) {
	f, _ := team(t)
	var ids []string
	for _, title := range []string{"A card", "Needed", "A turn", "Damaged", "Nothing"} {
		id, _, _ := built(t, f, title)
		end(t, f, id, EndMerged)
		ids = append(ids, id)
	}
	opened, _, _ := built(t, f, "Open")
	f.mu.Lock()
	f.raiseCard(f.items[ids[0]], &Decision{Kind: "ask", From: "builder", Question: "Which?"})
	f.items[opened].Needs = []string{ids[1]}
	f.saveItem(f.items[opened])
	f.st.LeadQueue = append(f.st.LeadQueue, &leadTurn{ID: "L-900", Task: ids[2], Owner: true})
	f.mu.Unlock()
	put(t, f, "items/damaged/"+ids[3]+".json", "{", 0)
	at(t, time.Now().Add(days(31)))
	for i, why := range []string{" waits for an answer", opened + " names it as a task it needs", "the Lead has a turn about it"} {
		if got := keeps(t, f, "items/"+ids[i]+".json"); !strings.Contains(got, why) {
			t.Fatalf("%s: %q, want %q", ids[i], got, why)
		}
	}
	tidy(t, f)
	for i, id := range ids {
		if moved := exists(filepath.Join(f.Dir(), "items", "archive", id+".json")); moved != (i == 4) {
			t.Fatalf("%s moved: %v", id, moved)
		}
	}
}

// A task may wait for one that ended without a merge and is in the archive
// now. That one is not gone, so the watchdog repairs nothing and asks nothing.
func TestTheWatchdogFindsANeedInTheArchive(t *testing.T) {
	f := watched(t)
	need := newTask(f, "Closed long ago")
	end(t, f, need, EndClosed)
	at(t, time.Now().Add(days(31)))
	tidy(t, f)
	if !exists(filepath.Join(f.Dir(), "items", "archive", need+".json")) {
		t.Fatal(need + " was not archived")
	}
	id := newTask(f, "Waits")
	hand(t, f, id, LaneBlocked, HandMove{Need: need})
	for range 4 {
		pass(f, id, nil)
	}
	if it := item(t, f, id); it.Lane != LaneBlocked || it.Repairs != 0 || len(openCards(it)) != 0 {
		t.Fatalf("lane %s, %d repairs, %d cards: %s", it.Lane, it.Repairs, len(openCards(it)), it.LaneWhy)
	}
}

// An archived task is found by its id, in the list and by a search in what
// was said; nothing starts, moves or changes it.
func TestAnArchivedTaskIsFoundAndNotReopened(t *testing.T) {
	f, dir, merged, _, opened := agedTeam(t)
	f.mu.Lock()
	f.items[merged].Blocks = append(f.items[merged].Blocks, Block{Who: "you", Text: "Not teal, please.", At: now()})
	f.saveItem(f.items[merged])
	f.mu.Unlock()
	if s := f.ArchiveList(""); s != "No task is in the archive. A task moves there 30 days after it was done." {
		t.Fatal(s)
	}
	at(t, time.Now().Add(days(31)))
	tidy(t, f)
	f.Close()
	f = heldOpen(t, dir)

	it, ok := f.Item(merged)
	if !ok || !it.Archived || it.Lane != LaneDone || it.Blocks[len(it.Blocks)-1].Text != "Not teal, please." {
		t.Fatalf("by its id: %+v", it)
	}
	if w, ok := f.Item("S-71"); !ok || w.Parent != merged {
		t.Fatalf("its work item: %+v", w)
	}
	for _, id := range []string{"T-99", "../state", "", "archive/" + merged} {
		if _, ok := f.Item(id); ok {
			t.Fatalf("%q was found", id)
		}
	}
	for words, ids := range map[string]string{"": merged + " C-7", "TEAL": merged, "blue teal": merged, "pears": "C-7", strings.ToLower(merged): merged, "blue pears": ""} {
		list, n := f.Archived(words, 10)
		var got []string
		for _, s := range list {
			got = append(got, s.ID)
			if !s.Archived {
				t.Fatalf("%s does not say it is archived", s.ID)
			}
		}
		w := strings.Fields(ids)
		if n != len(w) {
			t.Fatalf("%q: %d found, want %d", words, n, len(w))
		}
		want(t, got, w...)
	}
	if list, n := f.Archived("", 1); len(list) != 1 || n != 2 {
		t.Fatalf("one of them: %d of %d", len(list), n)
	}
	if s := f.ArchiveList("teal"); !strings.HasPrefix(s, "1 archived task with \"teal\"") || !strings.Contains(s, "- "+merged+" \"The blue button\"") {
		t.Fatal(s)
	}
	if s := f.ArchiveList("plum"); s != `No archived task holds "plum".` {
		t.Fatal(s)
	}

	file := filepath.Join(f.Dir(), "items", "archive", merged+".json")
	before, _ := os.ReadFile(file)
	need := []string{merged}
	for what, try := range map[string]func() error{
		"reopen":   func() error { return f.SetItemState(merged, "open") },
		"close":    func() error { return f.SetItemStateBy(merged, "done", "the Lead", "old") },
		"continue": func() error { return f.Continue(merged) },
		"move": func() error {
			_, err := f.MoveLaneByOwner(merged, LaneBuilding, HandMove{Seen: LaneDone, Sure: true})
			return err
		},
		"message":    func() error { _, err := f.Say("lead", "Go on", merged); return err },
		"stop":       func() error { _, err := f.StopTask("lead", merged, "x"); return err },
		"edit":       func() error { _, err := f.EditTaskByOwner(merged, "New", ""); return err },
		"item":       func() error { _, err := f.UpdateItem("lead", "S-71", "", "x"); return err },
		"to member":  func() error { _, err := f.MessageMember("builder", "lead", "Hello", merged, false); return err },
		"to owner":   func() error { _, err := f.AskOwner("builder", askWords("What?"), nil, merged); return err },
		"work item":  func() error { return f.SetItemState("S-71", "open") },
		"note until": func() error { _, err := f.AddNoteWith("builder", "x", merged); return err },
	} {
		err := try()
		if err == nil || strings.Contains(err.Error(), "There is no ") {
			t.Errorf("%s: %v", what, err)
		}
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Fatal("its file has changed")
	}
	if exists(f.itemPath(merged)) || strings.Contains(inMemory(f), merged) {
		t.Fatal("it is back in items/")
	}
	// An open task may still name it as one it needs: that is met.
	f.mu.Lock()
	defer f.mu.Unlock()
	if got, err := f.checkNeeds(opened, need); err != nil || len(got) != 1 || !f.needMet(f.find(merged)) || f.needLost(merged) != "" {
		t.Fatalf("a need of it: %v %v", got, err)
	}
}

// The sweep at start sees every hand-over folder, which stays, and still reads
// no archived task that left nothing else.
func TestASweepDoesNotReadArchivedTasks(t *testing.T) {
	f, dir, merged, stopped, _ := agedTeam(t)
	kept := put(t, f, "conversations/"+merged+"/01-build.md", "Built.", 0)
	put(t, f, "conversations/"+stopped+"/01-build.md", "Built.", 0)
	at(t, time.Now().Add(days(31)))
	tidy(t, f)
	f.Close()
	f = heldOpen(t, dir)
	want(t, tidy(t, f))
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.arch) != 0 {
		t.Fatalf("the sweep read %d archived tasks", len(f.arch))
	}
	there(t, kept)
}

// The changed files of a merged task are shown from the archive too.
func TestTheChangesOfAnArchivedTaskAreShown(t *testing.T) {
	f, dir, merged, _, _ := agedTeam(t)
	merge := git(t, dir, "log", "-1", "--format=%H", "--", merged+".txt")
	f.mu.Lock()
	f.items[merged].MergeCommit = git(t, dir, "log", "-1", "--merges", "--format=%H", "--ancestry-path", merge+"..HEAD")
	f.saveItem(f.items[merged])
	f.mu.Unlock()
	before, err := f.ItemDiff(merged)
	if err != nil || len(before) != 1 || before[0].Path != merged+".txt" {
		t.Fatalf("before: %+v %v", before, err)
	}
	at(t, time.Now().Add(days(31)))
	tidy(t, f)
	f.Close()
	f = heldOpen(t, dir)
	after, err := f.ItemDiff(merged)
	if err != nil || len(after) != 1 || after[0] != before[0] {
		t.Fatalf("after: %+v %v", after, err)
	}
}

// figures is everything the Flow page, Analytics, the spend and the
// retro's count say.
func figures(t *testing.T, f *Factory) string {
	t.Helper()
	var b strings.Builder
	add := func(what string, v any) {
		j, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s: %s\n", what, j)
	}
	add("flow", f.Flow("all"))
	add("analytics", f.Analytics("all", ""))
	add("costs", f.taskCosts())
	spent, ok := f.spendBetween(time.Time{}, time.Now().Add(days(1)))
	add("spend", []any{spent, ok})
	convs := f.UsageConvs("builder")
	add("conversations", convs)
	s := f.Summary()
	add("done", []int{s.Open, s.Done})
	f.mu.Lock()
	defer f.mu.Unlock()
	add("merged", f.mergedCount())
	add("member", []any{f.st.Members["builder"].Cost, f.st.Spend})
	return b.String()
}

// Counting goes on over the archive, and the text of its sessions goes with
// their entries in state.json (I10 to I12): never those of a task that is
// open or stopped.
func TestI10I11I12TheFiguresStayWhenTheSessionsGo(t *testing.T) {
	f, dir, merged, stopped, opened := agedTeam(t)
	old := flowNow
	fixed := time.Now()
	flowNow = func() time.Time { return fixed }
	defer func() { flowNow = old }()
	before := figures(t, f)
	for _, part := range []string{`merged: 1`, `"The blue button"`, `spend: [15,true]`} {
		if !strings.Contains(before, part) {
			t.Fatalf("the figures lack %s:\n%s", part, before)
		}
	}
	at(t, time.Now().Add(days(31)))
	tidy(t, f)
	if after := figures(t, f); after != before {
		t.Fatalf("before:\n%s\nafter:\n%s", before, after)
	}
	left, _ := filepath.Glob(filepath.Join(f.Dir(), "sessions", "*.jsonl"))
	kept, _ := filepath.Glob(filepath.Join(f.Dir(), usageArchive, "*.json"))
	if len(left) != 2 || !strings.Contains(strings.Join(left, " "), "-"+stopped+".jsonl") || !strings.Contains(strings.Join(left, " "), "-"+opened+".jsonl") || len(kept) != 2 {
		t.Fatalf("sessions %v, their figures %v", left, kept)
	}
	f.mu.Lock()
	ms := f.st.Members["builder"]
	for id, stays := range map[string]bool{merged: false, "C-7": false, stopped: true, opened: true} {
		s := "test-builder-" + id
		if _, cost := ms.SessionCost[s]; cost != stays || (f.st.Sessions[s] != nil) != stays {
			t.Errorf("%s: entry %v, cost %v, want %v", id, f.st.Sessions[s] != nil, cost, stays)
		}
	}
	f.mu.Unlock()
	if _, err := f.Conversation("test-builder-" + merged); err == nil || !strings.HasPrefix(err.Error(), "This conversation's text was removed") {
		t.Fatalf("its conversation: %v", err)
	}
	there(t, filepath.Join(f.Dir(), "items", "archive", merged+".json"))
	f.Close()
	f = heldOpen(t, dir)
	if after := figures(t, f); after != before {
		t.Fatalf("before:\n%s\nafter a restart:\n%s", before, after)
	}
}

// A copy that is still seated on a task's session keeps its text.
func TestASessionInUseStaysWhenItsTaskIsArchived(t *testing.T) {
	f, _, merged, _, _ := agedTeam(t)
	s := "test-builder-" + merged
	f.mu.Lock()
	m := f.member("builder")
	m.mu.Lock()
	was := m.session
	m.session = s
	m.mu.Unlock()
	f.mu.Unlock()
	at(t, time.Now().Add(days(31)))
	if why := keeps(t, f, "state.json: the session "+s); !strings.HasSuffix(why, " is on it") {
		t.Fatalf("kept: %q", why)
	}
	tidy(t, f)
	if n, _ := filepath.Glob(filepath.Join(f.Dir(), "sessions", "*"+s+".jsonl")); len(n) != 1 {
		t.Fatal("the session went under the copy's feet")
	}
	f.mu.Lock()
	m.mu.Lock()
	m.session = was
	m.mu.Unlock()
	f.mu.Unlock()
	tidy(t, f)
	if n, _ := filepath.Glob(filepath.Join(f.Dir(), "sessions", "*"+s+".jsonl")); len(n) != 0 {
		t.Fatal("the next sweep left the session")
	}
}

// Ids are not used again, whatever has left items/.
func TestIdsOfArchivedTasksAreNotUsedAgain(t *testing.T) {
	f, dir := team(t)
	var last string
	for _, title := range []string{"One", "Two"} {
		last, _, _ = built(t, f, title)
		end(t, f, last, EndMerged)
	}
	at(t, time.Now().Add(days(31)))
	tidy(t, f)
	if got := inMemory(f); got != "" {
		t.Fatalf("still there: %s", got)
	}
	f.Close()
	f = heldOpen(t, dir)
	if id := newTask(f, "Three"); idNum(id) != idNum(last)+1 {
		t.Fatalf("after %s comes %s", last, id)
	}
}

// A sweep cut at any step loses nothing and doubles nothing: after a restart
// every item has one file and is found, the figures are the same, and the
// next sweep ends where one that was not cut ends.
//
// Over the guard's 3 s line: each of the ten cuts needs an aged team of its
// own, with three tasks built and one merged, some 24 starts of git each.
func TestAMoveCutAtAnyStepIsFinishedByTheNextSweep(t *testing.T) {
	f, _, _, _, _ := agedTeam(t)
	old := flowNow
	fixed := time.Now()
	flowNow = func() time.Time { return fixed }
	defer func() { flowNow = old }()
	at(t, time.Now().Add(days(31)))
	p, err := f.TidyPlan()
	if err != nil {
		t.Fatal(err)
	}
	all := len(p.Remove)
	if all != 5+2*3 { // files, and session, entry and cost of two tasks
		t.Fatalf("%d steps: %+v", all, p.Remove)
	}
	f.Close()
	for n := 1; n < all; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			tidyClock = time.Now
			f, dir, _, _, _ := agedTeam(t)
			before, ids := figures(t, f), strings.Fields(inMemory(f))
			at(t, time.Now().Add(days(31)))
			left := n
			tidyCut = func() bool { left--; return left < 0 }
			defer func() { tidyCut = nil }()
			if first := tidy(t, f); len(first) != n {
				t.Fatalf("%d steps before the cut", len(first))
			}
			whole := func(when string) {
				t.Helper()
				seen := map[string]int{}
				for _, p := range files(t, f) {
					seen[strings.TrimSuffix(filepath.Base(p), ".json")]++
				}
				for _, id := range ids {
					if _, ok := f.Item(id); !ok || seen[id] != 1 {
						t.Fatalf("%s: %s found %v, with %d files", when, id, ok, seen[id])
					}
				}
				delete(seen, "C-1") // the card about the stopped task's branch
				if len(seen) != len(ids) {
					t.Fatalf("%s: %v", when, seen)
				}
				if after := figures(t, f); after != before {
					t.Fatalf("%s:\n%s\nwant:\n%s", when, after, before)
				}
			}
			whole("after the cut")
			f.shut = true // a crash: nothing more is saved
			f.Close()
			f = heldOpen(t, dir)
			whole("after the restart")
			tidyCut = nil
			tidy(t, f)
			whole("after the next sweep")
			want(t, tidy(t, f))
			if got := strings.Fields(inMemory(f)); len(got) != 3 {
				t.Fatalf("in items/: %v", got)
			}
		})
	}
}

// A second file of the same id in the archive is never overwritten.
func TestAFileInTheArchiveIsNotOverwritten(t *testing.T) {
	f, _ := team(t)
	id, _, _ := built(t, f, "One")
	end(t, f, id, EndMerged)
	other := put(t, f, "items/archive/"+id+".json", "{}", 0)
	at(t, time.Now().Add(days(31)))
	lines, err := f.TidyNow()
	if err != nil {
		t.Fatal(err)
	}
	failed := ""
	for _, l := range lines {
		if l.Group == "archive" {
			failed = l.Result
		}
	}
	if !strings.HasPrefix(failed, "failed: there is a file for "+id+" in the archive already") {
		t.Fatalf("%+v", lines)
	}
	if b, _ := os.ReadFile(other); string(b) != "{}" || !exists(f.itemPath(id)) {
		t.Fatal("one of the files changed")
	}
}

// A few work items from before tasks have a task's kind of id: the archive
// does not count or list them as tasks, also after a restart.
func TestAnOldWorkItemWithATasksIdIsNoTask(t *testing.T) {
	f, dir := team(t)
	putItem(f, conv("C-3", "done", "An old talk about plums.", nil))
	workItem(f, "T-95", "C-3", "builder")
	at(t, time.Now().Add(days(31)))
	tidy(t, f)
	check := func(when string) {
		if s := f.Summary(); s.Done != 1 || s.Older != 1 {
			t.Fatalf("%s: done %d, older %d", when, s.Done, s.Older)
		}
		if list, n := f.Archived("", 9); n != 1 || list[0].ID != "C-3" {
			t.Fatalf("%s: %d %+v", when, n, list)
		}
	}
	check("after the sweep")
	f.Close()
	f = open(t, dir)
	check("after a restart")
}

// An open page hears of it when a sweep has moved a task, and only then.
func TestAPageHearsOfTheArchive(t *testing.T) {
	f, _, _, _, _ := agedTeam(t)
	told := func() (n int) {
		for _, e := range f.Since(0) {
			if e.Kind == "item" && e.Item == nil {
				n++
			}
		}
		return n
	}
	at(t, time.Now().Add(days(29)))
	tidy(t, f)
	before := told()
	at(t, time.Now().Add(days(32)))
	tidy(t, f)
	if after := told(); before != 0 || after != 1 {
		t.Fatalf("told %d times before, %d after", before, after)
	}
}

// With RIGROLL_ARCHIVE_COPY=<a copy of a project> (made as for
// TestTidyPlanOfACopyOfARealTeam), this sweeps the copy with the clock 31
// days ahead: every item file is still there once, and every figure stays.
func TestArchiveOfACopyOfARealTeam(t *testing.T) {
	dir := os.Getenv("RIGROLL_ARCHIVE_COPY")
	if dir == "" {
		t.Skip("set RIGROLL_ARCHIVE_COPY to a copy of a project")
	}
	if exists(filepath.Join(dir, ".git", "worktrees")) || exists(filepath.Join(dir, ".rig-roll", "tasks")) {
		t.Fatal("the copy still names the worktrees of the original")
	}
	fixed, old := time.Now(), flowNow
	flowNow = func() time.Time { return fixed }
	defer func() { flowNow = old }()
	f := heldOpen(t, dir)
	stands := map[string]string{}
	count := func(when string) {
		n := map[string]int{}
		for _, p := range files(t, f) {
			id := strings.TrimSuffix(filepath.Base(p), ".json")
			where := "in " + filepath.Dir(p)
			n[where]++
			if strings.HasPrefix(id, "T-") {
				it, _ := f.Item(id)
				if it == nil {
					t.Errorf("%s: %s is lost", when, id)
					continue
				}
				n[string(it.Lane)+" tasks "+where]++
				if s := stands[id]; s != "" && s != it.Lane {
					t.Errorf("%s: %s was in %s, now %s", when, id, s, it.Lane)
				}
				stands[id] = it.Lane
			}
		}
		n["sessions"] = len(mustGlob(t, f, "sessions/*.jsonl"))
		n["kept figures"] = len(mustGlob(t, f, usageArchive+"/*.json"))
		f.mu.Lock()
		n["loaded"] = len(f.items)
		f.mu.Unlock()
		t.Logf("%s: %v", when, n)
	}
	same := func(before, after, when string) {
		a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
		for i := range a {
			if a[i] != b[i] {
				k := 0
				for k < len(a[i]) && k < len(b[i]) && a[i][k] == b[i][k] {
					k++
				}
				t.Errorf("%s, the figures differ:\n%.400s\n%.400s", when, a[i][max(0, k-150):], b[i][max(0, k-150):])
			}
		}
	}
	count("before")
	ids, before := files(t, f), figures(t, f)
	at(t, time.Now().Add(days(31)))
	start := time.Now()
	lines, err := f.TidyNow()
	if err != nil {
		t.Fatal(err)
	}
	did := map[string]int{}
	for _, l := range lines {
		did[l.Group+" "+l.Result]++
	}
	t.Logf("swept in %s: %v", time.Since(start), did)
	count("after")
	left := map[string]int{}
	for _, p := range files(t, f) {
		left[filepath.Base(p)]++
	}
	for _, p := range ids { // the sweep may add the branches card's item
		if left[filepath.Base(p)] != 1 {
			t.Errorf("%s has %d files now", filepath.Base(p), left[filepath.Base(p)])
		}
	}
	same(before, figures(t, f), "after the sweep")
	f.Close()
	f = heldOpen(t, dir)
	if _, err := f.TidyPlan(); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	var read []string
	for id := range f.arch {
		read = append(read, id)
	}
	f.mu.Unlock()
	t.Logf("a sweep after a restart reads %d archived tasks: %v", len(read), read)
	count("after a restart")
	same(before, figures(t, f), "after a restart")
}

func mustGlob(t *testing.T, f *Factory, pattern string) []string {
	t.Helper()
	out, err := filepath.Glob(filepath.Join(f.Dir(), pattern))
	if err != nil {
		t.Fatal(err)
	}
	return out
}
