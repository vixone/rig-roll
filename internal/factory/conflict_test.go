package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The briefs rig-roll sends for a merge conflict, as the fake Pi matches them.
const (
	fixBrief    = "## Fix the merge conflict"
	reviewBrief = "## Review the conflict resolution"
	both        = "from the owner\nfrom the team\n"
)

// conflictRun runs a task whose Builder writes README.md, and waits for its
// merge card. The owner then commits a change to the same line on main.
// extra gives the rules for the conflict briefs, which come first.
func conflictRun(t *testing.T, blueprint string, workers []string, extra func(work string) []pitest.Rule) (f *Factory, dir, log, ownerHead, oldTip string) {
	t.Helper()
	dir = project(t, blueprint, workers...)
	work := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	rules := append(extra(work),
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: change the readme."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
		pitest.Rule{Match: "Write a short report", Reply: "Changed the readme."},
	)
	log = pitest.Use(t, rules...)
	f = open(t, dir)
	off := false
	check := "grep -q team README.md"
	f.PatchConfig(ConfigPatch{Route: &off, Check: &check})
	f.Say("lead", "Change the readme", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("from the owner\n"), 0o644)
	git(t, dir, "commit", "-q", "-am", "owner")
	oldTip = git(t, dir, "rev-parse", item(t, f, "T-1").Branch)
	return f, dir, log, git(t, dir, "rev-parse", "HEAD"), oldTip
}

// fixes is a Builder that resolves the conflict by keeping both lines.
func fixes(work string) pitest.Rule {
	return pitest.Rule{Match: fixBrief, Reply: "README.md: kept the owner's line and the team's line, one after the other.", Write: &pitest.Write{Path: "README.md", Text: both}}
}

// secondCard answers Yes on the open merge card and waits for the next one.
func secondCard(t *testing.T, f *Factory) *Decision {
	t.Helper()
	first := pending(item(t, f, "T-1"))
	if err := f.Answer(first.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a new merge card", func() bool {
		c := item(t, f, "T-1")
		d := pending(c)
		return d != nil && d.Kind == "merge" && d.ID != first.ID || c.State == "done" || c.Run.Paused == "stopped"
	})
	c := item(t, f, "T-1")
	d := pending(c)
	if d == nil || d.Kind != "merge" {
		t.Fatalf("no new card; the task ended: %q / %q", c.Summary, c.Blocks[len(c.Blocks)-1].Text)
	}
	return d
}

func unchanged(t *testing.T, dir, head string) {
	t.Helper()
	if git(t, dir, "rev-parse", "HEAD") != head || git(t, dir, "status", "--porcelain") != "" {
		t.Fatal("the owner's checkout changed")
	}
}

func count(t *testing.T, log, s string) int {
	t.Helper()
	b, _ := os.ReadFile(log)
	return strings.Count(string(b), s)
}

func TestConflictGoesBackToTheBuilderThenTheReviewer(t *testing.T) {
	f, dir, log, head, oldTip := conflictRun(t, reviewed, []string{"analyst:spec", "builder:implement", "reviewer:review"}, func(work string) []pitest.Rule {
		return []pitest.Rule{fixes(work), {Match: reviewBrief, Reply: "Both lines are kept and the check passes.\nVERDICT: ready"}}
	})
	firstCheck := pending(item(t, f, "T-1")).Check
	d := secondCard(t, f)
	c := item(t, f, "T-1")
	unchanged(t, dir, head)

	if count(t, log, fixBrief) != 1 || count(t, log, reviewBrief) != 1 {
		t.Fatalf("Builder briefs %d, Reviewer briefs %d", count(t, log, fixBrief), count(t, log, reviewBrief))
	}
	saidBack := false
	for _, b := range c.Blocks {
		if b.Who == "rig-roll" && strings.Contains(b.Text, "Sending it back to Builder") && strings.Contains(b.Text, "README.md") && strings.Contains(b.Text, "Nothing was changed in your checkout") {
			saidBack = true
		}
	}
	if !saidBack {
		t.Fatal("the owner was not told the merge went back to the Builder")
	}
	ev := d.Evidence[0]
	if !strings.Contains(ev, "merge conflict with main was resolved in: README.md") || !strings.Contains(ev, "kept the owner's line") {
		t.Fatalf("first evidence line %q", ev)
	}
	for _, e := range d.Evidence {
		if strings.HasPrefix(e, "Warning:") {
			t.Fatalf("unexpected warning %q", e)
		}
	}
	if d.Check == nil || !d.Check.OK || d.Check.Commit == firstCheck.Commit {
		t.Fatalf("the check was not run again: %+v", d.Check)
	}
	// A two-parent merge commit on top of the old tip.
	tip := strings.Fields(git(t, dir, "rev-list", "--parents", "-n", "1", c.Branch))
	if len(tip) != 3 {
		t.Fatalf("the branch tip is not a merge commit: %v", tip)
	}
	git(t, dir, "merge-base", "--is-ancestor", oldTip, c.Branch)
	git(t, dir, "merge-base", "--is-ancestor", head, c.Branch)

	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	if b, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(b) != both {
		t.Fatalf("README.md after the merge: %q", b)
	}
	if !strings.Contains(item(t, f, "T-1").Summary, "Merged") {
		t.Fatalf("summary %q", item(t, f, "T-1").Summary)
	}
}

// An unclear verdict is not an approval either.
func TestReviewerRefusesTheResolution(t *testing.T) {
	const words = "The team's line should come first."
	for _, line := range []string{"VERDICT: changes needed", "VERDICT: ready once T-126 is merged"} {
		t.Run(line, func(t *testing.T) {
			f, dir, log, head, _ := conflictRun(t, reviewed, []string{"analyst:spec", "builder:implement", "reviewer:review"}, func(work string) []pitest.Rule {
				return []pitest.Rule{fixes(work), {Match: reviewBrief, Reply: words + "\n" + line}}
			})
			d := secondCard(t, f)
			unchanged(t, dir, head)
			if n := count(t, log, fixBrief); n != 3 {
				t.Fatalf("the Builder had %d conflict briefs, want 3", n)
			}
			if n := count(t, log, reviewBrief); n != 3 {
				t.Fatalf("the Reviewer had %d conflict briefs, want 3", n)
			}
			b, _ := os.ReadFile(log)
			if !strings.Contains(string(b), words) {
				t.Fatal("the Builder was not given the Reviewer's words")
			}
			warned := false
			for _, e := range d.Evidence {
				if strings.HasPrefix(e, "Warning:") && strings.Contains(e, "did not approve") {
					warned = true
				}
			}
			if !warned {
				t.Fatalf("no warning on the card: %v", d.Evidence)
			}
		})
	}
}

func TestLeftoverMarkersGoBackToTheBuilder(t *testing.T) {
	f, dir, log, head, _ := conflictRun(t, reviewed, []string{"analyst:spec", "builder:implement", "reviewer:review"}, func(work string) []pitest.Rule {
		return []pitest.Rule{
			{Match: fixBrief, Reply: "Done, I think.", Once: true}, // leaves the markers
			fixes(work),
			{Match: reviewBrief, Reply: "VERDICT: ready"},
		}
	})
	d := secondCard(t, f)
	unchanged(t, dir, head)
	if n := count(t, log, fixBrief); n != 2 {
		t.Fatalf("the Builder had %d conflict briefs, want 2", n)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "conflict markers") {
		t.Fatal("the Builder was not told about the markers")
	}
	if !strings.Contains(d.Evidence[0], "was resolved in: README.md") {
		t.Fatalf("evidence %v", d.Evidence)
	}
}

func TestUnresolvedConflictIsUndoneAndWarned(t *testing.T) {
	f, dir, log, head, oldTip := conflictRun(t, reviewed, []string{"analyst:spec", "builder:implement", "reviewer:review"}, func(work string) []pitest.Rule {
		return []pitest.Rule{{Match: fixBrief, Reply: "I could not do it."}}
	})
	d := secondCard(t, f)
	unchanged(t, dir, head)
	c := item(t, f, "T-1")
	if n := count(t, log, fixBrief); n != 3 {
		t.Fatalf("the Builder had %d conflict briefs, want 3", n)
	}
	if count(t, log, reviewBrief) != 0 {
		t.Fatal("the Reviewer was asked about an unresolved conflict")
	}
	if git(t, dir, "rev-parse", c.Branch) != oldTip {
		t.Fatal("the half-done merge was kept on the branch")
	}
	if strings.Contains(d.Evidence[0], "was resolved") || !strings.HasPrefix(d.Evidence[0], "Warning:") {
		t.Fatalf("evidence %v", d.Evidence)
	}
}

func TestConflictWithoutAReviewStage(t *testing.T) {
	f, dir, log, head, _ := conflictRun(t, linear, []string{"analyst:spec", "builder:implement"}, func(work string) []pitest.Rule {
		return []pitest.Rule{fixes(work)}
	})
	d := secondCard(t, f)
	unchanged(t, dir, head)
	if count(t, log, fixBrief) != 1 || count(t, log, reviewBrief) != 0 {
		t.Fatal("wrong briefs")
	}
	if !strings.Contains(d.Evidence[0], "was resolved in: README.md") || d.Check == nil || !d.Check.OK {
		t.Fatalf("card %v %+v", d.Evidence, d.Check)
	}
}

// Two tasks add a test at the same place in one file, as T-14 and C-11 did
// with internal/factory/auto_test.go.
func TestTwoTasksAddATestAtTheSamePlace(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	start := "package x\n\nfunc TestOne(t *testing.T) {}\n"
	os.WriteFile(filepath.Join(dir, "auto_test.go"), []byte(start), 0o644)
	git(t, dir, "add", "auto_test.go") // not the team's folder: the small route is switched in it
	git(t, dir, "commit", "-q", "-m", "tests")
	a := start + "\nfunc TestA(t *testing.T) {}\n"
	b := start + "\nfunc TestB(t *testing.T) {}\n"
	ab := start + "\nfunc TestA(t *testing.T) {}\n\nfunc TestB(t *testing.T) {}\n"
	pitest.Use(t,
		pitest.Rule{Match: fixBrief, Reply: "auto_test.go: kept TestA and TestB, one after the other.", Write: &pitest.Write{Path: "auto_test.go", Text: ab}},
		pitest.Rule{Match: "Add test A", Reply: "Added TestA.", Write: &pitest.Write{Path: "auto_test.go", Text: a}},
		pitest.Rule{Match: "Add test B", Reply: "Added TestB.", Write: &pitest.Write{Path: "auto_test.go", Text: b}},
	)
	f := open(t, dir)
	off := false
	f.PatchConfig(ConfigPatch{Route: &off})
	f.Say("lead", "Add test A", "")
	waitFor(t, "card A", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	f.Say("lead", "Add test B", "")
	// One merge card at a time: B waits for A's.
	waitFor(t, "B waits for A", func() bool { return item(t, f, "T-2").Summary == "Waiting for the merge of T-1 first." })
	f.Answer(pending(item(t, f, "T-1")).ID, "yes", "")
	waitFor(t, "A merged", func() bool { return item(t, f, "T-1").State == "done" })
	head := git(t, dir, "rev-parse", "HEAD")
	// rig-roll finds the clash itself before B's merge card (T-71): the
	// Builder resolves it first, and the only card says so.
	waitFor(t, "card B", func() bool { d := pending(item(t, f, "T-2")); return d != nil && d.Kind == "merge" })
	d := pending(item(t, f, "T-2"))
	unchanged(t, dir, head)
	if c := mergeCards(item(t, f, "T-2")); c != 1 {
		t.Fatalf("%d merge cards for B", c)
	}
	if !strings.Contains(lastClash(item(t, f, "T-2")), "Sending it back to Builder to resolve before the merge card") {
		t.Fatalf("no clash line: %+v", item(t, f, "T-2").Blocks)
	}
	if !strings.Contains(d.Evidence[0], "was resolved in: auto_test.go") {
		t.Fatalf("evidence %v", d.Evidence)
	}
	f.Answer(d.ID, "yes", "")
	waitFor(t, "B merged", func() bool { return item(t, f, "T-2").State == "done" })
	if got, _ := os.ReadFile(filepath.Join(dir, "auto_test.go")); string(got) != ab {
		t.Fatalf("auto_test.go = %q", got)
	}
}

// A merge refused for another reason than a conflict stays in Merging with
// a card (T-130); no fix brief goes out, and Yes merges once the checkout
// is clean again.
func TestADirtyCheckoutStillRefuses(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Change the readme", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("not committed\n"), 0o644)
	f.Answer(pending(item(t, f, "T-1")).ID, "yes", "")
	waitFor(t, "failed card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Failed })
	c := item(t, f, "T-1")
	if c.State == "done" || c.Lane != LaneMerging || count(t, log, fixBrief) != 0 {
		t.Fatalf("state %q lane %q", c.State, c.Lane)
	}
	if !strings.Contains(pending(c).Evidence[0], "uncommitted changes in your checkout are in the way") {
		t.Fatalf("card %v", pending(c).Evidence)
	}
	git(t, dir, "checkout", "README.md")
	f.Answer(pending(c).ID, "yes", "")
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
	if c := item(t, f, "T-1"); c.Ended != EndMerged {
		t.Fatalf("ended %q: %s", c.Ended, c.Summary)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(got) != "from the team\n" {
		t.Fatalf("README.md = %q", got)
	}
}

func mergeCards(it *Item) int {
	n := 0
	for _, d := range it.Decisions {
		if d.Kind == "merge" {
			n++
		}
	}
	return n
}

func lastClash(it *Item) string {
	for i := len(it.Blocks) - 1; i >= 0; i-- {
		if strings.HasPrefix(it.Blocks[i].Text, "Clash with work merged meanwhile") {
			return it.Blocks[i].Text
		}
	}
	return ""
}
