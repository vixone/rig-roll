package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A clean-up of junk code: the list's rules, how a task that only listed
// ends, and how the fixes are filed (junk.go).

const junkSource = `package a

func used() {}

// old is called by nothing.
func old() {
	used()
}

// API is what other programs call.
func API() {}
`

// junkProject is a team with a reviewer on a project with one file to clean.
func junkProject(t *testing.T, blueprint string, workers ...string) string {
	t.Helper()
	dir := project(t, blueprint, workers...)
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(junkSource), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "a.go")
	git(t, dir, "commit", "-qm", "code")
	return dir
}

func junkCall(t *testing.T, f *Factory, who, req string) string {
	t.Helper()
	out, err := f.JunkList(who, []byte(req))
	if err != nil {
		t.Fatalf("junk_list %s: %v", req, err)
	}
	return out
}

func junkFound(t *testing.T, from, to int, extra map[string]any) string {
	t.Helper()
	x := map[string]any{"type": "dead code", "file": "a.go", "from": from, "to": to, "what": "old does nothing", "proof": "grep finds no caller", "action": "delete", "risk": "low", "lines": to - from + 1}
	for k, v := range extra {
		x[k] = v
	}
	b, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func junkAddCall(list string, findings ...string) string {
	return `{"action":"add","list":"` + list + `","findings":[` + strings.Join(findings, ",") + `]}`
}

// copyAt is the copy that works on a task.
func copyAt(t *testing.T, f *Factory, task, role string) (name string) {
	t.Helper()
	waitFor(t, "the "+role+" on "+task, func() bool {
		for c, id := range f.BusyWith() {
			if id == task && strings.HasPrefix(c, role) {
				if m := f.Member(c); m != nil {
					m.mu.Lock()
					name = c
					ok := m.current == task
					m.mu.Unlock()
					return ok
				}
			}
		}
		return false
	})
	return name
}

func TestJunkFindingEndsListedAndFixesAreFiled(t *testing.T) {
	dir := junkProject(t, buildReview, "builder:implement", "reviewer:review")
	build, review := pitest.NewGate(t), pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: "Clean-up: Drop old", Reply: "Removed.", Write: &pitest.Write{Path: "a.go", Text: "package a\n\nfunc used() {}\n\n// API is what other programs call.\nfunc API() {}\n"}},
		pitest.Rule{Match: "Clean-up: Drop API", Reply: "Removed.", Write: &pitest.Write{Path: "a.go", Text: "package a\n\nfunc used() {}\n"}},
		pitest.Rule{Match: `Stage "build"`, Reply: "Listed it.", Until: build.File},
		pitest.Rule{Match: `Stage "review"`, Reply: "Checked it.", Until: review.File},
	)
	f := open(t, dir)
	before := git(t, dir, "for-each-ref", "refs/heads")
	if _, err := f.Say("lead", "find the slop", ""); err != nil {
		t.Fatal(err)
	}
	finder := copyAt(t, f, "T-1", "builder")
	out := junkCall(t, f, finder, junkAddCall("all",
		junkFound(t, 5, 8, nil),
		junkFound(t, 10, 11, map[string]any{"what": "API has no caller here", "owner": "a public function"}),
		junkFound(t, 3, 3, map[string]any{"what": "used is empty"}),
		junkFound(t, 40, 41, nil),
	))
	if !strings.Contains(out, "Added 3 to the list all: F1, F2, F3.") || !strings.Contains(out, "finding 4 (a.go:40-41): the file has 11 lines") {
		t.Fatal(out)
	}
	check := `{"action":"check","list":"all","verdicts":[{"id":"F1","holds":true,"why":"no caller anywhere"},{"id":"F2","holds":true,"why":"nothing here calls it"},{"id":"F3","holds":false,"why":"old calls it"}]}`
	if out = junkCall(t, f, finder, check); !strings.Contains(out, "Checked 0.") || !strings.Contains(out, "you wrote it in this task") {
		t.Fatal("the finder checked its own: " + out)
	}
	if _, err := f.JunkList("lead", []byte(`{"action":"file","list":"all","groups":[{"title":"Drop old","ids":["F1"]}]}`)); err == nil || !strings.Contains(err.Error(), "second look") {
		t.Fatalf("an unchecked finding was filed: %v", err)
	}
	build.Open()
	if out = junkCall(t, f, copyAt(t, f, "T-1", "reviewer"), check); !strings.Contains(out, "Checked 3. 0 of the list all wait") {
		t.Fatal(out)
	}
	review.Open()
	waitFor(t, "T-1 listed", func() bool { return item(t, f, "T-1").Ended == EndListed })
	it := item(t, f, "T-1")
	if it.Branch != "" || it.State != "done" || !strings.HasPrefix(it.Summary, "Listed: 1 finding can be removed, 1 needs your word") {
		t.Fatalf("%+v", it)
	}
	if after := git(t, dir, "for-each-ref", "refs/heads"); after != before {
		t.Fatalf("branches changed:\n%s\n%s", before, after)
	}
	if s := git(t, dir, "status", "--porcelain", "--", "a.go"); strings.TrimSpace(s) != "" {
		t.Fatal(s)
	}
	last := it.Blocks[len(it.Blocks)-1]
	for _, want := range []string{"## Can be removed", "## Needs your word", "## Stays", "a.go:5-8", "Proof: grep finds no caller", "risk low"} {
		if !last.Result || !strings.Contains(last.Text, want) {
			t.Fatalf("no %q in the result: %+v", want, last)
		}
	}

	// The owner's findings need his word, not auto mode's.
	file := `{"action":"file","list":"all","groups":[{"title":"Drop old","ids":["F1"]},{"title":"Drop API","ids":["F2"]}],"card":"D-90"}`
	ask := func(by string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.items["T-1"].Decisions = []*Decision{{ID: "D-90", Kind: "ask", From: "lead", Question: "Remove API (F2 of all)?", Answer: "yes", By: by}}
	}
	ask("auto mode")
	if _, err := f.JunkList("lead", []byte(file)); err == nil || !strings.Contains(err.Error(), "owner's word") {
		t.Fatalf("filed without the owner: %v", err)
	}
	ask("you")
	if _, err := f.JunkList(finder, []byte(file)); err == nil {
		t.Fatal("a member filed the fixes")
	}
	out = junkCall(t, f, "lead", file)
	if !strings.Contains(out, "T-2 Clean-up: Drop old") || !strings.Contains(out, "T-3 Clean-up: Drop API (after T-2)") {
		t.Fatal(out)
	}
	if n := item(t, f, "T-3").Needs; !slices.Equal(n, []string{"T-2"}) {
		t.Fatalf("needs %v", n)
	}
	if _, err := f.JunkList("lead", []byte(file)); err == nil || !strings.Contains(err.Error(), "filed already") {
		t.Fatalf("filed twice: %v", err)
	}
	for _, id := range []string{"T-2", "T-3"} {
		var d *Decision
		waitFor(t, id+" merge card", func() bool { d = pending(item(t, f, id)); return d != nil && d.Kind == "merge" })
		if err := f.AnswerWith(d.ID, "yes", "", false); err != nil {
			t.Fatal(err)
		}
		waitFor(t, id+" merged", func() bool { return item(t, f, id).Ended == EndMerged })
	}
	report := item(t, f, "T-3").Report
	for _, want := range []string{"Found: 3 findings; 1 proved wrong", "Removed: 2 findings, merged in T-2, T-3.", "Lines: 8 gone, 0 added: 8 fewer.", "Cost of its tasks: $", "Left: nothing."} {
		if !strings.Contains(report, want) {
			t.Fatalf("no %q in %s", want, report)
		}
	}
	if strings.Contains(item(t, f, "T-2").Report, "is done.") {
		t.Fatal("reported before the last fix")
	}
}

// A small run is a find task and a check task that needs it: the second starts
// once the first is listed, in a fresh session, which may check.
func TestJunkCheckTaskStartsOnceTheFindTaskIsListed(t *testing.T) {
	dir := junkProject(t, "  start:\n    to: build\n  stages:\n    build:\n      worker: builder\n      prompt: Build it.\n      to: end\n", "builder:implement")
	find, check := pitest.NewGate(t), pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: `on the branch rig-roll/T-2-`, Reply: "Checked.", Until: check.File},
		pitest.Rule{Match: `Stage "build"`, Reply: "Listed.", Until: find.File},
	)
	f := open(t, dir)
	f.Say("lead", "find the slop", "")
	c := copyAt(t, f, "T-1", "builder")
	if _, err := f.CreateTaskIn("lead", "Check the list", "Check the list all.", "", "waiting", "T-1"); err != nil {
		t.Fatal(err)
	}
	junkCall(t, f, c, junkAddCall("all", junkFound(t, 5, 8, nil)))
	find.Open()
	waitFor(t, "T-1 listed", func() bool { return item(t, f, "T-1").Ended == EndListed })
	out := junkCall(t, f, copyAt(t, f, "T-2", "builder"), `{"action":"check","list":"all","verdicts":[{"id":"F1","holds":true,"why":"no caller"}]}`)
	if !strings.Contains(out, "Checked 1.") {
		t.Fatal(out)
	}
	check.Open()
	waitFor(t, "T-2 listed", func() bool { return item(t, f, "T-2").Ended == EndListed })
	f.mu.Lock()
	needs := f.needsOf(f.items["T-2"])
	f.mu.Unlock()
	if len(needs) != 1 || !needs[0].Met || !needs[0].Listed {
		t.Fatalf("the page is not told the need ended as Listed: %+v", needs)
	}
}

func TestJunkStaysUntilThePlaceChanges(t *testing.T) {
	dir := junkProject(t, buildReview, "builder:implement", "reviewer:review")
	build := pitest.NewGate(t) // never opened
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Listed.", Until: build.File})
	f := open(t, dir)
	f.Say("lead", "find the slop", "")
	c := copyAt(t, f, "T-1", "builder")
	junkCall(t, f, c, junkAddCall("first", junkFound(t, 5, 8, map[string]any{"action": "keep", "proof": "a plugin loads it by name"})))
	// Another run, the text moved down a line: still the same place.
	change := func(text string) {
		if err := os.WriteFile(filepath.Join(f.dir, item(t, f, "T-1").Work, "a.go"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	change("// A.\n" + junkSource)
	out := junkCall(t, f, c, junkAddCall("second", junkFound(t, 6, 9, nil)))
	if !strings.Contains(out, "Added 0") || !strings.Contains(out, "a plugin loads it by name") {
		t.Fatal(out)
	}
	if out = junkCall(t, f, c, `{"action":"show","list":"second"}`); !strings.Contains(out, "do not list these again") {
		t.Fatal(out)
	}
	change(strings.Replace(junkSource, "used()\n}", "used()\n\tused()\n}", 1))
	if out = junkCall(t, f, c, junkAddCall("second", junkFound(t, 5, 9, nil))); !strings.Contains(out, "Added 1") {
		t.Fatal(out)
	}
	for _, bad := range []string{`{"action":"show","list":"../x"}`, `{"action":"show","list":"stays"}`} {
		if _, err := f.JunkList(c, []byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	if out = junkCall(t, f, c, junkAddCall("second", junkFound(t, 1, 1, map[string]any{"file": "../../../outside"}))); !strings.Contains(out, "not a path inside") {
		t.Fatal(out)
	}
}

func TestJunkSizeSaysTheCostOfALargeRun(t *testing.T) {
	dir := junkProject(t, buildReview, "builder:implement", "reviewer:review")
	f := open(t, dir)
	if out := junkCall(t, f, "lead", `{"action":"size","paths":["a.go"]}`); !strings.HasPrefix(out, "Small: 11 lines in 1 files.") {
		t.Fatal(out)
	}
	os.MkdirAll(filepath.Join(dir, "lib", "big"), 0o755)
	os.WriteFile(filepath.Join(dir, "lib", "big", "b.go"), []byte(strings.Repeat("x\n", 25000)), 0o644)
	git(t, dir, "add", "lib")
	git(t, dir, "commit", "-qm", "big")
	out := junkCall(t, f, "lead", `{"action":"size","paths":["lib"],"since":"1 year ago"}`)
	line := "A clean-up of about 25000 lines: finding costs about $13 at list prices, and fixing comes on top."
	if !strings.Contains(out, "about 3 parts") || !strings.Contains(out, line) || !strings.Contains(out, "- lib/big: 25000") {
		t.Fatal(out)
	}
	if !slices.ContainsFunc(f.log.since(0), func(e Event) bool { return e.Text == line && e.Member == "lead" }) {
		t.Fatal("the owner was not told the cost")
	}
}

func TestJunkGoalPiecesThatOnlyListLand(t *testing.T) {
	build := pitest.NewGate(t)
	p := func(n int, needs ...string) Piece {
		x := pc(n, needs...)
		x.NoCheck = true
		return x
	}
	r := startGoal(t, goalsBlueprint, "", []pitest.Rule{reportRule,
		{Match: "Add p2 part", Reply: "Checked.", Until: build.File},
		{Match: "Add p1 part", Reply: "Listed.", Until: build.File},
	}, p(1), p(2, "p1"))
	f := r.f
	tasks := pieceTasks(t, f, "T-1")
	junkAt := func(n int, req string) {
		junkCall(t, f, copyAt(t, f, tasks[n].ID, "builder"), req)
		build.Next()
	}
	junkAt(0, junkAddCall("all"))
	waitFor(t, "p1 on the goal", func() bool { return item(t, f, tasks[0].ID).Ended == endOnGoal })
	junkAt(1, `{"action":"check","list":"all","verdicts":[]}`)
	waitFor(t, "the goal listed", func() bool { return item(t, f, "T-1").Ended == EndListed })
	for _, x := range pieceTasks(t, f, "T-1") {
		if x.Branch != "" {
			t.Fatalf("%s keeps %s", x.ID, x.Branch)
		}
	}
}

func TestJunkResearchTeamHasNoCode(t *testing.T) {
	f := open(t, junkProject(t, buildReview, "builder:implement", "reviewer:review"))
	if len(f.junkEnv()) != 1 || len(f.junkTools()) != 1 {
		t.Fatal("no junk_list for a team with code")
	}
	// A research team of its own: the loops of a running team read what it is.
	f = open(t, junkProject(t, buildReview+"x-rig-roll:\n  ends: report\n", "builder:implement", "reviewer:review"))
	if f.junkEnv() != nil || f.junkTools() != nil {
		t.Fatal("a research team has junk_list")
	}
	if _, err := f.JunkList("lead", []byte(`{"action":"size"}`)); err == nil || !strings.Contains(err.Error(), "no code to clean") {
		t.Fatal(err)
	}
	// A new task goes to the searcher with no turn of the Lead, so whoever is
	// asked knows what to answer.
	for _, name := range []string{"lead", "builder"} {
		f.mu.Lock()
		p := f.composePrompt(f.member(name), f.work)
		f.mu.Unlock()
		if !strings.Contains(p, "no code to clean") {
			t.Fatalf("%s is not told: %s", name, p)
		}
	}
}

// The words the owner reads count in plain English, and a finding he kept is
// not one that proved wrong.
func TestJunkWordsForTheOwner(t *testing.T) {
	yes, no := true, false
	l := &junkList{Name: "all", Findings: []*junkFinding{
		{ID: "F1", Type: "dead-code", File: "a.go", From: 1, To: 1, Action: "delete", Lines: 1, Holds: &yes},
		{ID: "F2", Type: "dead-code", File: "a.go", From: 2, To: 2, Action: "delete", Lines: 1, Holds: &yes, Owner: "a flag"},
		{ID: "F3", Type: "dead-code", File: "a.go", From: 3, To: 3, Action: "delete", Lines: 1, Holds: &no, Owner: "a flag"},
		{ID: "F4", Type: "dead-code", File: "a.go", From: 4, To: 4, Action: "keep"},
	}}
	short := junkShort(l)
	for _, want := range []string{"1 finding can be removed, about 1 line. 1 needs your word. 0 wait for a second look. 2 look like junk and stay.", "Types: dead-code (1 line).", "Where most of it is: the top folder (1 line).", "(1 line).\n"} {
		if !strings.Contains(short, want) {
			t.Errorf("no %q in %s", want, short)
		}
	}
	if e := l.Findings[0].entry(); !strings.Contains(e, "· 1 line\n") {
		t.Error(e)
	}
	want := "Found: 4 findings; 0 proved wrong, 1 looks like junk and stays, 1 that needed your word stays."
	if report := (&Factory{}).junkReport(l); !strings.Contains(report, want) {
		t.Errorf("no %q in %s", want, report)
	}
}

// A team of one has no one else to check: rig-roll refuses the session that
// wrote a finding and starts a fresh one (design 8.13).
func TestJunkATeamOfOneChecksInAFreshSession(t *testing.T) {
	dir := junkProject(t, soloStage)
	find, check, again := pitest.NewGate(t), pitest.NewGate(t), pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: freshWords, Reply: "Checked.", Until: again.File},
		pitest.Rule{Match: midStageMark, Reply: "NOTE: the list is all."},
		stepRule(`on the branch rig-roll/T-2-`, check),
		pitest.Rule{Match: `Stage "build"`, Reply: "Listed.", Until: find.File})
	f := open(t, dir)
	f.Say("lead", "find the slop", "")
	// The stage's request is out: the Lead's Pi runs and works on the task.
	working := func(branch string) {
		waitFor(t, "the lead on "+branch, func() bool { return len(sentAs(log, "prompt", "on the branch rig-roll/"+branch)) > 0 })
	}
	working("T-1-")
	if _, err := f.CreateTaskIn("lead", "Check the list", "Check the list all.", "", "waiting", "T-1"); err != nil {
		t.Fatal(err)
	}
	junkCall(t, f, "lead", junkAddCall("all", junkFound(t, 5, 8, nil)))
	find.Open()
	waitFor(t, "T-1 listed", func() bool { return item(t, f, "T-1").Ended == EndListed })
	working("T-2-")
	inTool(t, f, "lead")
	verdict := `{"action":"check","list":"all","verdicts":[{"id":"F1","holds":true,"why":"no caller"}]}`
	if out := junkCall(t, f, "lead", verdict); !strings.Contains(out, "Checked 0.") || !strings.Contains(out, "in this session") {
		t.Fatal("the session that wrote it checked it: " + out)
	}
	steered(t, log)
	check.Open()
	waitFor(t, "the request again in a fresh session", func() bool { return on(sentAs(log, "prompt", freshWords), "test-lead.1") })
	if out := junkCall(t, f, "lead", verdict); !strings.Contains(out, "Checked 1.") {
		t.Fatal(out)
	}
	again.Open()
	waitFor(t, "T-2 listed", func() bool { return item(t, f, "T-2").Ended == EndListed })
}

// junkHeld is a team whose build stages hold, with checked findings on a
// clean-up's list, as two tasks would have left them.
func junkHeld(t *testing.T, names ...string) (*Factory, pitest.Gate) {
	t.Helper()
	dir := junkProject(t, buildOnly, "builder:implement")
	g := pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Left them.", Until: g.File})
	f := open(t, dir)
	yes := true
	lines := strings.Split(junkSource, "\n")
	for _, name := range names {
		l := &junkList{Name: name, Findings: []*junkFinding{
			{ID: "F1", Type: "dead code", File: "a.go", From: 5, To: 8, Text: strings.Join(lines[4:8], "\n"), What: "old does nothing", Action: "delete", Lines: 4, Holds: &yes},
			{ID: "F2", Type: "dead code", File: "a.go", From: 10, To: 11, Text: strings.Join(lines[9:11], "\n"), What: "API has no caller", Action: "delete", Lines: 2, Holds: &yes},
		}}
		if err := f.junkSave(l); err != nil {
			t.Fatal(err)
		}
	}
	return f, g
}

func TestJunkAFixThatRemovesNothingIsNotARemoval(t *testing.T) {
	f, g := junkHeld(t, "all")
	junkCall(t, f, "lead", `{"action":"file","list":"all","groups":[{"title":"Drop both","ids":["F1","F2"]}]}`)
	c := copyAt(t, f, "T-1", "builder")
	// The Builder edits the file first, then finds F1 wrong: what stays is the
	// text as it was listed, not what stands at those line numbers now.
	edited := "package a\n\n// API is what other programs call.\nfunc API() {}\n\n\n\n\n"
	if err := os.WriteFile(filepath.Join(f.dir, item(t, f, "T-1").Work, "a.go"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	junkCall(t, f, c, `{"action":"check","list":"all","verdicts":[{"id":"F1","holds":false,"why":"a plugin loads it"}]}`)
	if s := f.junkStays(); len(s) != 1 || !strings.HasPrefix(s[0].Text, "// old is called by nothing.\nfunc old() {") {
		t.Fatalf("stays: %+v", s)
	}
	os.WriteFile(filepath.Join(f.dir, item(t, f, "T-1").Work, "a.go"), []byte(junkSource), 0o644)
	g.Open()
	waitFor(t, "T-1 ended", func() bool { return item(t, f, "T-1").Lane == LaneDone })
	it := item(t, f, "T-1")
	for _, want := range []string{"Removed: 0 findings, merged in no task.", "Left: 1 finding (F2)."} {
		if !strings.Contains(it.Report, want) {
			t.Fatalf("no %q in the report: %q", want, it.Report)
		}
	}
	f.mu.Lock()
	for _, turn := range f.st.LeadQueue {
		if strings.Contains(turn.Prompt, "file the fixes") || strings.Contains(turn.Prompt, "is listed on") {
			t.Errorf("the Lead is told to file again: %s", turn.Prompt)
		}
	}
	f.mu.Unlock()
	// F2 was not removed, so it can be filed again.
	junkCall(t, f, "lead", `{"action":"file","list":"all","groups":[{"title":"Drop API","ids":["F2"]}]}`)
}

func TestJunkTwoCleanUpsNeverChangeOneFileAtOnce(t *testing.T) {
	f, _ := junkHeld(t, "first", "second")
	junkCall(t, f, "lead", `{"action":"file","list":"first","groups":[{"title":"Drop old","ids":["F1"]}]}`)
	if out := junkCall(t, f, "lead", `{"action":"file","list":"second","groups":[{"title":"Drop API","ids":["F2"]}]}`); !strings.Contains(out, "(after T-1)") {
		t.Fatal(out)
	}
}

// Ids start at F1 in every list, so the owner's Yes counts only for the list
// its question names.
func TestJunkTheOwnersYesNamesTheList(t *testing.T) {
	f, _ := junkHeld(t, "all", "all-2")
	for _, name := range []string{"all", "all-2"} {
		f.mu.Lock()
		l, err := f.junkRead(name)
		f.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		l.Findings[0].Owner = "a public function"
		f.junkSave(l)
	}
	f.mu.Lock()
	id := f.openTask(LaneBacklog, "Ask.", "Ask", "lead", nil, nil, nil)
	f.items[id].Decisions = []*Decision{{ID: "D-90", Kind: "ask", From: "lead", Question: "Remove F1 of all-2?", Answer: "yes", By: "you"}}
	f.mu.Unlock()
	if _, err := f.JunkList("lead", []byte(`{"action":"file","list":"all","groups":[{"title":"Drop old","ids":["F1"]}],"card":"D-90"}`)); err == nil || !strings.Contains(err.Error(), "owner's word") {
		t.Fatalf("a Yes for another list counted: %v", err)
	}
	junkCall(t, f, "lead", `{"action":"file","list":"all-2","groups":[{"title":"Drop old","ids":["F1"]}],"card":"D-90"}`)
}

// junkFixHeld is junkHeld with F1 filed as T-1, whose build removes old and
// holds until the gate that comes back opens. again is for the Pi a continued
// task starts.
func junkFixHeld(t *testing.T) (f *Factory, c string, again func(), g pitest.Gate) {
	t.Helper()
	f, _ = junkHeld(t, "all", "other")
	g = pitest.NewGate(t)
	rule := pitest.Rule{Match: `Stage "build"`, Reply: "Removed.", Until: g.File, Write: &pitest.Write{Path: "a.go", Text: "package a\n\nfunc used() {}\n\n// API is what other programs call.\nfunc API() {}\n"}}
	again = func() { pitest.Use(t, rule) }
	again()
	junkCall(t, f, "lead", `{"action":"file","list":"all","groups":[{"title":"Drop old","ids":["F1"]}]}`)
	return f, copyAt(t, f, "T-1", "builder"), again, g
}

// junkReports counts the clean-up reports shown on a task.
func junkReports(t *testing.T, f *Factory, id string) (n int, last string) {
	t.Helper()
	for _, b := range item(t, f, id).Blocks {
		if strings.HasPrefix(b.Text, "The clean-up all is done.") {
			n, last = n+1, b.Text
		}
	}
	return n, last
}

func junkMerge(t *testing.T, f *Factory, id string) {
	t.Helper()
	var d *Decision
	waitFor(t, id+" merge card", func() bool { d = pending(item(t, f, id)); return d != nil && d.Kind == "merge" })
	if err := f.AnswerWith(d.ID, "yes", "", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, id+" merged", func() bool { return item(t, f, id).Ended == EndMerged })
}

// junkPause stops the member on T-1 as the owner's Stop does: the task is
// parked with no end word.
func junkPause(t *testing.T, f *Factory, c string) {
	t.Helper()
	waitFor(t, "T-1 to pause", func() bool {
		f.Stop(c) // nothing while the member has not started yet
		return item(t, f, "T-1").Lane == LaneStopped
	})
	settled(t, f, c)
}

// A fix parked with no end word is paused: Continue goes on with it.
func TestJunkAPausedFixIsNotOver(t *testing.T) {
	f, c, again, g := junkFixHeld(t)
	junkPause(t, f, c)
	if n, last := junkReports(t, f, "T-1"); n != 0 {
		t.Fatalf("a paused fix ended the clean-up: %q", last)
	}
	if _, err := f.JunkList("lead", []byte(`{"action":"file","list":"all","groups":[{"title":"Again","ids":["F1"]}]}`)); err == nil || !strings.Contains(err.Error(), "filed already") {
		t.Fatalf("filed twice: %v", err)
	}
	if out := junkCall(t, f, "lead", `{"action":"file","list":"other","groups":[{"title":"Drop API","ids":["F2"]}]}`); !strings.Contains(out, "(after T-1)") {
		t.Fatalf("two fixes of one file could run at once: %s", out)
	}
	again()
	g.Open()
	if err := f.Continue("T-1"); err != nil {
		t.Fatal(err)
	}
	junkMerge(t, f, "T-1")
	if n, last := junkReports(t, f, "T-1"); n != 1 || !strings.Contains(last, "Removed: 1 finding, merged in T-1.") {
		t.Fatalf("%d reports, the last %q", n, last)
	}
}

func TestJunkAStoppedFixThatGoesOnIsReportedAgain(t *testing.T) {
	f, c, again, g := junkFixHeld(t)
	if err := f.stopTask("T-1", "you", ""); err != nil {
		t.Fatal(err)
	}
	settled(t, f, c)
	if n, last := junkReports(t, f, "T-1"); n != 1 || !strings.Contains(last, "merged in no task") {
		t.Fatalf("%d reports, the last %q", n, last)
	}
	again()
	g.Open()
	if err := f.Continue("T-1"); err != nil {
		t.Fatal(err)
	}
	junkMerge(t, f, "T-1")
	if n, last := junkReports(t, f, "T-1"); n != 2 || !strings.Contains(last, "Removed: 1 finding, merged in T-1.") {
		t.Fatalf("%d reports, the last %q", n, last)
	}
}

func TestJunkClosingAPausedFixEndsTheCleanUp(t *testing.T) {
	f, c, _, _ := junkFixHeld(t)
	junkPause(t, f, c)
	if err := f.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	if n, _ := junkReports(t, f, "T-1"); n != 1 {
		t.Fatalf("%d reports", n)
	}
}

// The owner's No keeps a finding, so no later run asks him again.
func TestJunkTheOwnersNoIsKept(t *testing.T) {
	f, _ := junkHeld(t, "all")
	f.mu.Lock()
	l, err := f.junkRead("all")
	if err != nil {
		t.Fatal(err)
	}
	l.Findings[1].Owner = "a public function"
	f.junkSave(l)
	id := f.openTask(LaneBacklog, "Ask.", "Ask", "lead", nil, nil, nil)
	card := &Decision{ID: "D-90", Kind: "ask", From: "lead", Question: "Remove F2 of all?", Answer: "yes", By: "you"}
	f.items[id].Decisions = []*Decision{card}
	f.mu.Unlock()
	keep := `{"action":"keep","list":"all","card":"D-90","verdicts":[{"id":"F2","why":"scripts call it"}]}`
	refused := func(who, req, want string) {
		t.Helper()
		if _, err := f.JunkList(who, []byte(req)); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", req, err)
		}
	}
	refused("lead", keep, "No")
	f.mu.Lock()
	card.Answer, card.By = "no", "auto mode"
	f.mu.Unlock()
	refused("lead", keep, "No")
	f.mu.Lock()
	card.By = "you"
	f.mu.Unlock()
	refused("lead", strings.Replace(keep, "F2", "F1", 1), "No")
	refused("builder", keep, "Only the Lead")
	junkCall(t, f, "lead", keep)
	if s := f.junkStays(); len(s) != 1 || s[0].Why != "scripts call it" || !strings.HasPrefix(s[0].Text, "// API is what") {
		t.Fatalf("stays: %+v", s)
	}
	refused("lead", `{"action":"file","list":"all","card":"D-90","groups":[{"title":"Drop API","ids":["F2"]}]}`, "stays")

	// The next run finds the same place: it does not come up again.
	f.mu.Lock()
	defer f.mu.Unlock()
	next := &junkList{Name: "next"}
	out, err := f.junkAdd(next, &junkBy{}, nil, []*junkFinding{{Type: "dead code", File: "a.go", From: 10, To: 11, What: "API has no caller", Proof: "grep", Action: "delete", Risk: "low"}})
	if err != nil || len(next.Findings) != 0 || !strings.Contains(out, "scripts call it") {
		t.Fatalf("the next run: %v %s", err, out)
	}
}
