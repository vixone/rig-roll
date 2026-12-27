package factory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// reportParks is a team whose Lead is on T-1's report turn, held at a gate.
// The report answers report there; the turn its call brings answers "Built
// and seen." with the criterion met.
func reportParks(t *testing.T, report string, more ...pitest.Rule) (f *Factory, dir, log string, gate pitest.Gate) {
	t.Helper()
	gate = pitest.NewGate(t)
	dir = project(t, linear, "analyst:spec", "builder:implement")
	log = pitest.Use(t, append(more,
		pitest.Rule{Match: "call you asked for", Reply: "Built and seen.\n1: met, seen in the file"},
		pitest.Rule{Match: "The run of this task is finished", Reply: report, Until: gate.File, Once: true},
		pitest.Rule{Match: "The run of this task is finished", Reply: "Built.\n1: met, seen in the file"},
		pitest.Rule{Match: "SIZE:", Reply: "Normal.\nCRITERIA:\n1. a.txt is there\nSIZE: normal"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"}},
	)...)
	f = open(t, dir)
	setAuto(t, f, true)
	f.Say("lead", "Make a", "")
	waitFor(t, "the report turn", gate.Reached)
	return f, dir, log, gate
}

// wake asks for a call on the turn the Lead is on.
func wake(t *testing.T, f *Factory, file string, minutes float64) {
	t.Helper()
	if _, err := f.WakeMe("lead", file, minutes, "go test ./x", "the tests of x"); err != nil {
		t.Fatal(err)
	}
}

// onCalls is the turns with a call, as "kind task".
func onCalls(f *Factory) (out []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.st.LeadQueue {
		if t.Call != nil && !t.Running {
			out = append(out, strings.TrimSpace(t.Kind+" "+t.Task))
		}
	}
	return out
}

// timeUp makes every call's minutes be over.
func timeUp(f *Factory) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.st.LeadQueue {
		if t.Call != nil {
			t.Call.Due = time.Now().Add(-time.Second)
		}
	}
}

func parkReport(t *testing.T, f *Factory, gate pitest.Gate) {
	t.Helper()
	gate.Open()
	waitFor(t, "the parked report", func() bool { return slices.Equal(onCalls(f), []string{"report T-1"}) })
}

func calledWith(t *testing.T, log, sub string) (n int, last string) {
	t.Helper()
	prompts, _ := leadPrompts(t, log)
	for _, p := range prompts {
		if strings.Contains(p, sub) {
			n, last = n+1, p
		}
	}
	return n, last
}

// reported waits until the report has been taken as the task's.
func reported(t *testing.T, f *Factory, words string) {
	t.Helper()
	waitFor(t, "the report", func() bool {
		if it := item(t, f, "T-1"); it.Report != "" {
			if !strings.Contains(it.Report, words) {
				t.Fatalf("report %q criteria %+v", it.Report, it.Run.Criteria)
			}
			return true
		}
		return false
	})
}

// A report that says it will wait is not the report: nothing is judged or
// merged, the owner is answered meanwhile, and the file brings the same
// question back.
func TestAReportThatWaitsIsNotTaken(t *testing.T) {
	done := filepath.Join(t.TempDir(), "done")
	f, _, log, gate := reportParks(t, "I'll wait for the tests.\n1: met, surely", pitest.Rule{Match: "how is it going", Reply: "Still testing."})
	wake(t, f, done, 30)
	parkReport(t, f, gate)

	it := item(t, f, "T-1")
	if it.Report != "" || it.State == "done" || it.Run.Judged != 0 || it.Run.Criteria[0].Mark != "" || pending(it) != nil {
		t.Fatalf("the report that waits was taken: %q %s %+v", it.Report, it.State, it.Run.Criteria)
	}
	const line = "Waiting on a command: the tests of x."
	f.mu.Lock()
	pl := f.taskPlace(f.items["T-1"], 0)
	f.mu.Unlock()
	if pl.Short != "Waiting on a command" || pl.Text != line {
		t.Fatalf("the task shows %+v", pl)
	}
	for _, c := range f.Board().Tasks {
		if c.ID == "T-1" && c.Why != line {
			t.Fatalf("the Board shows %q", c.Why)
		}
	}
	if n := f.DrainStages(); n != 0 {
		t.Fatalf("an update waits for %d", n)
	}

	f.Say("lead", "how is it going", "T-1")
	waitFor(t, "the owner's answer", func() bool {
		return slices.ContainsFunc(item(t, f, "T-1").Blocks, func(b Block) bool { return b.Text == "Still testing." })
	})
	if n, _ := calledWith(t, log, "call you asked for"); n != 0 || len(onCalls(f)) != 1 {
		t.Fatalf("the call came before the file: %d, %v", n, onCalls(f))
	}

	os.WriteFile(done, []byte("0\n"), 0o644)
	reported(t, f, "Built and seen.")
	n, p := calledWith(t, log, "call you asked for")
	for _, want := range []string{"the file " + done + " is there", "Command: go test ./x\n", "File: " + done + "\n", "Task: T-1\n", "About: the tests of x\n", "The run of this task is finished", recordedCheck} {
		if !strings.Contains(p, want) {
			t.Errorf("the call lacks %q: %s", want, p)
		}
	}
	if n != 1 || len(onCalls(f)) != 0 {
		t.Fatalf("called %d times, left %v", n, onCalls(f))
	}
}

// The minutes bring the call when the command has died, also while the team
// is paused once it goes on; a file that is there already brings it at once.
func TestACallComesAfterItsMinutesOrAtOnce(t *testing.T) {
	f, _, log, gate := reportParks(t, "Waiting.")
	wake(t, f, filepath.Join(t.TempDir(), "never"), 60)
	parkReport(t, f, gate)
	if err := f.Pause("you", "", ""); err != nil {
		t.Fatal(err)
	}
	timeUp(f)
	f.callStep()
	f.mu.Lock()
	next := f.nextLeadTurn()
	f.mu.Unlock()
	if next != nil || !slices.Equal(onCalls(f), []string{"report T-1"}) || item(t, f, "T-1").Report != "" {
		t.Fatal("the call ran in a pause")
	}
	f.Resume()
	reported(t, f, "Built and seen.")
	if _, p := calledWith(t, log, "call you asked for"); !strings.Contains(p, "the 60 minutes are over and the file") || !strings.Contains(p, "still runs or has died") {
		t.Errorf("the call: %s", p)
	}

	there := filepath.Join(t.TempDir(), "done")
	os.WriteFile(there, nil, 0o644)
	f, _, log, gate = reportParks(t, "Waiting.")
	wake(t, f, there, 1)
	gate.Open()
	reported(t, f, "Built and seen.")
	if _, p := calledWith(t, log, "call you asked for"); !strings.Contains(p, "the file "+there+" is there") {
		t.Errorf("the call: %s", p)
	}
}

// A call asked in a turn nobody reads is a turn of its own, after the
// answer that was given.
func TestACallFromAnAnswerIsATurnOfItsOwn(t *testing.T) {
	note := pitest.NewGate(t)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "slow note", Reply: "I started it.", Until: note.File, Once: true})
	f := open(t, dir)
	f.queueLeadNote("", "owner", "slow note", "", true, nil)
	waitFor(t, "the turn", note.Reached)
	wake(t, f, "", 5)
	note.Open()
	waitFor(t, "the call's turn", func() bool { return slices.Equal(onCalls(f), []string{"wake"}) })
	timeUp(f)
	waitFor(t, "the call", func() bool { n, _ := calledWith(t, log, "call you asked for"); return n == 1 && len(leadQueue(f)) == 0 })
	if _, p := calledWith(t, log, "call you asked for"); !strings.Contains(p, "the 5 minutes are over.\n") || !strings.Contains(p, "File: none\nTask: none\n") || strings.Contains(p, "slow note") {
		t.Errorf("the call: %s", p)
	}
}

// Every kind of turn says whether its answer is read, and every one read is
// parked. A new kind must be put in readsAnswer.
func TestEveryKindOfTurnIsParkedOrEnds(t *testing.T) {
	f := heldOpen(t, project(t, linear, "analyst:spec", "builder:implement"))
	for k := range readsAnswer {
		if _, ok := kindWords[k]; !ok {
			t.Errorf("readsAnswer holds %q, which is no kind", k)
		}
	}
	for k := range kindWords {
		reads, ok := readsAnswer[k]
		if !ok {
			t.Errorf("say in readsAnswer whether the answer of a %q turn is read", k)
			continue
		}
		f.mu.Lock()
		turn := &leadTurn{ID: "L-9", Kind: k, Running: true}
		f.st.LeadQueue = []*leadTurn{turn}
		if driven(k) {
			f.leadWait["L-9"] = make(chan leadResult, 1)
		}
		f.mu.Unlock()
		wake(t, f, "", 1)
		f.mu.Lock()
		got := f.callEnded("L-9", leadResult{reply: "I'll wait."})
		switch {
		case got != reads:
			t.Errorf("%s: parked %v", k, got)
		case reads && (turn.Running || !turn.onCall() || len(f.st.LeadQueue) != 1):
			t.Errorf("%s: the parked turn is %+v", k, turn)
		case !reads && (turn.Call != nil || len(f.st.LeadQueue) != 2 || f.st.LeadQueue[1].Kind != "wake"):
			t.Errorf("%s: no turn of its own for the call", k)
		}
		delete(f.leadWait, "L-9")
		f.mu.Unlock()
	}
}

func TestOnlyTheLeadIsCalledBackAndWithinAnHour(t *testing.T) {
	f := heldOpen(t, project(t, linear, "analyst:spec", "builder:implement"))
	f.st.LeadQueue = []*leadTurn{{ID: "L-9", Kind: "owner", Running: true}}
	for _, c := range []struct {
		member         string
		minutes        float64
		command, about string
		want           string
	}{
		{"builder", 5, "c", "a", "Only the Lead"},
		{"lead", 0, "c", "a", badMinutes},
		{"lead", 61, "c", "a", badMinutes},
		{"lead", 5, " ", "a", "command (what runs)"},
		{"lead", 5, "c", "", "about (what you need it for)"},
	} {
		if _, err := f.WakeMe(c.member, "", c.minutes, c.command, c.about); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	f.st.LeadQueue = nil
	if _, err := f.WakeMe("lead", "", 5, "c", "a"); err == nil {
		t.Error("a call with no turn")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opt.TeamTools = true
	if p := f.composePrompt(f.member("lead"), f.work); !strings.Contains(p, waitRule) {
		t.Error("the Lead's text does not say to use wake_me")
	}
}

// After a restart a parked step is asked again from its start and its old
// call is gone; a call that has a turn of its own stays.
func TestARestartAsksAParkedStepAgain(t *testing.T) {
	f, dir, log, gate := reportParks(t, "Waiting.")
	wake(t, f, "", 30)
	parkReport(t, f, gate)
	f.queueLeadNote("", "owner", "slow note", "", true, nil)
	waitFor(t, "the note taken", func() bool { return len(leadQueue(f)) == 1 })
	f.mu.Lock()
	f.st.LeadQueue = append(f.st.LeadQueue, &leadTurn{ID: "L-90", Kind: "wake", Call: &leadCall{Due: time.Now().Add(time.Hour), Command: "c", About: "a", Minutes: 60}})
	f.saveState()
	f.mu.Unlock()
	f.Close()

	f = open(t, dir)
	reported(t, f, "Waiting.") // the new Pi's script starts over
	if n, _ := calledWith(t, log, "call you asked for"); n != 0 || !slices.Equal(onCalls(f), []string{"wake"}) {
		t.Fatalf("called %d times, calls %v", n, onCalls(f))
	}
	if n, _ := calledWith(t, log, "The run of this task is finished"); n != 2 {
		t.Fatalf("the report was asked %d times", n)
	}
	timeUp(f)
	waitFor(t, "the kept call", func() bool { n, _ := calledWith(t, log, "call you asked for"); return n == 1 })
}

// A fresh start of the Lead keeps the call; a Pi that ended drops a parked
// step's, and the step is asked again, once.
func TestAFreshStartKeepsACallAndAnEndedPiDoesNot(t *testing.T) {
	done := filepath.Join(t.TempDir(), "done")
	f, _, log, gate := reportParks(t, "Waiting.")
	wake(t, f, done, 30)
	parkReport(t, f, gate)
	if err := f.FreshStart("lead"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(onCalls(f), []string{"report T-1"}) {
		t.Fatalf("after a fresh start: %v", onCalls(f))
	}
	os.WriteFile(done, nil, 0o644)
	reported(t, f, "Built and seen.")

	f, _, log, gate = reportParks(t, "Waiting.", pitest.Rule{Match: "die now", Exit: true, Once: true})
	wake(t, f, "", 30)
	parkReport(t, f, gate)
	f.queueLeadNote("", "owner", "die now", "", true, nil)
	reported(t, f, "Waiting.") // the new Pi's script starts over
	if n, _ := calledWith(t, log, "call you asked for"); n != 0 || len(onCalls(f)) != 0 {
		t.Fatalf("called %d times, calls %v", n, onCalls(f))
	}
	if n, _ := calledWith(t, log, "The run of this task is finished"); n != 2 {
		t.Fatalf("the report was asked %d times", n)
	}
}

// A stopped task's call is dropped, a parked step's and one with a turn of
// its own.
func TestAStoppedTasksCallIsDropped(t *testing.T) {
	f, _, log, gate := reportParks(t, "Waiting.")
	wake(t, f, "", 30)
	parkReport(t, f, gate)
	f.mu.Lock()
	f.st.LeadQueue = append(f.st.LeadQueue, &leadTurn{ID: "L-90", Task: "T-1", Kind: "wake", Call: &leadCall{Due: time.Now().Add(time.Hour)}})
	f.mu.Unlock()
	if _, err := f.StopTask("lead", "T-1", "not needed"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the calls dropped", func() bool { return len(leadQueue(f)) == 0 })
	timeUp(f)
	f.callStep()
	if n, _ := calledWith(t, log, "call you asked for"); n != 0 {
		t.Fatal("a stopped task's call came")
	}
}

// A call asked in a turn from the phone answers there too, also one asked
// from the turn a call brought.
func TestACallFromThePhoneAnswersToThePhone(t *testing.T) {
	first, second := pitest.NewGate(t), pitest.NewGate(t)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "slow one", Reply: "I started it.", Until: first.File, Once: true},
		pitest.Rule{Match: "call you asked for", Reply: "Still running.", Until: second.File, Once: true},
		pitest.Rule{Match: "call you asked for", Reply: "It passed."},
	)
	f := open(t, dir)
	if _, _, err := f.SayOutside("slow one", "", "7:1:1", nil); err != nil {
		t.Fatal(err)
	}
	for _, gate := range []pitest.Gate{first, second} {
		waitFor(t, "the turn", gate.Reached)
		wake(t, f, "", 5)
		gate.Open()
		waitFor(t, "the call's turn", func() bool { return slices.Equal(onCalls(f), []string{"wake"}) })
		timeUp(f)
	}
	got := replies(t, f, 3)
	// The phone takes one answer per ref, and one in its own chat only.
	refs := map[string]bool{}
	for i, want := range []string{"I started it.", "Still running.", "It passed."} {
		if got[i].Text != want || !strings.HasPrefix(got[i].Ref, "7:1:1") {
			t.Errorf("reply %d: %+v", i, got[i])
		}
		refs[got[i].Ref] = true
	}
	if len(refs) != 3 {
		t.Errorf("answers share a ref: %+v", got)
	}
	if n, _ := calledWith(t, log, phoneAsk); n != 3 {
		t.Errorf("%d turns were told to answer a phone", n)
	}
}

// A closed task's call is dropped and never comes.
func TestAClosedTasksCallIsDropped(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	id := newTask(f, "Not needed")
	hand(t, f, id, LaneBacklog, HandMove{})
	f.st.LeadQueue = []*leadTurn{{ID: "L-90", Task: id, Kind: "owner", Running: true}}
	wake(t, f, "", 1)
	f.mu.Lock()
	f.callEnded("L-90", leadResult{reply: "I started it."})
	f.removeTurn("L-90")
	f.mu.Unlock()
	if got := onCalls(f); !slices.Equal(got, []string{"wake " + id}) {
		t.Fatalf("calls %v", got)
	}
	if err := f.SetItemStateBy(id, "done", "the Lead", "not needed"); err != nil {
		t.Fatal(err)
	}
	timeUp(f)
	f.callStep()
	if q := leadQueue(f); len(q) != 0 || item(t, f, id).Ended != EndClosed {
		t.Fatalf("ended %q, left %+v", item(t, f, id).Ended, q)
	}
}

// The Lead held in a pause, its own stage parked on a call, is taken off the
// stages a rebuild waits for once.
func TestAHeldLeadsParkedStageCountsOnce(t *testing.T) {
	f := heldOpen(t, project(t, linear, "analyst:spec", "builder:implement"))
	f.mu.Lock()
	defer f.mu.Unlock()
	lead := f.member("lead")
	lead.held = true
	f.busy[lead.Copy] = "T-1"
	f.st.Pause = &Pause{}
	f.st.LeadQueue = []*leadTurn{{ID: "L-9", Kind: "stage", Task: "T-1", Call: &leadCall{}}}
	if n := f.drainStages(); n != 0 {
		t.Errorf("%d stages", n)
	}
	lead.held = false
	delete(f.busy, lead.Copy)
	f.st.Pause, f.st.LeadQueue = nil, nil
}
