package factory

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
)

func TestPhoneShortReadsTheTwoLinesOfAReport(t *testing.T) {
	for _, c := range []struct{ report, said, need, rest string }{
		{"In short: It is fast.\nYou need to: restart.\n\nDone: cached.", "It is fast.", "restart.", "Done: cached."},
		{"**In short:** It is fast.\n- **You need to**: nothing.\nDone.", "It is fast.", "", "Done."},
		{"## Report\n\n**In short: it is **very** fast.**\n\nYou need to: None\nDone.", "it is **very** fast.", "", "## Report\n\nDone."},
		{"In short:\nIt is fast.\n\nDone.", "It is fast.", "", "Done."},
		{"Done. In short, it is fast: yes.", "", "", "Done. In short, it is fast: yes."},
		{"You need to:\n- Restart it.\n2. Pick a model\n\nDone.", "", "Restart it. Pick a model.", "Done."},
	} {
		said, need, rest := splitShort(c.report)
		if said != c.said || need != c.need || rest != c.rest {
			t.Errorf("%q: %q, %q, %q", c.report, said, need, rest)
		}
	}
	if got := dropNeed("**You need to:**\n- Restart it.\n- Pick a model.\nDone."); got != "Done." {
		t.Errorf("for another team: %q", got)
	}
	if got := summaryLine("**In short:** It is fast.\n\nDone."); got != "It is fast." {
		t.Errorf("summary: %q", got)
	}
	if got := summaryLine("# A title\nIn short: x."); got != "A title" {
		t.Errorf("summary of a title: %q", got)
	}
}

func TestPhoneShortOfEachEnd(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	const report = "In short: The page is ready for merge.\nYou need to: answer the merge card.\n\nDone: it."
	for _, c := range []struct {
		lane, ended, commit, summary string
		failed                       bool
		said, need, report           string
		merged                       bool
	}{
		{LaneDone, EndMerged, "abc", "Merged into main.", false, "The page is merged.", "", "Done: it.", true},
		{LaneDone, EndNotMerged, "", "Not merged.", false, "The page is ready for merge.", "", "Done: it.", false},
		{LaneStopped, "", "", "Stopped: the model is down", true, "The model is down.", "look at the task in rig-roll.", "", false},
		{LaneStopped, "", "", "Ann could not answer 3 times: it ended. Fix the model in Settings, Members, then press Continue.", true,
			"Ann could not answer 3 times: it ended.", "fix the model in Settings, Members, then press Continue.", "", false},
		{LaneStopped, "", "", "Stopped at build. Press Continue to go on.", false, "Stopped at build.", "press Continue to go on.", "", false},
		{LaneStopped, EndStopped, "", "Stopped by the Lead: replaced (E-1). It was old.", false, "Stopped by the Lead: replaced (E-1).", "", "Stopped by the Lead: replaced (E-1). It was old.", false},
		{LaneDone, EndClosed, "", "Closed by you.", false, "Closed by you.", "", "", false},
		// The sign-in command shows: pressing Continue alone would fail again.
		{LaneStopped, "", "", "Ann cannot work: " + signInWhy("No model selected", "pi (then type /login)") + " Then press Continue.", true,
			"Ann cannot work: Pi is not signed in.", "to sign in, run: pi (then type /login). Then press Continue.", "", false},
		{LaneStopped, "", "", "Stopped: Ann cannot work: " + signInWhy("401 refused", "pi (then type /login)"), true,
			"Ann cannot work: the sign-in has expired or was refused.", "to sign in again, run: pi (then type /login).", "", false},
	} {
		id := newTask(f, "one")
		f.mu.Lock()
		it := f.items[id]
		f.park(it, c.lane, "")
		it.Ended, it.MergeCommit, it.Summary, it.Failed, it.Report, it.News = c.ended, c.commit, c.summary, c.failed, report, true
		f.saveItem(it)
		f.mu.Unlock()
		n := theNews(t, f, 1)[0]
		if n.Sentence != c.said || n.Need != c.need || n.Report != c.report || n.Merged != c.merged {
			t.Errorf("%s %s: %q, %q, %q, %v", c.lane, c.summary, n.Sentence, n.Need, n.Report, n.Merged)
		}
		f.PhoneNewsSent(id, "")
	}

	// A card that still waits for him is something to do.
	id := newTask(f, "carded")
	f.mu.Lock()
	it := f.items[id]
	f.raiseCard(it, &Decision{Kind: "ask", From: "builder", Question: "Which one?"})
	f.park(it, LaneDone, "")
	it.Report, it.News = "In short: Done.", true
	f.saveItem(it)
	f.mu.Unlock()
	if n := theNews(t, f, 1)[0]; n.Need != "answer its card." {
		t.Errorf("need: %q", n.Need)
	}
}

func TestPhoneShortIsAskedOfTheReportAndTheReview(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	f.mu.Lock()
	defer f.mu.Unlock()
	it := &Item{ID: "T-9", Title: "A thing", Run: &Run{Request: "Do it."}}
	for _, criteria := range [][]Criterion{nil, {{Text: "It works."}}} {
		it.Run.Criteria = criteria
		p := f.reportPrompt(it)
		at, judge := strings.Index(p, `"In short: "`), strings.Index(p, reportAsk)
		if at < 0 || !strings.Contains(p, `"You need to: "`) || (criteria == nil) != (judge < 0) || judge >= 0 && judge < at {
			t.Fatalf("report prompt: %s", p)
		}
	}
	asked := func(s *ofs.Stage, route string) bool {
		t.Helper()
		it.Run.Route, it.Run.Stage = route, s.Name
		return strings.Contains(f.stagePrompt(it, s, &Item{ID: "S-1", Member: "builder"}), `"In short: "`)
	}
	review, build := f.reviewStage(), f.implementStage()
	if !asked(review, "") || !asked(build, "small") || asked(build, "") {
		t.Error("the wrong stages are asked")
	}
	f.def.AskLead = true
	if asked(review, "") || asked(build, "small") {
		t.Error("asked though the Lead writes the report")
	}
}

func TestPhoneShortInRigRollsOwnReport(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	f.mu.Lock()
	defer f.mu.Unlock()
	review, build := f.reviewStage().Name, f.implementStage().Name
	own := func(stage, route, handover string) string {
		t.Helper()
		from := "reviewer"
		if route == "small" {
			from = "builder"
		}
		text, _ := f.ownReport(&Item{ID: "T-9", Run: &Run{Stage: stage, Route: route, From: from, Handover: handover}})
		report, _, _ := strings.Cut(text, "\n\n")
		return report
	}
	r, b := f.memberName("reviewer"), f.memberName("builder")
	for got, want := range map[string]string{
		own(review, "", "In short: The page is fast.\nYou need to: restart.\nT-9 review: ready.\nVERDICT: ready"): "In short: The page is fast.\nYou need to: restart.\nDone: " + r + "'s verdict is ready. " + r + "'s hand-over starts: T-9 review: ready.",
		own(review, "", "All good.\nVERDICT: ready"):                                                              "In short: It is built, and " + r + " found it ready.\nDone: " + r + "'s verdict is ready. " + r + "'s hand-over starts: All good.",
		own(build, "small", "Built it."):                                                                          "In short: " + b + " built it, with no review.\nDone: a small task, built by " + b + " with no plan and no review. " + b + "'s hand-over starts: Built it.",
	} {
		if got != want {
			t.Errorf("got %q\nwant %q", got, want)
		}
	}
	other := &Item{ID: "T-9", Run: &Run{}, Blocks: []Block{{Who: f.def.Foreman, To: "you", Text: "In short: It is fast.\nYou need to: restart.\n\nDone."}}}
	if got := f.reportOf(other, false); got != "In short: It is fast.\n\nDone." {
		t.Errorf("another team reads %q", got)
	}
}

func TestPhoneShortIsAskedOfAGoalsEnd(t *testing.T) {
	r := startGoal(t, goalsReviewed, "true", append([]pitest.Rule{reportRule, {Match: `Stage "review"`, Reply: "Read it.\nVERDICT: ready"}}, parts(2, "")...), pc(1), pc(2, "p1"))
	r.card("merge")
	n := 0
	for _, line := range phoneLines(t, r.log, "Every piece of this goal") {
		if strings.Contains(line, "In short: ") {
			n++
		}
	}
	if n == 0 {
		t.Error("the goal's end was not asked for the line")
	}
}

func TestPhoneShortATurnFromThePhoneSaysSo(t *testing.T) {
	log := pitest.Use(t, pitest.Rule{Match: "from-", Reply: "All is well."})
	f := open(t, project(t, linear, "lead:foreman", "analyst:spec", "builder:implement"))
	if _, _, err := f.SayOutside("from-the-phone", "", "7:1:1", nil); err != nil {
		t.Fatal(err)
	}
	replies(t, f, 1)
	if _, err := f.Say("lead", "from-the-page", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second turn", func() bool { return sentWith(t, log, "from-the-page") == 1 })
	if sentWith(t, log, "about 600 characters") != 1 || strings.Contains(strings.Join(phoneLines(t, log, "from-the-page"), ""), "600") {
		t.Errorf("phone %q\npage %q", phoneLines(t, log, "from-the-phone"), phoneLines(t, log, "from-the-page"))
	}
}

// phoneLines are the prompts in the fake Pi's log that hold s.
func phoneLines(t *testing.T, log, s string) (out []string) {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, `"type":"prompt"`) && strings.Contains(line, s) {
			out = append(out, line)
		}
	}
	return out
}

func TestPhoneShortOfAListOfJunk(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	id := newTask(f, "find the slop")
	f.mu.Lock()
	defer f.mu.Unlock()
	holds := true
	if err := f.junkSave(&junkList{Name: "all", Tasks: []string{id}, Findings: []*junkFinding{
		{ID: "F1", File: "a.go", Lines: 2, Holds: &holds},
		{ID: "F2", File: "a.go", Lines: 3, Holds: &holds, Owner: "a public function"},
	}}); err != nil {
		t.Fatal(err)
	}
	it := f.items[id]
	if it.Run == nil {
		it.Run = &Run{}
	}
	if !f.junkEnd(it) {
		t.Fatal("not listed")
	}
	said, need, _ := splitShort(it.Report)
	if said != "The junk code is listed, and 1 finding can be removed." || need != "say whether the finding that needs your word can go." {
		t.Errorf("%q, %q", said, need)
	}
}
