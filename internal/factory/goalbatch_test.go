package factory

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// The pieces of a goal that wait for the check share one (goalbatch.go).

// pieceLog is a check command that notes the piece files of each of its runs,
// a line a run, and then does check.
func pieceLog(t *testing.T, check string) (file, command string) {
	t.Helper()
	file, command = noting(t, "")
	command = "echo $(ls p*.txt 2>/dev/null) >> '" + file + "'; " + check
	return file, command
}

func ran(file string) []string {
	b, _ := os.ReadFile(file)
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// heldBy is a check that waits for the file g, and no longer than the test
// program.
func heldBy(g string) string {
	return fmt.Sprintf("while [ ! -f '%s' ] && kill -0 %d 2>/dev/null; do sleep 0.05; done", g, os.Getpid())
}

// together holds the check until n pieces wait for it, so that they are all
// there when it is free. The pieces are built once build is opened.
func together(t *testing.T, r *goalRig, build pitest.Gate, n int, goals ...string) {
	t.Helper()
	r.f.checkMu.Lock(true)
	defer r.f.checkMu.Unlock()
	build.Open()
	if len(goals) == 0 {
		goals = []string{"T-1"}
	}
	waitFor(t, "the pieces to wait", func() bool {
		waiting := 0
		for _, g := range goals {
			for _, p := range pieceTasks(t, r.f, g) {
				if strings.HasPrefix(p.Summary, "Waits to go onto") {
					waiting++
				}
			}
		}
		return waiting == n && r.f.checkMu.queued() == 1
	})
}

func (r *goalRig) onGoal(n int) {
	r.t.Helper()
	waitFor(r.t, "pieces on the goal's branch", func() bool {
		on := 0
		for _, p := range pieceTasks(r.t, r.f, "T-1") {
			if p.Ended == endOnGoal {
				on++
			}
		}
		return on == n
	})
}

// merges counts the merges of each piece's branch on the goal's branch.
func (r *goalRig) merges() {
	r.t.Helper()
	log := git(r.t, r.dir, "log", "--format=%s", "main.."+r.goal().Branch)
	for _, p := range pieceTasks(r.t, r.f, "T-1") {
		n := 0
		for line := range strings.SplitSeq(log, "\n") {
			if strings.HasPrefix(line, "Merge branch 'rig-roll/"+p.ID+"-") {
				n++
			}
		}
		if n != 1 {
			r.t.Errorf("%s merged %d times:\n%s", p.ID, n, log)
		}
	}
}

func five() []Piece { return []Piece{pc(1), pc(2), pc(3), pc(4), pc(5)} }

func TestWaitingPiecesShareOneCheck(t *testing.T) {
	g := pitest.NewGate(t)
	file, check := pieceLog(t, "true")
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(5, g.File)...), five()...)
	together(t, r, g, 5)
	r.card("merge")

	// One run for the five pieces, and one for the goal's end.
	all := "p1.txt p2.txt p3.txt p4.txt p5.txt"
	if got := ran(file); !slices.Equal(got, []string{all, all}) {
		t.Errorf("check runs: %q", got)
	}
	goal := r.goal()
	for _, p := range pieceTasks(t, r.f, "T-1") {
		if p.Ended != endOnGoal || p.Check == nil || !p.Check.OK {
			t.Fatalf("%s: ended %q, check %+v", p.ID, p.Ended, p.Check)
		}
		if tree := git(t, r.dir, "rev-parse", goal.Branch+"^{tree}"); tree != git(t, r.dir, "rev-parse", p.Check.Commit+"^{tree}") {
			t.Errorf("%s: the goal's branch is not what was checked", p.ID)
		}
	}
	r.merges()
}

func TestPiecesOfTwoGoalsNeverShareACheck(t *testing.T) {
	g := pitest.NewGate(t)
	file, check := pieceLog(t, "true")
	// First, since the Lead's second split also names the first goal's pieces.
	split := pitest.NewGate(t)
	rules := append([]pitest.Rule{{Match: "# T-4: Build another", Reply: "Filed.", Until: split.File}, reportRule}, parts(4, g.File)...)
	r := startGoal(t, goalsBlueprint, check, rules, pc(1), pc(2))
	r.f.Say("lead", "Build another thing", "")
	waitFor(t, "the second split", func() bool { return leadRunning(r.f, "split") })
	if _, err := r.f.GoalSplit("lead", "", []Piece{pc(3), pc(4)}); err != nil {
		t.Fatal(err)
	}
	split.Next()
	var second string
	waitFor(t, "the second plan", func() bool {
		r.f.mu.Lock()
		defer r.f.mu.Unlock()
		for id, it := range r.f.items {
			if d := it.pending(); id != "T-1" && it.Goal != nil && d != nil && d.Kind == "plan" {
				second = id
			}
		}
		return second != ""
	})
	r.answer(cardShown(t, r.f, second, "plan"), "yes", "")
	waitFor(t, "its pieces", func() bool { return len(pieceTasks(t, r.f, second)) == 2 })
	together(t, r, g, 4, "T-1", second)
	// A run for each goal's pieces, and one at each goal's end.
	waitFor(t, "four check runs", func() bool { return len(ran(file)) == 4 })
	got := ran(file)
	slices.Sort(got)
	if want := []string{"p1.txt p2.txt", "p1.txt p2.txt", "p3.txt p4.txt", "p3.txt p4.txt"}; !slices.Equal(got, want) {
		t.Errorf("check runs: %q", got)
	}
}

func TestOneBadPieceGoesBackAndTheOthersGoOn(t *testing.T) {
	g, fix := pitest.NewGate(t), pitest.NewGate(t)
	file, check := pieceLog(t, "echo saw $(ls p*.txt); if grep -q bad p3.txt 2>/dev/null; then exit 1; fi")
	rules := []pitest.Rule{reportRule,
		{Match: "check failed with your work", Reply: "Fixed.", Until: fix.File, Write: &pitest.Write{Path: "p3.txt", Text: "p3\n"}},
	}
	for _, p := range parts(5, g.File) {
		if strings.Contains(p.Match, "p3") {
			p.Write = &pitest.Write{Path: "p3.txt", Text: "bad\n"}
		}
		rules = append(rules, p)
	}
	r := startGoal(t, goalsBlueprint, check, rules, five()...)
	together(t, r, g, 5)
	r.onGoal(4)
	waitFor(t, "the bad piece at work again", func() bool { return r.said("check failed with your work") > 0 })

	// A run that fails is run once more.
	all, bad3 := "p1.txt p2.txt p3.txt p4.txt p5.txt", "p1.txt p2.txt p3.txt"
	want := []string{all, all, "p1.txt", "p1.txt p2.txt", bad3, bad3,
		"p1.txt p2.txt p4.txt", "p1.txt p2.txt p4.txt p5.txt"}
	if got := ran(file); !slices.Equal(got, want) {
		t.Errorf("check runs: %q", got)
	}
	bad := pieceTasks(t, r.f, "T-1")[2]
	// Its own check, not the shared one, which had all five.
	if bad.Run.PieceFails != 1 || bad.Check == nil || bad.Check.Output != "saw p1.txt p2.txt p3.txt\n" || r.has(r.goal().Branch, "p3.txt") {
		t.Errorf("bad piece: fails %d, check %+v", bad.Run.PieceFails, bad.Check)
	}
	fix.Open()
	r.card("merge")
	if n := r.said("check failed with your work"); n != 1 {
		t.Errorf("sent back %d times", n)
	}
	r.merges()
}

func TestASharedCheckThatCouldNotRunSendsNoPieceBack(t *testing.T) {
	was := checkTimeout
	checkTimeout = 2 * time.Second
	t.Cleanup(func() { checkTimeout = was })
	g := pitest.NewGate(t)
	once := pitest.NewGate(t).File
	_, check := pieceLog(t, "if mkdir '"+once+"' 2>/dev/null; then sleep 30; fi")
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(3, g.File)...), pc(1), pc(2), pc(3))
	together(t, r, g, 3)
	r.card("merge")
	if n := r.said("check failed with your work"); n != 0 {
		t.Errorf("sent back %d times", n)
	}
	for _, p := range pieceTasks(t, r.f, "T-1") {
		if !slices.ContainsFunc(p.Blocks, func(b Block) bool { return strings.Contains(b.Text, "did not give a result") }) {
			t.Errorf("%s says nothing about the shared check", p.ID)
		}
	}
}

// Two pieces that write the same file.
func clashing(until, first string) []pitest.Rule {
	return []pitest.Rule{
		{Match: "Add p2 part", Reply: "Built it.", Until: until, Write: &pitest.Write{Path: "p1.txt", Text: "p2\n"}},
		{Match: "Add p1 part", Reply: "Built it.", Until: until, Write: &pitest.Write{Path: "p1.txt", Text: first}},
	}
}

func TestAPieceThatClashesInTheTrialCopyIsLeftOut(t *testing.T) {
	g := pitest.NewGate(t)
	file, check := pieceLog(t, "true")
	rules := append([]pitest.Rule{reportRule,
		{Match: "Fix the merge conflict", Reply: "Kept both.", Write: &pitest.Write{Path: "p1.txt", Text: "p1\np2\n"}},
		{Match: "Add p3 part", Reply: "Built it.", Until: g.File, Write: &pitest.Write{Path: "p3.txt", Text: "p3\n"}},
	}, clashing(g.File, "p1\n")...)
	r := startGoal(t, goalsBlueprint, check, rules, pc(1), pc(2), pc(3))
	together(t, r, g, 3)
	r.card("merge")
	if got := ran(file); got[0] != "p1.txt p3.txt" || len(got) != 3 {
		t.Errorf("check runs: %q", got)
	}
	if p := pieceTasks(t, r.f, "T-1")[1]; p.Run.Fixes != 1 || p.Ended != endOnGoal {
		t.Errorf("p2: %d fixes, ended %q", p.Run.Fixes, p.Ended)
	}
	if got := git(t, r.dir, "show", r.goal().Branch+":p1.txt"); got != "p1\np2" {
		t.Errorf("p1.txt holds %q", got)
	}
}

func TestAPieceThatOnlyClashedWithABadOneGoesIn(t *testing.T) {
	g, fix := pitest.NewGate(t), pitest.NewGate(t)
	_, check := pieceLog(t, "if grep -q bad p1.txt 2>/dev/null; then exit 1; fi")
	rules := append([]pitest.Rule{reportRule,
		{Match: "check failed with your work", Reply: "Fixed.", Until: fix.File},
	}, clashing(g.File, "bad\n")...)
	r := startGoal(t, goalsBlueprint, check, rules, pc(1), pc(2))
	together(t, r, g, 2)
	r.onGoal(1)
	p := pieceTasks(t, r.f, "T-1")
	if p[1].Ended != endOnGoal || p[1].Run.Fixes != 0 || p[0].Run.PieceFails != 1 {
		t.Errorf("p2 ended %q after %d fixes; p1 failed %d times", p[1].Ended, p[1].Run.Fixes, p[0].Run.PieceFails)
	}
}

// A piece stopped while the shared check runs: what the run says is thrown
// away, and the others are checked without it.
func TestAPieceStoppedDuringTheSharedCheckStaysOff(t *testing.T) {
	for name, stopped := range map[string]int{"the first": 0, "another": 1} {
		t.Run(name, func(t *testing.T) {
			g, pass := pitest.NewGate(t), pitest.NewGate(t)
			file, check := pieceLog(t, heldBy(pass.File))
			r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(3, g.File)...), pc(1), pc(2), pc(3))
			together(t, r, g, 3)
			waitFor(t, "the shared check", func() bool { return len(ran(file)) == 1 && ran(file)[0] != "" })
			p := pieceTasks(t, r.f, "T-1")[stopped]
			if err := r.f.SetItemState(p.ID, "done"); err != nil {
				t.Fatal(err)
			}
			openGate(t, pass.File)
			r.onGoal(2)
			r.quiet()
			off := []string{"p1.txt", "p2.txt"}[stopped]
			if got := ran(file); len(got) != 2 || strings.Contains(got[1], off) {
				t.Errorf("check runs: %q", got)
			}
			if r.has(r.goal().Branch, off) {
				t.Errorf("%s is on the goal's branch", off)
			}
		})
	}
}

func TestAGoalStoppedDuringTheSharedCheckGetsNothing(t *testing.T) {
	g, pass := pitest.NewGate(t), pitest.NewGate(t)
	file, check := pieceLog(t, heldBy(pass.File))
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(2, g.File)...), pc(1), pc(2))
	together(t, r, g, 2)
	waitFor(t, "the shared check", func() bool { return ran(file)[0] != "" })
	if err := r.f.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	openGate(t, pass.File)
	r.quiet()
	if got := ran(file); len(got) != 1 || r.has(r.goal().Branch, "p1.txt") || r.has(r.goal().Branch, "p2.txt") {
		t.Errorf("check runs %q, or a piece is on the branch", got)
	}
}

func TestARestartDuringTheSharedCheckLosesNoPiece(t *testing.T) {
	g, pass := pitest.NewGate(t), pitest.NewGate(t)
	file, check := pieceLog(t, heldBy(pass.File))
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(3, g.File)...), pc(1), pc(2), pc(3))
	together(t, r, g, 3)
	waitFor(t, "the shared check", func() bool { return ran(file)[0] != "" })
	r.restart(func() { openGate(t, pass.File) })
	r.card("merge")
	r.merges()
}

func TestARestartBetweenTwoMergesMergesNoPieceTwice(t *testing.T) {
	g, pass := pitest.NewGate(t), pitest.NewGate(t)
	once, twice := pitest.NewGate(t).File, pitest.NewGate(t).File
	// The shared run fails, twice, then each is tried alone and p2's
	// is held.
	file, check := pieceLog(t, "if mkdir '"+once+"' 2>/dev/null || mkdir '"+twice+"' 2>/dev/null; then exit 1; fi; if [ -f p2.txt ]; then "+heldBy(pass.File)+"; fi")
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(3, g.File)...), pc(1), pc(2), pc(3))
	together(t, r, g, 3)
	waitFor(t, "p2 alone", func() bool { return len(ran(file)) == 4 })
	r.onGoal(1)
	r.restart(func() { openGate(t, pass.File) })
	r.card("merge")
	r.merges()
	if n := r.said("check failed with your work"); n != 0 {
		t.Errorf("sent back %d times", n)
	}
}
