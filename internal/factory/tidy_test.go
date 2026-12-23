package factory

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/testhub"
	"rigroll/internal/worktree"
)

// The tests of the tidy-up are named after the rows of the task-architecture
// design's inventory (§1) and rules (§4.2).

// No test sweeps the machine's own Go build cache.
var realGoCache = goCache

func init() { goCache = func(string) string { return "" } }

// at sets the sweep's clock.
func at(t *testing.T, now time.Time) {
	t.Helper()
	old := tidyClock
	tidyClock = func() time.Time { return now }
	t.Cleanup(func() { tidyClock = old })
}

func days(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

// put writes a file in .rig-roll, last changed age ago.
func put(t *testing.T, f *Factory, rel, text string, age time.Duration) string {
	t.Helper()
	p := filepath.Join(f.Dir(), filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
	return p
}

func there(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Lstat(p); err != nil {
			t.Fatalf("%s should have stayed: %v", p, err)
		}
	}
}

// tidy sweeps and gives what went, as "what" in order; a failure fails the
// test.
func tidy(t *testing.T, f *Factory) []string {
	t.Helper()
	lines, err := f.TidyNow()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range lines {
		if l.Failed {
			t.Fatalf("%s: %s", l.What, l.Result)
		}
		out = append(out, l.What)
	}
	return out
}

func want(t *testing.T, got []string, want ...string) {
	t.Helper()
	g, w := append([]string(nil), got...), append([]string(nil), want...)
	sort.Strings(g)
	sort.Strings(w)
	if strings.Join(g, "\n") != strings.Join(w, "\n") {
		t.Fatalf("went:\n  %s\nwant:\n  %s", strings.Join(g, "\n  "), strings.Join(w, "\n  "))
	}
}

// tidyLog is every line of the tidy log.
func tidyLog(t *testing.T, f *Factory) []TidyLine {
	t.Helper()
	files, err := monthFiles(filepath.Join(f.Dir(), "logs"), "tidy-", ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var out []TidyLine
	for _, p := range files {
		b, _ := os.ReadFile(p)
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var l TidyLine
			if err := json.Unmarshal([]byte(line), &l); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			out = append(out, l)
		}
	}
	return out
}

// keeps is why the plan keeps a thing, or "" when it does not say.
func keeps(t *testing.T, f *Factory, what string) string {
	t.Helper()
	p, err := f.TidyPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range p.Keep {
		if e.What == what {
			return e.Why
		}
	}
	return ""
}

// built starts a task by hand and commits a file on its branch. It returns
// its id, its folder and its branch.
func built(t *testing.T, f *Factory, title string) (id, dir, branch string) {
	t.Helper()
	id = newTask(f, title)
	hand(t, f, id, LaneBuilding, HandMove{})
	dir = filepath.Join(f.Dir(), "tasks", id)
	os.WriteFile(filepath.Join(dir, id+".txt"), []byte(title+"\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", title)
	return id, dir, item(t, f, id).Branch
}

// end puts a task in Done or Stopped as the engine does, with its folder
// left behind, as after a crash; merged merges its branch first.
func end(t *testing.T, f *Factory, id, how string) {
	t.Helper()
	if how == EndMerged {
		git(t, f.Project, "merge", "-q", "--no-ff", "--no-edit", item(t, f, id).Branch)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	if how == EndStopped {
		f.park(it, LaneStopped, EndStopped)
	} else {
		f.shift(it, LaneMerging, "rig-roll", "")
		f.finish(it, how)
	}
	f.saveItem(it)
}

func branchThere(t *testing.T, f *Factory, branch string) bool {
	t.Helper()
	return worktree.BranchExists(f.Project, branch)
}

func team(t *testing.T) (*Factory, string) {
	return held(t, linear, "analyst:spec", "builder:implement")
}

// I4: a file of a write a crash cut short goes: once it is a minute old, or
// at the next start whatever its age.
func TestI4TemporaryFilesOfACutWriteGo(t *testing.T) {
	f, dir := team(t)
	old := put(t, f, "items/.T-2.json.2964845216.tmp", "{", 2*time.Minute)
	deep := put(t, f, "conversations/T-1/.brief.md.12.tmp", "x", 2*time.Minute)
	fresh := put(t, f, "items/.T-3.json.55.tmp", "{", 0)
	others := []string{
		put(t, f, "items/notes.tmp", "a person's", days(9)),
		put(t, f, "items/.hidden.tmp", "a person's", days(9)),
		put(t, f, "tasks/odd/.x.json.1.tmp", "a member's", days(9)),
		put(t, f, "lead-scratch/repo/.x.json.1.tmp", "a clone's", days(9)),
	}
	want(t, tidy(t, f), "items/.T-2.json.2964845216.tmp", "conversations/T-1/.brief.md.12.tmp", "conversations/T-1")
	gone(t, old)
	gone(t, deep)
	there(t, fresh)
	f.Close()
	f = heldOpen(t, dir)
	gone(t, fresh)
	there(t, others...)
	if l := tidyLog(t, f); l[len(l)-1].What != "items/.T-3.json.55.tmp" || l[len(l)-1].Result != "removed" {
		t.Fatalf("the tidy log ends with %+v", l[len(l)-1])
	}
}

// Go's build cache: a file no build has used for three hours goes, also when
// only one task is swept. A newer one, a folder (a program that may be
// running) and what is not an entry stay.
func TestGoCacheFilesNoBuildUsesGo(t *testing.T) {
	f, _ := team(t)
	cache := t.TempDir()
	goCache = func(string) string { return cache }
	t.Cleanup(func() { goCache = func(string) string { return "" } })
	file := func(rel string, age time.Duration) string {
		p := filepath.Join(cache, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("12345"), 0o644)
		when := time.Now().Add(-age)
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := []string{file("0a/0a11-a", 4*time.Hour), file("0a/0a22-d", days(2)), file("ff/ff33-d", 4*time.Hour)}
	stay := []string{
		file("0a/0a44-a", 2*time.Hour),
		file("0b/0b55-d/program", 4*time.Hour),
		file("trim.txt", days(2)),
		file("0a/notes", days(2)),
		file("fuzz/x-a", days(2)),
	}
	p, err := f.TidyPlan()
	if err != nil || len(p.Remove) != 1 || p.Remove[0].Size != 15 || !strings.HasPrefix(p.Remove[0].Why, "3 files of Go's build cache") {
		t.Fatalf("%+v %v", p.Remove, err)
	}
	there(t, old...)
	want(t, tidy(t, f), filepath.ToSlash(cache))
	for _, o := range old {
		gone(t, o)
	}
	there(t, stay...)
	want(t, tidy(t, f))

	one := file("0a/0a66-a", 4*time.Hour)
	if lines, err := f.sweep("T-1"); err != nil || len(lines) != 1 || lines[0].Failed {
		t.Fatalf("%+v %v", lines, err)
	}
	gone(t, one)
}

// A work folder that a killed go command left in the temp folder goes after
// three hours, unless a program started from it still runs. Nothing else in
// the temp folder is touched.
func TestGoWorkFoldersOfKilledCommandsGo(t *testing.T) {
	f, _ := team(t)
	tmp := t.TempDir()
	goCache = func(string) string { return t.TempDir() }
	goTmp = func() string { return tmp }
	t.Cleanup(func() { goCache, goTmp = func(string) string { return "" }, os.TempDir })
	folder := func(name string, age time.Duration) string {
		p := filepath.Join(tmp, name)
		os.MkdirAll(filepath.Join(p, "b001"), 0o755)
		os.WriteFile(filepath.Join(p, "b001", "x.test"), []byte("12345"), 0o755)
		when := time.Now().Add(-age)
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old, fresh, other, used := folder("go-build11", 4*time.Hour), folder("go-build22", time.Hour), folder("TestOfAnother33", days(2)), folder("go-build44", 4*time.Hour)
	run := exec.Command("sh", "-c", "sleep 60; : "+used)
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { run.Process.Kill(); run.Wait() })
	want(t, tidy(t, f), filepath.ToSlash(old))
	gone(t, old)
	there(t, fresh, other, used)
	run.Process.Kill()
	run.Wait()
	want(t, tidy(t, f), filepath.ToSlash(used))
}

// Only a Go project has a build cache to sweep, and it is where go says.
func TestGoCacheIsOnlyAGoProjects(t *testing.T) {
	dir := t.TempDir()
	if got := realGoCache(dir); got != "" {
		t.Fatalf("no go.mod, yet %q", got)
	}
	out, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		t.Skip("go is not on PATH")
	}
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644)
	if got, want := realGoCache(dir), strings.TrimSpace(string(out)); got != want || !filepath.IsAbs(got) {
		t.Fatalf("got %q, go says %q", got, want)
	}
}

// I5: hand-overs stay with their task's file, wherever it is, and go
// without one.
func TestI5HandOversStayWithTheirTaskAndGoWithoutOne(t *testing.T) {
	f, _ := team(t)
	id, _, _ := built(t, f, "Real")
	end(t, f, id, EndMerged)
	put(t, f, "items/damaged/T-50.2.json", "{", 0)
	put(t, f, "items/archive/T-51.json", "{}", 0)
	stay := []string{
		put(t, f, "conversations/"+id+"/01-understand.md", "a", days(400)),
		put(t, f, "conversations/T-50/brief.md", "a", days(400)),
		put(t, f, "conversations/T-51/brief.md", "a", days(400)),
		put(t, f, "conversations/a-person-made-this/x.md", "a", days(400)),
	}
	lost := put(t, f, "conversations/T-52/brief.md", "a", 0)
	got := tidy(t, f)
	if !inList(got, "conversations/T-52") {
		t.Fatalf("went: %v", got)
	}
	gone(t, filepath.Dir(lost))
	there(t, stay...)
}

// I6: a merged task's folder goes at once; one left behind by a crash, or
// with no task at all, goes with the next sweep, its work committed first.
// Another repository, a merge half done and an odd name stay, and so does an
// open task's.
func TestI6FoldersOfEndedTasksGoWithTheirWorkCommitted(t *testing.T) {
	f, dir := team(t)
	open, openDir, openBranch := built(t, f, "Open")
	stopped, stoppedDir, stoppedBranch := built(t, f, "Stopped")
	os.WriteFile(filepath.Join(stoppedDir, "half.txt"), []byte("half\n"), 0o644)
	end(t, f, stopped, EndStopped)
	mid, midDir, _ := built(t, f, "Half merged")
	git(t, dir, "checkout", "-q", "-b", "side")
	os.WriteFile(filepath.Join(dir, mid+".txt"), []byte("other\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "clash")
	git(t, dir, "checkout", "-q", "main")
	if files, err := worktree.BeginMerge(midDir, "side"); err != nil || len(files) == 0 {
		t.Fatalf("no clash: %v %v", files, err)
	}
	end(t, f, mid, EndStopped)
	// A worktree of a task whose file is gone, one of them on no branch.
	lone := filepath.Join(f.Dir(), "tasks", "T-70")
	git(t, dir, "worktree", "add", "-q", "-b", "rig-roll/T-70-lone", lone, "main")
	os.WriteFile(filepath.Join(lone, "lone.txt"), []byte("lone\n"), 0o644)
	loose := filepath.Join(f.Dir(), "tasks", "T-71")
	git(t, dir, "worktree", "add", "-q", "--detach", loose, "main")
	os.WriteFile(filepath.Join(loose, "loose.txt"), []byte("loose\n"), 0o644)
	plain := put(t, f, "tasks/T-72/.testhub/home/x.json", "{}", 0)
	foreign := filepath.Join(f.Dir(), "tasks", "T-73")
	os.MkdirAll(foreign, 0o755)
	git(t, foreign, "init", "-q")
	odd := put(t, f, "tasks/my-notes/x.md", "x", days(400))

	if why := keeps(t, f, "tasks/"+open); why != open+" is open (Build)" {
		t.Fatalf("the open task's folder: %q", why)
	}
	if why := keeps(t, f, "tasks/"+mid); why != "a merge is half done in it" {
		t.Fatalf("the half merged folder: %q", why)
	}
	if why := keeps(t, f, "rig-roll/T-70-lone"); !strings.Contains(why, "committed on it first") {
		t.Fatalf("the branch that gets a commit: %q", why)
	}
	want(t, tidy(t, f), "tasks/"+stopped, "tasks/T-70", "tasks/T-71", "tasks/T-72")
	gone(t, stoppedDir)
	gone(t, lone)
	gone(t, loose)
	gone(t, filepath.Dir(filepath.Dir(filepath.Dir(plain))))
	there(t, openDir, midDir, foreign, odd)
	if git(t, dir, "show", stoppedBranch+":half.txt") != "half" || git(t, dir, "show", "rig-roll/T-70-lone:lone.txt") != "lone" {
		t.Fatal("work left uncommitted was lost")
	}
	saved := git(t, dir, "for-each-ref", "--format=%(refname:short)", "refs/heads/rig-roll/saved-*")
	if saved == "" || git(t, dir, "show", saved+":loose.txt") != "loose" {
		t.Fatalf("the work on no branch was lost: %q", saved)
	}
	if why := keeps(t, f, saved); !strings.Contains(why, "changes that were left on no branch") {
		t.Fatalf("the saved branch: %q", why)
	}
	if !branchThere(t, f, openBranch) {
		t.Fatal("the open task's branch went")
	}
}

// I6, as T-87 had it: a task stopped while a member works on it. The folder
// stays while the member's turn runs, and goes when it has ended, with the
// work committed; no one has to wait for the next start.
func TestI6ATaskStoppedWhileItRunsLeavesNoFolder(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "understand"`, Reply: "never", DelayMs: 60000, Once: true})
	f := open(t, dir)
	f.Say("lead", "Long job", "")
	waitFor(t, "analyst working", func() bool { return f.Member("analyst").Busy() })
	task := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	os.WriteFile(filepath.Join(task, "half.txt"), []byte("half\n"), 0o644)
	if err := f.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the folder to go", func() bool { return !exists(task) })
	c := item(t, f, "T-1")
	if git(t, dir, "show", c.Branch+":half.txt") != "half" {
		t.Fatal("the work was lost")
	}
	waitFor(t, "the log line", func() bool {
		for _, l := range tidyLog(t, f) {
			if l.What == "tasks/T-1" && l.Task == "T-1" && strings.Contains(l.Why, "was stopped today") {
				return true
			}
		}
		return false
	})
}

// I6: a copy that works in the folder of a task that has ended keeps it, the
// plan says who, and the folder goes when that turn ends.
func TestI6AFolderInUseIsKeptAndGoesWhenTheTurnEnds(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "understand"`, Reply: "Read it."}, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: "a last question", Reply: "never", DelayMs: 60000, Once: true})
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	d := mergeCard(t, f, "T-1")
	task := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	branch := item(t, f, "T-1").Branch
	if _, err := f.Say("builder", "a last question", "T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "builder working", func() bool { return f.Member("builder").Busy() })
	f.Answer(d.ID, "yes", "")
	waitFor(t, "done", func() bool { c := item(t, f, "T-1"); return c.State == "done" && c.Result != nil })
	tidy(t, f)
	there(t, task)
	if why := keeps(t, f, "tasks/T-1"); why != "Builder still works there" {
		t.Fatalf("kept because %q", why)
	}
	if why := keeps(t, f, branch); !strings.Contains(why, "checked out in") {
		t.Fatalf("the branch: %q", why)
	}
	if !hasBlock(item(t, f, "T-1"), "It is removed when that turn ends") {
		t.Fatal("the task does not say so")
	}
	f.Stop("builder")
	waitFor(t, "the folder and the branch to go", func() bool { return !exists(task) && !branchThere(t, f, branch) })
}

// I7: git's record of a worktree whose folder is gone goes; one of the
// owner's own, on a disk that is not there now, stays.
func TestI7GitsRecordsOfLostFoldersGo(t *testing.T) {
	f, dir := team(t)
	id, taskDir, _ := built(t, f, "Gone")
	end(t, f, id, EndStopped)
	os.RemoveAll(taskDir)
	own := filepath.Join(t.TempDir(), "mine")
	git(t, dir, "worktree", "add", "-q", "-b", "mine", own, "main")
	os.RemoveAll(own)
	want(t, tidy(t, f), "git's record of tasks/"+id)
	list := git(t, dir, "worktree", "list", "--porcelain")
	if strings.Contains(list, "tasks/"+id) || !strings.Contains(list, "/mine") {
		t.Fatalf("git's records:\n%s", list)
	}
}

// I8: a merged branch goes, also one of a task that is gone. Every branch
// with work of its own stays, and so do a stopped task's, an open task's, a
// damaged task's and one that is checked out.
func TestI8MergedBranchesGoAndNoOther(t *testing.T) {
	f, dir := team(t)
	merged, _, mergedB := built(t, f, "Merged")
	end(t, f, merged, EndMerged)
	refused, _, refusedB := built(t, f, "Not merged")
	end(t, f, refused, EndNotMerged)
	stopped, _, stoppedB := built(t, f, "Stopped")
	git(t, dir, "merge", "-q", "--no-ff", "--no-edit", stoppedB)
	end(t, f, stopped, EndStopped)
	_, _, openB := built(t, f, "Open")
	git(t, dir, "branch", merged2(mergedB), "main")
	git(t, dir, "branch", "rig-roll/T-90-lone", "main")
	git(t, dir, "branch", "rig-roll/T-91-damaged", "main")
	put(t, f, "items/damaged/T-91.json", "{", 0)
	git(t, dir, "branch", "rig-roll/T-92-out", "main")
	out := filepath.Join(t.TempDir(), "out")
	git(t, dir, "worktree", "add", "-q", out, "rig-roll/T-92-out")
	git(t, dir, "branch", "my-own", "main")

	want(t, tidy(t, f), "tasks/"+merged, "tasks/"+refused, "tasks/"+stopped, mergedB, merged2(mergedB), "rig-roll/T-90-lone")
	for _, b := range []string{refusedB, stoppedB, openB, "rig-roll/T-91-damaged", "rig-roll/T-92-out", "my-own", "main"} {
		if !branchThere(t, f, b) {
			t.Fatalf("%s went", b)
		}
	}
	due := day(time.Now().Add(branchAge))
	for b, why := range map[string]string{
		refusedB:                "it is not merged into your checkout; you are asked about it on " + due,
		stoppedB:                "its task is stopped and may go on; you are asked about it on " + due,
		"rig-roll/T-91-damaged": "T-91's file is in items/damaged/",
	} {
		if got := keeps(t, f, b); got != why {
			t.Fatalf("%s: %q, want %q", b, got, why)
		}
	}
	for _, l := range tidyLog(t, f) {
		if l.What == mergedB && (l.Task != merged || l.Why != merged+" was merged today" || l.Result != "removed" || l.At == "") {
			t.Fatalf("the log line: %+v", l)
		}
	}
	// A stopped task goes on from its branch.
	if err := f.Continue(stopped); err != nil {
		t.Fatal(err)
	}
}

// merged2 is the name of a task's second branch.
func merged2(b string) string { return strings.Replace(b, "-merged", "-2-merged", 1) }

// I8: `git branch -d` has the last word. Here the branch has an upstream
// that lacks its commits: git refuses, the branch stays, and the plan says
// what git said.
func TestI8ABranchGitRefusesToDeleteStays(t *testing.T) {
	f, dir := team(t)
	git(t, dir, "branch", "up")
	id, _, branch := built(t, f, "Refused")
	end(t, f, id, EndMerged)
	git(t, dir, "branch", "-q", "--set-upstream-to=up", branch)
	lines, err := f.TidyNow()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(lines); n != 2 || !lines[1].Failed || !strings.Contains(lines[1].Result, "not fully merged") {
		t.Fatalf("lines: %+v", lines)
	}
	if !branchThere(t, f, branch) {
		t.Fatal("the branch went")
	}
	p, _ := f.TidyPlan()
	if len(p.Remove) != 1 || p.Remove[0].What != branch || !strings.Contains(p.Remove[0].Failed, "not fully merged") {
		t.Fatalf("the plan: %+v", p.Remove)
	}
	// A month on, the owner is asked.
	at(t, time.Now().Add(days(31)))
	f.TidyNow()
	if _, d := card(f); d == nil || len(d.Branches) != 1 || d.Branches[0].Name != branch {
		t.Fatalf("the card: %+v", d)
	}
}

// I8: with another team in the same repository, whose branches have the same
// names, only a branch a task of this team names is touched.
func TestI8AnotherTeamsBranchesAreLeftAlone(t *testing.T) {
	f, dir := team(t)
	id, _, branch := built(t, f, "Mine")
	end(t, f, id, EndMerged)
	git(t, dir, "branch", "rig-roll/"+id+"-theirs", "main")
	git(t, dir, "branch", "rig-roll/T-90-theirs", "main")
	git(t, dir, "worktree", "add", "-q", "--detach", filepath.Join(t.TempDir(), "sub", ".rig-roll", "work"), "main")
	want(t, tidy(t, f), "tasks/"+id, branch)
	if why := keeps(t, f, "rig-roll/T-90-theirs"); !strings.Contains(why, "another team") {
		t.Fatalf("kept because %q", why)
	}
}

func card(f *Factory) (*Item, *Decision) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.branchesCard()
}

// I8: branches that were never merged go only by the owner's Yes, a month
// after their task ended. In auto mode the card is the owner's too, and the
// Lead cannot answer, pass or close it.
func TestI8TheBranchesCardIsTheOwnersAlone(t *testing.T) {
	f, dir := team(t)
	yes := true
	if err := f.PatchConfig(ConfigPatch{Auto: &yes, LeadFree: map[string]bool{ActMerge: true}}); err != nil {
		t.Fatal(err)
	}
	var ids, branches []string
	for i, title := range []string{"One", "Two", "Three", "Four"} {
		id, _, b := built(t, f, title)
		end(t, f, id, []string{EndNotMerged, EndClosed, EndStopped, EndStopped}[i])
		ids, branches = append(ids, id), append(branches, b)
	}
	git(t, dir, "branch", "rig-roll/T-90-fresh", "main")
	tidy(t, f)
	at(t, time.Now().Add(days(29)))
	tidy(t, f)
	if _, d := card(f); d != nil {
		t.Fatal("asked before a month was over")
	}
	at(t, time.Now().Add(days(31)))
	want(t, tidy(t, f), "items/"+ids[0]+".json", "items/"+ids[1]+".json") // to the archive
	it, d := card(f)
	if d == nil || len(d.Branches) != 4 || d.Question != "Delete 4 branches that were never merged?" || d.To != "" {
		t.Fatalf("the card: %+v", d)
	}
	if !strings.HasPrefix(d.Evidence[0], ids[0]+" One: 1 commit that main does not have, the last on ") || !strings.Contains(d.Evidence[0], "Ended without a merge 31 days ago. Branch "+branches[0]) {
		t.Fatalf("evidence: %q", d.Evidence[0])
	}
	if w := f.Summary().Waiting; len(w) != 1 || w[0].Kind != "Unmerged branches" {
		t.Fatalf("waiting: %+v", w)
	}
	for _, a := range []string{"yes", "no", "other"} {
		if _, err := f.LeadAnswer(d.ID, a, "keep "+ids[0], true); err == nil || !strings.Contains(err.Error(), "Only the owner answers it, in auto mode too.") {
			t.Fatalf("the Lead's %s: %v", a, err)
		}
		if _, err := f.CardAnswer("lead", d.ID, a, "keep "+ids[0]); err == nil {
			t.Fatalf("the Lead answered %s with card_answer", a)
		}
	}
	if err := f.SetItemStateBy(it.ID, "done", "the Lead", "tidy"); err == nil {
		t.Fatal("the Lead closed the card's item")
	}
	// A second sweep makes no second card.
	want(t, tidy(t, f))
	if again, _ := card(f); again != it {
		t.Fatal("another card")
	}

	// Other takes only "keep" and names on the card: the rest is deleted.
	for _, text := range []string{"delete only " + ids[0], "keep", "keep everything", "keep T-99", "keep " + ids[0] + " but not " + ids[1], ids[0]} {
		if err := f.Answer(d.ID, "other", text); err == nil || !strings.Contains(err.Error(), "the card stays open") {
			t.Fatalf("Other %q: %v", text, err)
		}
	}
	// Before the answer one task goes on, one branch gets a commit.
	if err := f.Continue(ids[2]); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "branch", "-f", branches[3], branches[3]+"~1")
	if err := f.Answer(d.ID, "other", "Keep "+strings.ToLower(ids[0])+"."); err != nil {
		t.Fatal(err)
	}
	for i, b := range branches {
		if branchThere(t, f, b) != (i != 1) {
			t.Fatalf("%s is there: %v", b, i == 1)
		}
	}
	x := item(t, f, it.ID)
	if r := x.Decisions[0].Result; x.State != "done" || !strings.HasPrefix(r, "Deleted "+branches[1]+". Kept until ") || !strings.Contains(r, ids[2]+" is open (Build)") || !strings.Contains(r, "it has other commits than when you were asked") {
		t.Fatalf("%s: %q", x.State, r)
	}
	if why := keeps(t, f, branches[0]); !strings.Contains(why, "you chose to keep it; you are asked again on "+day(tidyClock().Add(branchAge))) {
		t.Fatalf("the kept branch: %q", why)
	}
	last := tidyLog(t, f)
	if l := last[len(last)-1]; l.What != branches[1] || l.Why != "never merged; you did not name it to keep on "+d.ID {
		t.Fatalf("the log ends with %+v", l)
	}
}

// I8: Yes deletes them all, No keeps them all for another month.
func TestI8YesDeletesAllAndNoKeepsAll(t *testing.T) {
	f, _ := team(t)
	one, _, a := built(t, f, "One")
	two, _, b := built(t, f, "Two")
	end(t, f, one, EndClosed)
	end(t, f, two, EndStopped)
	at(t, time.Now().Add(days(31)))
	tidy(t, f)
	_, d := card(f)
	if err := f.Answer(d.ID, "no", ""); err != nil {
		t.Fatal(err)
	}
	tidy(t, f)
	if _, d := card(f); d != nil || !branchThere(t, f, a) || !branchThere(t, f, b) {
		t.Fatalf("after No: %+v", d)
	}
	at(t, time.Now().Add(days(62)))
	tidy(t, f)
	if _, d = card(f); d == nil {
		t.Fatal("not asked again")
	}
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if branchThere(t, f, a) || branchThere(t, f, b) {
		t.Fatal("a branch is still there after Yes")
	}
	f.mu.Lock()
	kept := len(f.st.Tidy.Kept)
	f.mu.Unlock()
	if kept != 0 {
		t.Fatalf("%d branches still noted as kept", kept)
	}
}

// I9: what a test hub left in the worktree goes with it, and one still
// running from there is stopped.
func TestI9TheTestHubGoesWithItsFolder(t *testing.T) {
	f, _ := team(t)
	id, dir, _ := built(t, f, "Page")
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".testhub\n"), 0o644)
	put(t, f, "tasks/"+id+"/.testhub/home/registry.json", "{}", 0)
	h, other := testhub.Fake("http://127.0.0.1:1"), testhub.Fake("http://127.0.0.1:2")
	h.Layout, other.Layout = testhub.LayoutOf(dir), testhub.LayoutOf(filepath.Join(f.Dir(), "tasks", "T-99"))
	f.tests.hubs["builder-1"], f.tests.hubs["analyst-1"] = h, other
	end(t, f, id, EndStopped)
	want(t, tidy(t, f), "tasks/"+id)
	gone(t, dir)
	waitFor(t, "the hub to stop", func() bool { return !h.Alive() })
	if !other.Alive() {
		t.Fatal("another task's test hub was stopped")
	}
}

// I10, I11, I12: the sessions of a task that is not there at all go, the
// file before its entry; those of any task with a file, of the roles' own
// chats and of the copies' scratch lines stay.
func TestI10I11I12SessionsOfNoTaskGo(t *testing.T) {
	f, _ := team(t)
	id, _, _ := built(t, f, "Ended")
	end(t, f, id, EndMerged)
	put(t, f, "items/damaged/T-60.json", "{", 0)
	const ts = "sessions/2026-12-20T17-32-03-505Z_"
	keep := []string{
		put(t, f, ts+"test-builder-"+id+".jsonl", "x", days(400)),
		put(t, f, ts+"test-builder-T-60.jsonl", "x", days(400)),
		put(t, f, ts+"test-builder.jsonl", "x", days(400)),
		put(t, f, ts+"test-builder.3.jsonl", "x", days(400)),
		put(t, f, ts+"test-builder-2.jsonl", "x", days(400)),
	}
	lost := []string{put(t, f, ts+"test-builder-T-61.jsonl", "x", 0), put(t, f, ts+"test-builder-T-61.2.jsonl", "x", 0)}
	f.mu.Lock()
	for _, k := range []string{"test-builder-" + id, "test-builder-T-60", "test-builder-T-61", "test-builder"} {
		f.st.Sessions[k] = &SessionState{ID: k}
	}
	f.st.Members["builder"].Cost = 7
	f.st.Members["builder"].SessionCost = map[string]float64{"test-builder-T-61.2": 3, "test-builder-" + id: 2, "test-builder": 2}
	f.mu.Unlock()
	got := tidy(t, f)
	for _, p := range lost {
		gone(t, p)
	}
	there(t, keep...)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.st.Sessions["test-builder-T-61"] != nil || f.st.Sessions["test-builder-T-60"] == nil || f.st.Sessions["test-builder-"+id] == nil || f.st.Sessions["test-builder"] == nil {
		t.Fatalf("sessions: %v", f.st.Sessions)
	}
	ms := f.st.Members["builder"]
	if len(ms.SessionCost) != 2 || ms.SessionCost["test-builder-T-61.2"] != 0 || ms.Cost != 7 {
		t.Fatalf("costs: %+v of %v", ms.SessionCost, ms.Cost)
	}
	file, entry := -1, -1
	for i, g := range got {
		if strings.HasSuffix(g, "T-61.jsonl") {
			file = i
		} else if g == "state.json: the session test-builder-T-61" {
			entry = i
		}
	}
	if file < 0 || entry < file {
		t.Fatalf("the entry went before the file: %v", got)
	}
}

// I13, I14: a turn of the Lead's about a task that has ended goes, with its
// pictures; the owner's own words stay, and a file of no turn goes.
func TestI13I14TheLeadsTurnsAndTheirPicturesGo(t *testing.T) {
	f, _ := team(t)
	id, _, _ := built(t, f, "Ended")
	end(t, f, id, EndMerged)
	f.mu.Lock()
	f.st.LeadQueue = []*LeadTurn{
		{ID: "L-1", Task: id, Kind: "route", Prompt: "Which way?", Images: true},
		{ID: "L-2", Task: id, Kind: "owner", Prompt: "Mine", Owner: true, Images: true},
	}
	f.mu.Unlock()
	one, two, three := put(t, f, "lead-mail/L-1.json", "[]", 0), put(t, f, "lead-mail/L-2.json", "[]", 0), put(t, f, "lead-mail/L-3.json", "[]", 0)
	other := put(t, f, "lead-mail/notes.json", "[]", 0)
	got := tidy(t, f)
	if !inList(got, "the Lead's waiting turn L-1") || !inList(got, "lead-mail/L-3.json") {
		t.Fatalf("went: %v", got)
	}
	gone(t, one)
	gone(t, three)
	there(t, two, other)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.st.LeadQueue) != 1 || f.st.LeadQueue[0].ID != "L-2" {
		t.Fatalf("the queue: %+v", f.st.LeadQueue)
	}
}

// I17: a picture goes once it is a month old and nothing names it.
func TestI17PicturesNothingNamesGo(t *testing.T) {
	f, _ := team(t)
	up := func(n string, age int) string {
		return put(t, f, "uploads/20261020-101010-"+n+".png", "png", days(age))
	}
	lost, fresh := up("lost", 31), up("fresh", 29)
	mine := put(t, f, "uploads/logo.png", "png", days(400))
	id := newTask(f, "Look at uploads/20261020-101010-task.png")
	inTask := up("task", 400)
	named := map[string]string{
		"logs/agents/builder.events-2026-10.jsonl": "events", "decisions.jsonl": "log", "conversations/" + id + "/01.md": "handover",
		"notes/builder.json": "note", "retired/old/notes.json": "retired", "items/damaged/T-60.json": "damaged", "items/archive/T-61.json": "archived",
	}
	stay := []string{fresh, mine, inTask}
	for file, n := range named {
		stay = append(stay, up(n, 400))
		put(t, f, file, `{"text": "see .rig-roll/uploads/20261020-101010-`+n+`.png"}`, 0)
	}
	inTurn := up("turn", 400)
	f.mu.Lock()
	f.st.LeadQueue = []*LeadTurn{{ID: "L-1", Kind: "owner", Owner: true, Prompt: "uploads/20261020-101010-turn.png"}}
	f.saveState()
	f.mu.Unlock()
	// The raw output is no reason to keep one: it goes itself.
	put(t, f, "logs/agents/builder-1-2026-12.jsonl", "20261020-101010-lost.png", 0)
	want(t, tidy(t, f), "uploads/20261020-101010-lost.png")
	gone(t, lost)
	there(t, append(stay, inTurn)...)
}

// I19: a copy's raw output and stderr go three months after their month; the
// page's events and the moves stay.
func TestI19RawLogsGoAfterThreeMonths(t *testing.T) {
	f, _ := team(t)
	at(t, time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC))
	log := func(n string) string { return put(t, f, "logs/"+n, "x\n", 0) }
	lost := []string{log("agents/builder-1-2026-12.jsonl"), log("agents/builder-1-2026-12.2.jsonl"), log("agents/builder-1-2026-12.stderr.log")}
	stay := []string{log("agents/builder-1-2027-01.jsonl"), log("agents/builder.events-2026-12.jsonl"), log("agents/builder.events-2026-12.2.jsonl"), log("moves-2026-12.jsonl"), log("agents/mine.jsonl")}
	if got := tidy(t, f); len(got) != 3 {
		t.Fatalf("went: %v", got)
	}
	for _, p := range lost {
		gone(t, p)
	}
	there(t, stay...)
	p, _ := f.TidyPlan()
	found := false
	for _, e := range p.Keep {
		found = found || e.What == "1 raw log in logs/agents" && e.Size == 2
	}
	if !found {
		t.Fatalf("the plan does not say what raw output stays: %+v", p.Keep)
	}
}

// I20: the prompt file of a copy goes when its Pi does not run, and is there
// again when it does.
func TestI20PromptFilesOfStoppedCopiesGo(t *testing.T) {
	f, _ := team(t)
	if err := f.Member("builder").ensure(); err != nil {
		t.Fatal(err)
	}
	runs := filepath.Join(f.Dir(), "run", "builder-1.prompt.md")
	idle, old := put(t, f, "run/analyst-1.prompt.md", "x", 0), put(t, f, "run/builder-9.prompt.md", "x", 0)
	ext := put(t, f, "run/rigroll-tools.ts", "x", 0)
	m := f.Member("analyst")
	m.startMu.Lock() // it is starting: its Pi has yet to read the file
	want(t, tidy(t, f), "run/builder-9.prompt.md")
	m.startMu.Unlock()
	want(t, tidy(t, f), "run/analyst-1.prompt.md")
	gone(t, idle)
	gone(t, old)
	there(t, runs, ext)
	if err := m.ensure(); err != nil {
		t.Fatal(err)
	}
	there(t, idle)
}

// I22: a copy is let go when its stage ends, also when a move by hand ends
// it. (The watchdog that looks for one still held is build L3.)
func TestI22ACopyIsLetGoWhenItsTaskMovesOn(t *testing.T) {
	f, _ := team(t)
	id, _, _ := built(t, f, "Moved")
	f.mu.Lock()
	f.busy["builder-1"] = id
	f.mu.Unlock()
	owned, err := f.owns("")
	if err != nil || len(owned[id].Copies) != 1 {
		t.Fatalf("owns names %v (%v)", owned[id].Copies, err)
	}
	hand(t, f, id, LaneStopped, HandMove{})
	if len(f.BusyWith()) != 0 {
		t.Fatalf("still held: %v", f.BusyWith())
	}
}

// I23: at the next start the shared folder comes off a task's branch, with
// what was left in it committed, so that the branch can go; not while an
// old task that works there is open.
func TestI23TheSharedFolderHoldsNoTasksBranch(t *testing.T) {
	f, dir := team(t)
	work := filepath.Join(dir, ".rig-roll", "work")
	id := newTask(f, "From before")
	f.mu.Lock()
	it := f.items[id]
	it.Branch, it.Work, it.Run.Base = "rig-roll/"+id+"-from-before", "", "main"
	f.shift(it, LaneBuilding, "rig-roll", "")
	it.Run.Step, it.Run.Stage = "work", "build"
	f.saveItem(it)
	f.mu.Unlock()
	if err := worktree.Start(work, "rig-roll/"+id+"-from-before", "main"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	f = heldOpen(t, dir)
	if b, _ := worktree.Current(work); b != "rig-roll/"+id+"-from-before" {
		t.Fatalf("taken from an open task: on %s", b)
	}
	end(t, f, id, EndNothingBuilt)
	os.WriteFile(filepath.Join(work, "left.txt"), []byte("left\n"), 0o644)
	f.Close()
	f = heldOpen(t, dir)
	if b, _ := worktree.Current(work); b != git(t, dir, "rev-parse", "HEAD") {
		t.Fatalf("the shared folder is on %s", b)
	}
	if git(t, dir, "show", "rig-roll/"+id+"-from-before:left.txt") != "left" {
		t.Fatal("what was left there was lost")
	}
	if l := tidyLog(t, f); len(l) != 1 || !strings.HasPrefix(l[0].What, "the shared folder work/") {
		t.Fatalf("the tidy log: %+v", l)
	}
}

// Backups made before an upgrade go after 90 days, never the newest, and
// none while an upgrade is not finished.
func TestBackupsGoAfterNinetyDaysButTheNewestStays(t *testing.T) {
	f, _ := team(t)
	b := func(name string) string { return filepath.Dir(put(t, f, "backups/"+name+"/state.json", "{}", 0)) }
	old, old2 := b("format-1-20261001T000000Z"), b("format-1-20261001T000000Z-2")
	young, newest := b("format-2-20270201T000000Z"), b("format-3-20270202T000000Z")
	mine := b("my-copy")
	mark := put(t, f, "backups/upgrading", "format-1-20261001T000000Z\n", 0)
	at(t, time.Date(2027, 2, 10, 0, 0, 0, 0, time.UTC))
	want(t, tidy(t, f))
	os.Remove(mark)
	want(t, tidy(t, f), "backups/format-1-20261001T000000Z", "backups/format-1-20261001T000000Z-2")
	gone(t, old)
	gone(t, old2)
	there(t, young, newest, mine)
	at(t, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	want(t, tidy(t, f), "backups/format-2-20270201T000000Z")
	there(t, newest)
}

// Copies of the notes, made before a retro's clean-up, go after 90 days too.
// The newest stays however old it is, and a newer backup of an upgrade does
// not count as one, nor the other way round.
func TestNotesCopiesGoAfterNinetyDaysButTheNewestStays(t *testing.T) {
	f, _ := team(t)
	b := func(name string) string { return filepath.Dir(put(t, f, "backups/"+name+"/lead.json", "[]", 0)) }
	old, newest := b("notes-20261001T000000Z-3"), b("notes-20261120T000000Z-4")
	upgrade := b("format-1-20261110T000000Z")
	at(t, time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC))
	want(t, tidy(t, f), "backups/notes-20261001T000000Z-3")
	gone(t, old)
	there(t, newest, upgrade)
	at(t, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	want(t, tidy(t, f))
	there(t, newest, upgrade)
	later := b("format-2-20290101T000000Z")
	want(t, tidy(t, f), "backups/format-1-20261110T000000Z")
	there(t, newest, later)
}

// leavings gives a team one leftover of each kind.
func leavings(t *testing.T, f *Factory) {
	t.Helper()
	merged, _, _ := built(t, f, "Merged")
	end(t, f, merged, EndMerged)
	stopped, _, _ := built(t, f, "Stopped")
	end(t, f, stopped, EndStopped)
	built(t, f, "Open")
	put(t, f, "items/.T-2.json.1.tmp", "{", days(1))
	put(t, f, "conversations/T-80/a.md", "a", 0)
	put(t, f, "sessions/x_test-builder-T-80.jsonl", "a", 0)
	put(t, f, "lead-mail/L-80.json", "[]", 0)
	put(t, f, "uploads/20261020-101010-a.png", "a", days(40))
	put(t, f, "run/builder-8.prompt.md", "a", 0)
	put(t, f, "logs/agents/builder-1-2020-01.jsonl", "a", 0)
	put(t, f, "backups/format-1-20200101T000000Z/a", "a", 0)
	put(t, f, "backups/format-1-20200201T000000Z/a", "a", 0)
	f.mu.Lock()
	f.st.Sessions["test-builder-T-80"] = &SessionState{ID: "test-builder-T-80"}
	f.mu.Unlock()
}

// A sweep cut after any number of removals is finished by the next one, also
// after a restart; and a second sweep in a row removes nothing.
func TestASweepCutHalfwayIsFinishedByTheNext(t *testing.T) {
	f, _ := team(t)
	leavings(t, f)
	p, err := f.TidyPlan()
	if err != nil {
		t.Fatal(err)
	}
	all := len(p.Remove)
	f.Close()
	if all != 12 {
		t.Fatalf("%d leftovers planned: %+v", all, p.Remove)
	}
	for _, n := range []int{1, all / 2, all - 1} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			f, dir := team(t)
			leavings(t, f)
			left := n
			tidyCut = func() bool { left--; return left < 0 }
			defer func() { tidyCut = nil }()
			first := tidy(t, f)
			if len(first) != n {
				t.Fatalf("%d removed before the cut, want %d", len(first), n)
			}
			tidyCut = nil
			f.Close()
			f = heldOpen(t, dir) // the start takes the temporary file itself
			tidy(t, f)
			var went []string
			for _, l := range tidyLog(t, f) {
				went = append(went, l.What)
			}
			var planned []string
			for _, r := range p.Remove {
				planned = append(planned, r.What)
			}
			want(t, went, planned...)
			want(t, tidy(t, f))
			if p, err := f.TidyPlan(); err != nil || len(p.Remove) != 0 || p.Size != 0 || p.Last == "" {
				t.Fatalf("still planned: %+v %v", p, err)
			}
		})
	}
}

// What the plan shows is what the sweep does, and showing it removes nothing.
func TestThePlanChangesNothing(t *testing.T) {
	f, dir := team(t)
	leavings(t, f)
	before := git(t, dir, "for-each-ref") + strings.Join(listing(t, f.Dir()), "\n")
	p, err := f.TidyPlan()
	if err != nil {
		t.Fatal(err)
	}
	if after := git(t, dir, "for-each-ref") + strings.Join(listing(t, f.Dir()), "\n"); after != before {
		t.Fatal("the plan changed something")
	}
	var planned []string
	size := int64(0)
	for _, r := range p.Remove {
		planned = append(planned, r.What)
		size += r.Size
		if r.Why == "" || r.Group == "" {
			t.Fatalf("no reason or group: %+v", r)
		}
	}
	if size != p.Size || size == 0 {
		t.Fatalf("size %d, summed %d", p.Size, size)
	}
	want(t, tidy(t, f), planned...)
}

func listing(t *testing.T, dir string) []string {
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		out = append(out, p)
		return nil
	})
	return out
}

// A folder that cannot be read may hold a task's file: nothing is removed.
func TestNothingGoesWhenSomethingCannotBeRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	f, _ := team(t)
	leavings(t, f)
	put(t, f, "items/damaged/T-80.json", "{", 0)
	aside := filepath.Join(f.Dir(), "items", "damaged")
	os.Chmod(aside, 0)
	defer os.Chmod(aside, 0o755)
	if lines, err := f.TidyNow(); err == nil || len(lines) != 0 || !strings.Contains(err.Error(), "so nothing is removed") {
		t.Fatalf("%v %v", lines, err)
	}
	there(t, filepath.Join(f.Dir(), "conversations", "T-80", "a.md"))
}

// owns names everything a task has.
func TestOwnsNamesEverythingOfATask(t *testing.T) {
	f, dir := team(t)
	id, taskDir, branch := built(t, f, "Whole")
	git(t, dir, "branch", "rig-roll/"+id+"-2-whole", "main")
	put(t, f, "conversations/"+id+"/a.md", "a", 0)
	put(t, f, "sessions/x_test-builder-"+id+".2.jsonl", "a", 0)
	put(t, f, "uploads/20261020-101010-a.png", "a", 0)
	put(t, f, "lead-mail/L-5.json", "[]", 0)
	f.mu.Lock()
	f.items["S-9"] = &Item{ID: "S-9", Kind: "work", Parent: id, Summary: "20261020-101010-a.png"}
	f.st.Sessions["test-builder-"+id] = &SessionState{ID: "x"}
	f.st.Members["builder"].SessionCost = map[string]float64{"test-builder-" + id + ".2": 1}
	f.st.LeadQueue = []*LeadTurn{{ID: "L-5", Task: id, Kind: "note"}}
	f.busy["builder-1"] = id
	f.mu.Unlock()
	all, err := f.owns("")
	if err != nil {
		t.Fatal(err)
	}
	o := all[id]
	got := fmt.Sprintf("%v %s %v %s %v %v %v %v %v %v", o.Items, o.Conversation, o.Uploads, o.Folder, o.Sessions, o.Entries, o.Costs, o.Turns, o.Mail, o.Copies)
	exp := strings.ReplaceAll("[items/S-9.json items/T.json] conversations/T [uploads/20261020-101010-a.png] tasks/T [sessions/x_test-builder-T.2.jsonl] [test-builder-T] [[builder test-builder-T.2]] [L-5] [lead-mail/L-5.json] [builder-1]", "/T", "/"+id)
	exp = strings.ReplaceAll(exp, "-T", "-"+id)
	if filepath.ToSlash(got) != exp {
		t.Fatalf("got  %s\nwant %s", got, exp)
	}
	if len(o.Branches) != 2 || o.Branches[0].Name != "rig-roll/"+id+"-2-whole" || o.Branches[1].Name != branch || !worktree.Inside(taskDir, o.Branches[1].Out) {
		t.Fatalf("branches: %+v", o.Branches)
	}
}

// The sweep comes at start and once a day by itself.
func TestTheSweepComesAtStartAndOnceADay(t *testing.T) {
	f, dir := team(t)
	f.Close()
	lost := filepath.Join(dir, ".rig-roll", "conversations", "T-80")
	os.MkdirAll(lost, 0o755)
	holdEngine = false
	oldEvery := watchEvery
	watchEvery = 20 * time.Millisecond
	defer func() { watchEvery = oldEvery }()
	f = open(t, dir)
	defer f.Close() // before watchEvery is put back
	waitFor(t, "the sweep at start", func() bool { return !exists(lost) })
	os.MkdirAll(lost, 0o755)
	time.Sleep(200 * time.Millisecond)
	there(t, lost)
	f.mu.Lock()
	f.st.Tidy.Last = time.Now().Add(-25 * time.Hour).UTC().Format(time.RFC3339)
	f.mu.Unlock()
	waitFor(t, "the daily sweep", func() bool { return !exists(lost) })
}

// With RIGROLL_TIDY_COPY=<a copy of a project>, this prints what a sweep of
// its team would remove. It opens the copy with nothing running and removes
// nothing itself. Take .git/worktrees and .rig-roll's tasks, work, check and
// hub.lock out of the copy first: git's records there name the originals.
func TestTidyPlanOfACopyOfARealTeam(t *testing.T) {
	dir := os.Getenv("RIGROLL_TIDY_COPY")
	if dir == "" {
		t.Skip("set RIGROLL_TIDY_COPY to a copy of a project")
	}
	if exists(filepath.Join(dir, ".git", "worktrees")) || exists(filepath.Join(dir, ".rig-roll", "tasks")) {
		t.Fatal("the copy still names the worktrees of the original")
	}
	f := heldOpen(t, dir)
	start := time.Now()
	p, err := f.TidyPlan()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("planned in %s; %d to remove, %d bytes", time.Since(start), len(p.Remove), p.Size)
	for _, e := range p.Remove {
		t.Logf("REMOVE %s | %s | %s | %d", e.Group, e.What, e.Why, e.Size)
	}
	for _, e := range p.Keep {
		t.Logf("KEEP %s | %s | %s | %d", e.Group, e.What, e.Why, e.Size)
	}
}
