package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// shotRun runs one small task whose Builder writes file and, on the second
// try (the one that says the screenshot is missing), writes second. It
// returns the task at its merge card and how many build briefs were sent.
func shotRun(t *testing.T, pages *[]string, file, second string) (*Factory, *Item, int) {
	t.Helper()
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	again := pitest.Rule{Match: shotMissing, Reply: "Built it again."}
	if second != "" {
		again.Write = &pitest.Write{Path: filepath.Join(dir, ".rig-roll", "conversations", "T-1", "shots", second), Text: "png"}
	}
	log := pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "One file.\nSIZE: small"},
		again,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: file, Text: "<p>new</p>\n"}},
	)
	f := open(t, dir)
	if pages != nil {
		if err := f.PatchConfig(ConfigPatch{PageFiles: pages}); err != nil {
			t.Fatal(err)
		}
	}
	f.Say("lead", "Change the page", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	b, _ := os.ReadFile(log)
	return f, item(t, f, "T-1"), strings.Count(string(b), `Stage \"build\"`)
}

func cardSaysShotMissing(it *Item) bool {
	for _, e := range pending(it).Evidence {
		if strings.Contains(e, shotMissing) {
			return true
		}
	}
	return false
}

func saidSentBack(it *Item) bool {
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" && strings.Contains(b.Text, shotMissing) {
			return true
		}
	}
	return false
}

// A page change handed over with no new screenshot goes back to the
// Builder once; the second hand-over without one goes on, and the merge
// card says the screenshot is missing.
func TestAPageChangeWithoutAScreenshotGoesBackOnce(t *testing.T) {
	_, it, builds := shotRun(t, nil, "internal/web/page.html", "")
	if builds != 2 || !saidSentBack(it) {
		t.Fatalf("build briefs %d, sent back %v", builds, saidSentBack(it))
	}
	if !it.Run.ShotAsked || !it.Run.ShotMissing || !cardSaysShotMissing(it) {
		t.Fatalf("run %+v, card %v", it.Run, pending(it).Evidence)
	}
	if it.Run.Visits["build"] != 1 || len(it.Run.Log) != 1 {
		t.Fatalf("the send-back counted as a visit: %v %v", it.Run.Visits, it.Run.Log)
	}
}

// A screenshot taken on the second try clears the card; the report lists
// the task's screenshots by path.
func TestAScreenshotOnTheSecondTryPasses(t *testing.T) {
	f, it, builds := shotRun(t, nil, "docs/mockup/board.html", "board-1440.png")
	if builds != 2 || it.Run.ShotMissing || cardSaysShotMissing(it) {
		t.Fatalf("build briefs %d, missing %v, card %v", builds, it.Run.ShotMissing, pending(it).Evidence)
	}
	shot := filepath.Join(f.convDir("T-1"), "shots", "board-1440.png")
	found := false
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" && strings.Contains(b.Text, "- "+shot) {
			found = true
		}
	}
	if !found {
		t.Fatalf("rig-roll's own report does not list %s", shot)
	}
	// The report the Lead writes is asked to list them too.
	f.mu.Lock()
	p := f.reportPrompt(f.items["T-1"])
	f.mu.Unlock()
	if !strings.Contains(p, "- "+shot) || !strings.Contains(p, "open them yourself with read") {
		t.Fatalf("report prompt:\n%s", p)
	}
}

// A task that changes no page file is never sent back.
func TestAGoOnlyTaskIsNotAskedForAScreenshot(t *testing.T) {
	_, it, builds := shotRun(t, nil, "main.go", "")
	if builds != 1 || saidSentBack(it) || it.Run.ShotAsked || cardSaysShotMissing(it) {
		t.Fatalf("build briefs %d, run %+v", builds, it.Run)
	}
}

// An empty list of page files switches the rule off.
func TestAnEmptyPageFileListSwitchesTheRuleOff(t *testing.T) {
	f, it, builds := shotRun(t, &[]string{}, "internal/web/page.html", "")
	if builds != 1 || saidSentBack(it) || cardSaysShotMissing(it) {
		t.Fatalf("build briefs %d, run %+v", builds, it.Run)
	}
	if c := f.Config(); c.PageFiles == nil || len(*c.PageFiles) != 0 {
		t.Fatalf("config: %v", c.PageFiles)
	}
}

func TestPageFilesAreRelativeToTheProject(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t)
	f := open(t, dir)
	for _, bad := range []string{"/etc/page.html", "../other/page.html", "web/../../x"} {
		if err := f.PatchConfig(ConfigPatch{PageFiles: &[]string{bad}}); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if f.Config().PageFiles != nil {
		t.Fatal("a refused list changed the setting")
	}
	list := []string{"web/index.html", "web/css/"}
	if err := f.PatchConfig(ConfigPatch{PageFiles: &list}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{"web/index.html": true, "web/css/a.css": true, "web/indexhtml": false, "internal/web/page.html": false} {
		if isPageFile(*f.Config().PageFiles, p) != want {
			t.Errorf("%s: want %v", p, want)
		}
	}
}

// The Reviewer's brief asks for its own screenshots of a page change, and
// not for a Go-only change.
func TestTheReviewBriefAsksForScreenshotsOfAPageChange(t *testing.T) {
	for _, c := range []struct {
		file string
		want bool
	}{{"internal/web/page.html", true}, {"internal/factory/x.go", false}} {
		dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
		shot := filepath.Join(dir, ".rig-roll", "conversations", "T-1", "shots", "x.png")
		log := pitest.Use(t,
			pitest.Rule{Match: "Is this small?", Reply: "It needs a plan.\nSIZE: normal"},
			pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: change it."},
			pitest.Rule{Match: shotMissing, Reply: "Looked at it.", Write: &pitest.Write{Path: shot, Text: "png"}},
			pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: c.file, Text: "x\n"}},
			pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
		)
		f := open(t, dir)
		f.Say("lead", "Change it", "")
		waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
		b, _ := os.ReadFile(log)
		prompts := string(b)
		at := strings.Index(prompts, `Stage \"review\"`)
		if at < 0 {
			t.Fatal("no review brief")
		}
		review := prompts[at:]
		got := strings.Contains(review, "This task changes how a page looks") && strings.Contains(review, "1440 pixels") &&
			strings.Contains(review, "mock or mockup") && strings.Contains(review, "List each screenshot in your verdict")
		if got != c.want {
			t.Errorf("%s: the review brief asks for screenshots: %v", c.file, got)
		}
		f.Close()
	}
}

// The size turn says a page change is never small.
func TestTheSizeTurnSaysAPageChangeIsNormal(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	p := f.sizePrompt(&Item{ID: "T-1", Title: "Make it", Run: &Run{Request: "Make it"}})
	f.mu.Unlock()
	if !strings.Contains(p, "A task that changes how a page looks is normal, never small, so a Reviewer sees it.") {
		t.Fatalf("size prompt:\n%s", p)
	}
}
