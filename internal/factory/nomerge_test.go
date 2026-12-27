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

// The tests of the mark "not for merging" (T-385).

const reportAsked = "The run of this task is finished"

func askedWith(log, part string) int {
	b, _ := os.ReadFile(log)
	n := 0
	for line := range strings.SplitSeq(string(b), "\n") {
		if strings.Contains(line, `"type":"prompt"`) && strings.Contains(line, part) {
			n++
		}
	}
	return n
}

func mark(t *testing.T, f *Factory, id string, on bool) {
	t.Helper()
	if _, err := f.Mark("you", id, on); err != nil {
		t.Fatal(err)
	}
}

// Auto mode merges nothing of a marked task: the Lead writes the report, the
// task is Done with its branch named, and a task that needs it starts.
func TestAMarkedTaskIsNotMergedInAutoMode(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	git(t, dir, "checkout", "-q", "-b", "work") // auto mode never merges into main
	build := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: reportAsked, Reply: "There is a study to read."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Wrote it.", Write: &pitest.Write{Path: "study.md", Text: "study\n"}, Until: build.File},
	)
	f := open(t, dir)
	check := "true"
	f.PatchConfig(ConfigPatch{Check: &check})
	setAuto(t, f, true)
	head := git(t, dir, "rev-parse", "HEAD")
	f.Say("lead", "Study it", "")
	waitFor(t, "the build turn", build.Reached)
	mark(t, f, "T-1", true)
	if out, err := f.CreateTaskIn("lead", "Act on it", "Do it.", "", "", "T-1"); err != nil || !strings.Contains(out, "needs T-1 done first") {
		t.Fatalf("%q %v", out, err)
	}
	build.Open()
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	c := item(t, f, "T-1")
	said := "Not merged: its work is on the branch " + c.Branch + "."
	if c.Ended != EndKept || c.Lane != LaneDone || c.Summary != said || !hasBlock(c, said) || c.Report != "There is a study to read." {
		t.Fatalf("ended %q lane %q: %q, report %q", c.Ended, c.Lane, c.Summary, c.Report)
	}
	if d := lastKind(c, "merge"); d != nil {
		t.Fatalf("a merge card: %+v", d)
	}
	if git(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal("the checkout moved")
	}
	if n, _, err := worktree.Ahead(dir, c.Branch, head); err != nil || n == 0 {
		t.Fatalf("the branch holds %d commits: %v", n, err)
	}
	if askedWith(log, "there is no merge card") == 0 {
		t.Fatal("the report turn is not told there is no merge")
	}
	waitFor(t, "the waiting task started", func() bool { return askedWith(log, "T-1 is not for merging: its work is on the branch "+c.Branch) > 0 })
	if _, err := f.Mark("you", "T-1", false); err == nil || !strings.Contains(err.Error(), "T-1 has ended") {
		t.Fatalf("after the end: %v", err)
	}
	if _, err := f.Mark("you", "T-1", true); err != nil {
		t.Fatalf("no change is no error: %v", err)
	}
}

// The mark closes an open merge card; taken off again, the card comes back.
func TestTheMarkClosesAMergeCardAndComesOff(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	report := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: reportAsked, Reply: "Done.", Until: report.File},
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Change the readme", "")
	waitFor(t, "the report turn", report.Reached)
	report.Next()
	card := func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" }
	waitFor(t, "merge card", card)
	head := git(t, dir, "rev-parse", "HEAD")
	first := pending(item(t, f, "T-1")).ID
	mark(t, f, "T-1", true)
	if d := lastKind(item(t, f, "T-1"), "merge"); !d.Used || !d.Withdrawn || d.By != "rig-roll" {
		t.Fatalf("the card: %+v", d)
	}
	if f.Answer(first, "yes", "") == nil {
		t.Fatal("the withdrawn card took a Yes")
	}
	waitFor(t, "the report asked again", func() bool { return askedWith(log, reportAsked) == 2 })
	mark(t, f, "T-1", false)
	report.Open()
	waitFor(t, "merge card again", card)
	if d := pending(item(t, f, "T-1")); d.ID == first || git(t, dir, "rev-parse", "HEAD") != head {
		t.Fatalf("card %+v", d)
	}
}

// A marked task that is stopped holds what needs it in Blocked, as any other.
func TestAStoppedMarkedTaskKeepsItsWaiterBlocked(t *testing.T) {
	f, _ := needsTeam(t)
	a := newTask(f, "Study")
	mark(t, f, a, true)
	b := create(t, f, "Next", a)
	hand(t, f, a, LaneStopped, HandMove{})
	f.mu.Lock()
	f.watchOnce()
	f.mu.Unlock()
	if got := laneOfTask(f, b); got != LaneBlocked {
		t.Fatalf("lane %s", got)
	}
	mark(t, f, a, false) // a stopped task has not ended
}

// The tidy-up keeps the branch of a task that was not merged and never asks
// about it, also once the task is in the archive.
func TestTheTidyUpKeepsAMarkedTasksBranch(t *testing.T) {
	f, dir := team(t)
	start := time.Now()
	id, _, branch := built(t, f, "Study")
	mark(t, f, id, true)
	end(t, f, id, EndKept)
	other, _, otherB := built(t, f, "Given up")
	end(t, f, other, EndStopped)
	tidy(t, f)
	at(t, start.Add(days(31)))
	tidy(t, f)
	if !exists(filepath.Join(f.Dir(), "items", "archive", id+".json")) {
		t.Fatal("the marked task is not in the archive")
	}
	at(t, start.Add(days(100)))
	tidy(t, f)
	f.mu.Lock()
	_, d := f.openCard("branches")
	f.mu.Unlock()
	if d == nil || len(d.Branches) != 1 || d.Branches[0].Name != otherB {
		t.Fatalf("the card: %+v", d)
	}
	if why := keeps(t, f, branch); why != "its task is not for merging, so it is kept" {
		t.Fatalf("why it is kept: %q", why)
	}
	f.Close()
	f = heldOpen(t, dir)
	if !branchThere(t, f, branch) {
		t.Fatal("the branch went")
	}
}

// Parts are tasks of their own, without the mark: a split that waits when the
// mark is set, or is answered after it, is built as one task.
func TestAMarkedTaskIsNotSplit(t *testing.T) {
	for _, c := range []struct{ name, blueprint, gate string }{
		{"while the parts card is open", linear, partsGate},
		{"while the gate card is open", gated, "plan-approval"},
		{"while the Lead looks at the parts", linear, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := partsProject(t, c.blueprint)
			g := pitest.NewGate(t)
			var more []pitest.Rule
			if c.gate == "" {
				more = append(more, pitest.Rule{Match: partsTurn, Reply: splitYes, Until: g.File})
			}
			pitest.Use(t, partsRules(twoParts, splitYes, more...)...)
			f := open(t, dir)
			setAuto(t, f, c.gate == "")
			f.Say("lead", "Write a and b", "")
			var card string
			if c.gate == "" {
				waitFor(t, "the parts turn", func() bool { return leadRunning(f, "parts") })
			} else {
				card = gateCard(t, f, c.gate).ID
			}
			mark(t, f, "T-1", true)
			g.Open()
			if c.gate == "plan-approval" { // its own question still stands
				if err := f.Answer(card, "yes", ""); err != nil {
					t.Fatal(err)
				}
			}
			waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
			it := item(t, f, "T-1")
			if it.Ended != EndKept || !it.Split.One || taskIDs(f) != "T-1" {
				t.Fatalf("ended %q, split %+v, tasks %s", it.Ended, it.Split, taskIDs(f))
			}
			if d := lastKind(it, "gate"); c.gate == partsGate && (!d.Withdrawn || strings.HasSuffix(d.Text, ".")) {
				t.Fatalf("the card: %+v", d)
			}
		})
	}
}

// A split already filed stays; the reply names the parts, which keep their
// own mark.
func TestMarkingASplitTaskNamesTheOtherParts(t *testing.T) {
	f, _ := needsTeam(t)
	a, b := newTask(f, "Write a and b"), newTask(f, "Write b")
	f.mu.Lock()
	f.items[a].Split = &Split{Keep: "A", Filed: true, Parts: []Part{{Key: "A", Task: a}, {Key: "B", Task: b}}}
	f.mu.Unlock()
	said, err := f.Mark("you", a, true)
	if err != nil || !strings.Contains(said, "split from it keep their own mark: "+b+".") {
		t.Fatalf("%q %v", said, err)
	}
}
