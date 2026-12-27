package factory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A check that only the test time limit fails does not count as failed
// (T-403).

// slowLine is the guard's line for a test over the limit.
func slowLine(test string) string {
	return test + " took 31.2s: no test may take longer than 25s (RIGROLL_TEST_CAP)"
}

// slowCheck is a check whose first run fails on the time limit of test and
// whose second writes it to the file rig-roll names, as the guard does, and
// then does after. count gets a line a run.
func slowCheck(t *testing.T, test, after string) (command, count string) {
	t.Helper()
	count = filepath.Join(t.TempDir(), "count")
	command = "echo run >> '" + count + "'; if [ $(grep -c run '" + count + "') = 1 ]; then echo '" + slowLine(test) + "'; echo first output; exit 1; fi; " +
		"echo '- " + slowLine(test) + "' >> \"${RIGROLL_TEST_OVER:-/dev/null}\"; echo second output; " + after
	return
}

func TestATimeLimitAloneFailsNoCheckAndTheLeadIsToldOnce(t *testing.T) {
	command, count := slowCheck(t, "TestSlow", "true")
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "Add a file", Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Add a file", "")
	passed := func() {
		t.Helper()
		var c *CheckResult
		waitFor(t, "the merge card", func() bool {
			d := pending(item(t, f, "T-1"))
			if d == nil || d.Kind != "merge" || d.Check == nil {
				return false
			}
			c = d.Check
			return true
		})
		if !c.OK || c.Code != 0 || len(c.Own) != 0 || !strings.Contains(c.Note, "the time limit was the only thing wrong") ||
			!strings.Contains(c.Note, "TestSlow (31.2s)") || strings.Contains(c.Note, "names no test") || !hasBlock(item(t, f, "T-1"), c.Note) {
			t.Fatalf("%+v", c)
		}
	}
	told := func() int { return len(sentAs(log, "prompt", "took longer than the time limit")) }
	passed()
	waitFor(t, "the Lead told", func() bool { return told() == 1 })
	os.Remove(count)
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second check", func() bool { return runs(count) == 2 })
	passed()
	waitFor(t, "the Lead's queue to empty", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.st.LeadQueue) == 0
	})
	if told() != 1 {
		t.Fatalf("the Lead was told %d times", told())
	}
}

func TestAnyOtherFailureBesideASlowTestStillFails(t *testing.T) {
	was := checkTimeout
	checkTimeout = 2 * time.Second
	t.Cleanup(func() { checkTimeout = was })
	for name, after := range map[string]string{
		"go vet":           "echo 'vet: unreachable code'; exit 1",
		"a failed test":    "echo '--- FAIL: TestBroken (0.00s)'; exit 1",
		"a build":          "echo 'FAIL x [build failed]'; exit 1",
		"a panic":          "echo 'panic: boom'; exit 2",
		"the check's time": "sleep 30",
	} {
		t.Run(name, func(t *testing.T) {
			command, count := slowCheck(t, "TestSlow", after)
			f, _ := checked(t, command)
			if c := pending(item(t, f, "T-1")).Check; c.OK || c.Note != "" || runs(count) != 2 {
				t.Fatalf("%d runs, %+v", runs(count), c)
			}
		})
	}
	// A project without the guard writes no file, and nothing changes.
	t.Run("no guard", func(t *testing.T) {
		f, _ := checked(t, "echo '"+slowLine("TestSlow")+"'; exit 1")
		if c := pending(item(t, f, "T-1")).Check; c.OK || c.Code != 1 || c.Note != "" {
			t.Fatalf("%+v", c)
		}
	})
}

func TestASlowTestTheTaskAddsCountsAsFailed(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "mine_test.go", Text: mineTest}},
		pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready"},
	)
	f := open(t, dir)
	command, _ := slowCheck(t, "TestMine", "true")
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	d := cardShown(t, f, "T-1", "merge")
	c := d.Check
	if c.OK || c.Code != 1 || !slices.Equal(c.Own, []string{"TestMine"}) || !strings.Contains(c.Output, "second output") ||
		!strings.Contains(c.Note, "on time only") || !strings.Contains(c.Note, "TestMine (31.2s)") || !strings.Contains(c.Note, "this branch adds or changes it") {
		t.Fatalf("%+v", c)
	}
	if len(sentAs(log, "prompt", "took longer than the time limit in")) != 0 {
		t.Fatal("the Lead was told of the task's own test")
	}
	if err := f.Answer(d.ID, "other", "Fix it."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the Builder told why", func() bool {
		return promptsWith(t, log, `Stage "build"`, "check failed on this task", "on time only", "TestMine (31.2s)") == 1
	})
}

func TestASharedCheckWithASlowTestOfItsOwnFails(t *testing.T) {
	files := fourFiles()
	files["beta"] = [2]string{"beta_test.go", mineTest}
	f, _ := waitingMerges(t, []string{"alpha", "beta"}, files)
	command, count := slowCheck(t, "TestMine", "true")
	startChecks(t, f, command, true)
	waitFor(t, "T-2 merged", merged(t, f, "T-2"))
	waitFor(t, "T-3's merge card", func() bool { d := pending(item(t, f, "T-3")); return d != nil && d.Kind == "merge" })
	it := item(t, f, "T-3")
	c := pending(it).Check
	if c == nil || c.OK || !slices.Equal(c.Own, []string{"TestMine"}) || !strings.Contains(c.Note, "on time only") ||
		!strings.Contains(c.Note, "TestMine (31.2s)") || !strings.Contains(c.Note, "this branch (T-3) adds or changes it") ||
		strings.Contains(c.Note, "failed the first time") || !strings.Contains(c.Output, c.Note) {
		t.Fatalf("%+v", c)
	}
	if n := runs(count); n != 3 {
		t.Fatalf("%d runs, want 3 (the shared one twice, then T-2 alone)", n)
	}
}
