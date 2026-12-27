package factory

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func criteriaOf(it *Item) []string {
	var out []string
	for _, c := range it.Run.Criteria {
		out = append(out, c.Text)
	}
	return out
}

func countIn(list []string, sub string) int {
	n := 0
	for _, s := range list {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}

func TestParseCriteria(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       []string
		before     string
	}{
		{"none", "It needs a plan.\nSIZE: normal", nil, ""},
		{"plain", "Two parts.\nCRITERIA:\n1. a\n2. b\nSIZE: normal", []string{"a", "b"}, "Two parts."},
		{"capped", "CRITERIA:\n1. a\n2. b\n3. c\n4. d\n5. e\n6. f\n7. g", []string{"a", "b", "c", "d", "e"}, ""},
		{"odd", "**Criteria:**\n\n1) the **button** works\n- the label reads Save\n\nSome closing words.\nSIZE: small", []string{"the **button** works", "the label reads Save"}, ""},
		{"last block wins", "CRITERIA:\n1. old\n\nOn second thought:\nCRITERIA:\n1. new", []string{"new"}, "CRITERIA:\n1. old\n\nOn second thought:"},
		{"stops at prose", "CRITERIA:\n1. a\nThat is all.\n3. not this", []string{"a"}, ""},
	} {
		got, before := parseCriteria(c.text)
		if strings.Join(got, "|") != strings.Join(c.want, "|") || before != c.before {
			t.Errorf("%s: got %q before %q, want %q before %q", c.name, got, before, c.want, c.before)
		}
	}
}

// The size reply is parsed into criteria, kept in brief.md and in state, a
// restart keeps them, and every later stage is pointed at brief.md.
func TestTheSizeTurnSetsTheCriteria(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	log := pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "It needs a plan.\nCRITERIA:\n1. new.txt exists\n2. the readme names it\nSIZE: normal"},
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: add a file."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.\nVERDICT: ready"},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	c := item(t, f, "T-1")
	if got := criteriaOf(c); strings.Join(got, "|") != "new.txt exists|the readme names it" {
		t.Fatalf("criteria: %q", got)
	}
	brief, err := os.ReadFile(f.briefPath("T-1"))
	if err != nil || !strings.Contains(string(brief), "1. new.txt exists\n2. the readme names it") || !strings.Contains(string(brief), "Add a file") {
		t.Fatalf("brief.md: %v %s", err, brief)
	}
	prompts, _ := leadPrompts(t, log)
	if countIn(prompts, "Is this small?") != 1 || countIn(prompts, briefMark) != 0 {
		t.Fatalf("a normal task cost an extra Lead turn: %d size, %d brief", countIn(prompts, "Is this small?"), countIn(prompts, briefMark))
	}
	b, _ := os.ReadFile(log)
	for _, stage := range []string{"understand", "build", "review"} {
		if !stageHas(string(b), stage, "What counts as done: "+f.briefPath("T-1")) {
			t.Errorf("the %s stage's brief does not name brief.md", stage)
		}
	}

	f.Close()
	g := open(t, dir)
	if got := criteriaOf(item(t, g, "T-1")); len(got) != 2 {
		t.Fatalf("after a restart: %q", got)
	}
}

// stageHas says whether the prompt of a stage in the fake Pi's log has sub.
func stageHas(log, stage, sub string) bool {
	for line := range strings.SplitSeq(log, "\n") {
		if strings.Contains(line, `Stage \"`+stage+`\"`) && strings.Contains(line, strings.ReplaceAll(sub, `"`, `\"`)) {
			return true
		}
	}
	return false
}

func TestASmallTaskCostsNoExtraLeadTurn(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	log := pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "One label.\nCRITERIA:\n1. the typo is gone\nSIZE: small"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Fixed the typo.", Write: &pitest.Write{Path: "README.md", Text: "hello world\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Fix the typo in the readme", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	c := item(t, f, "T-1")
	if c.Run.Route != "small" || strings.Join(criteriaOf(c), "|") != "the typo is gone" {
		t.Fatalf("route %q criteria %q", c.Run.Route, criteriaOf(c))
	}
	prompts, _ := leadPrompts(t, log)
	if countIn(prompts, "Is this small?") != 1 || countIn(prompts, briefMark) != 0 {
		t.Fatal("a small task cost an extra Lead turn")
	}
	b, _ := os.ReadFile(log)
	if !stageHas(string(b), "build", "brief.md") {
		t.Fatal("the Builder's brief does not name brief.md")
	}
}

// With routing off there is no size turn, so exactly one brief turn takes
// its place.
func TestRoutingOffAddsOneBriefTurn(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	log := pitest.Use(t,
		pitest.Rule{Match: briefMark, Reply: "CRITERIA:\n1. new.txt exists"},
		pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready"},
	)
	f := open(t, dir)
	f.PatchConfig(ConfigPatch{Route: new(false)})
	f.Say("lead", "Add a file", "")
	waitFor(t, "end", func() bool { s := item(t, f, "T-1").State; return s == "done" || s == "waiting" })
	prompts, _ := leadPrompts(t, log)
	if n := countIn(prompts, briefMark); n != 1 || countIn(prompts, "Is this small?") != 0 {
		t.Fatalf("%d brief turns, %d size turns", n, countIn(prompts, "Is this small?"))
	}
	if got := criteriaOf(item(t, f, "T-1")); strings.Join(got, "|") != "new.txt exists" {
		t.Fatalf("criteria: %q", got)
	}
	b, _ := os.ReadFile(log)
	if !stageHas(string(b), "build", "brief.md") {
		t.Fatal("the Builder's brief does not name brief.md")
	}
}

// A team with one stage (as Solo) gets the brief turn too.
func TestAOneStageTeamGetsABriefTurn(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: briefMark, Reply: "Assumed a text file.\nCRITERIA:\n1. it is done"})
	f := open(t, dir)
	f.PatchConfig(ConfigPatch{Auto: new(true)})
	f.Say("lead", "Do it", "")
	waitFor(t, "end", func() bool { s := item(t, f, "T-1").State; return s == "done" || s == "waiting" })
	prompts, _ := leadPrompts(t, log)
	if countIn(prompts, briefMark) != 1 {
		t.Fatalf("brief turns: %d", countIn(prompts, briefMark))
	}
	brief, _ := os.ReadFile(f.briefPath("T-1"))
	if !strings.Contains(string(brief), "Assumed a text file.") || !strings.Contains(string(brief), "1. it is done") {
		t.Fatalf("brief.md: %s", brief)
	}
}

// A team with no Lead gets no brief turn and no brief.md, and says so.
func TestNoLeadNoBrief(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	f.def.Foreman = ""
	f.mu.Unlock()
	f.newConversationIn(LaneWaiting, "Do it", "Do it", "you", nil, nil)
	waitFor(t, "the build", func() bool { return len(item(t, f, "T-1").Run.Log) > 0 })
	b, _ := os.ReadFile(log)
	if strings.Contains(string(b), briefMark) {
		t.Fatal("a team with no Lead was asked for a brief")
	}
	if _, err := os.Stat(f.briefPath("T-1")); err == nil {
		t.Fatal("brief.md was written with no Lead")
	}
	said := false
	for _, bl := range item(t, f, "T-1").Blocks {
		said = said || strings.Contains(bl.Text, "no Lead, so no criteria were set")
	}
	if !said {
		t.Fatal("the task does not say it has no criteria")
	}
}

// The fixed Lead block survives a prompt edit, and standing "- Always:"
// lines come first in every brief.
func TestTheLeadBlockAndStandingCriteria(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "CRITERIA:\n1. new.txt exists\nSIZE: normal"},
		pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready"},
	)
	f := open(t, dir)
	if err := f.setPromptSections("lead", map[string]string{"role": "You lead.", "done": "- Always: the tests pass\n- Usually: tidy\n- Always: the readme is current"}); err != nil {
		t.Fatal(err)
	}
	sec, _, _ := f.PromptSections("lead")
	if strings.Contains(sec["role"]+sec["does"], "Your role as Lead") {
		t.Fatal("the fixed block was read back into the editable sections")
	}
	f.mu.Lock()
	p := f.composePrompt(f.member("lead"), f.work)
	pb := f.composePrompt(f.member("builder"), f.work)
	f.mu.Unlock()
	if !strings.Contains(p, "## Your role as Lead") || !strings.Contains(p, "You lead.") {
		t.Fatal("the Lead's prompt lost the fixed block after an edit")
	}
	if strings.Contains(pb, "Your role as Lead") {
		t.Fatal("the Builder got the Lead's block")
	}
	f.Say("lead", "Add a file", "")
	waitFor(t, "end", func() bool { s := item(t, f, "T-1").State; return s == "done" || s == "waiting" })
	if got := strings.Join(criteriaOf(item(t, f, "T-1")), "|"); got != "the tests pass|the readme is current|new.txt exists" {
		t.Fatalf("criteria: %q", got)
	}
}
