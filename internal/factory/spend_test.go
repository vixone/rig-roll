package factory

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func TestSpendLimitPausesAndAsks(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	if s := f.Summary(); s.SpendLimit != DefaultSpendLimit {
		t.Fatalf("default limit %v", s.SpendLimit)
	}
	limit := 1.0
	f.PatchConfig(ConfigPatch{SpendLimit: &limit})
	f.AddSpend(1.5)
	if _, err := f.MessageMember("analyst", "builder", "hello", "", false); err == nil || !strings.Contains(err.Error(), "spend limit") {
		t.Fatalf("team message past the limit: %v", err)
	}
	f.Say("lead", "Add a file", "")
	waitFor(t, "the spend card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "spend" })
	if _, ok := f.Item("F-1"); ok {
		t.Fatal("a stage was sent past the limit")
	}
	// A second conversation waits behind the one card.
	f.Say("lead", "Another thing", "")
	if len(f.Summary().Waiting) != 1 {
		t.Fatalf("waiting: %+v", f.Summary().Waiting)
	}
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if s := f.Summary(); s.SpendLimit != 2.5 {
		t.Fatalf("raised limit %v, want spend so far plus one limit", s.SpendLimit)
	}
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
}

func TestRaisingTheLimitInConfigAnswersTheCard(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	limit := 1.0
	f.PatchConfig(ConfigPatch{SpendLimit: &limit})
	f.AddSpend(1)
	f.Say("lead", "Add a file", "")
	waitFor(t, "the spend card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "spend" })
	more := 5.0
	f.PatchConfig(ConfigPatch{SpendLimit: &more})
	deadline := time.Now().Add(25 * time.Second)
	for {
		if _, ok := f.Item("F-1"); ok {
			break
		}
		if time.Now().After(deadline) {
			c := item(t, f, "T-1")
			f.mu.Lock()
			q, running := idsOf(f.line()), f.active
			f.mu.Unlock()
			t.Fatalf("the run did not go on: state %s step %s paused %q summary %q queue %v running %v decisions %+v", c.State, c.Run.Step, c.Run.Paused, c.Summary, q, running, c.Decisions)
		}
		time.Sleep(20 * time.Millisecond)
	}
	waitFor(t, "T-1 ends", func() bool {
		s := item(t, f, "T-1").State
		return s == "done" || s == "waiting" && pending(item(t, f, "T-1")).Kind != "spend"
	})
	f.Close()
}

func TestNoAtTheSpendLimitStops(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	limit := 1.0
	f.PatchConfig(ConfigPatch{SpendLimit: &limit})
	f.AddSpend(1)
	f.Say("lead", "Add a file", "")
	waitFor(t, "the spend card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "spend" })
	f.Say("lead", "Another thing", "")
	f.Answer(pending(item(t, f, "T-1")).ID, "no", "")
	waitFor(t, "stopped", func() bool { return strings.Contains(item(t, f, "T-1").Summary, "spend limit") })
	if c, ok := f.Item("T-2"); !ok || len(c.Decisions) != 0 || c.Run.Step != "start" {
		t.Fatalf("the next conversation started after No: %+v", c)
	}
	waitFor(t, "T-2 says why it waits", func() bool { return strings.HasPrefix(item(t, f, "T-2").Summary, "Held: today's spend limit") })
	// No limit at all lets work go on.
	zero := 0.0
	f.PatchConfig(ConfigPatch{SpendLimit: &zero})
	f.wakeEngine()
	waitFor(t, "T-2 runs", func() bool { _, ok := f.Item("F-1"); return ok })
	waitFor(t, "T-2 ends", func() bool { s := item(t, f, "T-2").State; return s == "done" || s == "waiting" })
	f.Close()
}

// A cost report that arrives after the member moved on to its next session
// belongs to the session Pi names in it: it is not counted again under the
// new one, and its context size is not taken for the new session's.
func TestALateCostReportStaysWithItsSession(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: "lead words", Reply: "The Lead answers."})
	f := open(t, dir)
	if _, _, err := f.Member("lead").ask("lead words"); err != nil {
		t.Fatal(err)
	}
	m := f.Member("lead")
	m.refreshStats()
	total := func() (seat, day float64, sessions map[string]float64) {
		f.mu.Lock()
		defer f.mu.Unlock()
		sessions = map[string]float64{}
		for k, v := range m.state().SessionCost {
			sessions[k] = v
		}
		return m.state().Cost, f.st.Spend[today()], sessions
	}
	seat, day, _ := total()
	if seat <= 0 || day <= 0 {
		t.Fatalf("nothing counted: seat %v, day %v", seat, day)
	}
	statsRead(t) // or the turn's own reading could write after the change below
	// What a fresh start does while Pi still runs the old session.
	f.mu.Lock()
	old := m.sess().ID
	m.sess().ID = old + ".1"
	f.mu.Unlock()
	m.mu.Lock()
	m.ctx = ContextUsage{}
	m.mu.Unlock()

	m.refreshStats()
	seat2, day2, sessions := total()
	if seat2 != seat || day2 != day {
		t.Errorf("the old session was counted again: seat %v then %v, day %v then %v", seat, seat2, day, day2)
	}
	if v, ok := sessions[old+".1"]; ok {
		t.Errorf("the new session was given the old one's cost %v", v)
	}
	m.mu.Lock()
	tokens := m.ctx.Tokens
	m.mu.Unlock()
	if tokens != 0 {
		t.Errorf("the new session was given the old one's context size %d", tokens)
	}
}

// statsRead waits until no usage reading is under way. A turn's end starts
// one that nothing else waits for.
func statsRead(t *testing.T) {
	t.Helper()
	waitFor(t, "the usage readings to end", func() bool {
		buf := make([]byte, 1<<22)
		return !bytes.Contains(buf[:runtime.Stack(buf, true)], []byte("(*Member).refreshStats"))
	})
}
