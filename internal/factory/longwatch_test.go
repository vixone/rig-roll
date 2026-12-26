package factory

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// longRig is a team whose first task is at its build stage, held there by a
// gate, with a fake clock for the looks. The test makes each pass itself,
// and the Lead takes its turns only once lead() was called.
type longRig struct {
	t         *testing.T
	f         *Factory
	id        string
	off       atomic.Int64 // the clock, past t0
	t0        time.Time
	build     pitest.Gate
	log       string
	dir       string
	leadTurns bool
}

// newLongRig is a rig with the Lead's answer to a look; set, when given,
// changes the task before its build stage starts.
func newLongRig(t *testing.T, answer pitest.Rule, set func(it *Item)) *longRig {
	t.Helper()
	r := &longRig{t: t, t0: time.Now().Truncate(time.Second), build: pitest.NewGate(t)}
	oldNow, oldEvery := longNow, watchEvery
	t.Cleanup(func() { longNow, watchEvery = oldNow, oldEvery })
	watchEvery = time.Hour
	longNow = func() time.Time { return r.t0.Add(time.Duration(r.off.Load())) }
	r.dir = project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	answer.Match = "· long]"
	r.log = pitest.Use(t, answer,
		pitest.Rule{Match: lookSteerMark, Reply: "Hand-over after the steer."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Hand-over before the steer.", Until: r.build.File})
	r.f = heldOpen(t, r.dir)
	r.id = newTask(r.f, "Fix the brittle tests")
	hand(t, r.f, r.id, LaneBuilding, HandMove{})
	if set != nil {
		r.set(set)
	}
	t.Cleanup(r.build.Open)
	r.f.engine.Add(1)
	go r.f.loop()
	r.f.wakeEngine()
	waitFor(t, "the build stage", func() bool { return strings.Contains(r.prompts(), "Stage \\\"build\\\"") && r.holder() != nil })
	r.pass()
	return r
}

func (r *longRig) holder() *Member {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	if m := r.f.holder(r.id); m != nil && m.Busy() {
		return m
	}
	return nil
}

func (r *longRig) prompts() string {
	b, _ := os.ReadFile(r.log)
	return string(b)
}

func (r *longRig) pass() { r.f.watchLong() }

// work lets d go by, with a pass every 30 seconds.
func (r *longRig) work(d time.Duration) {
	for ; d > 0; d -= 30 * time.Second {
		r.off.Add(int64(min(d, 30*time.Second)))
		r.pass()
	}
}

func (r *longRig) set(do func(it *Item)) {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	do(r.f.items[r.id])
}

func (r *longRig) looks() []LeadTurn {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	var out []LeadTurn
	for _, x := range r.f.st.LeadQueue {
		if x.Kind == "long" {
			out = append(out, *x)
		}
	}
	return out
}

// why fails unless one look is queued, with each of the words as its reason.
func (r *longRig) why(words ...string) {
	r.t.Helper()
	l := r.looks()
	if len(l) != 1 {
		r.t.Fatalf("looks queued: %d, want 1", len(l))
	}
	for _, w := range words {
		if !strings.Contains(l[0].Long.Why, w) {
			r.t.Fatalf("why %q lacks %q", l[0].Long.Why, w)
		}
	}
}

func (r *longRig) none(when string) {
	r.t.Helper()
	if l := r.looks(); len(l) != 0 {
		r.t.Fatalf("%s: a look was queued: %s", when, l[0].Long.Why)
	}
}

// again waits until the Lead was given a second look, for words. Once lead()
// was called the Lead takes a queued look at once, so the queue does not tell.
func (r *longRig) again(words string) {
	r.t.Helper()
	const mark = "Why this look: "
	waitFor(r.t, "a second look for "+words, func() bool {
		p := r.prompts()
		why, _, _ := strings.Cut(p[strings.LastIndex(p, mark)+1:], "Is the work")
		return strings.Count(p, mark) == 2 && strings.Contains(why, words)
	})
}

// lead has the Lead take what is queued and waits until no look is left.
func (r *longRig) lead() {
	r.t.Helper()
	if !r.leadTurns {
		r.leadTurns = true
		r.f.engine.Add(1)
		go r.f.leadLoop()
	}
	r.f.kickLead()
	waitFor(r.t, "the look to end", func() bool { return len(r.looks()) == 0 })
}

// lines are the looks' lines in the task's chat.
func (r *longRig) lines() []string {
	var out []string
	r.set(func(it *Item) {
		for _, b := range it.Blocks {
			if b.Who == "rig-roll" && (strings.HasPrefix(b.Text, "The Lead looked at this") || strings.Contains(b.Text, "after a look at")) {
				out = append(out, b.Text)
			}
		}
	})
	return out
}

func (r *longRig) line(words string) {
	r.t.Helper()
	waitFor(r.t, "the line "+words, func() bool { return strings.Contains(strings.Join(r.lines(), "\n"), words) })
	if l := r.lines(); len(l) != 1 {
		r.t.Fatalf("lines of one look: %d: %q", len(l), l)
	}
}

func (r *longRig) watch() LongWatch {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	return *r.f.st.Long[r.id]
}

func TestALongStageGetsOneLookForEachStretch(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "All fine.\nLOOK: go on 45"}, nil)
	r.work(29 * time.Minute)
	r.none("after 29 minutes")
	r.work(90 * time.Second)
	r.why("the build stage has been worked on for 30 minutes")
	r.work(40 * time.Minute)
	r.why("30 minutes") // still the one
	r.lead()
	r.line("after 70 minutes in build: go on. Next look after 45 minutes more of work.")
	r.work(44 * time.Minute)
	r.none("44 minutes after go on 45")
	r.work(2 * time.Minute)
	r.again("stage has been worked on")
	if !strings.Contains(r.prompts(), "· long]") {
		t.Fatal("the Lead was not given its turn")
	}
}

func TestALongCommandGetsOneLook(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: go on"}, nil)
	m := r.holder()
	m.openCall("c1", "bash", map[string]any{"command": "go test ./... -count=10"})
	r.work(9*time.Minute + 30*time.Second)
	r.none("a command of 9 minutes")
	r.work(time.Minute)
	r.why("one command has run for 10 minutes: go test ./... -count=10")
	r.lead()
	r.work(15 * time.Minute)
	r.none("the same command again")
	if !strings.Contains(r.prompts(), "go test ./... -count=10, since ") {
		t.Fatal("the turn does not name the running command")
	}
}

// back is a task that was sent back twice, and is at build for the third time.
func back(it *Item) {
	for _, s := range []string{"build", "review", "build", "review", "build", "review"} {
		it.Run.Log = append(it.Run.Log, StageRun{Stage: s, Seconds: 60})
	}
}

func TestAThirdReturnGetsOneLook(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: go on"}, back)
	r.why("it has been sent back 3 times")
	r.lead()
	// A further stage of the task has no second look for its returns.
	r.set(func(it *Item) { it.Run.Log = append(it.Run.Log, StageRun{Stage: "build"}) })
	r.work(5 * time.Minute)
	r.none("the returns again")
}

func TestALookWaitsBehindTheOwnersMessages(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: go on"}, nil)
	r.work(31 * time.Minute)
	r.f.queueLeadNote("", "owner", "How is it going?", "", true, nil)
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	order := r.f.leadOrder()
	if len(order) != 2 || order[0].Kind != "owner" || order[1].Kind != "long" {
		t.Fatalf("order: %v", order)
	}
	if w := r.f.leadWaitOf(r.id); w != "" {
		t.Fatalf("a look holds nothing up, yet the task says %q", w)
	}
}

func TestTimeThatIsNotWorkDoesNotCount(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: go on"}, nil)
	r.work(20 * time.Minute)
	m := r.holder()
	rests := func(when string, on, off func()) {
		t.Helper()
		was := r.watch().Worked
		on()
		r.work(40 * time.Minute)
		off()
		r.none(when)
		if got := r.watch().Worked; got != was {
			t.Fatalf("%s: counted %v seconds", when, got-was)
		}
	}
	mu := func(do func()) func() {
		return func() {
			r.f.mu.Lock()
			defer r.f.mu.Unlock()
			do()
		}
	}
	rests("a restart's hold", func() { r.f.SetHold(true) }, func() { r.f.SetHold(false) })
	rests("a held team", mu(func() { r.f.st.Held = true }), mu(func() { r.f.st.Held = false }))
	rests("a held copy", func() { m.mu.Lock(); m.held = true; m.mu.Unlock() }, func() { m.mu.Lock(); m.held = false; m.mu.Unlock() })
	day := today()
	rests("the spend limit", mu(func() { r.f.st.Spend[day] += 1000 }), mu(func() { r.f.st.Spend[day] -= 1000 }))
	rests("a goal's limit", mu(func() { r.f.limits.short = map[string]string{r.id: "no room"} }), mu(func() { r.f.limits.short = map[string]string{} }))
	fresh := false
	rests("an open question", mu(func() {
		it := r.f.items[r.id]
		fresh, it.Run.Fresh, it.Run.Asking = it.Run.Fresh, false, true
		it.Decisions = append(it.Decisions, &Decision{ID: "D-99", Kind: "ask", Stage: "build", Question: "Which?"})
	}), mu(func() {
		it := r.f.items[r.id]
		it.Run.Fresh, it.Run.Asking, it.Decisions = fresh, false, it.Decisions[:len(it.Decisions)-1]
	}))
	// A restart: the first pass after it adds nothing.
	was := r.watch().Worked
	r.off.Add(int64(5 * time.Hour))
	mu(func() { r.f.longAt = time.Time{} })()
	r.pass()
	if got := r.watch().Worked; got != was {
		t.Fatalf("a restart counted %v seconds", got-was)
	}
	r.work(11 * time.Minute)
	r.why("30 minutes")
}

func TestTheTimeWorkedSurvivesARestart(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: go on"}, nil)
	r.work(20 * time.Minute)
	r.build.Open()
	r.f.Close()
	f := heldOpen(t, r.dir)
	f.mu.Lock()
	defer f.mu.Unlock()
	if w := f.st.Long[r.id]; w == nil || w.Worked < 1200 {
		t.Fatalf("watch after a restart: %+v", w)
	}
}

func TestNoLookAtATaskThatMovedOn(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: go on"}, nil)
	r.work(31 * time.Minute)
	r.why("30 minutes")
	r.set(func(it *Item) { it.Run.Log = append(it.Run.Log, StageRun{Stage: "build"}) })
	r.lead()
	if strings.Contains(r.prompts(), "· long]") || len(r.lines()) != 0 {
		t.Fatal("the Lead was given a look at a stage that is over")
	}
}

func TestAnAnswerForATaskThatMovedOnDoesNothing(t *testing.T) {
	gate := pitest.NewGate(t)
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: stop: too long", Until: gate.File}, nil)
	r.work(31 * time.Minute)
	r.f.engine.Add(1)
	r.leadTurns = true
	go r.f.leadLoop()
	r.f.kickLead()
	waitFor(t, "the Lead's turn", func() bool { return strings.Contains(r.prompts(), "· long]") })
	r.set(func(it *Item) { it.Run.Log = append(it.Run.Log, StageRun{Stage: "build"}) })
	gate.Open()
	r.line("said stop, but it had moved on by then, so nothing was done.")
	if l := laneOfTask(r.f, r.id); l != LaneBuilding {
		t.Fatalf("lane %s", l)
	}
}

func TestNoAnswerOrAWrongFormGoesOn(t *testing.T) {
	for name, answer := range map[string]pitest.Rule{
		"no answer":  {Reply: ""},
		"wrong form": {Reply: "Looks slow. LOOK: maybe"},
		"failed":     {Fail: "401 authentication_error: invalid x-api-key"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newLongRig(t, answer, nil)
			r.work(31 * time.Minute)
			r.lead()
			r.line("no readable answer, so it goes on. Next look after 30 minutes more of work.")
			if r.holder() == nil {
				t.Fatal("the member was interrupted")
			}
			r.work(31 * time.Minute)
			r.again("stage has been worked on")
		})
	}
}

func TestASteerReachesTheMemberAndKeepsItsHandover(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: go on\nOn second thought:\nLOOK: steer: Do not run ten full runs.\nOne is enough."}, nil)
	m := r.holder()
	r.work(31 * time.Minute)
	r.lead()
	r.line("steer. ")
	if l := r.lines()[0]; !strings.Contains(l, "was told: Do not run ten full runs. One is enough.") {
		t.Fatal(l)
	}
	waitFor(t, "the steer", func() bool { return strings.Contains(r.prompts(), lookSteerMark) })
	r.build.Open()
	var handover string
	waitFor(t, "the hand-over", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		handover = m.lastText
		return handover != ""
	})
	if handover != "Hand-over after the steer." {
		t.Fatalf("hand-over: %q", handover)
	}
}

func TestASteerWithNoTurnGoesWithTheNextBrief(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: go on"}, nil)
	m := r.holder()
	m.mu.Lock()
	m.noting = true // its turn takes no words now
	m.mu.Unlock()
	r.f.steerLook(r.id, &LongLook{Stage: "build", Visit: 0}, "The Lead looked at this after 31 minutes in build", "One run is enough.")
	r.line("No turn could take it now, so it goes with the next brief: One run is enough.")
	r.set(func(it *Item) {
		if !slices.ContainsFunc(it.Run.Notes, func(n string) bool { return strings.HasSuffix(n, "One run is enough.") }) {
			t.Errorf("notes: %q", it.Run.Notes)
		}
	})
	m.mu.Lock()
	m.noting = false
	m.mu.Unlock()
}

func TestAStopEndsTheTaskWithItsReason(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: stop: the fix is not worth two more hours."}, nil)
	r.work(31 * time.Minute)
	r.lead()
	r.line("Stopped by the Lead: after a look at 31 minutes in build: the fix is not worth two more hours.")
	if l := laneOfTask(r.f, r.id); l != LaneStopped {
		t.Fatalf("lane %s", l)
	}
	// The look is kept after the stop has written its line.
	waitFor(t, "the look to be kept", func() bool { return len(r.watch().Looks) > 0 })
	if w := r.watch(); len(w.Looks) != 1 {
		t.Fatalf("looks kept: %q", w.Looks)
	}
}

func TestParseLook(t *testing.T) {
	for reply, want := range map[string]string{
		"LOOK: go on":                        "go on 0s",
		"**LOOK:** go on 45":                 "go on 45m0s",
		"LOOK: go on (in 45)":                " 0s",
		"LOOK: go on in 45 minutes.":         "go on 45m0s",
		"LOOK: go on 1":                      "go on 5m0s",
		"LOOK: go on 999999999999":           "go on 4h0m0s",
		"LOOK: stop:":                        " 0s",
		"LOOK: steer:  ":                     " 0s",
		"I will look: later":                 " 0s",
		"LOOK: stop: a\nLOOK: go on 10":      "go on 10m0s",
		"- LOOK: steer: Skip it.\nReally.\n": "steer 0s Skip it.\nReally.",
	} {
		do, after, words := parseLook(reply)
		if got := strings.TrimSpace(fmt.Sprintf("%s %s %s", do, after, words)); got != strings.TrimSpace(want) {
			t.Errorf("%q: got %q, want %q", reply, got, want)
		}
	}
}

func TestNoLookAtMergingBlockedInLineOrTheLeadsStage(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	old := longNow
	t.Cleanup(func() { longNow = old })
	at := time.Now()
	longNow = func() time.Time { return at }
	inLine := newTask(f, "In line")
	merging := newTask(f, "Merging")
	hand(t, f, merging, LaneBuilding, HandMove{})
	hand(t, f, merging, LaneMerging, HandMove{})
	blocked := newTask(f, "Blocked")
	leads := newTask(f, "The Lead's stage")
	hand(t, f, leads, LaneBuilding, HandMove{})
	// Every copy is busy, the Lead's too.
	f.mu.Lock()
	f.items[blocked].Lane, f.items[blocked].Needs = LaneBlocked, []string{inLine}
	names := []string{}
	for _, m := range f.members {
		m.mu.Lock()
		m.busy = true
		m.mu.Unlock()
		names = append(names, m.Copy)
	}
	for _, m := range names {
		if m != "lead" {
			f.busy[m] = map[string]string{"builder-1": merging, "analyst-1": inLine, "reviewer-1": blocked}[m]
		}
	}
	f.busy["lead"] = leads
	f.mu.Unlock()
	for range 90 {
		at = at.Add(time.Minute)
		f.watchLong()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.st.LeadQueue) != 0 || len(f.st.Long) != 0 {
		t.Fatalf("queued %d, watched %v (copies %v)", len(f.st.LeadQueue), f.st.Long, names)
	}
}

// The turn for a case like T-297: a build deep in series of test runs.
func TestTheLooksTextHoldsWhatTheLeadNeeds(t *testing.T) {
	r := newLongRig(t, pitest.Rule{Reply: "LOOK: go on"}, func(it *Item) {
		it.Run.Request = "Fix the tests that fail by luck on a busy machine."
		it.Run.Criteria = []Criterion{{Text: "The five brittle tests pass on their own."}, {Text: "The whole suite passes ten times in a row."}}
		it.Cost = 11.4
		it.Run.Log = []StageRun{{Stage: "understand", Seconds: 480}}
	})
	// Earlier builds give the usual time.
	r.f.mu.Lock()
	for i, s := range []float64{300, 540, 780, 1200, 2400} {
		id := fmt.Sprintf("T-%d", 80+i)
		r.f.items[id] = &Item{ID: id, Kind: "conversation", State: "done", Run: &Run{Log: []StageRun{{Stage: "build", Seconds: s}}}}
	}
	work := r.f.workOf(r.f.items[r.id])
	r.f.st.Long = map[string]*LongWatch{r.id: {Stage: "build", Visit: 1, Next: 1800, Looks: []string{"Dec 26 09:00: an earlier look's line"}}}
	r.f.mu.Unlock()
	for _, m := range []string{"Wait for the real event, not for 50 ms", "Give the slow test 5 more seconds"} {
		if out, err := exec.Command("git", "-C", work, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--allow-empty", "-qm", m).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	m := r.holder()
	m.mu.Lock()
	m.noteStep(memberStep{words: "said: The five tests pass. Now the ten full runs the criteria ask for."})
	m.mu.Unlock()
	m.openCall("c1", "bash", map[string]any{"command": "go test ./internal/factory -run TestTidy -count=50"})
	r.work(2 * time.Minute)
	m.endCall("c1", false)
	r.work(18 * time.Minute)
	m.openCall("c2", "bash", map[string]any{"command": "for i in $(seq 10); do go test -count=1 ./...; done"})
	r.work(10 * time.Minute)
	l := r.looks()
	if len(l) != 1 {
		t.Fatalf("looks: %d", len(l))
	}
	r.f.mu.Lock()
	r.f.longTake(&l[0])
	r.f.mu.Unlock()
	text := r.f.longText(r.id, l[0].Long)
	t.Log("\n" + text)
	for _, want := range []string{
		"Fix the tests that fail by luck", "2. The whole suite passes ten times in a row.", "brief.md",
		"Stage build, worked by ", "30 minutes of work so far", "half take up to 13 minutes, nine in ten up to 40 minutes (5 runs)",
		"understand 8 minutes", "11.40 USD", "Now the ten full runs", "bash: go test ./internal/factory -run TestTidy -count=50 (2 minutes)",
		"for i in $(seq 10); do go test -count=1 ./...; done, since ", "Give the slow test 5 more seconds", "an earlier look's line", "LOOK: stop:",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the turn lacks %q", want)
		}
	}
}
