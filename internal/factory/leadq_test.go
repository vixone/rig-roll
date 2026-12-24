package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// twoWays starts with a route choice the Lead makes: alpha or beta, each
// worked by its own builder so two tasks run side by side.
const twoWays = `  start:
    to:
      - stage: alpha
        when: the work is alpha
      - stage: beta
        when: the work is beta
  stages:
    alpha:
      worker: builder
      prompt: Build alpha.
      to: end
    beta:
      worker: builder2
      prompt: Build beta.
      to: end
`

// leadPrompts is every prompt the Lead's Pi was given, in order, and
// whether anything was steered into a running turn of the Lead.
func leadPrompts(t *testing.T, log string) (prompts []string, steered bool) {
	t.Helper()
	b, _ := os.ReadFile(log)
	for _, line := range strings.Split(string(b), "\n") {
		sess, raw, ok := strings.Cut(line, " ")
		if !ok || !strings.HasPrefix(sess, "test-lead") {
			continue
		}
		var c struct{ Type, Message string }
		if json.Unmarshal([]byte(raw), &c) != nil {
			continue
		}
		switch c.Type {
		case "prompt":
			prompts = append(prompts, c.Message)
		case "steer", "follow_up":
			steered = true
		}
	}
	return prompts, steered
}

func indexOf(list []string, sub string) int {
	for i, s := range list {
		if strings.Contains(s, sub) {
			return i
		}
	}
	return -1
}

func leadQueue(f *Factory) []LeadTurnInfo { return f.Summary().LeadQueue }

func waitingTasks(f *Factory) int {
	n := 0
	for _, t := range leadQueue(f) {
		if t.Task != "" && !t.Running {
			n++
		}
	}
	return n
}

// Two tasks reach the Lead's route choice at the same moment: each gets
// its own answer, the turns run one after the other, and nothing is
// steered into a running turn.
func TestTwoTasksEachGetTheirOwnRouteChoice(t *testing.T) {
	dir := project(t, twoWays, "builder:implement", "builder2:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "alpha"`, Reply: "Built alpha.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"}},
		pitest.Rule{Match: `Stage "beta"`, Reply: "Built beta.", Write: &pitest.Write{Path: "b.txt", Text: "b\n"}},
		pitest.Rule{Match: "SIZE:", Reply: "Normal.\nSIZE: normal", DelayMs: 300},
		pitest.Rule{Match: "# T-1: Make one\n\nA new task starts", Reply: "Alpha it is.\nNEXT: alpha", DelayMs: 400},
		pitest.Rule{Match: "# T-2: Make two\n\nA new task starts", Reply: "Beta it is.\nNEXT: beta", DelayMs: 400},
	)
	f := open(t, dir)
	f.Say("lead", "Make one", "")
	f.Say("lead", "Make two", "")
	otherMerge(t, f, "T-1", "T-2")
	for id, want := range map[string]string{"T-1": "alpha", "T-2": "beta"} {
		it := item(t, f, id)
		if len(it.Run.Log) != 1 || it.Run.Log[0].Stage != want {
			t.Fatalf("%s worked %+v, want %s", id, it.Run.Log, want)
		}
	}
	prompts, steered := leadPrompts(t, log)
	if steered {
		t.Fatal("something was steered into a running Lead turn")
	}
	r1, r2 := indexOf(prompts, "· route]\n\n# T-1"), indexOf(prompts, "· route]\n\n# T-2")
	if r1 < 0 || r2 < 0 {
		t.Fatalf("route prompts missing: %q", prompts)
	}
	for _, p := range prompts {
		if !strings.HasPrefix(p, "[T-") && !strings.HasPrefix(p, "[rig-roll") {
			t.Fatalf("a Lead prompt does not start with its task and turn: %q", p)
		}
	}
	if q := leadQueue(f); len(q) != 0 {
		t.Fatalf("queue left %+v", q)
	}
}

// slowNote keeps the Lead busy with one turn while the test lines up more.
// heldNote is slowNote with a gate in place of the delay.
func heldNote(t *testing.T, more ...pitest.Rule) ([]pitest.Rule, pitest.Gate) {
	note := pitest.NewGate(t)
	return append([]pitest.Rule{{Match: "slow note", Reply: "Noted.", Until: note.File}}, more...), note
}

func slowNote(ms int, more ...pitest.Rule) []pitest.Rule {
	return append([]pitest.Rule{{Match: "slow note", Reply: "Noted.", DelayMs: ms}}, more...)
}

func TestOwnerMessageGoesAheadOfTaskTurns(t *testing.T) {
	dir := project(t, twoWays, "builder:implement", "builder2:implement")
	log := pitest.Use(t, slowNote(1500)...)
	f := open(t, dir)
	f.TellLead("slow note")
	waitFor(t, "the Lead on the note", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	f.Say("lead", "Make one", "")
	f.Say("lead", "Make two", "")
	waitFor(t, "two task turns waiting", func() bool { return waitingTasks(f) == 2 })
	// What the page shows while they wait.
	// The two tasks drive side by side, so either may have asked first.
	s := f.Summary()
	a, z := s.LeadQueue[1].Task, s.LeadQueue[2].Task
	if s.LeadLine != "2 waiting on Lead: "+a+" size, "+z+" size" {
		t.Fatalf("lead line %q", s.LeadLine)
	}
	if w := f.summaryLine(a); w != "Waiting for the Lead: size check (1 ahead)." {
		t.Fatalf("%s lead wait %q", a, w)
	}
	if w := f.summaryLine(z); w != "Waiting for the Lead: size check (2 ahead)." {
		t.Fatalf("%s lead wait %q", z, w)
	}
	if _, err := f.SayWith("lead", "owner words here", "", nil, false); err != nil {
		t.Fatal(err)
	}
	q := leadQueue(f)
	if len(q) != 4 || !q[1].Owner || q[1].Kind != "owner" {
		t.Fatalf("queue %+v", q)
	}
	if s := f.Summary().LeadLine; s != "3 waiting on Lead: your message, "+a+" size, "+z+" size" {
		t.Fatalf("lead line %q", s)
	}
	waitFor(t, "the size turns done", func() bool {
		p, _ := leadPrompts(t, log)
		return indexOf(p, "· size]\n\n# T-1") >= 0 && indexOf(p, "· size]\n\n# T-2") >= 0
	})
	prompts, steered := leadPrompts(t, log)
	if steered {
		t.Fatal("the owner's words were steered into the running turn")
	}
	own, s1 := indexOf(prompts, "owner words here"), indexOf(prompts, "· size]")
	if own < 0 || own > s1 || indexOf(prompts, "slow note") > own {
		t.Fatalf("order: %q", prompts)
	}
	if !strings.HasPrefix(prompts[own], "[rig-roll · L-") || !strings.Contains(prompts[own], "· owner]") {
		t.Fatalf("owner prompt %q", prompts[own])
	}
}

// summaryLine is a task's LeadWait as the page gets it.
func (f *Factory) summaryLine(id string) string {
	for _, s := range f.Items() {
		if s.ID == id {
			return s.LeadWait
		}
	}
	return ""
}

func TestRestartKeepsTheLeadsWaitingTurns(t *testing.T) {
	dir := project(t, twoWays, "builder:implement", "builder2:implement")
	rules, note := heldNote(t,
		pitest.Rule{Match: `Stage "alpha"`, Reply: "Built alpha.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"}},
		pitest.Rule{Match: `Stage "beta"`, Reply: "Built beta.", Write: &pitest.Write{Path: "b.txt", Text: "b\n"}},
		pitest.Rule{Match: "# T-1: Make one\n\nA new task starts", Reply: "NEXT: alpha"},
		pitest.Rule{Match: "# T-2: Make two\n\nA new task starts", Reply: "NEXT: beta"},
	)
	log := pitest.Use(t, rules...)
	f := open(t, dir)
	f.TellLead("slow note")
	waitFor(t, "the Lead on the note", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	f.Say("lead", "Make one", "")
	f.Say("lead", "Make two", "")
	waitFor(t, "two task turns waiting", func() bool { return waitingTasks(f) == 2 })
	before := leadQueue(f)
	f.Close()

	var st State
	b, _ := os.ReadFile(filepath.Join(dir, ".rig-roll", "state.json"))
	json.Unmarshal(b, &st)
	if len(st.LeadQueue) != 3 {
		t.Fatalf("saved queue %+v", st.LeadQueue)
	}

	f = open(t, dir)
	after := leadQueue(f)
	if len(after) != 3 {
		t.Fatalf("queue after restart %+v", after)
	}
	for i := range before {
		if before[i].Turn != after[i].Turn || before[i].Task != after[i].Task || before[i].Kind != after[i].Kind {
			t.Fatalf("before %+v\nafter %+v", before, after)
		}
	}
	note.Open()
	otherMerge(t, f, "T-1", "T-2")
	prompts, _ := leadPrompts(t, log)
	for _, tt := range before[1:] {
		head := "[" + tt.Task + " · " + tt.Turn + " · " + tt.Kind + "]"
		n := 0
		for _, p := range prompts {
			if strings.HasPrefix(p, head) {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("%s was asked %d times: %q", head, n, prompts)
		}
	}
	for id, want := range map[string]string{"T-1": "alpha", "T-2": "beta"} {
		if it := item(t, f, id); len(it.Run.Log) != 1 || it.Run.Log[0].Stage != want {
			t.Fatalf("%s worked %+v", id, it.Run.Log)
		}
	}
}

func TestOldStateWithoutLeadQueueLoads(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	os.MkdirAll(filepath.Join(dir, ".rig-roll"), 0o755)
	os.WriteFile(filepath.Join(dir, ".rig-roll", "state.json"), []byte(`{"members":{},"queue":[],"running":""}`), 0o644)
	f := open(t, dir)
	if q := leadQueue(f); len(q) != 0 {
		t.Fatalf("queue %+v", q)
	}
}

func TestStoppingATaskDropsItsLeadTurns(t *testing.T) {
	dir := project(t, twoWays, "builder:implement", "builder2:implement")
	log := pitest.Use(t, slowNote(1200)...)
	f := open(t, dir)
	f.TellLead("slow note")
	waitFor(t, "the Lead on the note", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	f.Say("lead", "Make one", "")
	f.Say("lead", "Make two", "")
	waitFor(t, "two task turns waiting", func() bool { return waitingTasks(f) == 2 })
	if _, err := f.StopTask("lead", "T-1", "not needed"); err != nil {
		t.Fatal(err)
	}
	for _, q := range leadQueue(f) {
		if q.Task == "T-1" {
			t.Fatalf("T-1's turn stayed: %+v", leadQueue(f))
		}
	}
	waitFor(t, "T-2's size turn", func() bool { p, _ := leadPrompts(t, log); return indexOf(p, "· size]\n\n# T-2") >= 0 })
	if p, _ := leadPrompts(t, log); indexOf(p, "# T-1") >= 0 {
		t.Fatalf("T-1 reached the Lead after its stop: %q", p)
	}
	if s := item(t, f, "T-1"); s.Run.Paused != "stopped" {
		t.Fatalf("T-1 %+v", s.Run)
	}
}

// A fresh start comes between two turns, never inside one, and the later
// turn still arrives.
func TestFreshStartBetweenLeadTurns(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, slowNote(600, pitest.Rule{Match: "fresh session", Reply: "Handover: nothing open."})...)
	f := open(t, dir)
	f.mu.Lock()
	at := 1500
	f.st.Config.HandoverAt = &at
	f.mu.Unlock()
	f.TellLead("first note, slow note")
	waitFor(t, "the Lead on the note", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	f.TellLead("second note")
	waitFor(t, "the second note", func() bool { p, _ := leadPrompts(t, log); return indexOf(p, "second note") >= 0 })
	prompts, _ := leadPrompts(t, log)
	first, fresh, second := indexOf(prompts, "first note"), indexOf(prompts, "fresh session"), indexOf(prompts, "second note")
	if !(first < fresh && fresh < second) {
		t.Fatalf("order %d %d %d: %q", first, fresh, second, prompts)
	}
}
