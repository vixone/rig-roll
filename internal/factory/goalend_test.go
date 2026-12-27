package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// The end of a goal: its pieces go onto its own branch, which rig-roll
// checks against the owner's, and one merge card asks.

const goalsReviewed = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      to: end
x-rig-roll:
  goals: true
`

const reportAsk = "Then judge each criterion"

var reportRule = pitest.Rule{Match: reportAsk, Reply: "Built and checked.\n1: met – seen."}

// parts are the builder's turns for pieces 1 to n: piece k writes pk.txt,
// once until lets it go on.
func parts(n int, until string) []pitest.Rule {
	var rules []pitest.Rule
	for i := n; i >= 1; i-- { // p12 before p1
		k := fmt.Sprintf("p%d", i)
		rules = append(rules, pitest.Rule{Match: "Add " + k + " part", Reply: "Built it.", Until: until, Write: &pitest.Write{Path: k + ".txt", Text: k + "\n"}})
	}
	return rules
}

type goalRig struct {
	t     *testing.T
	dir   string
	log   string
	rules []pitest.Rule
	f     *Factory
	done  chan Done
}

// startGoal starts a goal with a check command and says Yes on its plan.
// The rules of the fake Pi come before the split turn's.
func startGoal(t *testing.T, blueprint, check string, rules []pitest.Rule, pieces ...Piece) *goalRig {
	t.Helper()
	return plannedGoal(t, blueprint, check, rules, 0, PlanAnswer{}, pieces...)
}

// plannedGoal is startGoal with the plan card's numbers, and a cost on the
// split turn.
func plannedGoal(t *testing.T, blueprint, check string, rules []pitest.Rule, splitCost float64, plan PlanAnswer, pieces ...Piece) *goalRig {
	t.Helper()
	workers := []string{"builder:implement:1:10"}
	if blueprint == goalsReviewed {
		workers = append(workers, "reviewer:review")
	}
	dir := project(t, blueprint, workers...)
	sg, split := splitGate(t)
	split.Cost = splitCost
	r := &goalRig{t: t, dir: dir, rules: append(rules, split)}
	r.log = pitest.Use(t, r.rules...)
	r.open()
	if check != "" {
		if err := r.f.PatchConfig(ConfigPatch{Check: &check}); err != nil {
			t.Fatal(err)
		}
	}
	d := planned(t, r.f, sg, pieces...)
	if err := r.f.AnswerWith(d.ID, "yes", "", false, plan); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the pieces", func() bool { return len(pieceTasks(t, r.f, "T-1")) == len(pieces) })
	return r
}

func (r *goalRig) open() {
	r.t.Helper()
	r.f, r.done = openSending(r.t, r.dir)
}

// restart closes rig-roll in the middle of its work and opens it again.
// release lets go of what held the work.
func (r *goalRig) restart(release ...func()) {
	r.t.Helper()
	r.f.Close()
	for _, f := range release {
		f()
	}
	r.log = pitest.Use(r.t, r.rules...)
	r.open()
}

// stopAndContinue stops the goal, waits for every turn to end and continues.
func (r *goalRig) stopAndContinue(release func()) {
	r.t.Helper()
	if err := r.f.SetItemState("T-1", "done"); err != nil {
		r.t.Fatal(err)
	}
	release()
	r.quiet()
	if it := r.goal(); it.Lane != LaneStopped {
		r.t.Fatalf("the goal is in %s: %s", it.Lane, it.Summary)
	}
	r.log = pitest.Use(r.t, r.rules...) // a stopped task's Pi starts anew
	if err := r.f.Continue("T-1"); err != nil {
		r.t.Fatal(err)
	}
}

func (r *goalRig) quiet() {
	r.t.Helper()
	waitFor(r.t, "all turns ended", func() bool {
		r.f.mu.Lock()
		defer r.f.mu.Unlock()
		return len(r.f.active) == 0 && len(r.f.ending) == 0
	})
}

func (r *goalRig) goal() *Item { return item(r.t, r.f, "T-1") }

// card waits for the goal's open card of one kind.
func (r *goalRig) needs() []Need {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	return r.f.needsOf(r.f.items["T-1"])
}

func (r *goalRig) card(kind string) *Decision {
	r.t.Helper()
	waitFor(r.t, "a "+kind+" card on the goal", func() bool {
		d := pending(r.goal())
		return d != nil && d.Kind == kind
	})
	return pending(r.goal())
}

func (r *goalRig) answer(d *Decision, answer, text string) {
	r.t.Helper()
	if err := r.f.AnswerWith(d.ID, answer, text, false); err != nil {
		r.t.Fatal(err)
	}
}

func (r *goalRig) merged() {
	r.t.Helper()
	waitFor(r.t, "the goal merged", func() bool { it := r.goal(); return it.Ended == EndMerged && it.Result != nil })
	for _, l := range moveLines(r.t, r.f) {
		if l.Refused {
			r.t.Errorf("%s: %s", l.Task, l.Why)
		}
	}
}

// onMain commits a file on the owner's branch.
func (r *goalRig) onMain(file, text string) {
	r.t.Helper()
	commitIn(r.t, r.dir, file, text, "Owner: "+file)
}

func (r *goalRig) has(ref, file string) bool {
	r.t.Helper()
	return git(r.t, r.dir, "ls-tree", "--name-only", ref, file) == file
}

// said counts a text in what the fake Pi was sent.
func (r *goalRig) said(text string) int {
	b, _ := os.ReadFile(r.log)
	return strings.Count(string(b), text)
}

// fixes are the fix pieces of the goal.
func (r *goalRig) fixes() []Piece {
	r.t.Helper()
	var out []Piece
	for _, p := range r.goal().Goal.Pieces {
		if p.Fix {
			out = append(out, p)
		}
	}
	return out
}

// quietPieces checks that no piece ever had a card, a report or a result.
func (r *goalRig) quietPieces() {
	r.t.Helper()
	for _, p := range pieceTasks(r.t, r.f, "T-1") {
		if p.Ended != EndOnGoal || len(p.Decisions) != 0 || p.Report != "" || p.Result != nil || p.News {
			r.t.Errorf("piece %s: ended %q, %d cards, report %q, result %v, news %v", p.ID, p.Ended, len(p.Decisions), p.Report, p.Result != nil, p.News)
		}
	}
}

// noting is a check command that notes each of its runs in a file.
func noting(t *testing.T, check string) (file, command string) {
	file = filepath.Join(t.TempDir(), "runs")
	return file, "echo run >> '" + file + "'; " + check
}

func TestASmallGoalEndsInOneMergeCard(t *testing.T) {
	count, check := noting(t, "true")
	rules := append([]pitest.Rule{reportRule, {Match: `Stage "review"`, Reply: "Read it.\nVERDICT: ready"}}, parts(2, "")...)
	r := startGoal(t, goalsReviewed, check, rules, pc(1), pc(2, "p1"))
	d := r.card("merge")

	goal := r.goal()
	if goal.Branch != "rig-roll/goal-T-1" || goal.Work == "" {
		t.Fatalf("goal branch %q work %q", goal.Branch, goal.Work)
	}
	if _, err := os.Stat(filepath.Join(r.f.workOf(goal), "p1.txt")); err != nil {
		t.Errorf("the goal's worktree: %v", err)
	}
	p := pieceTasks(t, r.f, "T-1")
	if p[1].Run.Base != goal.Branch || !r.has(p[1].Run.BaseCommit, "p1.txt") {
		t.Errorf("p2 started from %s at %s, without p1", p[1].Run.Base, p[1].Run.BaseCommit)
	}
	for _, f := range []string{"p1.txt", "p2.txt"} {
		if !r.has(goal.Branch, f) || r.has("main", f) {
			t.Errorf("%s: on the goal %v, on main %v", f, r.has(goal.Branch, f), r.has("main", f))
		}
	}
	r.quietPieces()
	if n := r.needs(); len(n) != 2 || !n[0].OnGoal || !n[0].Met {
		t.Errorf("the goal waits for %+v", n)
	}
	// A check for each piece and one for the goal; one review, one report.
	if n := runs(count); n != 3 {
		t.Errorf("%d check runs", n)
	}
	if n := leadTurnsRun(r.log, "size", "brief", "route", "gate"); n != 0 {
		t.Errorf("%d Lead turns for the pieces", n)
	}
	if n := leadTurnsRun(r.log, "report"); n != 1 {
		t.Errorf("%d report turns", n)
	}
	if len(goal.Report) == 0 || goal.Check == nil || !goal.Check.OK {
		t.Errorf("report %q check %+v", goal.Report, goal.Check)
	}

	r.answer(d, "yes", "")
	r.merged()
	if !r.has("main", "p1.txt") || !r.has("main", "p2.txt") {
		t.Error("main lacks the pieces")
	}
	if n := r.needs(); n[0].OnGoal {
		t.Errorf("merged, yet on the goal's branch: %+v", n)
	}
	r.quietPieces()

	if d := <-r.done; d.ID != "T-1" || len(r.done) != 0 {
		t.Errorf("done reported for %s and %d more", d.ID, len(r.done))
	}
	for _, n := range r.f.PhoneNews() {
		if n.Item != "T-1" {
			t.Errorf("phone news for %s", n.Item)
		}
	}
}

func TestAPieceThatClashesOrFailsGoesBackToItsWorker(t *testing.T) {
	t.Run("clash", func(t *testing.T) {
		g := pitest.NewGate(t)
		// Both pieces write the same file, though they own different ones.
		rules := []pitest.Rule{reportRule,
			{Match: "Fix the merge conflict", Reply: "Took it in.", Write: &pitest.Write{Path: "same.txt", Text: "p1\np2\n"}},
			{Match: "Add p2 part", Reply: "Built it.", Until: g.File, Write: &pitest.Write{Path: "same.txt", Text: "p2\n"}},
			{Match: "Add p1 part", Reply: "Built it.", Write: &pitest.Write{Path: "same.txt", Text: "p1\n"}},
		}
		r := startGoal(t, goalsBlueprint, "true", rules, pc(1), pc(2))
		waitFor(t, "p1 on the goal", func() bool { return pieceTasks(t, r.f, "T-1")[0].Ended == EndOnGoal })
		g.Open()
		r.card("merge")
		r.quietPieces()
		if got := git(t, r.dir, "show", r.goal().Branch+":same.txt"); got != "p1\np2" {
			t.Errorf("same.txt on the goal: %q", got)
		}
		if r.said("Other pieces of the same goal") == 0 {
			t.Error("p2's worker was not told to take in the goal's branch")
		}
		if n := len(r.fixes()); n != 0 {
			t.Errorf("%d fix pieces", n)
		}
	})
	t.Run("failed check", func(t *testing.T) {
		rules := append([]pitest.Rule{reportRule,
			{Match: "rig-roll's check failed with your work", Reply: "Mended.", Write: &pitest.Write{Path: "good.txt", Text: "good\n"}},
		}, parts(1, "")...)
		r := startGoal(t, goalsBlueprint, "test ! -f p1.txt || test -f good.txt", rules, pc(1))
		r.card("merge")
		r.quietPieces()
		if !r.has(r.goal().Branch, "good.txt") || r.said("rig-roll's check failed with your work") != 1 {
			t.Errorf("sent back %d times", r.said("rig-roll's check failed with your work"))
		}
	})
	t.Run("failed twice", func(t *testing.T) {
		rules := append([]pitest.Rule{reportRule}, parts(1, "")...)
		check := filepath.Join(t.TempDir(), "fixed")
		r := startGoal(t, goalsBlueprint, "test -f '"+check+"'", rules, pc(1))
		waitFor(t, "the piece stopped", func() bool { return pieceTasks(t, r.f, "T-1")[0].Lane == LaneStopped })
		if it := r.goal(); it.Lane != LaneBlocked || r.has(it.Branch, "p1.txt") {
			t.Errorf("goal in %s", it.Lane)
		}
		// The Lead's turns settle nothing here, so the owner is asked.
		d := r.card("pieces")
		openGate(t, check)
		if err := r.f.Continue(pieceTasks(t, r.f, "T-1")[0].ID); err != nil {
			t.Fatal(err)
		}
		r.answer(d, "yes", "")
		r.card("merge")
		r.quietPieces()
	})
}

func TestTheGoalsEndIsMendedByFixPieces(t *testing.T) {
	for name, c := range map[string]struct {
		file, text, check, title, told string
		fix                            pitest.Rule
	}{
		"clash with the owner's branch": {
			file: "p1.txt", text: "owner\n", check: "true", title: "Fix the clash with main", told: "p1.txt",
			fix: pitest.Rule{Match: "Fix the merge conflict", Reply: "Kept both.", Write: &pitest.Write{Path: "p1.txt", Text: "owner\np1\n"}},
		},
		"failed check": {
			file: "bad.txt", text: "bad\n", check: "test ! -f bad.txt || test -f good.txt || { echo bad is there; exit 1; }", title: "Fix the end of T-1", told: "bad is there",
			fix: pitest.Rule{Match: "Fix the end of", Reply: "Mended.", Write: &pitest.Write{Path: "good.txt", Text: "good\n"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := pitest.NewGate(t)
			r := startGoal(t, goalsBlueprint, c.check, append([]pitest.Rule{reportRule, c.fix}, parts(1, g.File)...), pc(1))
			r.onMain(c.file, c.text) // the owner's branch moves while p1 is built
			g.Open()
			d := r.card("merge")
			fixes := r.fixes()
			if len(fixes) != 1 || fixes[0].Title != c.title || !strings.Contains(fixes[0].What, c.told) {
				t.Fatalf("fix pieces %+v", fixes)
			}
			r.quietPieces()
			if n := leadTurnsRun(r.log, "report"); n != 1 {
				t.Errorf("%d Lead turns, want the report's only", n)
			}
			if !r.has(r.goal().Branch, c.file) {
				t.Errorf("the goal's branch lacks the owner's %s", c.file)
			}
			r.answer(d, "yes", "")
			r.merged()
			if !r.has("main", "p1.txt") {
				t.Error("main lacks p1.txt")
			}
		})
	}
}

func TestAfterTwoFixPiecesTheLeadTriesAndThenTheOwnerIsAsked(t *testing.T) {
	g := pitest.NewGate(t)
	rules := append([]pitest.Rule{reportRule,
		{Match: "The end of this goal failed", Reply: "Only the owner can settle it."},
		{Match: "Fix the end of", Reply: "No idea."},
	}, parts(1, g.File)...)
	r := startGoal(t, goalsBlueprint, "test ! -f bad.txt", rules, pc(1))
	r.onMain("bad.txt", "bad\n")
	g.Open()
	d := r.card("goal")
	if n := len(r.fixes()); n != goalFixes {
		t.Errorf("%d fix pieces before the card", n)
	}
	if n := r.said("The end of this goal failed"); n != 1 {
		t.Errorf("%d Lead turns on the failure", n)
	}
	if d.To != "" {
		t.Errorf("the card is held for %q", d.To)
	}
	if _, err := r.f.LeadAnswer(d.ID, "yes", "", false); err == nil {
		t.Error("the Lead answered the card")
	}

	// Their words become one more piece; the end fails again and asks again.
	r.answer(d, "other", "Delete bad.txt.")
	waitFor(t, "their piece", func() bool { return len(r.fixes()) == goalFixes+1 })
	d = r.card("goal")
	if n := r.said("The end of this goal failed"); n != 1 {
		t.Errorf("%d Lead turns on the failure", n)
	}
	r.answer(d, "yes", "")
	r.card("merge")
	r.quietPieces()
}

func TestWhatTheReviewFindsBecomesPiecesForTwoRounds(t *testing.T) {
	gate := pitest.NewGate(t)
	rules := append([]pitest.Rule{
		{Match: reportAsk, Reply: "Built and checked.\n1: met – seen.", Until: gate.File},
		{Match: `Stage "review"`, Reply: "p1 is thin.\nVERDICT: changes needed"},
		{Match: "Thicken it 1", Reply: "Thicker.", Write: &pitest.Write{Path: "more1.txt", Text: "more\n"}},
		{Match: "Thicken it 2", Reply: "Thicker.", Write: &pitest.Write{Path: "more2.txt", Text: "more\n"}},
		{Match: "Thicken it 3", Reply: "Thicker.", Write: &pitest.Write{Path: "more3.txt", Text: "more\n"}},
	}, parts(1, "")...)
	r := startGoal(t, goalsReviewed, "true", rules, pc(1))
	for round := 1; round <= goalRounds+1; round++ {
		waitFor(t, "the Lead's judging turn", func() bool { return len(pieceTasks(t, r.f, "T-1")) == round && r.reporting() })
		p := pc(1)
		p.Key, p.Title, p.What = fmt.Sprintf("more%d", round), fmt.Sprintf("Thicken it %d", round), "Thicken it."
		if _, err := r.f.GoalSplit("lead", "", []Piece{p}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.f.GoalSplit("lead", "", []Piece{pc(1)}); err == nil {
			t.Error("a used key was filed")
		}
		gate.Next()
	}
	d := r.card("goal")
	if !strings.Contains(strings.Join(d.Evidence, "\n"), "Thicken it") {
		t.Errorf("the card says %v", d.Evidence)
	}
	if n := len(pieceTasks(t, r.f, "T-1")); n != 1+goalRounds {
		t.Errorf("%d pieces", n)
	}
	if n := r.goal().Goal.Rounds; n != goalRounds {
		t.Errorf("%d rounds", n)
	}
	if !strings.Contains(r.goal().Report, "Built and checked") {
		t.Errorf("no report for the merge card after the rounds: %q", r.goal().Report)
	}
	r.answer(d, "no", "")
	waitFor(t, "stopped", func() bool { return r.goal().Lane == LaneStopped })
	git(t, r.dir, "rev-parse", "--verify", r.goal().Branch)
}

func TestSendingAGoalsMergeCardBackBuildsAPiece(t *testing.T) {
	rules := append([]pitest.Rule{reportRule,
		{Match: "Fix the end of", Reply: "Done.", Write: &pitest.Write{Path: "said.txt", Text: "said\n"}},
	}, parts(1, "")...)
	r := startGoal(t, goalsBlueprint, "true", rules, pc(1))
	d := r.card("merge")
	r.answer(d, "other", "Say hello too.")
	waitFor(t, "a new merge card", func() bool {
		next := pending(r.goal())
		return next != nil && next.ID != d.ID && next.Kind == "merge"
	})
	if !r.has(r.goal().Branch, "said.txt") || r.has("main", "p1.txt") {
		t.Error("the words built nothing on the goal's branch")
	}
	b, _ := os.ReadFile(r.log)
	told := slices.ContainsFunc(strings.Split(string(b), "\n"), func(line string) bool {
		return strings.Contains(line, "Every piece of this goal") && strings.Contains(line, "Say hello too.")
	})
	if !told {
		t.Error("the report turn was not told the owner's words")
	}
	r.quietPieces()
}

// An end that fails after an earlier report asks the owner, and the merge
// card after their Yes claims no criteria and says what was skipped.
func TestAMergeCardAfterAFailedEndShowsNoEarlierMarks(t *testing.T) {
	rules := append([]pitest.Rule{reportRule,
		{Match: "The end of this goal failed", Reply: "Only the owner can settle it."},
		{Match: "Fix the end of", Reply: "Added.", Write: &pitest.Write{Path: "bad.txt", Text: "bad\n"}},
	}, parts(1, "")...)
	r := startGoal(t, goalsBlueprint, "test ! -f bad.txt", rules, pc(1))
	d := r.card("merge")
	if _, judged := metCount(d.Criteria); !judged {
		t.Fatal("the first card has no marks")
	}
	r.triesUsed(false)
	r.answer(d, "other", "Add bad.txt.")
	r.answer(r.card("goal"), "yes", "")
	d = r.card("merge")
	if len(d.Criteria) != 0 || r.goal().Report != "" || !strings.Contains(strings.Join(d.Evidence, "\n"), "No report") {
		t.Errorf("criteria %+v, report %q, evidence %v", d.Criteria, r.goal().Report, d.Evidence)
	}
}

// triesUsed leaves a goal no fix pieces of its own before the Lead's try.
func (r *goalRig) triesUsed(leadTried bool) {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	g := r.f.items["T-1"].Goal
	g.Tries, g.LeadTried = goalFixes, leadTried
}

// Git cannot merge a clash, so the card's Yes is one more fix piece.
func TestYesOnAClashedGoalIsOneMoreTry(t *testing.T) {
	g := pitest.NewGate(t)
	rules := append([]pitest.Rule{reportRule,
		{Match: "Fix the merge conflict", Reply: "Kept both.", Write: &pitest.Write{Path: "p1.txt", Text: "owner\np1\n"}},
	}, parts(1, g.File)...)
	r := startGoal(t, goalsBlueprint, "true", rules, pc(1))
	r.onMain("p1.txt", "owner\n")
	r.triesUsed(true)
	g.Open()
	d := r.card("goal")
	if words := d.Question + strings.Join(d.Evidence, "\n"); !strings.Contains(words, "one more") || strings.Contains(words, "as it is") {
		t.Errorf("the card says %q", words)
	}
	r.answer(d, "yes", "")
	r.answer(r.card("merge"), "yes", "")
	r.merged()
}

// A piece that waited its turn to merge runs no check once it is stopped.
func TestAStoppedPieceThatWaitedRunsNoCheck(t *testing.T) {
	g := pitest.NewGate(t)
	count, check := noting(t, heldBy(g.File))
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(2, "")...), pc(1), pc(2))
	waitFor(t, "one checks, one waits", func() bool {
		p := pieceTasks(t, r.f, "T-1")
		return runs(count) == 1 && strings.Count(p[0].Summary+p[1].Summary, "Waits to go onto") == 2
	})
	if err := r.f.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	openGate(t, g.File)
	r.quiet()
	if n := runs(count); n != 1 {
		t.Errorf("%d check runs", n)
	}
}

func TestAGoalPastTheSpendLimitAsksBeforeItsEnd(t *testing.T) {
	g := pitest.NewGate(t)
	count, check := noting(t, heldBy(g.File))
	r := startGoal(t, goalsBlueprint, check, append([]pitest.Rule{reportRule}, parts(1, "")...), pc(1))
	waitFor(t, "the piece's check", func() bool { return runs(count) == 1 })
	r.f.mu.Lock()
	one := 1.0
	r.f.st.Config.SpendLimit = &one
	r.f.st.Spend[today()] = 5
	r.f.mu.Unlock()
	openGate(t, g.File)
	r.card("spend")
	if n := runs(count); n != 1 {
		t.Errorf("%d check runs past the limit", n)
	}
}

// reporting says whether the Lead's judging turn runs now.
func (r *goalRig) reporting() bool {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	for _, turn := range r.f.st.LeadQueue {
		if turn.Kind == "report" && turn.Running {
			return true
		}
	}
	return false
}

func TestAYesAfterTheOwnersBranchMovedChecksAgain(t *testing.T) {
	for name, c := range map[string]struct {
		file  string
		clean bool
	}{"clean": {"other.txt", true}, "not clean": {"bad.txt", false}} {
		t.Run(name, func(t *testing.T) {
			count, check := noting(t, "test ! -f bad.txt || test -f good.txt")
			rules := append([]pitest.Rule{reportRule,
				{Match: "Fix the end of", Reply: "Mended.", Write: &pitest.Write{Path: "good.txt", Text: "good\n"}},
			}, parts(1, "")...)
			r := startGoal(t, goalsBlueprint, check, rules, pc(1))
			d := r.card("merge")
			before := runs(count)
			r.onMain(c.file, "x\n")
			r.answer(d, "yes", "")
			if c.clean {
				r.merged()
				if runs(count) != before+1 || len(r.fixes()) != 0 || !r.has("main", "p1.txt") {
					t.Errorf("%d check runs after the Yes, %d fixes", runs(count)-before, len(r.fixes()))
				}
				return
			}
			var next *Decision
			waitFor(t, "a new merge card", func() bool {
				next = pending(r.goal())
				return next != nil && next.ID != d.ID && next.Kind == "merge"
			})
			old := lastDecision(r.goal(), d.ID)
			if !old.Withdrawn || r.has("main", "p1.txt") || len(r.fixes()) != 1 {
				t.Errorf("old card withdrawn %v, merged %v, %d fixes", old.Withdrawn, r.has("main", "p1.txt"), len(r.fixes()))
			}
			r.answer(next, "yes", "")
			r.merged()
		})
	}
}

func lastDecision(it *Item, id string) *Decision {
	for _, d := range it.Decisions {
		if d.ID == id {
			return d
		}
	}
	return &Decision{}
}

// Stop with Continue, and a restart, at each place of the road: while a
// piece is checked, while the goal is, in the review and in the report.
func TestAGoalGoesOnAfterAStopAndARestart(t *testing.T) {
	for name, interrupt := range map[string]func(*goalRig, func()){
		"stop":    (*goalRig).stopAndContinue,
		"restart": func(r *goalRig, release func()) { r.restart(release) },
	} {
		t.Run(name, func(t *testing.T) {
			// Only the goal's check sees the owner's later file.
			gates := t.TempDir()
			check := "n=piece; test -f owner.txt && n=goal; while [ ! -f '" + gates + "/'$n ]; do sleep 0.1; done"
			review, report := pitest.NewGate(t), pitest.NewGate(t)
			rules := append([]pitest.Rule{
				{Match: reportAsk, Reply: "Built and checked.\n1: met – seen.", Until: report.File},
				{Match: `Stage "review"`, Reply: "Read it.\nVERDICT: ready", Until: review.File},
			}, parts(2, "")...)
			r := startGoal(t, goalsReviewed, check, rules, pc(1), pc(2, "p1"))
			r.onMain("owner.txt", "x\n")
			checking := func(step string) {
				t.Helper()
				waitFor(t, "a check at "+step, func() bool {
					r.f.mu.Lock()
					defer r.f.mu.Unlock()
					g := r.f.items["T-1"]
					return r.f.checks.Load() > 0 && (step == "goal") == (g.Run.Step == "goal")
				})
			}

			checking("goal") // a piece's check: the goal waits for its pieces
			interrupt(r, func() { openGate(t, filepath.Join(gates, "piece")) })
			checking("goalsync")
			interrupt(r, func() { openGate(t, filepath.Join(gates, "goal")) })
			waitFor(t, "the review", func() bool { g := r.goal(); return g.Lane != LaneStopped && r.said(`Stage \"review\"`) > 0 })
			interrupt(r, func() {})
			review.Open()
			waitFor(t, "the report", r.reporting)
			interrupt(r, report.Next) // the Lead's turn is not cut: it ends first
			report.Open()
			d := r.card("merge")

			g := r.goal()
			if n := len(r.fixes()); n != 0 {
				t.Errorf("%d fix pieces", n)
			}
			if n := countKind(g, "merge"); n != 1 {
				t.Errorf("%d merge cards", n)
			}
			for _, p := range pieceTasks(t, r.f, "T-1") {
				puts := 0
				for _, b := range p.Blocks {
					if strings.HasPrefix(b.Text, "Put ") {
						puts++
					}
				}
				if puts != 1 {
					t.Errorf("%s went onto the goal %d times", p.ID, puts)
				}
			}
			r.quietPieces()
			r.restart() // with the card up: it stays the one card
			if again := r.card("merge"); again.ID != d.ID || countKind(r.goal(), "merge") != 1 {
				t.Errorf("another merge card after a restart")
			}
			r.answer(d, "yes", "")
			r.merged()
			if !r.has("main", "p1.txt") || !r.has("main", "p2.txt") {
				t.Error("main lacks the pieces")
			}
		})
	}
}

func countKind(it *Item, kind string) int {
	n := 0
	for _, d := range it.Decisions {
		if d.Kind == kind {
			n++
		}
	}
	return n
}
