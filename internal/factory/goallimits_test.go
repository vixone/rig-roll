package factory

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/plan"
)

// A goal rests at its limits and goes on: the spending cap, the account's
// usage limit, free memory and the account's window (goallimits.go).

// The clock and the free memory of this package's tests. Memory is unknown
// until a test sets it, so it holds nothing back.
var (
	clockAhead atomic.Int64 // nanoseconds
	fakeFree   atomic.Int64 // bytes; 0 is unknown, -1 none
)

func init() {
	limitClock = func() time.Time { return time.Now().Add(time.Duration(clockAhead.Load())) }
	readMemory = func() (int64, bool) {
		n := fakeFree.Load()
		return max(n, 0), n != 0
	}
}

// movedOn moves the limits' clock on for this test.
func movedOn(t *testing.T, f *Factory, d time.Duration) {
	t.Helper()
	t.Cleanup(func() { clockAhead.Store(0) })
	clockAhead.Add(int64(d))
	f.wakeScale()
}

// cappedGoal is startGoal with the plan card's numbers, and costs on turns.
func cappedGoal(t *testing.T, workers int, cap float64, rules []pitest.Rule, splitCost float64, pieces ...Piece) *goalRig {
	t.Helper()
	dir := project(t, goalsBlueprint, "builder:implement:1:10")
	sg, split := splitGate(t)
	split.Cost = splitCost
	r := &goalRig{t: t, dir: dir, rules: append(rules, split)}
	r.log = pitest.Use(t, r.rules...)
	r.open()
	d := planned(t, r.f, sg, pieces...)
	if err := r.f.AnswerWith(d.ID, "yes", "", false, PlanAnswer{Workers: &workers, Cap: &cap}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the pieces", func() bool { return len(pieceTasks(t, r.f, "T-1")) == len(pieces) })
	return r
}

func (r *goalRig) asked(sub string) int { return sentWith(r.t, r.log, sub) }

func (r *goalRig) waitSaid(sub string, n int) {
	r.t.Helper()
	waitFor(r.t, sub, func() bool { return r.asked(sub) >= n })
}

func (r *goalRig) pieceDone(n int) bool { return r.piece(n).Lane == LaneDone }

func openCaps(it *Item) (n int) {
	for _, d := range it.Decisions {
		if d.Kind == "cap" && d.Answer == "" && !d.Withdrawn {
			n++
		}
	}
	return n
}

// costly are the builder's turns for pieces 1 to n, each with its cost and
// its own gate.
func costly(t *testing.T, costs ...float64) ([]pitest.Gate, []pitest.Rule) {
	var gates []pitest.Gate
	rules := []pitest.Rule{reportRule}
	for i, c := range costs {
		g := pitest.NewGate(t)
		gates = append(gates, g)
		rule := parts(i+1, g.File)[0]
		rule.Cost = c
		rules = append(rules, rule)
	}
	return gates, rules
}

func TestAtTheCapNoNewTurnStartsAndTheOwnersYesGoesOn(t *testing.T) {
	g, rules := costly(t, 1.5, 0, 0)
	r := cappedGoal(t, 1, 2, rules, 1, pc(1), pc(2), pc(3))
	r.waitSaid("Add p1 part", 1)
	g[0].Open() // the turn under way finishes, past the cap
	d := r.card("cap")
	waitFor(t, "piece 1 merged", func() bool { return r.pieceDone(1) })
	// The Lead's split turn counts too.
	if got := r.goal().GoalSpent; got < 2.5 || got > 2.51 {
		t.Fatal("spent", got)
	}
	all := ""
	waitFor(t, "the card without piece 1", func() bool {
		d = r.card("cap")
		all = d.Question + " " + strings.Join(d.Evidence, " ")
		return !strings.Contains(all, "p1 ·")
	})
	for _, want := range []string{"$2.50", "$2 ", "p2", "p3"} {
		if !strings.Contains(all, want) {
			t.Fatalf("the card does not say %q: %s", want, all)
		}
	}
	if d.Plan == nil || d.Plan.Cap != 4 {
		t.Fatalf("proposed %+v", d.Plan)
	}
	waitFor(t, "piece 2 held", func() bool { return strings.Contains(r.piece(2).Summary, "spending cap") })
	if r.asked("Add p2 part") != 0 {
		t.Fatal("a turn started past the cap")
	}
	line, _ := func() (string, string) { r.f.mu.Lock(); defer r.f.mu.Unlock(); return r.f.heldLine() }()
	if !strings.Contains(line, "spending cap") {
		t.Fatal("held line: " + line)
	}
	// The Lead's turns about the goal wait too; the owner's words do not.
	r.f.mu.Lock()
	trouble := r.f.heldTurn(&LeadTurn{Task: "T-2", Kind: "trouble"})
	owner := r.f.heldTurn(&LeadTurn{Task: "T-1", Kind: "owner", Owner: true})
	r.f.mu.Unlock()
	if !trouble || owner {
		t.Fatal("Lead turns held:", trouble, owner)
	}
	if _, err := r.f.LeadAnswer(d.ID, "yes", "", false); err == nil {
		t.Fatal("the Lead answered the cap card")
	}
	low := 2.0
	if err := r.f.AnswerWith(d.ID, "yes", "", false, PlanAnswer{Cap: &low}); err == nil {
		t.Fatal("a cap below what is spent was taken")
	}
	if err := r.f.AnswerWith(d.ID, "other", "do less", false); err == nil {
		t.Fatal("words were taken")
	}
	phone := r.f.PhoneCards()
	if len(phone) != 1 || phone[0].Kind != "Spending cap" || phone[0].Words {
		t.Fatalf("on the phone: %+v", phone)
	}
	r.restart()
	d2 := r.card("cap")
	if d2.ID != d.ID || openCaps(r.goal()) != 1 || r.goal().GoalSpent < 2.5 {
		t.Fatalf("after a restart: %s, %d cards", d2.ID, openCaps(r.goal()))
	}
	time.Sleep(200 * time.Millisecond)
	if r.asked("Add p2 part") != 0 {
		t.Fatal("a turn started after the restart")
	}
	g[1].Open()
	g[2].Open()
	r.answer(d2, "yes", "") // the number proposed, as the phone sends it
	waitFor(t, "the other pieces", func() bool { return r.pieceDone(2) && r.pieceDone(3) })
	if got := r.goal().Goal.Cap; got != 4 {
		t.Fatal("cap", got)
	}
}

// The sum is the goal's own counter: a piece tried again or dropped takes
// nothing out of it, and what its session still costs is added.
func TestARetriedOrDroppedPieceStillCounts(t *testing.T) {
	g, rules := costly(t, 1.5, 0)
	r := cappedGoal(t, 1, 100, rules, 1, pc(1), pc(2))
	g[0].Open()
	waitFor(t, "piece 1 merged", func() bool { return r.pieceDone(1) })
	x := r.piece(1)
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	goal, piece := r.f.items["T-1"], r.f.items[x.ID]
	countAnew(piece)
	goal.Goal.Pieces[0].Dropped = true
	if got := goal.GoalSpent; got < 2.5 || got > 2.51 {
		t.Fatal("after try again and drop, spent", got)
	}
	r.f.billGoal(r.f.member("builder"), "builder-"+x.ID, 0.5)
	if got := goal.GoalSpent; got < 3 || got > 3.01 {
		t.Fatal("with the dropped piece's late cost, spent", got)
	}
}

func TestAtTheCapTheReportWaitsAndNoStopsTheGoal(t *testing.T) {
	g, rules := costly(t, 3)
	r := cappedGoal(t, 2, 2, rules, 0, pc(1))
	g[0].Open()
	d := r.card("cap")
	waitFor(t, "the goal held", func() bool { return strings.Contains(r.goal().Summary, "spending cap") || pending(r.goal()) != nil })
	waitFor(t, "piece 1 merged", func() bool { return r.pieceDone(1) })
	time.Sleep(500 * time.Millisecond)
	if r.asked(reportAsk) != 0 {
		t.Fatal("the report was asked past the cap")
	}
	notRepaired(t, r)
	r.answer(d, "no", "")
	waitFor(t, "the goal stopped", func() bool { return r.goal().Lane == LaneStopped })
	if !r.has(r.goal().Branch, "p1.txt") {
		t.Fatal("the work was not kept")
	}
	if err := r.f.Continue("T-1"); err != nil {
		t.Fatal(err)
	}
	d = r.card("cap")
	r.answer(d, "yes", "")
	r.waitSaid(reportAsk, 1)
}

// notRepaired says that the watchdog takes a task held at a limit for one
// that waits, not for a lost one.
func notRepaired(t *testing.T, r *goalRig) {
	t.Helper()
	// The passes below run with no time between them, so a task caught
	// between two steps would count as lost: wait until none is, and keep the
	// lock. A lost one never passes, and the wait fails.
	waitFor(t, "every task accounted for", func() bool {
		r.f.mu.Lock()
		for _, it := range r.f.items {
			if !isTask(it) || it.Lane == "" {
				continue
			}
			if ok, _ := r.f.proofOf(it); !ok {
				r.f.mu.Unlock()
				return false
			}
		}
		return true
	})
	defer r.f.mu.Unlock()
	for range 3 {
		r.f.watchOnce()
	}
	for _, it := range r.f.items {
		if it.Repairs != 0 {
			t.Fatalf("%s was repaired %d times in %s: %s", it.ID, it.Repairs, it.Lane, it.Summary)
		}
	}
}

// stageBrief is in a stage's brief and in no other prompt.
const stageBrief = "of the blueprint, recorded as"

// limitOf is what a task's own page says of its goal's limit.
func (r *goalRig) limitOf(id string) string {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	return r.f.summaryOf(r.f.items[id]).Limit
}

// restingGoal waits until the goal rests and checks that the page says so.
func restingGoal(t *testing.T, r *goalRig) {
	t.Helper()
	waitFor(t, "the goal resting", func() bool { return strings.HasPrefix(r.goal().Summary, "Resting until ") })
	line, _ := func() (string, string) { r.f.mu.Lock(); defer r.f.mu.Unlock(); return r.f.heldLine() }()
	if !strings.Contains(line, "Resting until ") {
		t.Fatal("held line: " + line)
	}
	// A piece already merged waits for nothing.
	for _, id := range []string{"T-1", "T-2"} {
		if why, done := r.limitOf(id), item(t, r.f, id).Lane == LaneDone; strings.HasPrefix(why, "Resting until ") == done {
			t.Fatalf("%s's page: %q, done %v", id, why, done)
		}
	}
}

const chatGPTLimit = "You have hit your ChatGPT usage limit (plus plan). Try again in ~5 min."

func TestAtChatGPTsLimitTheGoalRestsAndTheTurnGoesOn(t *testing.T) {
	rules := append([]pitest.Rule{reportRule, {Match: "Add p1 part", Fail: chatGPTLimit, Once: true}}, parts(1, "")...)
	r := startGoal(t, goalsBlueprint, "", rules, pc(1))
	restingGoal(t, r)
	r.rules = slices.Delete(r.rules, 1, 2) // the account is over its limit no more
	waitFor(t, "the piece held", func() bool { return strings.HasPrefix(r.piece(1).Summary, "Resting until ") })
	time.Sleep(300 * time.Millisecond)
	x := r.piece(1)
	if x.Lane == LaneStopped || x.Failed || x.Run.Visits["build"] != 1 || r.asked("Add p1 part") != 1 {
		t.Fatalf("lane %s, visits %v, asked %d", x.Lane, x.Run.Visits, r.asked("Add p1 part"))
	}
	if p := r.goal().Goal.Pieces[0]; p.Trouble != "" || p.Reached {
		t.Fatal("the Lead got the piece: " + p.Trouble)
	}
	notRepaired(t, r)
	r.restart()
	restingGoal(t, r)
	notRepaired(t, r)
	time.Sleep(300 * time.Millisecond)
	if r.asked("Add p1 part") != 0 {
		t.Fatal("asked while resting")
	}
	movedOn(t, r.f, 6*time.Minute)
	waitFor(t, "the piece merged", func() bool { return r.pieceDone(1) })
	if r.asked("cut off by the account's usage limit") != 1 {
		t.Fatal("the turn was not carried on")
	}
	if v := r.piece(1).Run.Visits["build"]; v != 1 {
		t.Fatal("visits", v)
	}
}

// claude gives f a plan store that shows Anthropic's 5-hour window at use.
func claude(t *testing.T, f *Factory, use string) {
	t.Helper()
	dir := t.TempDir()
	s := plan.Open(filepath.Join(dir, "plan.json"), dir, nil)
	s.Now = func() time.Time { return limitClock() }
	t.Setenv("ANTHROPIC_OAUTH_TOKEN", "t")
	f.mu.Lock()
	f.opt.Plan = s
	f.mu.Unlock()
	windowAt(t, f, use)
}

func windowAt(t *testing.T, f *Factory, use string) {
	t.Helper()
	h := LimitHeaders{Provider: "anthropic", Model: "claude-opus-5-5", Headers: map[string]string{
		"anthropic-ratelimit-unified-5h-utilization": use,
		"anthropic-ratelimit-unified-5h-reset":       unixAfter(time.Hour),
	}}
	f.planSeen(h)
	f.wakeScale()
}

func unixAfter(d time.Duration) string {
	return strconv.FormatInt(limitClock().Add(d).Unix(), 10)
}

func TestAtClaudesLimitTheLeadsTurnIsKeptAndSentAgain(t *testing.T) {
	g := pitest.NewGate(t)
	rules := append([]pitest.Rule{{Match: reportAsk, Fail: fable429, Once: true}, reportRule}, parts(1, g.File)...)
	r := startGoal(t, goalsBlueprint, "", rules, pc(1))
	claude(t, r.f, "1.0")
	g.Open()
	restingGoal(t, r)
	time.Sleep(300 * time.Millisecond)
	if r.asked(reportAsk) != 1 {
		t.Fatal("asked", r.asked(reportAsk))
	}
	r.rules = slices.Delete(r.rules, 0, 1) // the account is over its limit no more
	r.restart()
	restingGoal(t, r)
	notRepaired(t, r)
	movedOn(t, r.f, 2*time.Hour)
	r.waitSaid(reportAsk, 1)
	r.waitSaid("cut off by the account's usage limit", 1)
	waitFor(t, "the merge card", func() bool { d := pending(r.goal()); return d != nil && d.Kind == "merge" })
}

func TestAShortLimitWithNoFullWindowIsTriedAgainAsBefore(t *testing.T) {
	g := pitest.NewGate(t)
	rules := append([]pitest.Rule{reportRule, {Match: "Add p1 part", Fail: fable429, Once: true}}, parts(1, g.File)...)
	r := startGoal(t, goalsBlueprint, "", rules, pc(1))
	r.waitSaid("Add p1 part", 2)
	if r.goal().RestUntil != "" {
		t.Fatal("rests")
	}
	g.Open()
	waitFor(t, "the piece merged", func() bool { return r.pieceDone(1) })
}

func heldSays(r *goalRig, sub string) func() bool {
	return func() bool {
		r.f.wakeScale()
		r.f.mu.Lock()
		defer r.f.mu.Unlock()
		line, _ := r.f.heldLine()
		return strings.Contains(line, sub) && strings.Contains(r.f.items["T-1"].Summary, sub)
	}
}

func TestNoWorkerStartsWhileMemoryIsShort(t *testing.T) {
	t.Cleanup(func() { fakeFree.Store(0) })
	fakeFree.Store(-1)
	g := pitest.NewGate(t)
	r := startGoal(t, goalsBlueprint, "", append([]pitest.Rule{reportRule}, parts(3, g.File)...), pc(1), pc(2), pc(3))
	const why = "free memory is below 0.5 GB"
	waitFor(t, "the reason on the page", heldSays(r, why))
	if r.asked(stageBrief) != 0 {
		t.Fatal("a worker started")
	}
	r.restart()
	waitFor(t, "still held", heldSays(r, why))
	if r.asked(stageBrief) != 0 {
		t.Fatal("a worker started after the restart")
	}
	notRepaired(t, r)
	fakeFree.Store(workerMemory + workerMemory/2) // room for one
	waitFor(t, "one worker", func() bool { r.f.wakeScale(); return r.asked(stageBrief) == 1 })
	time.Sleep(300 * time.Millisecond)
	if n := r.asked(stageBrief); n != 1 {
		t.Fatal("workers", n)
	}
	fakeFree.Store(100 * workerMemory)
	waitFor(t, "all three", func() bool { r.f.wakeScale(); return r.asked(stageBrief) == 3 })
	waitFor(t, "the reason gone", func() bool { r.f.wakeScale(); return !heldSays(r, why)() })
	g.Open()
}

func TestNoWorkerStartsAtNinetyPercentOfTheWindow(t *testing.T) {
	sg := pitest.NewGate(t)
	g := pitest.NewGate(t)
	dir := project(t, goalsBlueprint, "builder:implement:1:10")
	r := &goalRig{t: t, dir: dir, rules: append([]pitest.Rule{reportRule, {Match: "Split it into pieces", Reply: "Filed.", Until: sg.File}}, parts(1, g.File)...)}
	r.log = pitest.Use(t, r.rules...)
	r.open()
	claude(t, r.f, "0.92")
	model := opus
	if err := r.f.PatchMember("builder", MemberPatch{Model: &model}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the window read", func() bool {
		r.f.wakeScale()
		r.f.mu.Lock()
		defer r.f.mu.Unlock()
		return r.f.limits.windows["anthropic"] == 92
	})
	d := planned(t, r.f, sg, pc(1))
	r.answer(d, "yes", "")
	waitFor(t, "the reason on the page", heldSays(r, "5-hour window is at 92%"))
	if r.asked(stageBrief) != 0 {
		t.Fatal("a worker started")
	}
	windowAt(t, r.f, "0.5")
	waitFor(t, "the worker", func() bool { r.f.wakeScale(); return r.asked(stageBrief) == 1 })
	g.Open()
}

// spendPast puts the goal over its cap, as a turn's cost would.
func (r *goalRig) spendPast() {
	r.f.mu.Lock()
	r.f.items["T-1"].Goal.Cap, r.f.items["T-1"].GoalSpent = 2, 3
	r.f.mu.Unlock()
	r.f.wakeScale()
}

// The report turn crosses the cap: only the merge is left, so no card stays.
func TestTheCapCardGoesWhenOnlyTheMergeIsLeft(t *testing.T) {
	g := pitest.NewGate(t)
	report := reportRule
	report.Until = g.File
	r := startGoal(t, goalsBlueprint, "", append([]pitest.Rule{report}, parts(1, "")...), pc(1))
	r.waitSaid(reportAsk, 1)
	r.spendPast()
	d := r.card("cap")
	g.Open()
	r.card("merge")
	waitFor(t, "the cap card gone", func() bool { return openCaps(r.goal()) == 0 })
	for _, x := range r.goal().Decisions {
		if x.ID == d.ID && !x.Withdrawn {
			t.Fatal("the cap card was not withdrawn")
		}
	}
}

// The goal's own review is a turn like any other: it waits at the cap.
func TestAtTheCapTheGoalsReviewWaits(t *testing.T) {
	g := pitest.NewGate(t)
	rules := append([]pitest.Rule{reportRule, {Match: `Stage "review"`, Reply: "Read it.\nVERDICT: ready"}}, parts(1, g.File)...)
	r := startGoal(t, goalsReviewed, "", rules, pc(1))
	r.waitSaid("Add p1 part", 1)
	r.spendPast()
	d := r.card("cap")
	g.Open()
	waitFor(t, "piece 1 merged", func() bool { return r.pieceDone(1) })
	waitFor(t, "the goal at its review", func() bool {
		run := r.goal().Run
		return run.Step == "work" && run.Stage == "review"
	})
	time.Sleep(500 * time.Millisecond) // a review that did not wait would be asked by now
	before := r.asked(`Stage \"review\"`)
	r.answer(d, "yes", "")
	r.waitSaid(`Stage \"review\"`, before+1)
	r.card("merge")
}

// A limit that ended while rig-roll was down leaves no stale line: a rest
// that is over, and memory that is free again.
func TestALimitGoneOverARestartLeavesNoStaleLine(t *testing.T) {
	gone := func(t *testing.T, r *goalRig, said string) {
		t.Helper()
		waitFor(t, "the line gone", func() bool {
			r.f.wakeScale()
			return !strings.Contains(r.goal().Summary, said)
		})
		if it := r.goal(); it.Run.Step != "goal" {
			t.Fatal("the goal moved on, which hides the line: " + it.Run.Step)
		}
	}
	t.Run("rest", func(t *testing.T) {
		g := pitest.NewGate(t)
		rules := []pitest.Rule{reportRule, {Match: "cut off by the account's usage limit", Reply: "Done.", Until: g.File}, {Match: "Add p1 part", Fail: chatGPTLimit, Once: true}}
		r := startGoal(t, goalsBlueprint, "", rules, pc(1))
		restingGoal(t, r)
		t.Cleanup(func() { clockAhead.Store(0) })
		r.restart(func() { clockAhead.Add(int64(6 * time.Minute)) })
		gone(t, r, "Resting until")
	})
	t.Run("memory", func(t *testing.T) {
		g := pitest.NewGate(t)
		t.Cleanup(func() { fakeFree.Store(0) })
		fakeFree.Store(-1)
		dir := project(t, goalsBlueprint, "builder:implement:1:10")
		sg, split := splitGate(t)
		r := &goalRig{t: t, dir: dir, rules: append(parts(1, g.File), split)}
		r.log = pitest.Use(t, r.rules...)
		r.open()
		r.answer(planned(t, r.f, sg, pc(1)), "yes", "")
		waitFor(t, "the reason on the page", heldSays(r, "starts no more workers"))
		r.restart(func() { fakeFree.Store(100 * workerMemory) })
		gone(t, r, "starts no more workers")
	})
}

// A member's own chat after a goal's piece is not the goal's: at a model's
// limit it still moves to the fallback.
func TestAChatAfterAPieceStillFallsBack(t *testing.T) {
	rules := append([]pitest.Rule{reportRule, {Match: "Hello there", Fail: fable429, Model: fable}}, parts(1, "")...)
	r := startGoal(t, goalsBlueprint, "", rules, pc(1))
	r.card("merge")
	on, model := true, fable
	if err := r.f.PatchConfig(ConfigPatch{ModelFallback: &FallbackPatch{Model: fable, Fallback: ptrS(opus), On: &on}}); err != nil {
		t.Fatal(err)
	}
	if err := r.f.PatchMember("builder", MemberPatch{Model: &model}); err != nil {
		t.Fatal(err)
	}
	claude(t, r.f, "1.0")
	r.f.Say("builder", "Hello there", "")
	waitFor(t, "the answer", func() bool {
		b := r.f.Member("builder")
		b.mu.Lock()
		defer b.mu.Unlock()
		return !b.busy && b.lastErr != ""
	})
	r.f.Say("builder", "And again", "")
	waitFor(t, "the fallback", func() bool {
		return slices.ContainsFunc(r.f.Since(0), func(e Event) bool { return strings.Contains(e.Text, "Builder now runs on Opus 5.5") })
	})
}

func TestATaskThatIsNoGoalDoesNotRest(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	f.mu.Lock()
	defer f.mu.Unlock()
	it := &Item{Kind: "conversation", ID: "T-9"}
	f.items[it.ID] = it
	defer delete(f.items, it.ID)
	if f.restTurn(it.ID, f.member("builder"), chatGPTLimit) || it.RestUntil != "" {
		t.Fatal("a task that is no goal rests")
	}
}
