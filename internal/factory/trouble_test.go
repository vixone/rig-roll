package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A goal's piece in trouble gets help or asks (trouble.go).

const troubleAsk = "of this goal is in trouble"

func (r *goalRig) piece(n int) *Item { return pieceTasks(r.t, r.f, "T-1")[n-1] }

// shortLimits sets the pieces' figures for one test. Call it before the
// goal starts.
func shortLimits(t *testing.T, ran time.Duration, cost float64) {
	was := pieceLimits
	t.Cleanup(func() { pieceLimits = was })
	pieceLimits.ran, pieceLimits.cost, pieceLimits.tick = ran, cost, 20*time.Millisecond
}

// troubled starts a goal whose Lead turns about trouble wait at a gate.
func troubled(t *testing.T, check string, rules []pitest.Rule, pieces ...Piece) (*goalRig, pitest.Gate) {
	t.Helper()
	g := pitest.NewGate(t)
	rules = append([]pitest.Rule{{Match: troubleAsk, Reply: "Settled.", Until: g.File}, reportRule}, rules...)
	return startGoal(t, goalsBlueprint, check, rules, pieces...), g
}

// stopped waits until piece n stands stopped by its trouble.
func (r *goalRig) stopped(n int) *Item {
	r.t.Helper()
	waitFor(r.t, "the piece in the Lead's hands", func() bool {
		x := r.piece(n)
		return x.Lane == LaneStopped && x.Ended == "" && r.goal().Goal.Pieces[n-1].Trouble != ""
	})
	return r.piece(n)
}

// turn waits for the Lead to be on a trouble turn.
func (r *goalRig) turn(n int) {
	r.t.Helper()
	waitFor(r.t, "trouble turn", func() bool { return sentWith(r.t, r.log, troubleAsk) >= n })
}

func (r *goalRig) change(c GoalChange) string {
	r.t.Helper()
	said, err := r.f.GoalChange("lead", c)
	if err != nil {
		r.t.Fatal(err)
	}
	return said
}

// script gives the Pis started from now on new rules. The Lead's trouble
// turns wait at troubled's gate still: they name the pieces too.
func (r *goalRig) script(rules ...pitest.Rule) {
	r.log = pitest.Use(r.t, append([]pitest.Rule{r.rules[0], reportRule}, rules...)...)
}

func (r *goalRig) onGoalAlready(n int) {
	r.t.Helper()
	waitFor(r.t, "the piece on the goal", func() bool { return r.piece(n).Ended == EndOnGoal })
}

func TestEveryRoadTakesOnlyThatPieceToTheLead(t *testing.T) {
	other := func(t *testing.T) (pitest.Gate, pitest.Rule) {
		g := pitest.NewGate(t)
		return g, pitest.Rule{Match: "Add p2 part", Reply: "Built it.", Until: g.File, Write: &pitest.Write{Path: "p2.txt", Text: "p2\n"}}
	}
	build := func(rule pitest.Rule) pitest.Rule {
		rule.Match = "Add p1 part"
		if rule.Write == nil {
			rule.Write = &pitest.Write{Path: "p1.txt", Text: "p1\n"}
		}
		return rule
	}
	fail := build(pitest.Rule{Fail: "500 overloaded", Once: true})
	hang := build(pitest.Rule{Reply: "Built it.", Until: filepath.Join(t.TempDir(), "never"), LingerMs: 300, Once: true})
	dear := build(pitest.Rule{Reply: "Built it.", Until: filepath.Join(t.TempDir(), "never"), Cost: 2, Once: true})
	for name, c := range map[string]struct {
		ran   time.Duration
		cost  float64
		check string
		first []pitest.Rule
		why   string
	}{
		"three failed tries":  {first: []pitest.Rule{fail, fail, fail}, why: "could not answer three times"},
		"90 minutes":          {ran: 2 * time.Second, first: []pitest.Rule{hang}, why: "the most a piece gets"},
		"ten dollars":         {cost: 1, first: []pitest.Rule{dear}, why: "a piece gets $1"},
		"second failed check": {check: "fixed", why: "check failed twice"},
		"split wrong": {first: []pitest.Rule{build(pitest.Rule{Reply: "Looked.\n\nSPLIT WRONG: it needs the file of another piece", Once: true})},
			why: "it needs the file of another piece"},
	} {
		t.Run(name, func(t *testing.T) {
			if c.ran == 0 {
				c.ran = time.Hour
			}
			if c.cost == 0 {
				c.cost = 100
			}
			shortLimits(t, c.ran, c.cost)
			gate, p2 := other(t)
			if name == "90 minutes" { // both would run that long
				p2.Until = ""
			}
			check, fixed := "true", filepath.Join(t.TempDir(), "fixed")
			if c.check != "" {
				check = "test -f '" + fixed + "' || test ! -f p1.txt"
			}
			good := build(pitest.Rule{Reply: "Built it."})
			r, lead := troubled(t, check, append(append([]pitest.Rule{}, c.first...), good, p2), pc(1), pc(2))
			x := r.stopped(1)
			r.turn(1)
			if why := r.goal().Goal.Pieces[0].Trouble; !strings.Contains(why, c.why) {
				t.Errorf("why: %q", why)
			}
			if x.Branch == "" || git(t, r.dir, "rev-parse", "--verify", x.Branch) == "" {
				t.Errorf("no branch kept: %q", x.Branch)
			}
			if r.said("end your hand-over with the line `SPLIT WRONG: why`") == 0 {
				t.Error("the brief does not explain SPLIT WRONG")
			}
			// The other piece goes on while the Lead has its turn.
			gate.Open()
			r.onGoalAlready(2)
			if r.goal().Lane != LaneBlocked || pending(r.goal()) != nil {
				t.Errorf("goal in %s", r.goal().Lane)
			}
			openGate(t, fixed)
			r.script(good)
			r.change(GoalChange{Retry: []string{"p1"}})
			lead.Open()
			r.card("merge")
			if p := r.goal().Goal.Pieces[0]; p.Trouble != "" || !p.Reached || r.piece(1).Ended != EndOnGoal {
				t.Errorf("piece after the retry: %+v, ended %q", p, r.piece(1).Ended)
			}
			if got := r.piece(1).Run; got.Ran >= c.ran.Seconds() || got.Spent >= c.cost {
				t.Errorf("counts not anew: %v s, $%v", got.Ran, got.Spent)
			}
		})
	}
}

func TestTheLimitsCountOnAfterARestart(t *testing.T) {
	for name, limit := range map[string]func(x *Item){
		"time": func(x *Item) { pieceLimits.ran = time.Duration((x.Run.Ran + 0.3) * float64(time.Second)) },
		"cost": func(x *Item) { pieceLimits.cost = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			shortLimits(t, time.Hour, 100)
			never := pitest.NewGate(t)
			r, _ := troubled(t, "true", []pitest.Rule{{Match: "Add p1 part", Reply: "Built it.", Until: never.File, Cost: 2}}, pc(1))
			waitFor(t, "work counted", func() bool { x := r.piece(1); return x.Run.Ran > 0.1 && x.Run.Spent >= 2 })
			var before *Item
			r.restart(func() {
				before = r.f.items[r.f.items["T-1"].Goal.Pieces[0].Task]
				limit(before)
			})
			r.stopped(1)
			if got := r.piece(1).Run; got.Spent < 2 || got.Ran <= 0.1 {
				t.Errorf("counts lost: %v s, $%v", got.Ran, got.Spent)
			}
			// Past its cost before it is sent again: what it was to be told
			// is kept.
			if name == "cost" && !slices.Contains(r.piece(1).Run.Notes, interrupted) {
				t.Errorf("notes lost: %q", r.piece(1).Run.Notes)
			}
		})
	}
}

// pieces is the goal's split as saved, to see that nothing changed.
func (r *goalRig) pieces() string {
	b, _ := json.Marshal(r.goal().Goal.Pieces)
	return string(b)
}

// wrong says the split is wrong in piece n's turns. It writes a file first,
// so the piece's branch holds something.
func wrong(n string) pitest.Rule {
	return pitest.Rule{Match: "Add " + n + " part", Reply: "SPLIT WRONG: cut badly", Once: true, Write: &pitest.Write{Path: "half-" + n + ".txt", Text: "half\n"}}
}

func TestARefusedChangeChangesNothing(t *testing.T) {
	g := pitest.NewGate(t)
	rules := append([]pitest.Rule{wrong("p1")}, parts(3, g.File)...)
	rules = append(rules, pitest.Rule{Match: "Add p2 part", Reply: "Built it."})
	// p2 finishes; p3 is at work.
	rules = append([]pitest.Rule{{Match: "Add p2 part", Reply: "Built it.", Write: &pitest.Write{Path: "p2.txt", Text: "p2\n"}}}, rules...)
	r, _ := troubled(t, "true", rules, pc(1), pc(2), pc(3))
	r.stopped(1)
	r.onGoalAlready(2)
	before, tasks := r.pieces(), taskCount(r.f)
	add := func(key string, files string, replaces string, needs ...string) []PieceAdd {
		p := pc(9, needs...)
		p.Key, p.Files = key, []string{files}
		return []PieceAdd{{Piece: p, Replaces: replaces}}
	}
	needs := func(n ...string) *[]string { return &n }
	for name, c := range map[string]struct {
		change GoalChange
		says   string
	}{
		"nothing":            {GoalChange{}, "Say what to do"},
		"retry finished":     {GoalChange{Retry: []string{"p2"}}, "finished"},
		"drop finished":      {GoalChange{Drop: []string{"p2"}}, "finished"},
		"change finished":    {GoalChange{Change: []PieceChange{{Key: "p2", What: "Else."}}}, "finished"},
		"replace finished":   {GoalChange{Add: add("p4", "p4.txt", "p2")}, "finished"},
		"unknown":            {GoalChange{Drop: []string{"p9"}}, "no piece p9"},
		"not in trouble":     {GoalChange{Retry: []string{"p3"}}, "not in trouble"},
		"key taken":          {GoalChange{Add: add("p1", "p4.txt", "")}, "taken"},
		"unknown need":       {GoalChange{Change: []PieceChange{{Key: "p1", Needs: needs("p9")}}}, "not one of the pieces"},
		"circle":             {GoalChange{Change: []PieceChange{{Key: "p1", Needs: needs("p3")}, {Key: "p3", Needs: needs("p1")}}}, "circle"},
		"old files shared":   {GoalChange{Change: []PieceChange{{Key: "p1", Files: []string{"p3.txt"}}}}, "could run together"},
		"new and old shared": {GoalChange{Add: add("p4", "p1.txt", "")}, "could run together"},
		"half good":          {GoalChange{Retry: []string{"p1"}, Drop: []string{"p2"}}, "finished"},
		"drop and retry":     {GoalChange{Retry: []string{"p1"}, Drop: []string{"p1"}}, "at once"},
		"replace and needed": {GoalChange{Add: add("p4", "p4.txt", "p1", "p1")}, "which it replaces"},
	} {
		_, err := r.f.GoalChange("lead", c.change)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.f.GoalChange("builder", GoalChange{Retry: []string{"p1"}}); err == nil {
		t.Error("a builder changed the pieces")
	}
	if after := r.pieces(); after != before || taskCount(r.f) != tasks || r.piece(1).Lane != LaneStopped {
		t.Errorf("changed:\n%s\n%s", before, after)
	}
}

func TestAPieceSplitAgainIsReplacedAndTheReportNamesIt(t *testing.T) {
	rules := append([]pitest.Rule{wrong("p1")}, parts(5, "")...)
	r, lead := troubled(t, "true", rules, pc(1), pc(2, "p1"), pc(3))
	r.stopped(1)
	r.turn(1)
	old := r.piece(1)
	r.change(GoalChange{Add: []PieceAdd{{Piece: pc(4), Replaces: "p1"}, {Piece: pc(5), Replaces: "p1"}}})
	if got := r.goal().Goal.Pieces[1].Needs; !slices.Equal(got, []string{"p4", "p5"}) {
		t.Errorf("p2 needs %v", got)
	}
	lead.Open()
	r.card("merge")
	it := r.goal()
	if x := item(t, r.f, old.ID); x.Lane != LaneDone || git(t, r.dir, "rev-parse", "--verify", x.Branch) == "" {
		t.Errorf("the dropped piece: %s, branch %q", x.Lane, x.Branch)
	}
	if !strings.Contains(it.Report, "Dropped from this goal") || !strings.Contains(it.Report, old.ID) {
		t.Errorf("report: %q", it.Report)
	}
	if !slices.ContainsFunc(pending(it).Evidence, func(s string) bool { return strings.Contains(s, old.ID) }) {
		t.Errorf("merge card: %q", pending(it).Evidence)
	}
	for _, c := range it.Run.Criteria {
		if c.Text == pc(1).Done {
			t.Error("the dropped piece is still a criterion")
		}
	}
	for _, f := range []string{"p2.txt", "p3.txt", "p4.txt", "p5.txt"} {
		if !r.has(it.Branch, f) {
			t.Errorf("%s is not on the goal", f)
		}
	}
}

func TestPiecesThatNeedADroppedOneWaitForItsReplacement(t *testing.T) {
	rules := append([]pitest.Rule{wrong("p1")}, parts(3, "")...)
	r, lead := troubled(t, "true", rules, pc(1), pc(2, "p1"))
	r.stopped(1)
	r.turn(1)
	if said := r.change(GoalChange{Drop: []string{"p1"}}); !strings.Contains(said, "p2 still needs it") {
		t.Errorf("said %q", said)
	}
	lead.Next()
	// Still open trouble: the Lead has another turn, and p2 waits.
	r.turn(2)
	if x := r.piece(2); x.Lane != LaneBlocked {
		t.Errorf("p2 in %s", x.Lane)
	}
	r.change(GoalChange{Add: []PieceAdd{{Piece: pc(3), Replaces: "p1"}}})
	lead.Open()
	r.card("merge")
	if !r.has(r.goal().Branch, "p2.txt") || !r.has(r.goal().Branch, "p3.txt") || r.has(r.goal().Branch, "p1.txt") {
		t.Error("the goal's branch is not as it should be")
	}
}

func TestAGoalFinishesWithoutADroppedPiece(t *testing.T) {
	rules := append([]pitest.Rule{wrong("p1")}, parts(2, "")...)
	r, lead := troubled(t, "true", rules, pc(1), pc(2))
	r.stopped(1)
	r.turn(1)
	r.change(GoalChange{Drop: []string{"p1"}})
	lead.Open()
	r.card("merge")
	it := r.goal()
	if !strings.Contains(it.Report, "Dropped from this goal") || len(it.Needs) != 1 {
		t.Errorf("needs %v, report %q", it.Needs, it.Report)
	}
	if slices.ContainsFunc(it.Run.Criteria, func(c Criterion) bool { return c.Text == pc(1).Done }) {
		t.Error("the dropped piece is still a criterion")
	}
}

func TestAChangedPieceAtWorkStartsAgainAndOneThatGainsANeedWaits(t *testing.T) {
	g := pitest.NewGate(t)
	rules := append([]pitest.Rule{wrong("p1"),
		{Match: "Write p2 anew", Reply: "Built it.", Until: g.File, Write: &pitest.Write{Path: "p2.txt", Text: "new\n"}},
	}, parts(3, g.File)...)
	r, lead := troubled(t, "true", rules, pc(1), pc(2), pc(3))
	r.stopped(1)
	r.turn(1)
	waitFor(t, "p2 and p3 at work", func() bool { return atWork(r.f) == 2 })
	r.script(append([]pitest.Rule{{Match: "Write p2 anew", Reply: "Built it.", Until: g.File, Write: &pitest.Write{Path: "p2.txt", Text: "new\n"}}}, parts(3, g.File)...)...)
	r.f.mu.Lock()
	asker := r.f.holder(r.f.items["T-1"].Goal.Pieces[1].Task)
	r.f.mu.Unlock()
	if _, err := r.f.AskOwner(asker.Copy, "Which colour?", nil, ""); err != nil {
		t.Fatal(err)
	}
	if pending(r.piece(2)) == nil {
		t.Fatal("no card on p2")
	}
	needs := []string{"p1"}
	r.change(GoalChange{Retry: []string{"p1"}, Change: []PieceChange{
		{Key: "p2", What: "Write p2 anew.", Files: []string{"p2.txt", "more.txt"}},
		{Key: "p3", Needs: &needs},
	}})
	if d := pending(r.piece(2)); d != nil {
		t.Errorf("p2's card is still open: %s", d.Question)
	}
	if x := r.piece(3); x.Lane != LaneBlocked {
		t.Errorf("p3 in %s: %s", x.Lane, x.Summary)
	}
	if x := r.piece(2); !strings.Contains(x.Run.Request, "Write p2 anew.") || !strings.Contains(x.Run.Request, "more.txt") {
		t.Errorf("p2 asks: %q", x.Run.Request)
	}
	lead.Open()
	g.Open()
	r.card("merge")
	if got := git(t, r.dir, "show", r.goal().Branch+":p2.txt"); got != "new" {
		t.Errorf("p2.txt: %q", got)
	}
	// p3 started on top of what p1 built.
	if !r.has(r.piece(3).Branch, "p1.txt") {
		t.Error("p3 did not take in the goal's branch")
	}
}

// eight is a goal of eight pieces, of which the first n say the split is wrong.
func eight(n int, gate string) (rules []pitest.Rule, pieces []Piece) {
	for i := 1; i <= n; i++ {
		rules = append(rules, pitest.Rule{Match: pc(i).Title, Reply: "SPLIT WRONG: cut badly", Until: gate + string(rune('0'+i))})
	}
	rules = append(rules, parts(8, gate)...)
	for i := 1; i <= 8; i++ {
		pieces = append(pieces, pc(i))
	}
	return rules, pieces
}

func TestTheOwnerIsAskedWhenTooManyPiecesNeedTheLead(t *testing.T) {
	for _, answer := range []string{"yes", "no", "other"} {
		t.Run(answer, func(t *testing.T) {
			gate := filepath.Join(t.TempDir(), "gate")
			rules, pieces := eight(3, gate)
			r, lead := troubled(t, "true", rules, pieces...)
			// A quarter of eight is two: that asks nobody.
			openGate(t, gate+"1")
			openGate(t, gate+"2")
			r.stopped(1)
			r.stopped(2)
			if pending(r.goal()) != nil {
				t.Fatal("asked at a quarter")
			}
			openGate(t, gate+"3")
			d := r.card("pieces")
			if !strings.Contains(d.Question, "3 of its 8 pieces") {
				t.Errorf("asks %q", d.Question)
			}
			if _, err := r.f.GoalChange("lead", GoalChange{Task: "T-1", Retry: []string{"p1"}}); err == nil || !strings.Contains(err.Error(), "paused") {
				t.Errorf("change while paused: %v", err)
			}
			if err := func() error { _, err := r.f.LeadAnswer(d.ID, "yes", "", false); return err }(); err == nil {
				t.Error("the Lead answered the owner's card")
			}
			// Turns under way finish; a piece that waits starts no more.
			r.restart()
			r.card("pieces")
			r.script(parts(8, gate)...)
			switch answer {
			case "no":
				r.answer(d, "no", "")
				waitFor(t, "the goal stopped", func() bool { return r.goal().Lane == LaneStopped })
				for n := 1; n <= 8; n++ {
					if x := r.piece(n); x.Branch == "" {
						t.Errorf("piece %d lost its branch", n)
					}
				}
			default:
				words := ""
				if answer == "other" {
					words = "Keep the pages apart."
				}
				r.answer(d, answer, words)
				waitFor(t, "the Lead's turn", func() bool { return sentWith(t, r.log, troubleAsk)+sentWith(t, r.log, "Keep the pages apart.") > 0 })
				if answer == "other" {
					waitFor(t, "the owner's words", func() bool { return sentWith(t, r.log, "The owner said about the pieces: Keep the pages apart.") > 0 })
				}
				lead.Open()
				waitFor(t, "every piece retried or asked", func() bool {
					d := pending(r.goal())
					return d != nil && d.Kind == "pieces"
				})
				// The same trouble did not ask again: this card is about the
				// Lead's two turns that settled nothing.
				if d := pending(r.goal()); !strings.Contains(d.Question, "still in trouble") {
					t.Errorf("asks %q", d.Question)
				}
			}
		})
	}
}

func TestTheOwnerIsAskedAfterTwoTurnsThatSettleNothing(t *testing.T) {
	for name, turn := range map[string]pitest.Rule{
		"settles nothing": {Match: troubleAsk, Reply: "I will think about it."},
		"fails":           {Match: troubleAsk, Fail: "500 overloaded"},
		"says nothing":    {Match: troubleAsk, Reply: ""},
	} {
		t.Run(name, func(t *testing.T) {
			rules := append([]pitest.Rule{turn, reportRule, wrong("p1")}, parts(2, "")...)
			r := startGoal(t, goalsBlueprint, "true", rules, pc(1), pc(2))
			d := r.card("pieces")
			if !strings.Contains(d.Question, "p1 is still in trouble after 2 turns") {
				t.Errorf("asks %q", d.Question)
			}
			if p := r.goal().Goal.Pieces[0]; p.Turns != 2 {
				t.Errorf("%d turns", p.Turns)
			}
			r.onGoalAlready(2)
		})
	}
}

func TestARestartLosesNoTrouble(t *testing.T) {
	rules := append([]pitest.Rule{wrong("p1")}, parts(2, "")...)
	r, lead := troubled(t, "true", rules, pc(1), pc(2))
	r.stopped(1)
	r.turn(1)
	// In the Lead's turn: it comes again.
	r.restart()
	r.turn(1)
	r.script(parts(2, "")...)
	r.change(GoalChange{Retry: []string{"p1"}})
	lead.Open()
	r.card("merge")

	// With nothing queued, as when rig-roll died between the two saves.
	t.Run("the turn was not saved", func(t *testing.T) {
		rules := append([]pitest.Rule{wrong("p1")}, parts(2, "")...)
		r, _ := troubled(t, "true", rules, pc(1), pc(2))
		r.stopped(1)
		r.turn(1)
		r.restart(func() {
			r.f.st.LeadQueue = nil
			r.f.saveState()
		})
		r.turn(1)
	})
}

func TestAHandEndsATroubleAndOtherTasksAreAsBefore(t *testing.T) {
	rules := append([]pitest.Rule{wrong("p1")}, parts(2, "")...)
	r, lead := troubled(t, "true", rules, pc(1), pc(2))
	x := r.stopped(1)
	r.turn(1)
	r.script(parts(2, "")...)
	// The owner continues the piece: it starts anew, and the Lead's turn
	// finds nothing to settle.
	if err := r.f.Continue(x.ID); err != nil {
		t.Fatal(err)
	}
	lead.Open()
	r.card("merge")
	if p := r.goal().Goal.Pieces[0]; p.Trouble != "" || countKind(r.goal(), "pieces") != 0 {
		t.Errorf("piece %+v", p)
	}

	t.Run("no goal", func(t *testing.T) {
		dir := project(t, linear, "analyst:spec", "builder:implement")
		pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "SPLIT WRONG: no"})
		f := open(t, dir)
		f.Say("lead", "Add a file", "")
		waitFor(t, "the run to finish", func() bool {
			c := item(t, f, "T-1")
			d := pending(c)
			return c.State == "done" || d != nil && d.Kind == "merge"
		})
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.pieceTrouble(f.items["T-1"], "no") || f.splitWrongLine(f.items["T-1"]) != "" {
			t.Error("a task that is no goal's piece is handled as one")
		}
	})
}

func TestAClashWhenAPieceStartsAgainIsCheckedForMarkers(t *testing.T) {
	// The first turn on the clash leaves the markers.
	leaves := pitest.Rule{Match: "Fix the merge conflict", Reply: "Looked.", Once: true}
	fixes := pitest.Rule{Match: "Fix the merge conflict", Reply: "Kept both.", Write: &pitest.Write{Path: "same.txt", Text: "p1\np2\n"}}
	rules := []pitest.Rule{leaves, fixes,
		{Match: "Add p1 part", Reply: "SPLIT WRONG: the same file", Once: true, Write: &pitest.Write{Path: "same.txt", Text: "p1\n"}},
		{Match: "Add p2 part", Reply: "Built it.", Write: &pitest.Write{Path: "same.txt", Text: "p2\n"}},
	}
	// No check command: only the look for markers stands between.
	r, lead := troubled(t, "", rules, pc(1), pc(2))
	r.stopped(1)
	r.turn(1)
	r.onGoalAlready(2)
	r.script(leaves, fixes, pitest.Rule{Match: "Add p1 part", Reply: "Built it."})
	r.change(GoalChange{Retry: []string{"p1"}})
	lead.Open()
	r.card("merge")
	if got := git(t, r.dir, "show", r.goal().Branch+":same.txt"); got != "p1\np2" {
		t.Errorf("same.txt on the goal: %q", got)
	}
	if r.said("conflict markers") == 0 {
		t.Error("the markers left were not sent back")
	}
}

func TestAHandMoveEndsATroubleAndItsCounts(t *testing.T) {
	shortLimits(t, time.Hour, 1)
	dear := pitest.Rule{Match: "Add p1 part", Reply: "Built it.", Until: filepath.Join(t.TempDir(), "never"), Cost: 2, Once: true}
	r, lead := troubled(t, "true", []pitest.Rule{dear}, pc(1))
	x := r.stopped(1)
	r.turn(1)
	waitFor(t, "the stopped piece's folder taken", func() bool {
		_, err := os.Stat(filepath.Join(r.f.dir, taskWork(x.ID)))
		return os.IsNotExist(err)
	})
	// The tidy-up takes a stopped piece's folder, so after the move its Pi
	// starts anew, having forgotten "once": give it the rule for after.
	r.script(pitest.Rule{Match: "Add p1 part", Reply: "Built it.", Write: &pitest.Write{Path: "p1.txt", Text: "p1\n"}})
	if _, err := r.f.MoveLaneByOwner(x.ID, LaneWaiting, HandMove{Seen: LaneStopped}); err != nil {
		t.Fatal(err)
	}
	if p := r.goal().Goal.Pieces[0]; p.Trouble != "" {
		t.Errorf("still in trouble: %q", p.Trouble)
	}
	lead.Open()
	r.card("merge")
	if got := r.piece(1).Run; got.Spent >= 1 {
		t.Errorf("counts not anew: $%v", got.Spent)
	}
}

func TestAStoppedGoalKeepsItsTroubleForLater(t *testing.T) {
	rules := append([]pitest.Rule{wrong("p1")}, parts(2, "")...)
	r, lead := troubled(t, "true", rules, pc(1), pc(2))
	r.stopped(1)
	r.turn(1)
	r.onGoalAlready(2)
	leads := r.log // the Lead's Pi goes on, and writes where it did
	r.stopAndContinue(lead.Next)
	// The Lead has its turn about the piece again.
	waitFor(t, "a new trouble turn", func() bool { return sentWith(t, leads, troubleAsk) >= 2 })
	if x := r.piece(1); x.Lane != LaneStopped || r.goal().Goal.Pieces[0].Trouble == "" {
		t.Errorf("p1 in %s", x.Lane)
	}
}
