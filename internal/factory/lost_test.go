package factory

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

const notCommitted = "could not commit the work left in this task's folder"

// workDir is the folder of a task.
func workDir(f *Factory, id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.workOf(f.items[id])
}

// cannotCommit leaves a file uncommitted in a task's folder and locks git's
// index there, so that no commit works until unlock.
func cannotCommit(t *testing.T, work string) (loose string, unlock func()) {
	t.Helper()
	loose = filepath.Join(work, "loose.txt")
	if err := os.WriteFile(loose, []byte("loose\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(strings.TrimSpace(git(t, work, "rev-parse", "--absolute-git-dir")), "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return loose, func() { os.Remove(lock) }
}

// stoppedUncommitted waits for a task to stop for its commit and checks that
// it says so, with git's reason, and that the work is still there.
func stoppedUncommitted(t *testing.T, f *Factory, id, loose string) {
	t.Helper()
	waitFor(t, id+" stopped for its commit", func() bool {
		it := item(t, f, id)
		return it.Lane == LaneStopped && strings.Contains(it.Summary, notCommitted)
	})
	it := item(t, f, id)
	if !hasBlock(it, notCommitted) || !hasBlock(it, "index.lock") {
		t.Fatalf("%s does not say why: %+v", id, it.Blocks)
	}
	if it.Ended == EndNothingBuilt || lastKind(it, "merge") != nil {
		t.Fatalf("%s went on: ended %q, card %+v", id, it.Ended, lastKind(it, "merge"))
	}
	if b, err := os.ReadFile(loose); err != nil || string(b) != "loose\n" {
		t.Fatalf("the loose work: %q, %v", b, err)
	}
}

func TestAFailedCommitStopsTheCheck(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	build := pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: "Make thing", Reply: "Built it.", Until: build.File})
	f := open(t, dir)
	check := "true"
	if err := f.PatchConfig(ConfigPatch{Check: &check}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make thing", "")
	waitFor(t, "the build", func() bool { _, err := os.Stat(build.File + ".reached"); return err == nil })
	loose, unlock := cannotCommit(t, workDir(f, "T-1"))
	build.Open()
	stoppedUncommitted(t, f, "T-1", loose)

	unlock()
	if err := f.Continue("T-1"); err != nil {
		t.Fatal(err)
	}
	cardShown(t, f, "T-1", "merge")

	// A second check, asked for on the open card, says it on the card.
	_, unlock = cannotCommit(t, workDir(f, "T-1"))
	defer unlock()
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the card to say why", func() bool {
		it := item(t, f, "T-1")
		d := pending(it)
		return !it.Checking && d != nil && d.Check != nil && !d.Check.OK && strings.Contains(d.Check.Error, notCommitted) && hasBlock(it, "The check did not run.")
	})
}

func TestAFailedCommitStopsAMergeTogether(t *testing.T) {
	// The task whose turn it is, and one that waits behind it.
	for _, bad := range []string{"T-2", "T-3"} {
		t.Run(bad, func(t *testing.T) {
			f, _ := waitingMerges(t, four[:3], fourFiles())
			loose, unlock := cannotCommit(t, workDir(f, bad))
			defer unlock()
			command, count, _ := countingCheck(t)
			startChecks(t, f, command, false)
			stoppedUncommitted(t, f, bad, loose)
			var others []string
			for _, id := range []string{"T-2", "T-3", "T-4"} {
				if id != bad {
					others = append(others, id)
					cardShown(t, f, id, "merge")
				}
			}
			sharedGroup(t, f, others...)
			if n := runs(count); n != 1 {
				t.Fatalf("the check ran %d times, want once, without %s", n, bad)
			}
		})
	}
}

func TestAFailedCommitStopsAGoalsCollection(t *testing.T) {
	g := pitest.NewGate(t)
	r := startGoal(t, goalsBlueprint, "true", append([]pitest.Rule{reportRule}, parts(2, g.File)...), pc(1), pc(2))
	var loose string
	unlock := func() {}
	func() {
		r.f.checkMu.Lock(true)
		defer r.f.checkMu.Unlock()
		g.Open()
		waitFor(t, "the pieces to wait", func() bool {
			waiting := 0
			for _, p := range pieceTasks(t, r.f, "T-1") {
				if strings.HasPrefix(p.Summary, "Waits to go onto") {
					waiting++
				}
			}
			return waiting == 2 && r.f.checkMu.queued() == 1
		})
		loose, unlock = cannotCommit(t, workDir(r.f, pieceTasks(t, r.f, "T-1")[0].ID))
	}()
	defer unlock()
	bad := pieceTasks(t, r.f, "T-1")[0].ID
	stoppedUncommitted(t, r.f, bad, loose)
	r.onGoal(1)
	if r.has(r.goal().Branch, "p1.txt") {
		t.Fatal("the piece went onto the goal without its work")
	}
}

func TestAFileThatCannotBeWrittenIsTold(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Change the readme")
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	// A folder in the way of each file.
	for _, name := range []string{"brief.md", "00-build.md"} {
		if err := os.MkdirAll(filepath.Join(f.convDir(id), name, "x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.writeBrief(it, "")
	f.keepHandover(it, "build", "builder", "Built it.")
	for _, name := range []string{"brief.md", "00-build.md"} {
		if !hasBlock(it, "could not write "+filepath.Join(f.convDir(id), name)+": ") {
			t.Fatalf("nothing about %s: %+v", name, it.Blocks)
		}
	}
}

func TestACheckFileThatCannotBeWrittenIsTold(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	build := pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: "Make thing", Reply: "Built it.", Until: build.File, Write: &pitest.Write{Path: "new.txt", Text: "n\n"}})
	f := open(t, dir)
	check := "true"
	if err := f.PatchConfig(ConfigPatch{Check: &check}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make thing", "")
	waitFor(t, "the build", func() bool { _, err := os.Stat(build.File + ".reached"); return err == nil })
	path := filepath.Join(f.convDir("T-1"), "check.txt")
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	build.Open()
	cardShown(t, f, "T-1", "merge")
	if it := item(t, f, "T-1"); !hasBlock(it, "could not write "+path+": ") {
		t.Fatalf("nothing about check.txt: %+v", it.Blocks)
	}
}

func TestChangesThatCannotBeReadSayWhy(t *testing.T) {
	f, dir, it, work := branched(t)
	if err := os.WriteFile(filepath.Join(work, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := worktree.CommitAll(work, "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ItemDiff(it.ID); err != nil { // the file list is kept from here
		t.Fatal(err)
	}
	blob := strings.TrimSpace(git(t, work, "rev-parse", "HEAD:new.txt"))
	if err := os.Remove(filepath.Join(dir, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	if files, err := f.ItemDiff(it.ID); err == nil || !strings.Contains(err.Error(), "git diff failed") {
		t.Fatalf("%+v, %v", files, err)
	}
}

func TestADamagedNotesFileIsNotWrittenOver(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	path := filepath.Join(dir, ".rig-roll", "notes", "builder.json")
	damaged := []byte(`[{"id":"N-1","text":"keep me"`)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, damaged, 0o644); err != nil {
		t.Fatal(err)
	}
	pitest.Use(t, pitest.Rule{Match: "Make thing", Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "n\n"}})
	f := open(t, dir)
	// The team opens and the member works.
	f.Say("lead", "Make thing", "")
	cardShown(t, f, "T-1", "merge")

	named := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "builder.json is damaged") {
			t.Fatalf("%s: %v", what, err)
		}
	}
	_, err := f.ReadNotes("builder")
	named("list", err)
	_, err = f.AddNote("builder", "new")
	named("add", err)
	_, err = f.AddNoteWith("builder", "new", "")
	named("add by the member", err)
	named("remove", f.RemoveNote("builder", "N-1"))
	if _, err := f.AddNote("lead", "mine"); err != nil {
		t.Fatal(err)
	}
	named("join into it", f.joinNotes("lead", "builder"))
	named("join from it", f.joinNotes("builder", "lead"))
	if list, _ := f.notesList(); !strings.Contains(list, "builder.json is damaged") {
		t.Fatalf("the retro's list: %s", list)
	}
	f.notesEnded("T-1")
	if b, _ := os.ReadFile(path); !bytes.Equal(b, damaged) {
		t.Fatalf("the file was written over: %s", b)
	}
}

func TestASeatCanBeRemovedOnceItsNotesAreRepaired(t *testing.T) {
	// The removed seat's notes, and those of the seat they join.
	for _, bad := range []string{"builder2", "builder"} {
		t.Run(bad, func(t *testing.T) {
			dir := builder2Team(t)
			pitest.Use(t)
			f := open(t, dir)
			path := filepath.Join(dir, ".rig-roll", "notes", bad+".json")
			good, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, good[:len(good)/2], 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := f.RemoveSeat("owner", "builder2", ""); err == nil || !strings.Contains(err.Error(), bad+".json is damaged") {
				t.Fatalf("removed over damaged notes: %v", err)
			}
			if err := os.WriteFile(path, good, 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := f.RemoveSeat("owner", "builder2", ""); err != nil {
				t.Fatal(err)
			}
		})
	}
}
