package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func hasBlock(it *Item, part string) bool { return blockBy(it, "rig-roll", part) }

// blockBy says whether one of who's lines on the item holds text.
func blockBy(it *Item, who, text string) bool {
	for _, b := range it.Blocks {
		if b.Who == who && strings.Contains(b.Text, text) {
			return true
		}
	}
	return false
}

func TestAutoModeSkipsGateAndMerges(t *testing.T) {
	dir := project(t, gated, "analyst:spec", "builder:implement")
	git(t, dir, "checkout", "-q", "-b", "work") // auto mode never merges into main
	pitest.Use(t,
		pitest.Rule{Match: "The blueprint has a gate here", Reply: "QUESTION: Start building?\nASK: yes"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	check := "test -f new.txt"
	f.PatchConfig(ConfigPatch{Check: &check})
	setAuto(t, f, true)
	if !f.Summary().Auto {
		t.Fatal("summary does not show auto")
	}
	f.Say("lead", "Add a file", "")
	waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
	c := item(t, f, "T-1")
	for _, d := range c.Decisions {
		if d.Kind == "gate" {
			t.Fatalf("a gate card was raised: %+v", d)
		}
	}
	if d := lastKind(c, "merge"); d == nil || !d.Auto || d.Answer != "yes" {
		t.Fatalf("merge card %+v", d)
	}
	if !hasBlock(c, "Auto mode answered for you: Merge") {
		t.Fatal("the merge is not shown in the conversation")
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); err != nil {
		t.Fatal("not merged")
	}
}

func TestAutoModeLeavesFailedOrMissingCheckForTheOwner(t *testing.T) {
	for _, check := range []string{"", "false"} {
		dir := project(t, linear, "analyst:spec", "builder:implement")
		pitest.Use(t,
			pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		)
		f := open(t, dir)
		f.PatchConfig(ConfigPatch{Check: &check})
		setAuto(t, f, true)
		f.Say("lead", "Add a file", "")
		waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
		f.Close()
	}
}

func TestAutoModeNeverAnswersTheSpendCard(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	limit := 1.0
	f.PatchConfig(ConfigPatch{SpendLimit: &limit})
	f.AddSpend(1.5)
	setAuto(t, f, true)
	f.Say("lead", "Add a file", "")
	waitFor(t, "spend card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "spend" })
	// It waits on the owner, not on the Lead, and the Lead cannot answer it.
	d := pending(item(t, f, "T-1"))
	if d.To != "" || !inWaiting(f, d.ID) {
		t.Fatalf("spend card %+v", d)
	}
	if _, err := f.CardAnswer("lead", d.ID, "yes", ""); err == nil {
		t.Fatal("the Lead answered the spend card")
	}
	f.Close()
}

func TestAutoModeAnswersTheVisitLimitTwiceThenAsks(t *testing.T) {
	dir := project(t, loop, "analyst:spec")
	pitest.Use(t, pitest.Rule{Match: "Choose where the run goes next", Reply: "Again.\nNEXT: revise"})
	f := open(t, dir)
	setAuto(t, f, true)
	f.Say("lead", "Polish it", "")
	waitFor(t, "third limit card", func() bool {
		d := pending(item(t, f, "T-1"))
		return d != nil && d.Kind == "limit"
	})
	n := 0
	for _, d := range item(t, f, "T-1").Decisions {
		if d.Kind == "limit" && d.Auto {
			n++
		}
	}
	if n != AutoLimit {
		t.Fatalf("%d auto answers, want %d", n, AutoLimit)
	}
	f.Close()
}

func TestAutoModeIsSaved(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	if f.Summary().Auto {
		t.Fatal("auto is on by default")
	}
	setAuto(t, f, true)
	f.Close()
	f = open(t, dir)
	if !f.Summary().Auto {
		t.Fatal("auto mode was not kept")
	}
	f.Close()
}

// On main, auto mode still asks before merging: the owner's Yes is needed
// to merge into main.
func TestAutoModeNeverMergesIntoMain(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	check := "test -f new.txt"
	f.PatchConfig(ConfigPatch{Check: &check})
	setAuto(t, f, true)
	f.Say("lead", "Add a file", "")
	waitFor(t, "the merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if d := pending(item(t, f, "T-1")); d.Auto || d.Answer != "" {
		t.Fatalf("auto mode answered the merge into main: %+v", d)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); err == nil {
		t.Fatal("merged into main without the owner")
	}
}
