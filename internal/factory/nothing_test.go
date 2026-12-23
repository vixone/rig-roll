package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

const nothingOffer = "NOTHING TO DO: <reason>"

const onlyBuild = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: end
`

// openSending opens a team that reports the tasks it ends as done.
func openSending(t *testing.T, dir string) (*Factory, chan Done) {
	t.Helper()
	out := make(chan Done, 4)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, OnDone: func(_ *Factory, d Done) { out <- d }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f, out
}

func openFrom(t *testing.T, f *Factory) {
	t.Helper()
	if _, err := f.OpenLinked("Work came in from the factory A.", "From A T-7: A word", Origin{Factory: "a", FactoryName: "A", Task: "T-7"}, ""); err != nil {
		t.Fatal(err)
	}
}

func TestNothingToDoEndsALinkedTaskAtOnce(t *testing.T) {
	for name, c := range map[string]struct {
		blueprint      string
		workers        []string
		noRoute, noGit bool
	}{
		"size turn":             {blueprint: linear},
		"size turn without git": {blueprint: linear, noGit: true},
		"one stage":             {blueprint: onlyBuild},
		"one stage without git": {blueprint: onlyBuild, noGit: true},
		"small route off":       {blueprint: linear, noRoute: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, c.blueprint, "analyst:spec", "builder:implement")
			if c.noGit {
				os.RemoveAll(filepath.Join(dir, ".git"))
			}
			pitest.Use(t, pitest.Rule{Match: nothingOffer, Reply: "It is one word in their README.\n\n**NOTHING TO DO:** their README word is not in our docs."})
			f, out := openSending(t, dir)
			if c.noRoute {
				f.mu.Lock()
				f.st.Config.NoRoute = true
				f.mu.Unlock()
			}
			openFrom(t, f)
			d := <-waitDone(t, out)
			const why = "their README word is not in our docs."
			if d.Nothing != why || d.Origin == nil || d.Origin.Task != "T-7" {
				t.Fatalf("done = %+v", d)
			}
			it := item(t, f, "T-1")
			ended := EndNothingBuilt
			if c.noGit {
				ended = ""
			}
			if it.Lane != LaneDone || it.Ended != ended || it.Summary != "Nothing to do: "+why || it.Result == nil {
				t.Fatalf("task = lane %s ended %q summary %q", it.Lane, it.Ended, it.Summary)
			}
			if !strings.Contains(it.Blocks[len(it.Blocks)-1].Text, "Nothing to do: "+why) {
				t.Fatalf("blocks = %+v", it.Blocks)
			}
			if len(it.Run.Log) != 0 || len(it.Decisions) != 0 {
				t.Fatalf("a member ran or a card was raised: %+v %+v", it.Run.Log, it.Decisions)
			}
			if _, ok := f.Item("S-1"); ok {
				t.Fatal("a work item was made")
			}
			if it.Branch != "" || it.Work != "" {
				t.Fatalf("branch %q work %q", it.Branch, it.Work)
			}
			if _, err := os.Stat(filepath.Join(f.dir, "tasks", "T-1")); err == nil {
				t.Fatal("the task's folder is left")
			}
			if !c.noGit {
				if b := git(t, dir, "branch", "--list", "rig-roll/*"); b != "" {
					t.Fatalf("branches left: %s", b)
				}
			}
		})
	}
}

// waitDone waits for the one Done a test expects.
func waitDone(t *testing.T, out chan Done) chan Done {
	t.Helper()
	waitFor(t, "the task to end", func() bool { return len(out) > 0 })
	return out
}

func TestNothingToDoNeedsAReason(t *testing.T) {
	for reply, want := range map[string]string{
		"NOTHING TO DO: not ours.":                                   "not ours.",
		"Why.\n\nNOTHING TO DO: not ours.\nTITLE: Docs: nothing\n\n": "not ours.",
		"NOTHING TO DO:":          "",
		"NOTHING TO DO: <reason>": "",
		"NOTHING TO DO: -":        "",
		"NOTHING TO DO: not ours.\nBut add a page anyway.": "",
		"CRITERIA:\n1. x\nNOTHING TO DO: not ours.":        "",
		"SIZE: small\nNOTHING TO DO: not ours.":            "",
		"There is nothing to do.":                          "",
	} {
		if got := parseNothing(reply); got != want {
			t.Errorf("parseNothing(%q) = %q, want %q", reply, got, want)
		}
	}
}

// An answer without a reason, and the answer on a task no link brought in,
// run the task as normal.
func TestNothingToDoRunsAsNormal(t *testing.T) {
	for name, c := range map[string]struct {
		linked bool
		reply  string
	}{
		"no reason":  {linked: true, reply: "NOTHING TO DO:"},
		"not linked": {reply: "NOTHING TO DO: the owner's words need nothing."},
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, linear, "analyst:spec", "builder:implement")
			log := pitest.Use(t,
				pitest.Rule{Match: "Is this small?", Reply: c.reply},
				pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
			)
			f := open(t, dir)
			if c.linked {
				openFrom(t, f)
			} else if _, err := f.Say("lead", "Add a file", ""); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
			b, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(b), "This task came in over a link"); got != c.linked {
				t.Fatalf("offered = %v, want %v", got, c.linked)
			}
		})
	}
}

const linkedBlueprint = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      to: end
`

// The Lead writes the report where the criteria are still to be judged;
// where the Reviewer found all met, rig-roll writes it and the Reviewer's
// hand-over is what goes along.
func TestLinkedReportLeavesOutRigRollsLines(t *testing.T) {
	const judged = "\n\n## Criteria\n- 1: met – it is there.\nCriteria met: 1 of 1.\n**VERDICT:** "
	for name, c := range map[string]struct {
		review, report, want string
	}{
		"the Lead's report": {
			review: "Looked.\n\nVERDICT: changes needed",
			report: "Added new.txt. It is ready for merge." + judged + "accept",
			want:   "Added new.txt. It is merged.",
		},
		"rig-roll's own report": {
			review: "Looked at new.txt. It is ready to be merged." + judged + "ready\n\nVERDICT: ready",
			want:   "Looked at new.txt. It is merged.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, linkedBlueprint, "builder:implement", "reviewer:review")
			pitest.Use(t,
				pitest.Rule{Match: "Is this small?", Reply: "CRITERIA:\n1. A file is there.\nSIZE: normal"},
				pitest.Rule{Match: "Write a short report", Reply: c.report},
				pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
				pitest.Rule{Match: `Stage "review"`, Reply: c.review},
			)
			f, out := openSending(t, dir)
			openFrom(t, f)
			waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
			if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil {
				t.Fatal(err)
			}
			d := <-waitDone(t, out)
			if d.MergeCommit == "" || d.Report != c.want {
				t.Fatalf("report = %q, want %q (commit %q)", d.Report, c.want, d.MergeCommit)
			}
			// The first is the Lead's words, the second rig-roll's.
			if got := lastFrom(item(t, f, "T-1"), "lead"); (got == "(none)") != (c.report == "") {
				t.Fatalf("the Lead's report = %q", got)
			}
		})
	}
}

// The Lead's fixed instructions ask for a CRITERIA block, which would make
// the answer be ignored: they name the exception.
func TestLeadPromptAllowsNothingToDoWithoutCriteria(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	f.mu.Lock()
	defer f.mu.Unlock()
	const want = "The one exception: when the turn offers NOTHING TO DO and that is your answer, end with that line instead, with no CRITERIA: block."
	if p := f.composePrompt(f.member("lead"), f.work); !strings.Contains(p, want) {
		t.Fatalf("the Lead's prompt lacks the exception:\n%s", p)
	}
}

func TestForOthers(t *testing.T) {
	for _, c := range []struct {
		in, want         string
		criteria, merged bool
	}{
		{in: "Done. Ready for merge.", want: "Done. Ready for merge."},
		{in: "Done. Ready for the merge.", want: "Done. merged.", merged: true},
		{in: "It is not ready to merge.", want: "It is not ready to merge.", merged: true},
		{in: "1: met in the old sense.\n1: met", want: "1: met in the old sense.\n1: met"},
		{in: "Criteria for names are in a.go.\n\n2: not met – no.\n\nAll five criteria are met.\n\nEnd.", want: "Criteria for names are in a.go.\n\nEnd.", criteria: true},
		{in: "VERDICT: ready", want: ""},
		{in: "**Criteria (all met)**\n## Criteria judgement\nCriteria (see a.go) moved.", want: "Criteria (see a.go) moved.", criteria: true},
	} {
		if got := forOthers(c.in, c.criteria, c.merged); got != c.want {
			t.Errorf("forOthers(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
