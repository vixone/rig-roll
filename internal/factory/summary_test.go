package factory

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// workID is a work item's id (S-4, R-2, F-1): rig-roll's own, never in
// text the owner reads (T-112). Task ids (T-n) may appear.
var workID = regexp.MustCompile(`\b[A-SU-Z]-\d+\b`)

// T-112: a task's summary says who has it now. Between build and review,
// with the only Reviewer busy, no summary names the Builder copy whose
// stage is over, and none carries a work-item id.
func TestTheSummaryFollowsTheTaskFromBuildToAWaitedReview(t *testing.T) {
	dir := project(t, buildReview, "builder:implement:2", "reviewer:review")
	review := pitest.NewGate(t)
	slowBuild(t, 300, pitest.Rule{Match: `Stage "review"`, Reply: "Looks right.", Until: review.File})
	f := open(t, dir)
	check := "sleep 0.2"
	if err := f.PatchConfig(ConfigPatch{Check: &check}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	f.Say("lead", "Make beta", "")
	waiting, _ := reviewWait(t, f)
	review.Next() // the first review ends, the second one stays
	waitFor(t, "the reviewer on "+waiting, func() bool { return f.BusyWith()["reviewer-1"] == waiting })
	waitFor(t, waiting+"'s review summary", func() bool { return strings.HasSuffix(item(t, f, waiting).Summary, " is reviewing.") })

	// Every summary the task had, in order, from the events rig-roll sent.
	var seen []string
	for _, e := range f.Since(0) {
		if e.Kind == "item" && e.Item != nil && e.Item.ID == waiting && (len(seen) == 0 || seen[len(seen)-1] != e.Item.Summary) {
			seen = append(seen, e.Item.Summary)
		}
	}
	start := -1
	for i, s := range seen {
		if strings.HasSuffix(s, " is building.") {
			start = i
		}
	}
	if start < 0 {
		t.Fatalf("no building summary in %q", seen)
	}
	builder := strings.TrimSuffix(seen[start], " is building.")
	after := seen[start+1:]
	want := []string{"Build is done.", "rig-roll is checking the work before the review.", "Waiting for Reviewer", " is reviewing."}
	at := 0
	for _, s := range after {
		if strings.Contains(s, builder) {
			t.Errorf("after the build, a summary names %s: %q", builder, s)
		}
		if workID.MatchString(s) {
			t.Errorf("a summary names a work item: %q", s)
		}
		if at < len(want) && strings.Contains(s, want[at]) {
			at++
		}
	}
	if at < len(want) {
		t.Fatalf("summaries after the build %q lack %q in order", after, want[at])
	}
	for _, s := range seen {
		if workID.MatchString(s) {
			t.Errorf("a summary names a work item: %q", s)
		}
	}
	if a := f.Summary().Activity; workID.MatchString(a) {
		t.Errorf("the activity names a work item: %q", a)
	}
}

// No format string puts a work item's id into a task's summary, the team's
// activity line or a member's activity.
func TestNoSummaryOrActivityCarriesAWorkItemID(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	bad := regexp.MustCompile(`(Summary|Activity|activity)\s*=.*\b(wi|wid|w)\.ID\b`)
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if bad.MatchString(line) {
				t.Errorf("%s:%d puts a work item's id into text the owner reads: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}

func TestStageWords(t *testing.T) {
	for in, want := range map[string]string{"build": "building", "review": "reviewing", "understand": "planning", "polish": "working on polish"} {
		if got := stageDoing(in); got != want {
			t.Errorf("stageDoing(%q) = %q, want %q", in, got, want)
		}
	}
	if got := stageDone("build"); got != "Build is done." {
		t.Errorf("stageDone = %q", got)
	}
}
