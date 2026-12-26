package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
)

// verdictWays is build, then review, which goes back to build or to the
// end by the Reviewer's verdict.
const verdictWays = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      to:
        - stage: build
          when: the verdict is changes needed
        - stage: end
          when: the verdict is ready
`

// askTheLead is the team's switch: the Lead routes and reports every task.
const askTheLead = "x-rig-roll:\n  leadRoutes: ask\n"

func verdictRules(review ...pitest.Rule) []pitest.Rule {
	return append([]pitest.Rule{
		{Match: "Is this small?", Reply: "A plan is needed.\nSIZE: normal"},
		{Match: "Choose where the run goes next", Reply: "It is done.\nNEXT: end"},
		{Match: "Write a short report", Reply: "The Lead's report."},
		{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"}},
	}, review...)
}

func leadKinds(t *testing.T, log string) map[string]int {
	t.Helper()
	prompts, _ := leadPrompts(t, log)
	n := map[string]int{}
	for _, p := range prompts {
		for _, k := range []string{"size", "route", "report", "gate", "note", "owner"} {
			if strings.Contains(firstLine(p), "· "+k+"]") {
				n[k]++
			}
		}
	}
	return n
}

func blockBy(it *Item, who, text string) bool {
	for _, b := range it.Blocks {
		if b.Who == who && strings.Contains(b.Text, text) {
			return true
		}
	}
	return false
}

func mergeCardOf(t *testing.T, f *Factory, id string) *Item {
	t.Helper()
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, id)); return d != nil && d.Kind == "merge" })
	return item(t, f, id)
}

// A ready verdict goes to the end with no Lead turn, and rig-roll writes
// the report: a normal task costs the Lead one turn, its size.
func TestAReadyVerdictEndsWithNoLeadTurn(t *testing.T) {
	dir := project(t, verdictWays, "builder:implement", "reviewer:review")
	log := pitest.Use(t, verdictRules(pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\n\nVERDICT: ready"})...)
	f := open(t, dir)
	f.Say("lead", "Make it", "")
	it := mergeCardOf(t, f, "T-1")
	if !hasBlock(it, "Routed to end: the Reviewer's verdict is ready.") {
		t.Fatalf("no route line: %+v", it.Blocks)
	}
	if !hasBlock(it, "Done: Reviewer's verdict is ready.") {
		t.Fatalf("no report: %+v", it.Blocks)
	}
	if k := leadKinds(t, log); k["size"] != 1 || k["route"] != 0 || k["report"] != 0 {
		t.Fatalf("Lead turns %v", k)
	}
}

// Changes needed goes back to the build stage, with no Lead turn.
func TestChangesNeededGoesBackToBuild(t *testing.T) {
	dir := project(t, verdictWays, "builder:implement", "reviewer:review")
	log := pitest.Use(t, verdictRules(
		pitest.Rule{Match: `Stage "review"`, Reply: "A test is missing.\nVERDICT: changes needed", Once: true},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine now.\nVERDICT: ready"},
	)...)
	f := open(t, dir)
	f.Say("lead", "Make it", "")
	it := mergeCardOf(t, f, "T-1")
	if !hasBlock(it, "Routed to build: the Reviewer's verdict is changes needed.") {
		t.Fatalf("no route line: %+v", it.Blocks)
	}
	var stages []string
	for _, l := range it.Run.Log {
		stages = append(stages, l.Stage)
	}
	if got := strings.Join(stages, " "); got != "build review build review" {
		t.Fatalf("stages %s", got)
	}
	if k := leadKinds(t, log); k["route"] != 0 || k["report"] != 0 {
		t.Fatalf("Lead turns %v", k)
	}
}

// A verdict counts only when it stands alone on its line, and the last
// VERDICT line decides, also when it is unclear.
func TestAVerdictCountsOnlyAsAWholeLine(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"VERDICT: ready", "ready"},
		{"VERDICT: changes needed", "changes needed"},
		{"VERDICT: ready.", "ready"},
		{"VERDICT: changes needed.", "changes needed"},
		{"Verdict: Ready", "ready"},
		{"verdict: CHANGES NEEDED", "changes needed"},
		{"**VERDICT:** ready", "ready"},
		{"**VERDICT**: changes needed", "changes needed"},
		{"**VERDICT: ready**", "ready"},
		{"**VERDICT: changes needed.**", "changes needed"},
		{"VERDICT: **ready**.", "ready"},
		{"VERDICT: **changes needed**", "changes needed"},
		{"__VERDICT: ready__", "ready"},
		{"`VERDICT: ready`", "ready"},
		{"`VERDICT: changes needed`.", "changes needed"},
		{"Fine.\r\n\r\n  VERDICT: ready  \r\n", "ready"},
		{"VERDICT: ready\n\nThe shots are in the folder.", "ready"},

		{"VERDICT: ready once T-126 is merged", ""},
		{"VERDICT: ready, but a test is missing", ""},
		{"**VERDICT:** ready, but a test is missing", ""},
		{"VERDICT: ready. One small thing is left.", ""},
		{"VERDICT: changes needed: a test is missing", ""},
		{"VERDICT: not ready", ""},
		{"VERDICT: readying", ""},
		{"VERDICT:", ""},
		{"VERDICT:\nready", ""},
		{"My VERDICT: ready", ""},
		{"VERDICT: ready or VERDICT: changes needed", ""},

		{"", ""},
		{"Looks fine to me.", ""},
		{"It is ready", ""},

		{"VERDICT: ready\nVERDICT: ready once T-126 is merged", ""},
		{"VERDICT: changes needed\n\nVERDICT: ready, but look again", ""},
		{"VERDICT: ready once T-126 is merged\n\nVERDICT: ready", "ready"},
		{"VERDICT: ready, but look again\nVERDICT: changes needed", "changes needed"},
		{"VERDICT: ready\nVERDICT: changes needed", "changes needed"},
	} {
		if got := verdict(c.text); got != c.want {
			t.Errorf("%q: got %q, want %q", c.text, got, c.want)
		}
	}
}

// A missing or unclear verdict leaves the choice to the Lead, and the
// report too.
func TestAnUnclearVerdictAsksTheLead(t *testing.T) {
	for _, reply := range []string{"Looks fine to me.", "VERDICT: maybe later", "VERDICT: ready once T-126 is merged"} {
		t.Run(reply, func(t *testing.T) {
			dir := project(t, verdictWays, "builder:implement", "reviewer:review")
			log := pitest.Use(t, verdictRules(pitest.Rule{Match: `Stage "review"`, Reply: reply})...)
			f := open(t, dir)
			f.Say("lead", "Make it", "")
			it := mergeCardOf(t, f, "T-1")
			if k := leadKinds(t, log); k["route"] != 1 || k["report"] != 1 {
				t.Fatalf("Lead turns %v", k)
			}
			if !blockBy(it, "lead", "The Lead's report.") || hasBlock(it, "Routed to") || hasBlock(it, "Done: ") {
				t.Fatalf("blocks %+v", it.Blocks)
			}
		})
	}
}

// A team that switched it off has the Lead route and report every task.
func TestTheSwitchAsksTheLeadEveryTime(t *testing.T) {
	dir := project(t, verdictWays+askTheLead, "builder:implement", "reviewer:review")
	log := pitest.Use(t, verdictRules(pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"})...)
	f := open(t, dir)
	if !f.def.AskLead {
		t.Fatal("x-rig-roll.leadRoutes: ask was not read")
	}
	f.Say("lead", "Make it", "")
	mergeCardOf(t, f, "T-1")
	if k := leadKinds(t, log); k["route"] != 1 || k["report"] != 1 {
		t.Fatalf("Lead turns %v", k)
	}
}

// Two ways to the same place, or none, or a review that is not the
// review stage, leave a choice: the Lead is asked.
func TestOnlyOneMatchingWayIsTakenByItself(t *testing.T) {
	ways := func(to ...string) []ofs.Edge {
		var out []ofs.Edge
		for _, s := range to {
			out = append(out, ofs.Edge{Stage: s, When: "when " + s})
		}
		return out
	}
	for _, c := range []struct {
		handover, from string
		edges          []ofs.Edge
		want           string
	}{
		{"VERDICT: ready", "review", ways("build", "end"), "end"},
		{"**VERDICT:** changes needed", "review", ways("build", "end"), "build"},
		{"VERDICT: ready", "review", ways("build", "end", "end"), ""},
		{"VERDICT: changes needed", "review", ways("build", "build", "end"), ""},
		{"VERDICT: changes needed", "review", ways("end"), ""},
		{"VERDICT: ready", "build", ways("review", "end"), ""},
		{"no verdict here", "review", ways("build", "end"), ""},
		{"VERDICT: changes needed\n\nVERDICT: ready", "review", ways("build", "end"), "end"},
	} {
		if got, _ := pickByVerdict(c.handover, c.from, "review", "build", c.edges); got != c.want {
			t.Errorf("%q from %s to %v: got %q, want %q", c.handover, c.from, c.edges, got, c.want)
		}
	}
}

// A small task costs the Lead one turn: its size. rig-roll writes the report.
func TestASmallTaskCostsOneLeadTurn(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	log := pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "One label.\nSIZE: small"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Fixed the typo.", Write: &pitest.Write{Path: "README.md", Text: "hello world\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Fix the typo", "")
	it := mergeCardOf(t, f, "T-1")
	if k := leadKinds(t, log); k["size"] != 1 || k["report"] != 0 || k["route"] != 0 {
		t.Fatalf("Lead turns %v", k)
	}
	if !hasBlock(it, "Done: a small task") {
		t.Fatalf("no report: %+v", it.Blocks)
	}
}

// Turns queued while the Lead works are given one by one: each prompt
// carries one turn, and nothing is steered into a running turn.
func TestTwoQueuedTurnsArriveOneByOne(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	rules, note := heldNote(t)
	log := pitest.Use(t, rules...)
	f := open(t, dir)
	f.TellLead("first, slow note")
	waitFor(t, "the Lead on the note", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	f.TellLead("second note")
	f.TellLead("third note")
	note.Open()
	waitFor(t, "all three", func() bool { return len(leadQueue(f)) == 0 })
	prompts, steered := leadPrompts(t, log)
	if steered || len(prompts) != 3 {
		t.Fatalf("steered %v, prompts %q", steered, prompts)
	}
	for i, want := range []string{"first", "second", "third"} {
		if !strings.Contains(prompts[i], want) || strings.Count(prompts[i], " · note]") != 1 {
			t.Fatalf("prompt %d: %q", i, prompts[i])
		}
	}
}

// The stuck sign of Dec 21: a task's turn that nothing will ever answer
// (its task done, closed, gone, or at another step) leaves the mailbox at
// once, and the line on the Lead goes away.
func TestATurnNothingAnswersLeavesTheMailbox(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	f.items["T-7"] = conv("T-7", "done", "Merged.", &Run{Step: "done"})
	f.items["T-8"] = conv("T-8", "done", "Closed.", &Run{Step: "work", Paused: "closed"})
	f.items["T-8"].Ended = EndClosed
	f.items["T-9"] = conv("T-9", "open", "", &Run{Step: "merge"})
	f.st.LeadQueue = append(f.st.LeadQueue,
		&LeadTurn{ID: "L-71", Task: "T-7", Kind: "report"},
		&LeadTurn{ID: "L-72", Task: "T-8", Kind: "card"},
		&LeadTurn{ID: "L-73", Task: "T-9", Kind: "report"},
		&LeadTurn{ID: "L-74", Task: "T-6", Kind: "route"},
	)
	f.mu.Unlock()
	f.kickLead()
	waitFor(t, "the mailbox empty", func() bool { return len(leadQueue(f)) == 0 })
	if s := f.Summary().LeadLine; s != "" {
		t.Fatalf("lead line %q", s)
	}
	// A closed task costs the Lead no turn at all.
	f.queueLeadNote("T-8", "member", "about the closed task", "", false, nil)
	if q := leadQueue(f); len(q) != 0 {
		t.Fatalf("a closed task's message was queued: %+v", q)
	}
}

// The fault of Dec 21: the Lead was on the T-62 report (L-80) when the hub
// restarted. The prompt stayed in its session with no answer, the next
// turn (T-63 size, L-81) came after it, and the Lead answered both in one
// reply. Now the turn after a restart tells the Lead not to answer the cut
// one there, and a cut turn that nothing will answer leaves the mailbox.
func TestACutTurnIsNeverAnsweredInsideTheNext(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	f.items["T-62"] = conv("T-62", "open", "", &Run{Step: "report", Paused: "stopped"})
	f.st.LeadQueue = append(f.st.LeadQueue, &LeadTurn{ID: "L-80", Task: "T-62", Kind: "report", Running: true})
	f.saveState()
	f.mu.Unlock()
	f.Close()

	f = open(t, dir)
	if q := leadQueue(f); len(q) != 0 {
		t.Fatalf("the cut turn waits for ever: %+v", q)
	}
	f.TellLead("the next note")
	waitFor(t, "the note", func() bool { p, _ := leadPrompts(t, log); return indexOf(p, "the next note") >= 0 })
	prompts, _ := leadPrompts(t, log)
	p := prompts[indexOf(prompts, "the next note")]
	if !strings.Contains(p, "The hub restarted before you answered L-80 (T-62 report). Do not answer it here") || !strings.Contains(p, "Answer only this turn, L-") {
		t.Fatalf("prompt %q", p)
	}
	// Told once.
	f.TellLead("a later note")
	waitFor(t, "the later note", func() bool { p, _ := leadPrompts(t, log); return indexOf(p, "a later note") >= 0 })
	prompts, _ = leadPrompts(t, log)
	if strings.Contains(prompts[indexOf(prompts, "a later note")], "L-80") {
		t.Fatal("the cut turn was told twice")
	}
}

// A piece the Lead was on when the hub stopped comes again first, saying
// so; the pictures of the mail survive the restart; the owner's piece goes
// ahead of the rest; each piece shows when it came in.
func TestTheMailboxKeepsItsMailOverARestart(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	rules, note := heldNote(t)
	log := pitest.Use(t, rules...)
	f := open(t, dir)
	f.TellLead("slow note")
	waitFor(t, "the Lead on the note", func() bool { q := leadQueue(f); return len(q) == 1 && q[0].Running })
	f.TellLead("a plain note")
	pic := []Image{{Type: "image", Data: "aGVsbG8=", MimeType: "image/png"}}
	f.queueLeadNote("", "owner", "look at this picture", "", true, pic)
	q := leadQueue(f)
	if len(q) != 3 || q[1].Kind != "owner" || q[1].At == "" || !q[1].Images || q[2].Words != "note from rig-roll" {
		t.Fatalf("mailbox %+v", q)
	}
	f.Close()
	if _, err := os.Stat(filepath.Join(dir, ".rig-roll", "lead-mail", q[1].Turn+".json")); err != nil {
		t.Fatalf("the picture was not saved: %v", err)
	}

	f = open(t, dir)
	note.Open()
	waitFor(t, "the mailbox empty", func() bool { return len(leadQueue(f)) == 0 })
	prompts, _ := leadPrompts(t, log)
	slow, own, plain := -1, indexOf(prompts, "look at this picture"), indexOf(prompts, "a plain note")
	for i, p := range prompts {
		if strings.Contains(p, "slow note") {
			slow = i // the last time it was given
		}
	}
	if !(slow < own && own < plain) {
		t.Fatalf("order %d %d %d: %q", slow, own, plain, prompts)
	}
	if !strings.Contains(prompts[slow], "The hub restarted while you were on "+q[0].Turn+", so it comes again here.") {
		t.Fatalf("the cut turn did not say so: %q", prompts[slow])
	}
	b, _ := os.ReadFile(log)
	found := false
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, "look at this picture") && strings.Contains(line, "aGVsbG8=") {
			found = true
		}
	}
	if !found {
		t.Fatal("the picture was lost over the restart")
	}
	if _, err := os.Stat(filepath.Join(dir, ".rig-roll", "lead-mail", q[1].Turn+".json")); err == nil {
		t.Fatal("the picture's file stayed after its turn")
	}
}
