package factory

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/platform"
)

// T-293: a check that fails is run once more before its result counts.

// flakyCheck is a check that fails its first run, naming test as failed
// (no test when empty), and passes after it. count gets a line a run.
func flakyCheck(t *testing.T, test string) (command, count string) {
	t.Helper()
	count = filepath.Join(t.TempDir(), "count")
	said := "no luck"
	if test != "" {
		said = "--- FAIL: " + test + " (0.00s)\n    --- FAIL: " + test + "/sub (0.00s)"
	}
	command = "echo run >> '" + count + "'; if [ $(grep -c run '" + count + "') = 1 ]; then echo '" + said + "'; echo first output; exit 1; fi; echo second output"
	return
}

func TestAFailedCheckIsRunAgainAndTheLeadToldOnce(t *testing.T) {
	command, count := flakyCheck(t, "TestLucky")
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "Add another", Reply: "Built it.", Write: &pitest.Write{Path: "other.txt", Text: "other\n"}},
		pitest.Rule{Match: "Add a file", Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	passed := func(id string) *CheckResult {
		t.Helper()
		var c *CheckResult
		waitFor(t, id+"'s merge card", func() bool {
			d := pending(item(t, f, id))
			if d == nil || d.Kind != "merge" || d.Check == nil {
				return false
			}
			c = d.Check
			return true
		})
		if !c.OK || !strings.Contains(c.Output, "second output") || strings.Contains(c.Output, "first output") {
			t.Fatalf("%s's check %+v", id, c)
		}
		if !strings.Contains(c.Note, "Failed the first time: TestLucky.") || !hasBlock(item(t, f, id), c.Note) {
			t.Fatalf("%s's note %q", id, c.Note)
		}
		file := filepath.Join(f.convDir(id), "check-first-"+short(c.Commit)+".txt")
		b, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(b), "first output") || !strings.HasSuffix(c.Note, file) {
			t.Fatalf("%s's first run: %v %q", id, err, b)
		}
		return c
	}
	told := func() int { return len(sentAs(log, "prompt", "these tests failed in rig-roll's check")) }

	f.Say("lead", "Add a file", "")
	passed("T-1")
	if n := runs(count); n != 2 {
		t.Fatalf("%d runs, want 2", n)
	}
	waitFor(t, "the Lead told", func() bool { return told() == 1 })

	// T-1 merges, so that the next task's card is not held behind it.
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "T-1 merged", merged(t, f, "T-1"))
	os.Remove(count)
	f.Say("lead", "Add another", "")
	passed("T-2")
	f.Close()
	f = open(t, dir)
	os.Remove(count)
	if _, err := f.Recheck("T-2"); err != nil {
		t.Fatal(err)
	}
	passed("T-2")
	waitFor(t, "the Lead's queue to empty", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.st.LeadQueue) == 0
	})
	if told() != 1 {
		t.Fatalf("the Lead was told %d times", told())
	}
}

func TestACheckThatFailsTwiceStaysFailed(t *testing.T) {
	count := filepath.Join(t.TempDir(), "count")
	f, _ := checked(t, "echo run >> '"+count+"'; echo '--- FAIL: TestBroken (0.00s)'; echo output of run $(grep -c run '"+count+"'); exit 1")
	c := pending(item(t, f, "T-1")).Check
	if c.OK || c.Code != 1 || !strings.Contains(c.Output, "output of run 2") || strings.Contains(c.Output, "output of run 1") || c.Note != "" || runs(count) != 2 {
		t.Fatalf("%d runs, check %+v", runs(count), c)
	}
	if m, _ := filepath.Glob(filepath.Join(f.convDir("T-1"), "check-first-*")); len(m) != 0 {
		t.Fatal("a first run was kept")
	}
}

func TestAPassedSecondRunWithNoTestNamed(t *testing.T) {
	command, _ := flakyCheck(t, "")
	f, _ := checked(t, command)
	c := pending(item(t, f, "T-1")).Check
	if !c.OK || !strings.Contains(c.Note, "names no test") {
		t.Fatalf("%+v", c)
	}
}

func TestACheckThatRanOverItsTimeIsNotRunAgain(t *testing.T) {
	was := CheckTimeout
	CheckTimeout = 500 * time.Millisecond
	t.Cleanup(func() { CheckTimeout = was })
	count := filepath.Join(t.TempDir(), "count")
	f, _ := checked(t, "echo run >> '"+count+"'; sleep 30")
	c := pending(item(t, f, "T-1")).Check
	if c.OK || !strings.Contains(c.Error, "longer than") || runs(count) != 1 {
		t.Fatalf("%d runs, check %+v", runs(count), c)
	}
}

func TestACheckThatCouldNotStartIsNotWorthASecondRun(t *testing.T) {
	r := runCommand(context.Background(), filepath.Join(t.TempDir(), "gone"), "true")
	if r.ok || r.exited || !strings.Contains(r.err, "could not be started") {
		t.Fatalf("%+v", r)
	}
}

// The names come from the whole output, not only from the end that is kept.
func TestTheFailedTestsAreReadFromTheWholeOutput(t *testing.T) {
	var l failLog
	l.Write([]byte("--- FAIL: TestEar"))
	l.Write([]byte("ly (1s)\n"))
	l.Write([]byte(strings.Repeat("x\n", checkKeep*2)))
	l.Write([]byte("    --- FAIL: FuzzLate/seed#0 (0s)\n--- FAIL: TestEarly/sub (0s)"))
	l.scan()
	if got := strings.Join(l.failed, " "); got != "TestEarly FuzzLate" {
		t.Fatalf("failed %q", got)
	}
}

func TestASharedCheckThatPassesTheSecondTimeDoesNotSplit(t *testing.T) {
	f, _ := waitingMerges(t, []string{"alpha", "beta"}, fourFiles())
	command, count := flakyCheck(t, "TestLucky")
	startChecks(t, f, command, true)
	waitFor(t, "both merged", merged(t, f, "T-2", "T-3"))
	for _, id := range sharedGroup(t, f, "T-2", "T-3") {
		it := item(t, f, id)
		if c := lastKind(it, "merge").Check; !strings.Contains(c.Note, "TestLucky") || hasBlock(it, "The shared check of ") {
			t.Fatalf("%s: %+v %+v", id, c, it.Blocks)
		}
		if _, err := os.Stat(filepath.Join(f.convDir(id), "check-first-"+short(it.Check.Commit)+".txt")); err != nil {
			t.Fatal(err)
		}
	}
	if n := runs(count); n != 2 {
		t.Fatalf("%d runs, want 2", n)
	}
}

const mineTest = "package x\n\nimport \"testing\"\n\nfunc TestMine(t *testing.T) {}\n"

// A test one of the shared check's branches adds counts: that task keeps the
// failed result, so it is not checked again where the test may pass by luck.
// The others are checked on their own.
func TestASharedCheckWithATestOfItsOwnFails(t *testing.T) {
	files := fourFiles()
	files["beta"] = [2]string{"beta_test.go", mineTest}
	f, _ := waitingMerges(t, []string{"alpha", "beta"}, files)
	command, count := flakyCheck(t, "TestMine")
	startChecks(t, f, command, true)
	waitFor(t, "T-2 merged", merged(t, f, "T-2"))
	waitFor(t, "T-3's merge card", func() bool { d := pending(item(t, f, "T-3")); return d != nil && d.Kind == "merge" })
	it := item(t, f, "T-3")
	c := pending(it).Check
	if c == nil || c.OK || !slices.Equal(c.Own, []string{"TestMine"}) || !strings.Contains(c.Output, "this branch (T-3) adds or changes it") {
		t.Fatalf("%+v", c)
	}
	if !hasBlock(it, "this branch (T-3) adds or changes it") {
		t.Fatalf("%+v", it.Blocks)
	}
	if other := item(t, f, "T-2"); !hasBlock(other, "failed (exit 1). Each is checked on its own now") {
		t.Fatalf("%+v", other.Blocks)
	}
	if n := runs(count); n != 3 {
		t.Fatalf("%d runs, want 3 (the shared one twice, then T-2 alone)", n)
	}
}

// The same for a goal's pieces: the piece whose test it is goes back to its
// worker with the reason, and the other is checked on its own.
func TestASharedPieceCheckWithATestOfItsOwnFails(t *testing.T) {
	g := pitest.NewGate(t)
	command, count := flakyCheck(t, "TestMine")
	mine := pitest.Rule{Match: "Add p2 part", Reply: "Built it.", Until: g.File, Write: &pitest.Write{Path: "p2_test.go", Text: mineTest}}
	r := startGoal(t, goalsBlueprint, command, append([]pitest.Rule{reportRule, mine}, parts(2, g.File)...), pc(1), pc(2))
	together(t, r, g, 2)
	r.onGoal(2)
	for _, p := range pieceTasks(t, r.f, "T-1") {
		if own := hasBlock(p, "this branch ("+p.ID+") adds or changes it"); own != strings.Contains(p.Title, "p2") {
			t.Fatalf("%s %q: %+v", p.ID, p.Title, p.Blocks)
		}
	}
	told := sentAs(r.log, "prompt", "check failed with your work merged")
	if len(told) != 1 || !strings.Contains(told[0], "adds or changes it") {
		t.Fatal("the piece's worker was not told why")
	}
	if n := runs(count); n < 4 {
		t.Fatalf("%d runs, want the shared one twice, then one each", n)
	}
}

// The failed result stays when rig-roll merges the base in before the task's
// turn: a new check may pass by luck.
func TestAnOwnFailureStandsThroughABaseMerge(t *testing.T) {
	// Both branches add the same test file, so each keeps the failed result,
	// and merging the first into the second is clean.
	files := fourFiles()
	files["alpha"], files["beta"] = [2]string{"mine_test.go", mineTest}, [2]string{"mine_test.go", mineTest}
	f, _ := waitingMerges(t, []string{"alpha", "beta"}, files)
	command, count := flakyCheck(t, "TestMine")
	startChecks(t, f, command, true)
	card := func(id string) *Decision {
		waitFor(t, id+"'s merge card", func() bool { d := pending(item(t, f, id)); return d != nil && d.Kind == "merge" })
		return pending(item(t, f, id))
	}
	if err := f.AnswerWith(card("T-2").ID, "yes", "", true); err != nil {
		t.Fatal(err)
	}
	c := card("T-3").Check
	if it := item(t, f, "T-3"); !hasBlock(it, "rig-roll merged work into the task's branch") {
		t.Fatalf("the base was not merged in: %+v", it.Blocks)
	}
	if c == nil || c.OK || c.Stands == "" || runs(count) != 2 {
		t.Fatalf("%+v, %d runs", c, runs(count))
	}
}

// A conflict resolved in the merge commit is checked, also with no review.
func TestAResolvedConflictIsCheckedDespiteAnOwnFailure(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	git(t, dir, "checkout", "-q", "-b", "work")
	log := pitest.Use(t,
		pitest.Rule{Match: "Fix the merge conflict", Reply: "Resolved.", Write: &pitest.Write{Path: "mine_test.go", Text: mineTest + "// both\n"}},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "mine_test.go", Text: mineTest}},
	)
	f := open(t, dir)
	command, count := flakyCheck(t, "TestMine")
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	d := cardShown(t, f, "T-1", "merge")
	if d.Check == nil || d.Check.OK {
		t.Fatalf("%+v", d.Check)
	}
	os.WriteFile(filepath.Join(dir, "mine_test.go"), []byte("package x\n"), 0o644)
	git(t, dir, "add", "mine_test.go")
	git(t, dir, "commit", "-q", "-m", "the same file")
	if err := f.Answer(d.ID, "other", "Fix it."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a new card", func() bool { n := pending(item(t, f, "T-1")); return n != nil && n.Kind == "merge" && n.ID != d.ID })
	if c := pending(item(t, f, "T-1")).Check; c == nil || !c.OK || runs(count) != 3 {
		t.Fatalf("%+v, %d runs", c, runs(count))
	}
	if promptsWith(t, log, "Fix the merge conflict") == 0 {
		t.Fatal("there was no conflict")
	}
}

func TestATestTheTaskAddsCountsAsFailed(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "mine_test.go", Text: mineTest}},
		pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready"},
	)
	f := open(t, dir)
	command, _ := flakyCheck(t, "TestMine")
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	d := cardShown(t, f, "T-1", "merge")
	c := d.Check
	if c.OK || c.Code != 1 || !slices.Equal(c.Own, []string{"TestMine"}) || !strings.Contains(c.Output, "first output") ||
		!strings.Contains(c.Output, "TestMine failed the first time, and this branch adds or changes it") {
		t.Fatalf("%+v", c)
	}
	if promptsWith(t, log, `Stage "review"`, "FAILED with exit code 1", "this branch adds or changes it") == 0 {
		t.Fatal("the Reviewer's brief does not say why")
	}
	if len(sentAs(log, "prompt", "these tests failed in rig-roll's check")) != 0 {
		t.Fatal("the Lead was told of the task's own test")
	}
	if err := f.Answer(d.ID, "other", "Fix it."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the Builder told why", func() bool {
		return promptsWith(t, log, `Stage "build"`, "check failed on this task", "TestMine", "this branch adds or changes it") == 1
	})
}

// A test the branch does not touch passes, also in a file the branch changed.
func TestAnUntouchedTestInAChangedFilePasses(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	old := "package x\n\nimport \"testing\"\n\nfunc TestLucky(t *testing.T) {}\n"
	os.WriteFile(filepath.Join(dir, "old_test.go"), []byte(old), 0o644)
	git(t, dir, "add", "old_test.go")
	git(t, dir, "commit", "-q", "-m", "a test")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "old_test.go", Text: old + "\nfunc TestOther(t *testing.T) {}\n"}})
	f := open(t, dir)
	command, _ := flakyCheck(t, "TestLucky")
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Add a test", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if c := pending(item(t, f, "T-1")).Check; !c.OK || len(c.Own) != 0 {
		t.Fatalf("%+v", c)
	}
}

func TestWhichTestsAreTheBranchsOwn(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	write := func(name, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
	}
	commit := func(msg string) { git(t, dir, "add", "-A", "--", "p"); git(t, dir, "commit", "-q", "-m", msg) }
	write("p/a_test.go", "package p\nfunc TestMoved(t *T) {}\nfunc TestEdited(t *T) { one() }\nfunc TestSame(t *T) {}\n")
	commit("base")
	git(t, dir, "checkout", "-q", "-b", "topic")
	write("p/a_test.go", "package p\n// A new comment.\nfunc TestEdited(t *T) { two() }\nfunc TestSame(t *T) {}\nfunc helper() {}\n")
	write("p/b_test.go", "package p\nfunc TestMoved(t *T) {}\nfunc TestNew(t *T) {}\n")
	commit("topic")
	f := &Factory{Project: dir}
	got, err := f.ownTests("topic~1", "topic", []string{"TestMoved", "TestEdited", "TestSame", "TestNew", "TestElsewhere"})
	if err != nil || !slices.Equal(got, []string{"TestEdited", "TestNew"}) {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := f.ownTests("no-such-branch", "topic", []string{"TestNew"}); err == nil {
		t.Fatal("no error for a base that is not there")
	}
}

func TestAGoalsPiecesPassTheSecondTimeTogether(t *testing.T) {
	g := pitest.NewGate(t)
	command, count := flakyCheck(t, "TestLucky")
	r := startGoal(t, goalsBlueprint, command, append([]pitest.Rule{reportRule}, parts(2, g.File)...), pc(1), pc(2))
	together(t, r, g, 2)
	r.onGoal(2)
	for _, p := range pieceTasks(t, r.f, "T-1") {
		if p.Check == nil || !p.Check.OK || !strings.Contains(p.Check.Note, "TestLucky") || hasBlock(p, "The shared check of ") {
			t.Fatalf("%s: %+v %+v", p.ID, p.Check, p.Blocks)
		}
	}
	if runs(count) < 2 {
		t.Fatalf("%d runs", runs(count))
	}
}

// secondRunHangs is a check whose first run fails and whose second waits for
// gate, with a sleeper whose process id is in pid. The third fails again and
// the later ones pass.
func secondRunHangs(t *testing.T) (command, count, gate, pid string) {
	marks := t.TempDir()
	count, gate, pid = filepath.Join(marks, "count"), filepath.Join(marks, "gate"), filepath.Join(marks, "pid")
	command = "echo run >> '" + count + "'; n=$(grep -c run '" + count + "'); " +
		"if [ $n = 1 ] || [ $n = 3 ]; then echo '--- FAIL: TestLucky (0.00s)'; exit 1; fi; " +
		"if [ $n = 2 ]; then sleep 60 & echo $! > '" + pid + "'; while [ ! -f '" + gate + "' ]; do sleep 0.05; done; kill $!; fi; echo done"
	return
}

func TestARestartStopOrMoveDuringTheSecondRun(t *testing.T) {
	for _, how := range []string{"restart", "stop", "move"} {
		t.Run(how, func(t *testing.T) {
			dir := project(t, buildReview, "builder:implement", "reviewer:review")
			pitest.Use(t,
				pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
				pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready"},
			)
			f := open(t, dir)
			command, count, gate, pidFile := secondRunHangs(t)
			if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
				t.Fatal(err)
			}
			f.Say("lead", "Make alpha", "")
			var sleeper int
			waitFor(t, "the second run", func() bool {
				b, _ := os.ReadFile(pidFile)
				sleeper, _ = strconv.Atoi(strings.TrimSpace(string(b)))
				return sleeper > 0
			})
			waitFor(t, "the held verdict", func() bool { return item(t, f, "T-1").Summary == verdictHeld })
			nothingKept := func() {
				t.Helper()
				waitFor(t, "the check's processes to end", func() bool { return !platform.Alive(sleeper) })
				if c := item(t, f, "T-1").Check; c != nil {
					t.Fatalf("a result was kept: %+v", c)
				}
				if m, _ := filepath.Glob(filepath.Join(f.convDir("T-1"), "check*")); len(m) != 0 {
					t.Fatalf("files were written: %v", m)
				}
			}
			idle := func() bool {
				f.mu.Lock()
				defer f.mu.Unlock()
				return !f.isActive("T-1") && f.checkJobs.Load() == 0
			}
			switch how {
			case "restart":
				f.Close()
				waitFor(t, "the check's processes to end", func() bool { return !platform.Alive(sleeper) })
				f = open(t, dir)
				d := cardShown(t, f, "T-1", "merge")
				// The check began again with a first run, so it has a second.
				if !d.Check.OK || !strings.Contains(d.Check.Note, "TestLucky") || runs(count) != 4 {
					t.Fatalf("%d runs, check %+v", runs(count), d.Check)
				}
			case "move":
				if _, err := f.MoveLaneByOwner("T-1", LaneStopped, HandMove{Seen: item(t, f, "T-1").Lane}); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "the run to let go", idle)
				nothingKept()
			case "stop":
				// A stop leaves the check running, as during the first run.
				if err := f.stopTask("T-1", "you", ""); err != nil {
					t.Fatal(err)
				}
				if !platform.Alive(sleeper) {
					t.Fatal("the stop ended the check")
				}
				os.WriteFile(gate, nil, 0o600)
				waitFor(t, "the run to let go", idle)
				it := item(t, f, "T-1")
				if it.Lane != LaneStopped || pending(it) != nil || it.Check == nil || !it.Check.OK || runs(count) != 2 {
					t.Fatalf("%s, card %v, check %+v", it.Lane, pending(it), it.Check)
				}
			}
		})
	}
}

// A check that passes the second time while the Reviewer is in a tool call
// tells it so, and its verdict stays the hand-over. With no tool call running
// nothing is sent, so the verdict cannot be replaced.
func TestTheReviewerIsToldInAToolCallOnly(t *testing.T) {
	for _, tool := range []bool{true, false} {
		t.Run(map[bool]string{true: "in a tool call", false: "writing"}[tool], func(t *testing.T) {
			turn := pitest.NewGate(t)
			pending := pitest.Rule{Reply: "Looks right.\nVERDICT: ready", Until: turn.File}
			if tool {
				pending.Until = ""
				pending.Tools = []map[string]any{{"name": "bash", "args": map[string]any{}, "until": turn.File}}
			}
			dir := project(t, buildReview, "builder:implement", "reviewer:review")
			pending.Match = notDone
			log := pitest.Use(t,
				pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
				pitest.Rule{Match: checkNoteMark, Reply: "Noted.\nVERDICT: ready"},
				pending,
			)
			f := open(t, dir)
			gate, wait := codeCheck(t)
			flaky, _ := flakyCheck(t, "TestLucky")
			command := "(" + wait + "); " + flaky
			if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
				t.Fatal(err)
			}
			f.Say("lead", "Make alpha", "")
			waitFor(t, "the brief", func() bool { return promptsWith(t, log, `Stage "review"`, notDone) == 1 })
			openCheck(t, gate, "0")
			waitFor(t, "the result", func() bool { c := item(t, f, "T-1").Check; return c != nil && c.Note != "" })
			steered := func() bool { return len(sentAs(log, "steer", checkNoteMark)) > 0 }
			if tool {
				waitFor(t, "the note", steered)
			} else {
				time.Sleep(300 * time.Millisecond)
			}
			turn.Open()
			cardShown(t, f, "T-1", "merge")
			it := item(t, f, "T-1")
			if steered() != tool || briefs(t, log, "review") != 1 || verdict(it.Run.Handover) != "ready" || strings.Contains(it.Run.Handover, lateLine) {
				t.Fatalf("steered %v, hand-over %q", steered(), it.Run.Handover)
			}
		})
	}
}
