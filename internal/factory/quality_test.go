package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

const reviewed = `  start:
    to: understand
  stages:
    understand:
      worker: analyst
      prompt: Plan it.
      to: build
    build:
      worker: builder
      prompt: Build it.
      to: review
    review:
      worker: reviewer
      prompt: Review it.
      to: end
`

func TestSmallWorkGoesStraightToTheBuilder(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	work := filepath.Join(dir, ".rig-roll", "work")
	log := pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "One label.\nSIZE: small"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Fixed the typo.", Write: &pitest.Write{Path: filepath.Join(work, "README.md"), Text: "hello world\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Fix the typo in the readme", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	c := item(t, f, "T-1")
	if c.Run.Route != "small" || len(c.Run.Log) != 1 || c.Run.Log[0].Stage != "build" {
		t.Fatalf("run: route %q log %+v", c.Run.Route, c.Run.Log)
	}
	if !strings.Contains(c.Blocks[1].Text, "judged it small") {
		t.Fatalf("no line about the small route: %q", c.Blocks[1].Text)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), `Stage \"build\"`) {
		t.Fatal("the log does not show stages the way this test looks for them")
	}
	if strings.Contains(string(b), `Stage \"understand\"`) || strings.Contains(string(b), `Stage \"review\"`) {
		t.Fatal("the small route ran the plan or the review")
	}
}

func TestNormalWorkRunsTheBlueprintWithFilesAndTheCheck(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	work := filepath.Join(dir, ".rig-roll", "work")
	log := pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "It needs a plan.\nSIZE: normal"},
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: add a file."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: filepath.Join(work, "new.txt"), Text: "new\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.\nVERDICT: ready"},
	)
	f := open(t, dir)
	check := "test -f new.txt"
	f.PatchConfig(ConfigPatch{Check: &check})
	f.Say("lead", "Add a file", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	c := item(t, f, "T-1")
	if c.Run.Route != "normal" || len(c.Run.Log) != 3 {
		t.Fatalf("run: route %q log %+v", c.Run.Route, c.Run.Log)
	}
	conv := f.convDir("T-1")
	plan, err := os.ReadFile(filepath.Join(conv, "01-understand.md"))
	if err != nil || !strings.Contains(string(plan), "PLAN: add a file.") {
		t.Fatalf("plan file: %v %s", err, plan)
	}
	b, _ := os.ReadFile(log)
	prompts := string(b)
	// The builder was pointed at the plan file; the reviewer at the check and the diff.
	if !strings.Contains(prompts, filepath.Join(conv, "01-understand.md")) {
		t.Fatal("the builder's brief does not list the plan file")
	}
	if !strings.Contains(prompts, "check.txt") || !strings.Contains(prompts, "diff.patch") || !strings.Contains(prompts, "PASSED") {
		t.Fatal("the reviewer's brief lacks the check or the diff")
	}
	if _, err := os.Stat(filepath.Join(conv, "03-review.md")); err != nil {
		t.Fatal("the review was not kept as a file")
	}
}

func TestRouteCanBeTurnedOff(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	log := pitest.Use(t)
	f := open(t, dir)
	off := false
	f.PatchConfig(ConfigPatch{Route: &off})
	f.Say("lead", "Add a file", "")
	waitFor(t, "end", func() bool { s := item(t, f, "T-1").State; return s == "done" || s == "waiting" })
	b, _ := os.ReadFile(log)
	if strings.Contains(string(b), "Is this small?") {
		t.Fatal("the Lead was asked for a size with the route off")
	}
}

func TestTierModelsForNewMembers(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "reviewer", "worker.md"),
		[]byte("---\nworkerRole: review\nx-rig-roll:\n  tier: review\n---\n## Role\n\nYou review.\n"), 0o644)
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, DefaultModel: "anthropic/claude-haiku-4-5",
		TierModels: map[string]string{"review": "openai-codex/gpt-6.2-sol", "strong": ""}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	for _, m := range f.Members() {
		want := "anthropic/claude-haiku-4-5"
		if m.Name == "reviewer" {
			want = "openai-codex/gpt-6.2-sol"
		}
		if m.Model != want {
			t.Errorf("%s: %s, want %s", m.Name, m.Model, want)
		}
	}
}

// A reviewer whose model call fails gave no review: the run stops and says
// why, and no merge card is offered as if the work had been reviewed.
func TestAFailedModelCallIsNoReview(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	work := filepath.Join(dir, ".rig-roll", "work")
	pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "SIZE: normal"},
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: add a file."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: filepath.Join(work, "new.txt"), Text: "new\n"}},
		pitest.Rule{Match: `Stage "review"`, Fail: "Your subscription has ended."},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "the run stops", func() bool { c := item(t, f, "T-1"); return c.Run.Paused == "stopped" })
	c := item(t, f, "T-1")
	if d := pending(c); d != nil && d.Kind == "merge" {
		t.Fatal("a merge card came after a failed review")
	}
	if !strings.Contains(c.Summary, "subscription has ended") || !strings.Contains(c.Summary, "Reviewer") {
		t.Fatalf("summary does not say why: %q", c.Summary)
	}
	// The reviewer was given the whole change to read.
	diff, err := os.ReadFile(filepath.Join(f.convDir("T-1"), "diff.patch"))
	if err != nil || !strings.Contains(string(diff), "new.txt") {
		t.Fatalf("diff.patch: %v %q", err, diff)
	}
}
