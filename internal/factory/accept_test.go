package factory

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

const threeCriteria = "It needs a review.\nCRITERIA:\n1. a.txt exists\n2. the readme names it\n3. the tests pass\nSIZE: normal"

const allMet = "Fine.\n1: met – seen in the diff\n2: met – seen in the diff\n3: met – the check passed\nVERDICT: ready"

// acceptRules is a build and review task with three criteria. The rules
// given come first, so they win over the usual replies.
func acceptRules(rules ...pitest.Rule) []pitest.Rule {
	return append(rules,
		pitest.Rule{Match: "Is this small?", Reply: threeCriteria},
		pitest.Rule{Match: "Choose where the run goes next", Reply: "It is done.\nNEXT: end"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: "a\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: allMet},
	)
}

func acceptRig(t *testing.T, rules ...pitest.Rule) (*Factory, string) {
	t.Helper()
	dir := project(t, verdictWays, "builder:implement", "reviewer:review")
	log := pitest.Use(t, acceptRules(rules...)...)
	f := open(t, dir)
	f.PatchConfig(ConfigPatch{Check: new("exit 0")})
	return f, log
}

func marksOf(it *Item) string {
	var out []string
	for _, c := range it.Run.Criteria {
		out = append(out, c.Mark)
	}
	return strings.Join(out, "|")
}

func cardLine(it *Item) string { return pending(it).Evidence[0] }

func stagesOf(it *Item) string {
	var out []string
	for _, l := range it.Run.Log {
		out = append(out, l.Stage)
	}
	return strings.Join(out, " ")
}

func TestParseMarks(t *testing.T) {
	cs := []Criterion{{Text: "a"}, {Text: "b"}, {Text: "c"}}
	for _, c := range []struct{ text, want string }{
		{"1: met – x\n2: not met – y\n3: could not verify – z", "met x|not met y|could not verify z"},
		{"- **1: met** – x\n* 2: **Not met** - y\r\nCriterion 3: met", "met x|not met y|met "},
		{"**1**: met: x\n2. met (x)\n3) not met; y", "met x|met x)|not met y"},
		{"1: met – old\n1: not met – new\n2: met\n3: met.", "not met new|met |met "},
		{"1: met only in part\n2: metrics\n3: maybe\n4: met\n0: met", strings.Repeat("|could not verify "+noMark, 3)[1:]},
		{"1: met, but not the label\n2: met", "could not verify " + noMark + "|met |could not verify " + noMark},
	} {
		got, all := parseMarks(c.text, cs)
		var out []string
		for _, g := range got {
			out = append(out, g.Mark+" "+g.Why)
		}
		if strings.Join(out, "|") != c.want || all {
			t.Errorf("%q: got %q (all %v), want %q", c.text, out, all, c.want)
		}
	}
	if _, all := parseMarks(allMet, cs); !all {
		t.Error("three met lines are not all met")
	}
	if cs[0].Mark != "" {
		t.Error("the slice given was changed")
	}
}

func TestParseAcceptance(t *testing.T) {
	for _, c := range []struct {
		text, stage string
		n           int
		ok          bool
	}{
		{"VERDICT: accept", "", 0, true},
		{"**VERDICT: accept.**", "", 0, true},
		{"VERDICT: back build – 2", "build", 2, true},
		{"**VERDICT:** back to Build - criterion 2", "Build", 2, true},
		{"VERDICT: back fix-it — 3 (the label)", "fix-it", 3, true},
		{"VERDICT: back <build> 1", "build", 1, true},
		{"VERDICT: accept\nVERDICT: back build – 1", "build", 1, true},
		{"VERDICT: accept\nVERDICT: hm", "", 0, false},
		{"VERDICT: accept or not", "", 0, false},
		{"VERDICT: back build", "", 0, false},
		{"I accept it.", "", 0, false},
	} {
		if stage, n, ok := parseAcceptance(c.text); stage != c.stage || n != c.n || ok != c.ok {
			t.Errorf("%q: got %q %d %v", c.text, stage, n, ok)
		}
	}
}

// All met, a ready verdict and a passed check: the marks are recorded and
// the Lead gets no turn at the end.
func TestAllCriteriaMetTakesNoLeadTurn(t *testing.T) {
	f, log := acceptRig(t)
	f.Say("lead", "Make it", "")
	it := mergeCardOf(t, f, "T-1")
	if k := leadKinds(t, log); k["size"] != 1 || k["route"] != 0 || k["report"] != 0 {
		t.Fatalf("Lead turns %v", k)
	}
	if marksOf(it) != "met|met|met" || it.Run.Criteria[2].Why != "the check passed" {
		t.Fatalf("marks %+v", it.Run.Criteria)
	}
	if got := cardLine(it); got != "Met 3 of 3." {
		t.Fatalf("card %q", got)
	}
	if d := pending(it); d.Check == nil || !d.Check.OK {
		t.Fatalf("check %+v", d.Check)
	}
	b, _ := os.ReadFile(log)
	if !stageHas(string(b), "review", "Right before your VERDICT line, write one line for each criterion") || !stageHas(string(b), "review", "2. the readme names it") {
		t.Fatal("the review brief does not ask for the criterion lines")
	}
	if stageHas(string(b), "build", "Right before your VERDICT line") {
		t.Fatal("the build brief asks for criterion lines")
	}
}

// Anything else at the end gives the Lead exactly one acceptance turn, with
// the criteria, the hand-over files, the check and the diff in it.
func TestAnythingElseGivesOneAcceptanceTurn(t *testing.T) {
	report := "It is built.\n1: met – seen\n2: not met – the readme is as before\n3: met – it passed\nVERDICT: accept"
	for _, c := range []struct {
		name, review, check, size, passed string
	}{
		{"not met", "1: met\n2: not met – no line\n3: met\nVERDICT: ready", "exit 0", "", "PASSED"},
		{"not verified", "1: met\n2: could not verify – no tool\n3: met\nVERDICT: ready", "exit 0", "", "PASSED"},
		{"no line", "1: met\n3: met\nVERDICT: ready", "exit 0", "", "PASSED"},
		{"red check", allMet, "exit 3", "", "FAILED with exit code 3"},
		{"small task", "", "exit 0", strings.Replace(threeCriteria, "normal", "small", 1), "PASSED"},
	} {
		t.Run(c.name, func(t *testing.T) {
			rules := []pitest.Rule{{Match: "Write a short report", Reply: report}}
			if c.size != "" {
				rules = append(rules, pitest.Rule{Match: "Is this small?", Reply: c.size})
			} else {
				rules = append(rules, pitest.Rule{Match: `Stage "review"`, Reply: c.review})
			}
			f, log := acceptRig(t, rules...)
			f.PatchConfig(ConfigPatch{Check: &c.check})
			f.Say("lead", "Make it", "")
			it := mergeCardOf(t, f, "T-1")
			if k := leadKinds(t, log); k["report"] != 1 || k["route"] != 0 {
				t.Fatalf("Lead turns %v", k)
			}
			if got := cardLine(it); got != "Met 2 of 3. Not met: 2 (the readme names it)." {
				t.Fatalf("card %q", got)
			}
			if it.Run.Criteria[1].Why != "the readme is as before" {
				t.Fatalf("marks %+v", it.Run.Criteria)
			}
			prompts, _ := leadPrompts(t, log)
			p := ""
			for _, x := range prompts {
				if strings.Contains(x, "Write a short report") {
					p = x
				}
			}
			want := []string{"1. a.txt exists\n2. the readme names it\n3. the tests pass", c.passed, "check.txt", "diff.patch", "01-build.md", "VERDICT: back <stage>", "build (Builder)"}
			if c.size == "" {
				want = append(want, "02-review.md")
			}
			for _, w := range want {
				if !strings.Contains(p, w) {
					t.Errorf("the prompt lacks %q:\n%s", w, p)
				}
			}
		})
	}
}

// A plain "changes needed" goes back to the build with no Lead turn, and
// the marks of the second review count.
func TestChangesNeededWithCriteriaGoesBackAsBefore(t *testing.T) {
	f, log := acceptRig(t, pitest.Rule{Match: `Stage "review"`, Reply: "1: met\n2: not met – missing\n3: met\nVERDICT: changes needed", Once: true})
	f.Say("lead", "Make it", "")
	it := mergeCardOf(t, f, "T-1")
	if k := leadKinds(t, log); k["route"] != 0 || k["report"] != 0 {
		t.Fatalf("Lead turns %v", k)
	}
	if s := stagesOf(it); s != "build review build review" || cardLine(it) != "Met 3 of 3." {
		t.Fatalf("stages %q card %q", s, cardLine(it))
	}
}

// The acceptance run of the design's §8: the first build misses criterion
// 2, the Lead sends it back, and the second report accepts. Once with a
// review, once as a small task, where the Lead writes both reports.
func TestTheLeadSendsAMissedCriterionBack(t *testing.T) {
	back := pitest.Rule{Match: "Write a short report", Reply: "Not there yet.\n1: met\n2: not met – the readme is as before\n3: met\nVERDICT: back build – 2", Once: true}
	for _, c := range []struct {
		name, stages string
		reports      int
		rules        []pitest.Rule
	}{
		{"reviewed", "build review build review", 1, []pitest.Rule{back,
			{Match: `Stage "review"`, Reply: "1: met\n2: could not verify – unsure\n3: met\nVERDICT: ready", Once: true}}},
		{"small", "build build", 2, []pitest.Rule{back,
			{Match: "Write a short report", Reply: strings.Replace(allMet, "ready", "accept", 1)},
			{Match: "Is this small?", Reply: strings.Replace(threeCriteria, "normal", "small", 1)}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, log := acceptRig(t, c.rules...)
			f.Say("lead", "Make it", "")
			it := mergeCardOf(t, f, "T-1")
			b, _ := os.ReadFile(log)
			if !stageHas(string(b), "build", "criterion 2 was not met: the readme is as before") {
				t.Fatal("the Builder was not told what was missed")
			}
			if got := cardLine(it); got != "Met 3 of 3. Sent back 1." {
				t.Fatalf("card %q", got)
			}
			if s := stagesOf(it); s != c.stages {
				t.Fatalf("stages %q", s)
			}
			if k := leadKinds(t, log); k["report"] != c.reports {
				t.Fatalf("Lead turns %v", k)
			}
			if !hasBlock(it, "Lead sent it back to Builder (build): criterion 2 not met: the readme is as before.") {
				t.Fatalf("no line on the send-back: %+v", it.Blocks)
			}
			f.mu.Lock()
			res := f.resultOf(f.items["T-1"])
			f.mu.Unlock()
			if res.Criteria != "3/3" || res.SentBack == nil || *res.SentBack != 1 {
				t.Fatalf("result %q %v", res.Criteria, res.SentBack)
			}
			d := pending(it)
			if len(d.Criteria) != 3 || d.Criteria[1].Text != "the readme names it" || d.Criteria[1].Mark != markMet {
				t.Fatalf("the card's criteria %+v", d.Criteria)
			}
		})
	}
}

// onABranch puts the project on a branch auto mode may merge into.
func onABranch(t *testing.T, f *Factory) {
	t.Helper()
	git(t, f.Project, "checkout", "-q", "-b", "work")
	f.PatchConfig(ConfigPatch{Auto: new(true)})
}

// A send-back past the limit, or to a stage the task has not been through,
// is refused: the criterion reads not met, and auto mode leaves the card
// to the Lead.
func TestARefusedSendBackLeavesTheCardToTheLead(t *testing.T) {
	small := pitest.Rule{Match: "Is this small?", Reply: strings.Replace(threeCriteria, "normal", "small", 1)}
	for _, c := range []struct {
		name, back, stages, why, line string
	}{
		{"third", "build", "build build build", "it was sent back twice already", "Met 2 of 3. Not met: 2 (the readme names it). Sent back 2."},
		{"unrun stage", "review", "build", "has not been through that stage", "Met 2 of 3. Not met: 2 (the readme names it)."},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, log := acceptRig(t, small, pitest.Rule{Match: "Write a short report", Reply: "1: met\n2: met\n3: met\nVERDICT: back " + c.back + " – 2"})
			onABranch(t, f)
			f.Say("lead", "Make it", "")
			it := mergeCardOf(t, f, "T-1")
			d := pending(it)
			if d.To != "lead" || d.Auto {
				t.Fatalf("card %+v", d)
			}
			if d.Evidence[0] != c.line || !strings.HasPrefix(d.Evidence[1], "Warning: ") || !strings.Contains(d.Evidence[1], c.why) {
				t.Fatalf("evidence %q", d.Evidence)
			}
			if s := stagesOf(it); s != c.stages || marksOf(it) != "met|not met|met" {
				t.Fatalf("stages %q marks %q", s, marksOf(it))
			}
			if c.name == "third" {
				prompts, _ := leadPrompts(t, log)
				if countIn(prompts, "cannot be sent back: it was sent back twice already") != 1 {
					t.Fatal("the third turn still offers a send-back")
				}
			}
		})
	}
}

// Accepted with a criterion not met: auto mode merges as usual.
func TestAnAcceptedMissIsMergedInAutoMode(t *testing.T) {
	f, _ := acceptRig(t,
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
		pitest.Rule{Match: "Write a short report", Reply: "1: met\n2: not met – later\n3: met\nVERDICT: accept"})
	onABranch(t, f)
	f.Say("lead", "Make it", "")
	waitFor(t, "the merge", func() bool { return item(t, f, "T-1").Ended == EndMerged })
}

// A reply that cannot be read never blocks: nothing is verified, and the
// Lead is not asked again.
func TestAnUnreadableAnswerGoesOnToTheCard(t *testing.T) {
	for i, reply := range []string{"All fine by me.", "1: met\n2: met\n3: met\nVERDICT: back build – 9"} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f, log := acceptRig(t,
				pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
				pitest.Rule{Match: "Write a short report", Reply: reply})
			f.Say("lead", "Make it", "")
			it := mergeCardOf(t, f, "T-1")
			if marksOf(it) != "could not verify|could not verify|could not verify" || !strings.HasPrefix(cardLine(it), "Met 0 of 3. Could not verify: 1 (a.txt exists), 2 ") {
				t.Fatalf("marks %q card %q", marksOf(it), cardLine(it))
			}
			if k := leadKinds(t, log); k["report"] != 1 {
				t.Fatalf("Lead turns %v", k)
			}
		})
	}
}

// Solo judges its own work and is not offered a send-back.
func TestSoloIsNotOfferedASendBack(t *testing.T) {
	dir := project(t, strings.Replace(buildOnly, "worker: builder", "worker: lead", 1))
	log := pitest.Use(t,
		pitest.Rule{Match: briefMark, Reply: "CRITERIA:\n1. it is done\n2. it is tested"},
		pitest.Rule{Match: "Write a short report", Reply: "1: met\n2: not met – no tests\nVERDICT: accept"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: dir + "/.rig-roll/tasks/T-1/a.txt", Text: "a\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Do it", "")
	it := mergeCardOf(t, f, "T-1")
	if got := cardLine(it); got != "Met 1 of 2. Not met: 2 (it is tested)." {
		t.Fatalf("card %q", got)
	}
	prompts, _ := leadPrompts(t, log)
	if countIn(prompts, "This task cannot be sent back: you did all of it yourself.") != 1 || countIn(prompts, "VERDICT: back") != 0 {
		t.Fatal("Solo was offered a send-back")
	}
}

// A team with no Lead has no criteria: nothing is asked and the card has no
// line on them.
func TestNoLeadNoAcceptance(t *testing.T) {
	dir := project(t, verdictWays, "builder:implement", "reviewer:review")
	log := pitest.Use(t, acceptRules(pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"})...)
	f := open(t, dir)
	f.PatchConfig(ConfigPatch{Route: new(false)}) // no Lead to ask for a size
	f.mu.Lock()
	f.def.Foreman = ""
	f.mu.Unlock()
	f.newConversationIn(LaneWaiting, "Do it", "Do it", "you", nil, nil)
	it := mergeCardOf(t, f, "T-1")
	b, _ := os.ReadFile(log)
	if strings.Contains(string(b), "Judge each criterion") || strings.Contains(string(b), "Write a short report") || strings.Contains(cardLine(it), "Met ") {
		t.Fatalf("a team with no Lead was asked about criteria; card %q", cardLine(it))
	}
}

// The review of a conflict's resolution keeps the marks; any other
// hand-over clears them, on a new slice.
func TestMarksAreClearedByNewWorkOnly(t *testing.T) {
	f, _ := acceptRig(t)
	f.Say("lead", "Make it", "")
	it := mergeCardOf(t, f, "T-1")
	f.mu.Lock()
	defer f.mu.Unlock()
	live := f.items["T-1"]
	old := live.Run.Criteria
	live.Run.Conflict = &ConflictFix{Phase: "review"}
	if f.criteriaAsked(live, f.reviewStage()) != "" {
		t.Error("a conflict review asks for criterion lines")
	}
	live.Run.Conflict = nil
	live.Run.clearMarks()
	if old[0].Mark != markMet || live.Run.Criteria[0].Mark != "" || marksOf(it) != "met|met|met" {
		t.Error("clearing the marks changed the slice a copy shares")
	}
	if len(criteriaEvidence(live.Run)) != 0 {
		t.Error("a card line with nothing judged")
	}
}

// "Sent back" in Results counts every run of the same or an earlier stage,
// whoever sent the task there; a task without criteria has only the count,
// and a record from before has neither.
func TestResultsCountEverySendBack(t *testing.T) {
	f, _ := acceptRig(t, pitest.Rule{Match: `Stage "review"`, Reply: "1: met\n2: not met – no\n3: met\nVERDICT: changes needed", Once: true},
		pitest.Rule{Match: "Choose where the run goes next", Reply: "Again.\nNEXT: build", Once: true})
	f.Say("lead", "Make it", "")
	it := mergeCardOf(t, f, "T-1")
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.resultOf(it); stagesOf(it) != "build review build review" || *r.SentBack != 1 || it.Run.SentBack != 0 {
		t.Fatalf("the Reviewer's send-back: %q %d", stagesOf(it), *r.SentBack)
	}
	for _, c := range []struct {
		stages string
		want   int
	}{{"", 0}, {"build review", 0}, {"review", 0}, {"build build", 1}, {"build review build build review", 2}, {"build gone review", 0}} {
		var log []StageRun
		for s := range strings.FieldsSeq(c.stages) {
			log = append(log, StageRun{Stage: s})
		}
		if n := f.sentBack(log); n != c.want {
			t.Errorf("%q: %d, want %d", c.stages, n, c.want)
		}
	}
	it.Run.Criteria = []Criterion{{Text: "a"}}
	b, _ := json.Marshal(f.resultOf(it))
	if strings.Contains(string(b), `"criteria"`) || !strings.Contains(string(b), `"sentBack":1`) {
		t.Errorf("a result with nothing judged: %s", b)
	}
	if b, _ := json.Marshal(Result{}); strings.Contains(string(b), "criteria") || strings.Contains(string(b), "sentBack") {
		t.Errorf("an old result: %s", b)
	}
	d := f.failedCard(&Item{Branch: "x", Run: &Run{Base: "main", Criteria: []Criterion{{Text: "a", Mark: markMet}}}}, "no")
	if len(d.Criteria) != 1 {
		t.Errorf("the card of a refused merge has no criteria: %+v", d)
	}
}
