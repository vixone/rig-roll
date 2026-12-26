package factory

import (
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A piece marked as changing nothing the check could test goes onto its
// goal's branch without one (nocheck.go).

func marked(p Piece) Piece {
	p.NoCheck = true
	return p
}

func partAt(n string, until pitest.Gate, file string) pitest.Rule {
	return pitest.Rule{Match: "Add " + n + " part", Reply: "Built it.", Until: until.File, Write: &pitest.Write{Path: file, Text: n + "\n"}}
}

func saysNotChecked(it *Item) bool {
	return strings.Contains(it.Summary, "not checked by itself") &&
		slices.ContainsFunc(it.Blocks, func(b Block) bool {
			return strings.Contains(b.Text, "not checked by itself") && strings.Contains(b.Text, "goal's end checks everything")
		})
}

func outsideBlocks(it *Item) (n int) {
	for _, b := range it.Blocks {
		if strings.Contains(b.Text, "outside the ones it owns") {
			n++
		}
	}
	return n
}

func TestAMarkedPieceDoesNotWaitForTheCheckThatRuns(t *testing.T) {
	g1, g2, g3, pass := pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t)
	file, check := pieceLog(t, heldBy(pass.File))
	rules := []pitest.Rule{reportRule, partAt("p3", g3, "p3.txt"), partAt("p2", g2, "p2.txt"), partAt("p1", g1, "p1.txt")}
	r := startGoal(t, goalsBlueprint, check, rules, pc(1), marked(pc(2)), pc(3, "p2"))
	g1.Open()
	waitFor(t, "p1's check", func() bool { return ran(file)[0] != "" })
	g2.Open()
	r.onGoalAlready(2)
	waitFor(t, "p3 at work", func() bool { return r.said("Add p3 part") > 0 && r.piece(3).Lane != LaneBlocked })
	if r.piece(1).Ended != "" || !r.has(r.goal().Branch, "p2.txt") {
		t.Fatalf("p1 ended %q before its check, or p2 is not on the branch", r.piece(1).Ended)
	}
	if p := r.piece(2); p.Check != nil || !saysNotChecked(p) {
		t.Errorf("p2: check %v, %q", p.Check, p.Summary)
	}
	openGate(t, pass.File)
	r.onGoalAlready(1)
	if p := r.piece(1); p.Check == nil || !p.Check.OK || saysNotChecked(p) {
		t.Errorf("p1: check %v, %q", p.Check, p.Summary)
	}
	g3.Open()
	r.card("merge")
	// p1's own run, p3's, and the goal's end: none twice.
	all := "p1.txt p2.txt p3.txt"
	if got := ran(file); !slices.Equal(got, []string{"p1.txt", all, all}) {
		t.Errorf("check runs: %q", got)
	}
	r.merges(1)
}

// The check that passed no longer fits the branch: the piece goes back to
// take in the marked one, and nothing is stuck.
func TestACheckedPieceThatClashesWithAMarkedOneGoesBack(t *testing.T) {
	g1, g2, pass, fix := pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t)
	file, check := pieceLog(t, heldBy(pass.File))
	rules := []pitest.Rule{reportRule, {Match: "conflict", Reply: "Resolved.", Until: fix.File},
		partAt("p2", g2, "p2.txt"), partAt("p1", g1, "p2.txt")}
	r := startGoal(t, goalsBlueprint, check, rules, pc(1), marked(pc(2)))
	g1.Open()
	waitFor(t, "p1's check", func() bool { return len(ran(file)) == 1 && ran(file)[0] != "" })
	g2.Open()
	r.onGoalAlready(2)
	openGate(t, pass.File)
	waitFor(t, "p1 sent back", func() bool {
		r.f.mu.Lock()
		defer r.f.mu.Unlock()
		it := r.f.items[r.f.items["T-1"].Goal.Pieces[0].Task]
		return it.Run.Conflict != nil && it.Run.Conflict.When == "goal"
	})
}

func TestAMarkedPieceLandsWhileTheCheckIsHeld(t *testing.T) {
	g := pitest.NewGate(t)
	file, check := pieceLog(t, "true")
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(1, g.File)...), marked(pc(1)))
	r.f.checkMu.Lock(true)
	g.Open()
	r.onGoal(1)
	r.f.checkMu.Unlock()
	r.card("merge")
	if got := ran(file); !slices.Equal(got, []string{"p1.txt"}) {
		t.Errorf("check runs, only the goal's end: %q", got)
	}
}

func TestAMarkedPieceThatChangedAnotherFileIsChecked(t *testing.T) {
	g := pitest.NewGate(t)
	file, check := pieceLog(t, "true")
	p := marked(pc(1))
	p.Files = []string{"notes"}
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(1, g.File)...), p)
	g.Open()
	r.card("merge")
	x := r.piece(1)
	if got := ran(file); len(got) != 2 {
		t.Errorf("check runs: %q", got)
	}
	if x.Check == nil || !x.Check.OK || saysNotChecked(x) || outsideBlocks(x) != 1 {
		t.Errorf("check %v, %q, %d blocks", x.Check, x.Summary, outsideBlocks(x))
	}
	if !slices.ContainsFunc(x.Blocks, func(b Block) bool { return strings.Contains(b.Text, "owns: p1.txt.") }) {
		t.Error("the page does not name the file")
	}
}

func TestAMarkedPieceOfATeamWithoutACheckSaysNothingOfOne(t *testing.T) {
	g := pitest.NewGate(t)
	r := startGoal(t, goalsBlueprint, "", append([]pitest.Rule{reportRule}, parts(2, g.File)...), marked(pc(1)), pc(2))
	card := r.goal().Decisions[0]
	if !strings.HasSuffix(card.Evidence[1], "Not checked by itself.") || strings.Contains(card.Evidence[2], "Not checked") {
		t.Errorf("the plan card: %q", card.Evidence)
	}
	g.Open()
	r.card("merge")
	if p := r.piece(1); saysNotChecked(p) {
		t.Errorf("%q", p.Summary)
	}
}

func TestGoalChangeSetsAndClearsTheMark(t *testing.T) {
	g := pitest.NewGate(t)
	rules := []pitest.Rule{wrong("p1"), partAt("p2", g, "p2.txt")}
	first := pc(1)
	first.Files = append(first.Files, "half-p1.txt")
	r, lead := troubled(t, "true", rules, first, pc(2))
	r.stopped(1)
	r.turn(1)
	waitFor(t, "p2 at work", func() bool { return atWork(r.f) == 1 })
	gen := r.piece(2).Gen
	yes, no := true, false
	for _, v := range []*bool{&yes, &no, &yes} {
		r.change(GoalChange{Change: []PieceChange{{Key: "p2", NoCheck: v}}})
		if got := r.goal().Goal.Pieces[1].NoCheck; got != *v {
			t.Fatalf("p2's mark is %v, want %v", got, *v)
		}
	}
	if x := r.piece(2); x.Gen != gen {
		t.Error("p2 was started again for its mark")
	}
	if !slices.ContainsFunc(r.goal().Blocks, func(b Block) bool { return b.Text == "The Lead changed p2." }) {
		t.Error("the goal does not say p2 changed")
	}
	// A new piece may carry it too.
	add := marked(pc(3))
	r.change(GoalChange{Add: []PieceAdd{{Piece: add}}})
	if !r.goal().Goal.Pieces[2].NoCheck {
		t.Error("the added piece lost its mark")
	}
	// On the piece in trouble, the mark alone has it tried again.
	r.script(append(parts(1, ""), partAt("p2", g, "p2.txt"))...)
	r.change(GoalChange{Change: []PieceChange{{Key: "p1", NoCheck: &yes}}})
	r.onGoalAlready(1)
	if p := r.piece(1); !saysNotChecked(p) {
		t.Errorf("p1: %q", p.Summary)
	}
	lead.Open()
	g.Open()
}
