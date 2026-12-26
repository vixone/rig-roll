package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// clashedInReview is a team whose T-1 is clashed and in a gated review that
// ends with verdict, while T-2, of the same file, waits for it at its merge.
func clashedInReview(t *testing.T, verdict string) (f *Factory, review, build pitest.Gate) {
	t.Helper()
	dir := project(t, verdictWays, "builder:implement", "reviewer:review:2")
	git(t, dir, "checkout", "-q", "-b", "work")
	review, build = pitest.NewGate(t), pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "Is this small?", Reply: "A plan is needed.\nSIZE: normal"},
		pitest.Rule{Match: "Write a short report", Reply: "Done."},
		pitest.Rule{Match: "Alpha lacks a test.", Reply: "Added it.", Until: build.File},
		pitest.Rule{Match: "Built alpha.", Reply: "Alpha lacks a test.\nVERDICT: " + verdict, Until: review.File},
		pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready"},
		pitest.Rule{Match: "Make alpha", Reply: "Built alpha.", Write: &pitest.Write{Path: "same.txt", Text: "alpha\n"}},
		pitest.Rule{Match: "Make beta", Reply: "Built beta.", Write: &pitest.Write{Path: "same.txt", Text: "beta\n"}},
	)
	f = open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "T-1's review", func() bool { return count(t, log, "Built alpha.") > 0 })
	clashedAgo(f, "T-1", time.Minute) // before T-2 is ready
	f.Say("lead", "Make beta", "")
	waitFor(t, "T-2 waiting for T-1", func() bool { return strings.HasPrefix(item(t, f, "T-2").Summary, "T-1"+clashWait) })
	return f, review, build
}

// "changes needed" ends the hold: at once, T-2's line, its Board card and
// its place no longer say that it waits for T-1.
func TestAReviewThatSendsAClashedTaskBackEndsItsHold(t *testing.T) {
	f, review, _ := clashedInReview(t, "changes needed")
	review.Open()
	var line, place string
	var held *Held
	waitFor(t, "the hold's end", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		if !f.items["T-1"].Run.HoldOver {
			return false
		}
		x := f.items["T-2"]
		p, _ := f.placeOf("T-2")
		line, held, place = x.Summary, f.heldOf(x), p.Short+" "+p.Text
		return true
	})
	if strings.Contains(line, "T-1") || strings.Contains(place, "T-1") || held != nil {
		t.Fatalf("line %q, place %q, card %+v", line, place, held)
	}
	yes(t, f, "T-2") // T-1 is still being built again
	mergedOne(t, f, "T-2")
}

// A review that finds nothing to change leaves the hold as it was: T-1
// gets its merge card first and merges first.
func TestAClashedTaskFoundReadyStillGoesFirst(t *testing.T) {
	f, review, _ := clashedInReview(t, "ready")
	review.Open()
	waitFor(t, "T-1's merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if it := item(t, f, "T-2"); pending(it) != nil || !strings.Contains(it.Summary, "T-1") {
		t.Fatalf("T-2 says %q", it.Summary)
	}
	if item(t, f, "T-1").Run.HoldOver {
		t.Fatal("the hold ended")
	}
	yes(t, f, "T-1")
	mergedOne(t, f, "T-1")
}

// A review dropped because rig-roll's check failed sends nothing back.
func TestADroppedReviewKeepsTheHold(t *testing.T) {
	f, _, log, gate := reviewBeside(t, pitest.Rule{Reply: "VERDICT: changes needed"})
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the held verdict", func() bool { return item(t, f, "T-1").Summary == verdictHeld })
	clashedAgo(f, "T-1", time.Minute)
	openCheck(t, gate, "1")
	failedReview(t, f, log, 1)
	if item(t, f, "T-1").Run.HoldOver {
		t.Fatal("the dropped review ended the hold")
	}
}

// releaseOf is releaseHold as the review's step calls it.
func releaseOf(f *Factory, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releaseHold(f.items[id])
	f.saveItem(f.items[id])
}

// A clash after a review ended the hold is a new one with its own time; any
// other keeps the first time.
func TestAClashAfterTheHoldEndedIsNew(t *testing.T) {
	r := Run{}
	r.clashed()
	first := r.ClashedAt
	clashClock(t, clashHold+time.Minute)
	if r.clashed(); r.ClashedAt != first {
		t.Fatal("a clash before any review started the time again")
	}
	r.HoldOver = true
	if r.clashed(); r.ClashedAt == first || r.HoldOver {
		t.Fatalf("clashed at %q, over %v", r.ClashedAt, r.HoldOver)
	}
}

func TestATaskThatClashesAgainHoldsForAnotherHour(t *testing.T) {
	f, _ := heldLine(t, "blocker.txt", "same.txt", "same.txt")
	clashedAgo(f, "T-3", 50*time.Minute)
	ahead(t, f, "first clash", map[string]string{"T-2": "T-3"})
	releaseOf(f, "T-3")
	ahead(t, f, "sent back", map[string]string{"T-2": ""})
	f.mu.Lock()
	f.items["T-3"].Run.clashed()
	f.mu.Unlock()
	time.Sleep(time.Millisecond) // a later time than the clash
	readyNow(f, "T-2")
	ahead(t, f, "clashed again", map[string]string{"T-2": "T-3"})
	clashClock(t, clashHold-time.Minute)
	ahead(t, f, "59 minutes on", map[string]string{"T-2": "T-3"})
	clashClock(t, clashHold+time.Minute)
	ahead(t, f, "61 minutes on", map[string]string{"T-2": ""})
}

// T-2 had its hold ended, T-3 clashed anew after that, and T-4 was ready
// before T-2's clash; T-1, ready after it, is what a hold of T-2 would stop.
func TestAnEndedHoldSurvivesARestart(t *testing.T) {
	f, dir := heldLine(t, "same.txt", "same.txt", "same.txt", "same.txt")
	ago := func(d time.Duration) string { return clashNow().Add(-d).UTC().Format(time.RFC3339Nano) }
	f.mu.Lock()
	one, two, three, four := f.items["T-1"], f.items["T-2"], f.items["T-3"], f.items["T-4"]
	four.Run.ReadyAt = ago(40 * time.Minute)
	two.Run.ClashedAt, two.Run.ReadyAt = ago(30*time.Minute), ago(10*time.Minute)
	one.Run.ReadyAt = ago(20 * time.Minute)
	three.Run.ClashedAt = ago(50 * time.Minute)
	f.releaseHold(two)
	f.releaseHold(three)
	three.Run.clashed()
	three.Run.ready()
	for _, it := range []*Item{one, two, three, four} {
		f.saveItem(it)
	}
	f.mu.Unlock()
	want := map[string]string{"T-1": "", "T-2": "T-4", "T-3": "T-4", "T-4": ""}
	ahead(t, f, "before", want)
	f.Close()
	f = open(t, dir)
	ahead(t, f, "after the restart", want)
	if a, b := item(t, f, "T-2").Run, item(t, f, "T-3").Run; !a.HoldOver || b.HoldOver {
		t.Fatalf("over: T-2 %v, T-3 %v", a.HoldOver, b.HoldOver)
	}
}

// Newer work that conflicts after a clash fix is a new clash too.
func TestANewerConflictAfterTheHoldEndedIsANewClash(t *testing.T) {
	again := "from the owner again\nfrom the team\n"
	f, dir, log, fix := fixingClash(t, pitest.Rule{Match: newerBrief, Reply: "README.md: kept both again.", Write: &pitest.Write{Path: "README.md", Text: again}})
	releaseOf(f, "T-1")
	at := item(t, f, "T-1").Run.ClashedAt
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("from the owner again\n"), 0o644)
	git(t, dir, "commit", "-q", "-am", "owner again")
	fix.Open()
	waitFor(t, "a new merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if r := item(t, f, "T-1").Run; count(t, log, newerBrief) != 1 || r.HoldOver || r.ClashedAt == at {
		t.Fatalf("over %v, clashed at %q, then %q", r.HoldOver, at, r.ClashedAt)
	}
}
