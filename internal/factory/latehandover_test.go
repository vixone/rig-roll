package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// heldPlan runs T-1 with the Analyst held in its first plan while the
// messages reach it, and gives the Analyst's hand-over as recorded, the
// hand-over file and the fakes' log.
func heldPlan(t *testing.T, plan string, rules []pitest.Rule, messages ...string) (handover, file, log string) {
	t.Helper()
	dir := project(t, linear, "analyst:spec", "builder:implement")
	gate := pitest.NewGate(t)
	log = pitest.Use(t, append([]pitest.Rule{{Match: `Stage "understand"`, Reply: plan, Until: gate.File}}, rules...)...)
	f := open(t, dir)
	f.Say("lead", "Plan a change", "")
	waitFor(t, "the plan's turn", func() bool { return sentWith(t, log, `Stage \"understand\"`) == 1 })
	for _, m := range messages {
		if _, err := f.MessageMember("builder", "analyst", m, "T-1", false); err != nil {
			t.Fatal(err)
		}
	}
	gate.Open()
	waitFor(t, "the run to finish", func() bool { return item(t, f, "T-1").State == "done" })
	ws := workItems(f, "T-1", "analyst")
	if len(ws) != 1 {
		t.Fatalf("work items %+v", ws)
	}
	for _, b := range item(t, f, ws[0].ID).Blocks {
		if b.Who == "analyst" {
			handover = b.Text
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, ".rig-roll", "conversations", "T-1", "01-understand.md"))
	if err != nil {
		t.Fatal(err)
	}
	all, _ := os.ReadFile(log)
	return handover, string(b), string(all)
}

var readTool = []map[string]any{{"name": "read", "args": map[string]any{"path": "a.txt"}}}

// T-243's order: a plan, a message, tool calls, a second message, and the
// revised plan with no tool call after it.
func TestARevisedPlanAfterALateMessageReachesTheNextStage(t *testing.T) {
	handover, file, log := heldPlan(t, "PLAN ONE", []pitest.Rule{
		{Match: "Use SQLite", Tools: readTool},
		{Match: "Use Postgres", Reply: "PLAN TWO"},
	}, "Use SQLite", "Use Postgres")
	want := "PLAN ONE\n\n" + lateLine + "\n\nPLAN TWO"
	if handover != want {
		t.Fatalf("hand-over %q", handover)
	}
	if !strings.Contains(file, want) {
		t.Fatalf("hand-over file %q", file)
	}
	brief := ""
	for l := range strings.SplitSeq(log, "\n") {
		if strings.Contains(l, `Stage \"build\"`) {
			brief = l
		}
	}
	for _, s := range []string{"PLAN ONE", "counts", "PLAN TWO"} {
		if !strings.Contains(brief, s) {
			t.Fatalf("the build brief lacks %q: %s", s, brief)
		}
	}
}

func TestAShortLateReplyKeepsTheWholeHandover(t *testing.T) {
	plan := "PLAN\n\n1. one\n2. two"
	handover, _, _ := heldPlan(t, plan, []pitest.Rule{{Match: "Use SQLite", Reply: "Noted."}}, "Use SQLite")
	if handover != plan+"\n\n"+lateLine+"\n\nNoted." {
		t.Fatalf("hand-over %q", handover)
	}
}

func TestARunWithNoLateMessageHandsOverAsBefore(t *testing.T) {
	handover, _, _ := heldPlan(t, "PLAN ONE", nil)
	if handover != "PLAN ONE" {
		t.Fatalf("hand-over %q", handover)
	}
}

func TestAReviewersLaterVerdictCounts(t *testing.T) {
	const changes = "1: met\n2: not met – missing\n3: met\nVERDICT: changes needed"
	for _, c := range []struct{ name, first, late, stages string }{
		{"ready after changes needed", changes, allMet, "build review"},
		{"changes needed after ready", allMet, changes, "build review build review"},
		{"noted after ready", allMet, "Noted.", "build review"},
		{"noted after changes needed", changes, "Noted.", "build review build review"},
	} {
		t.Run(c.name, func(t *testing.T) {
			gate := pitest.NewGate(t)
			f, log := acceptRig(t,
				pitest.Rule{Match: `Stage "review"`, Reply: c.first, Until: gate.File, Once: true},
				pitest.Rule{Match: "Look again", Reply: c.late})
			f.Say("lead", "Make it", "")
			waitFor(t, "the review's turn", func() bool { return sentWith(t, log, `Stage \"review\"`) == 1 })
			if _, err := f.MessageMember("builder", "reviewer", "Look again", "T-1", false); err != nil {
				t.Fatal(err)
			}
			gate.Open()
			it := mergeCardOf(t, f, "T-1")
			if s := stagesOf(it); s != c.stages || cardLine(it) != "Met 3 of 3." || marksOf(it) != "met|met|met" {
				t.Fatalf("stages %q card %q marks %q", s, cardLine(it), marksOf(it))
			}
		})
	}
}

// The Lead's set form is read from its own reply, and its answer to the
// owner's late words shows in the chat they came from.
func TestTheLeadsSetFormIsReadWithTheOwnersLateWords(t *testing.T) {
	gate := pitest.NewGate(t)
	f, log := acceptRig(t,
		pitest.Rule{Match: "Is this small?", Reply: threeCriteria, Until: gate.File},
		pitest.Rule{Match: "Any news?", Reply: "Yes, I am sizing it."})
	f.Say("lead", "Make it", "")
	waitFor(t, "the size turn", func() bool { return sentWith(t, log, "Is this small?") == 1 })
	if err := f.Member("lead").say("Any news?", "T-1"); err != nil {
		t.Fatal(err)
	}
	gate.Open()
	it := mergeCardOf(t, f, "T-1")
	if s := stagesOf(it); s != "build review" || len(it.Run.Criteria) != 3 {
		t.Fatalf("stages %q criteria %+v", s, it.Run.Criteria)
	}
	for _, b := range it.Blocks {
		if b.Who == "lead" && b.To == "you" && b.Text == "Yes, I am sizing it." {
			return
		}
	}
	t.Fatalf("the answer is not in the task's thread: %+v", it.Blocks)
}
