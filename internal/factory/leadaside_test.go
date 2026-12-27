package factory

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

const asideSize = "It needs a plan.\nCRITERIA:\n1. it works\nSIZE: normal\nTITLE: Lead: sized beside"

// asideNow lets a size turn go to the second session without the wait.
func asideNow(t *testing.T) {
	a, tick := asideAfter, asideTick
	asideAfter, asideTick = 0, 10*time.Millisecond
	t.Cleanup(func() { asideAfter, asideTick = a, tick })
}

// longTurn gives the Lead a turn about T-1, a task in the Backlog, and
// waits until it is on it.
func longTurn(t *testing.T, f *Factory, log string) {
	t.Helper()
	if _, err := f.SayForLater("The old task", nil, nil); err != nil {
		t.Fatal(err)
	}
	f.queueLeadNote("T-1", "owner", "LONGTALK about the old task", "T-1", true, nil)
	waitFor(t, "the long turn", func() bool { return sentWith(t, log, "LONGTALK") == 1 })
}

func blocksSaying(t *testing.T, f *Factory, task, text string) int {
	n := 0
	for _, b := range item(t, f, task).Blocks {
		if b.Text == text {
			n++
		}
	}
	return n
}

func runStage(f *Factory, id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.items[id].Run; r != nil {
		return r.Stage
	}
	return ""
}

func TestASizeTurnPassesALongTurnOfTheLead(t *testing.T) {
	asideNow(t)
	long, size, plan, news := pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "LONGTALK", Reply: "The long answer.", Until: long.File},
		pitest.Rule{Match: "Is this small?", Reply: asideSize, Until: size.File},
		pitest.Rule{Match: `Stage "understand"`, Reply: "Planned.", Until: plan.File},
		// Held, so its cost does not come in before the sum below.
		pitest.Rule{Match: "NEWS-FOR-LATER", Reply: "Noted.", Until: news.File},
	)
	f := open(t, dir)
	longTurn(t, f, log)
	// News told only once: it is for the Lead's own session.
	f.mu.Lock()
	f.st.LeadCut = []leadCut{{ID: "L-90", Kind: "note"}}
	f.mu.Unlock()
	if _, err := f.Say(f.Lead(), "Second thing", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the size turn", func() bool { return sentWith(t, log, "Is this small?") == 1 })
	f.queueLeadNote("", "note", "NEWS-FOR-LATER", "", false, nil)

	// While both run, the page has both, and the Lead is one member.
	lead := roleInfo(t, f, "lead")
	if !strings.HasPrefix(lead.StatusText, "Answering you") || lead.Also != "Judging the size of the work for T-2" || len(lead.Copies) != 1 {
		t.Fatalf("lead: %q also %q, %d copies", lead.StatusText, lead.Also, len(lead.Copies))
	}
	running := 0
	for _, x := range f.Summary().LeadQueue {
		if x.Running {
			running++
		}
	}
	if running != 2 {
		t.Fatalf("%d turns run", running)
	}
	if n := f.WorkingMembers(); n != 1 {
		t.Fatalf("%d members at work", n)
	}
	if busy := f.Busy(); len(slices.DeleteFunc(busy, func(s string) bool { return s != "Lead is working" })) != 1 {
		t.Fatalf("busy: %v", f.Busy())
	}

	size.Next()
	waitFor(t, "T-2 in its first stage", func() bool { return sentWith(t, log, `Stage \"understand\"`) == 1 })
	it := item(t, f, "T-2")
	brief, err := os.ReadFile(f.briefPath("T-2"))
	if it.Title != "Lead: sized beside" || runStage(f, "T-2") != "understand" || err != nil || !strings.Contains(string(brief), "1. it works") {
		t.Fatalf("title %q, stage %q, brief %s %v", it.Title, runStage(f, "T-2"), brief, err)
	}
	if got := sentTo(t, log, "Is this small?"); !slices.Equal(got, []string{"test-lead-2.1"}) {
		t.Fatalf("the size turn went to %v", got)
	}
	if sentWith(t, log, "L-90") != 0 || blocksSaying(t, f, "T-1", "The long answer.") != 0 {
		t.Fatal("the second session took the news, or the long turn was cut")
	}
	// The spend of the second session is the Lead's, the task's and the day's.
	waitFor(t, "the spend", func() bool { return roleInfo(t, f, "lead").Cost > 0 })
	lead = roleInfo(t, f, "lead")
	if s := f.Summary().Spend; lead.Cost != 0.001 || s != 0.001 || item(t, f, "T-2").Cost != 0.001 {
		t.Fatalf("lead %v, day %v, T-2 %v", lead.Cost, s, item(t, f, "T-2").Cost)
	}
	waitFor(t, "its Pi stopped", func() bool { return f.aside.running() == nil })

	long.Next()
	waitFor(t, "the long answer", func() bool { return blocksSaying(t, f, "T-1", "The long answer.") == 1 })
	waitFor(t, "the news", func() bool { return sentWith(t, log, "NEWS-FOR-LATER") == 1 })
	if blocksSaying(t, f, "T-2", "The long answer.") != 0 {
		t.Fatal("the long answer went to the new task")
	}
	// Both sessions' spend adds up, under the Lead and the day.
	waitFor(t, "the spend of both", func() bool { return roleInfo(t, f, "lead").Cost > 0.001 })
	if c, s := roleInfo(t, f, "lead").Cost, f.Summary().Spend; c != 0.002 || s != 0.002 {
		t.Fatalf("both sessions: lead %v, day %v", c, s)
	}
	for _, s := range []string{"NEWS-FOR-LATER", "L-90"} {
		if got := sentTo(t, log, s); !slices.Equal(got, []string{"test-lead"}) {
			t.Fatalf("%s went to %v", s, got)
		}
	}
	news.Open()
	plan.Open()
}

func TestASizeTurnWaitsForTheLeadFirst(t *testing.T) {
	long := pitest.NewGate(t)
	tick := asideTick
	asideTick = 10 * time.Millisecond
	t.Cleanup(func() { asideTick = tick })
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "LONGTALK", Reply: "The long answer.", Until: long.File},
		pitest.Rule{Match: "Is this small?", Reply: asideSize},
	)
	f := open(t, dir)
	longTurn(t, f, log)
	f.Say(f.Lead(), "Second thing", "")
	waitFor(t, "the size turn in line", func() bool { return strings.Contains(f.Summary().LeadLine, "T-2 size") })
	time.Sleep(100 * time.Millisecond)
	if sentWith(t, log, "Is this small?") != 0 {
		t.Fatal("it did not wait its minute")
	}
	long.Next()
	waitFor(t, "the size turn", func() bool { return sentWith(t, log, "Is this small?") == 1 })
	if got := sentTo(t, log, "Is this small?"); !slices.Equal(got, []string{"test-lead"}) {
		t.Fatalf("the size turn went to %v", got)
	}
}

func TestAFailedSecondSessionLeavesTheTurnToTheLead(t *testing.T) {
	asideNow(t)
	long := pitest.NewGate(t)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "LONGTALK", Reply: "The long answer.", Until: long.File},
		pitest.Rule{Match: "Is this small?", Exit: true, Once: true},
		pitest.Rule{Match: "Is this small?", Reply: asideSize},
	)
	f := open(t, dir)
	longTurn(t, f, log)
	f.Say(f.Lead(), "Second thing", "")
	waitFor(t, "the turn put back", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return slices.ContainsFunc(f.st.LeadQueue, func(x *leadTurn) bool { return x.Main && !x.Running })
	})
	long.Next()
	waitFor(t, "T-2 sized", func() bool { return item(t, f, "T-2").Title == "Lead: sized beside" })
	if got := sentTo(t, log, "Is this small?"); !slices.Equal(got, []string{"test-lead-2.1", "test-lead"}) {
		t.Fatalf("the size turn went to %v", got)
	}
}

func TestARestartInBothTurnsLosesAndRepeatsNothing(t *testing.T) {
	asideNow(t)
	long, size := pitest.NewGate(t), pitest.NewGate(t)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "LONGTALK", Reply: "The long answer.", Until: long.File},
		pitest.Rule{Match: "Is this small?", Reply: asideSize, Until: size.File},
	)
	f := open(t, dir)
	longTurn(t, f, log)
	f.Say(f.Lead(), "Second thing", "")
	waitFor(t, "the size turn", func() bool { return sentWith(t, log, "Is this small?") == 1 })
	f.Close()

	again, plan := pitest.NewGate(t), pitest.NewGate(t)
	log = pitest.Use(t,
		pitest.Rule{Match: "LONGTALK", Reply: "The long answer.", Until: again.File},
		pitest.Rule{Match: "Is this small?", Reply: asideSize},
		pitest.Rule{Match: `Stage "understand"`, Reply: "Planned.", Until: plan.File},
	)
	f = open(t, dir)
	waitFor(t, "T-2 in its first stage", func() bool { return sentWith(t, log, `Stage \"understand\"`) == 1 })
	if got := sentTo(t, log, "Is this small?"); !slices.Equal(got, []string{"test-lead-2.2"}) {
		t.Fatalf("the size turn went to %v", got)
	}
	again.Next()
	waitFor(t, "the long answer", func() bool { return blocksSaying(t, f, "T-1", "The long answer.") == 1 })
	waitFor(t, "an empty queue", func() bool { return len(f.Summary().LeadQueue) == 0 })
	if sentWith(t, log, "LONGTALK about") != 1 || sentWith(t, log, "Is this small?") != 1 || blocksSaying(t, f, "T-1", "The long answer.") != 1 {
		t.Fatal("a turn was asked or answered twice")
	}
	plan.Open()
}
