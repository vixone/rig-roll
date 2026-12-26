package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// T-200: a review runs beside its check.

const notDone = "The check is not done yet"

// codeCheck is a check that runs until openCheck writes its exit code.
func codeCheck(t *testing.T) (gate, command string) {
	t.Helper()
	gate = filepath.Join(t.TempDir(), "code")
	return gate, "while [ ! -s '" + gate + "' ]; do sleep 0.05; done; exit $(cat '" + gate + "')"
}

func openCheck(t *testing.T, gate, code string) {
	t.Helper()
	if err := os.WriteFile(gate+".new", []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(gate+".new", gate); err != nil {
		t.Fatal(err)
	}
}

// reviewBeside opens a team with a build and a review whose check waits for
// its gate. The review brief that says the check is not done is answered by
// pending, one with a failed check at once.
func reviewBeside(t *testing.T, pending pitest.Rule) (f *Factory, dir, log, gate string) {
	t.Helper()
	dir = project(t, buildReview, "builder:implement", "reviewer:review")
	pending.Match = notDone
	log = pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: "FAILED with exit code", Reply: "VERDICT: ready"},
		pending,
	)
	f = open(t, dir)
	gate, command := codeCheck(t)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	return f, dir, log, gate
}

func visits(f *Factory) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.items["T-1"].Run.Visits["review"]
}

func cardAfterReview(t *testing.T, f *Factory) *Decision {
	t.Helper()
	waitFor(t, "the merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	return pending(item(t, f, "T-1"))
}

const verdictHeld = "Reviewed; rig-roll's check still runs."

// The review starts while the check waits for the check folder and goes on
// while it runs: the brief, the task's line and the board say so. A verdict
// given before the check has passed waits for it.
func TestTheReviewStartsBeforeTheCheckAndItsVerdictWaits(t *testing.T) {
	review := pitest.NewGate(t)
	f, _, log, gate := reviewBeside(t, pitest.Rule{Reply: "Looks right.\nVERDICT: ready", Until: review.File})
	f.checkMu.Lock(true) // another task's check has the folder
	f.Say("lead", "Make alpha", "")
	working := func(check string) func() bool {
		return func() bool {
			a := atWorkOn(f, "T-1")
			return a.Kind == "member" && a.Stage == "review" && a.Check == check
		}
	}
	waitFor(t, "the Reviewer beside a waiting check", working("waits"))
	if a := atWorkOn(f, "T-1"); a.Since != "" {
		t.Fatalf("a waiting check counts: %+v", a)
	}
	f.checkMu.Unlock()
	waitFor(t, "the Reviewer beside a running check", working("runs"))
	if a := atWorkOn(f, "T-1"); a.Since == "" || a.Name != "Reviewer" {
		t.Fatalf("at work %+v", a)
	}
	for _, c := range f.Board().Tasks {
		if c.ID == "T-1" && (c.Owner != "Reviewer" || c.Check != "runs" || c.CheckSince == "") {
			t.Fatalf("the board's card %+v", c)
		}
	}
	waitFor(t, "the brief", func() bool { return promptsWith(t, log, `Stage "review"`, notDone) == 1 })
	review.Open()
	waitFor(t, "the held verdict", func() bool { return item(t, f, "T-1").Summary == verdictHeld })
	if b := f.BusyWith()["reviewer-1"]; b != "" {
		t.Fatalf("the Reviewer is still on %q", b)
	}
	if a := atWorkOn(f, "T-1"); a.Kind != "check" {
		t.Fatalf("during the hold: %+v", a)
	}
	if it := item(t, f, "T-1"); pending(it) != nil || len(it.Run.Log) != 1 {
		t.Fatalf("on before the check passed: %v %+v", pending(it), it.Run.Log)
	}
	openCheck(t, gate, "0")
	d := cardAfterReview(t, f)
	if d.Check == nil || !d.Check.OK {
		t.Fatalf("the card's check %+v", d.Check)
	}
	if n := briefs(t, log, "review"); n != 1 || visits(f) != 1 {
		t.Fatalf("%d review briefs, %d visits", n, visits(f))
	}
}

// A check that passes during the review changes nothing for the Reviewer,
// and its verdict goes straight on.
func TestAVerdictAfterThePassedCheckGoesOn(t *testing.T) {
	review := pitest.NewGate(t)
	f, _, log, gate := reviewBeside(t, pitest.Rule{Reply: "VERDICT: ready", Until: review.File})
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the brief", func() bool { return promptsWith(t, log, `Stage "review"`, notDone) == 1 })
	openCheck(t, gate, "0")
	waitFor(t, "the passed check during the review", func() bool {
		a := atWorkOn(f, "T-1")
		return a.Kind == "member" && a.Stage == "review" && a.Check == ""
	})
	review.Open()
	cardAfterReview(t, f)
	if n := briefs(t, log, "review"); n != 1 {
		t.Fatalf("%d review briefs", n)
	}
}

// failedReview is what every failed check during a review ends in: the
// review again, once, with the failure in its brief; the stage counted once;
// and the merge card with the failed check, as before (today's outcome).
// voided is how many reviews were dropped with a line saying so.
func failedReview(t *testing.T, f *Factory, log string, voided int) {
	t.Helper()
	d := cardAfterReview(t, f)
	if d.Check == nil || d.Check.OK {
		t.Fatalf("the card's check %+v", d.Check)
	}
	if n := briefs(t, log, "review"); n != 2 {
		t.Fatalf("%d review briefs, want 2", n)
	}
	if n := promptsWith(t, log, `Stage "review"`, "FAILED with exit code 1"); n != 1 {
		t.Fatalf("%d briefs with the failed check", n)
	}
	it := item(t, f, "T-1")
	if len(it.Run.Log) != 2 || it.Run.Log[1].Stage != "review" || visits(f) != 1 {
		t.Fatalf("stages %+v, %d visits", it.Run.Log, visits(f))
	}
	said := 0
	for _, b := range it.Blocks {
		if strings.Contains(b.Text, "that review does not count") {
			said++
		}
	}
	if said != voided {
		t.Fatalf("%d lines say the review does not count: %+v", said, it.Blocks)
	}
}

func TestAFailedCheckStopsTheReviewersTurn(t *testing.T) {
	// The turn would outlast the test: only a stop ends it.
	f, _, log, gate := reviewBeside(t, pitest.Rule{Reply: "VERDICT: ready", DelayMs: 600000})
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the brief", func() bool { return promptsWith(t, log, `Stage "review"`, notDone) == 1 })
	openCheck(t, gate, "1")
	failedReview(t, f, log, 1)
}

func TestAFailedCheckDropsTheVerdictGivenBeforeIt(t *testing.T) {
	f, _, log, gate := reviewBeside(t, pitest.Rule{Reply: "VERDICT: ready"})
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the held verdict", func() bool { return item(t, f, "T-1").Summary == verdictHeld })
	openCheck(t, gate, "1")
	failedReview(t, f, log, 1)
}

// A question the Reviewer asked is answered after the check failed: it gets
// the whole brief, with the failure and the answer. It had given no verdict, so
// none is dropped.
func TestACheckThatFailsWhileTheReviewerWaitsForAnAnswer(t *testing.T) {
	asked := pitest.NewGate(t)
	f, _, log, gate := reviewBeside(t, pitest.Rule{Reply: "I asked.", Until: asked.File})
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the review", func() bool { return briefs(t, log, "review") == 1 })
	card := ask(t, f, "Which name?")
	asked.Open()
	waitFor(t, "the wait", func() bool { s, _ := askWaitOf(f, "T-1"); return s != "" })
	openCheck(t, gate, "1")
	waitFor(t, "the result", func() bool { c := item(t, f, "T-1").Check; return c != nil && !c.OK })
	if err := f.Answer(card, "yes", ""); err != nil {
		t.Fatal(err)
	}
	failedReview(t, f, log, 0)
	if n := promptsWith(t, log, `Stage "review"`, "FAILED with exit code 1", "Which name?"); n != 1 {
		t.Fatalf("%d briefs with the answer", n)
	}
}

func askWaitOf(f *Factory, id string) (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return askWait(f.items[id])
}

// A restart while the Reviewer works and the check runs: both start again.
func TestARestartDuringTheReviewAndItsCheck(t *testing.T) {
	review := pitest.NewGate(t)
	f, dir, log, gate := reviewBeside(t, pitest.Rule{Reply: "VERDICT: ready", Until: review.File})
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the brief", func() bool { return briefs(t, log, "review") == 1 })
	f.Close()
	f = open(t, dir)
	waitFor(t, "the review again", func() bool { return briefs(t, log, "review") == 2 })
	waitFor(t, "the check again", func() bool { return atWorkOn(f, "T-1").Check == "runs" })
	openCheck(t, gate, "0")
	review.Open()
	cardAfterReview(t, f)
	if visits(f) != 1 {
		t.Fatalf("%d visits", visits(f))
	}
}

// A restart while a verdict waits for the check: the task goes on without
// help, on a pass and on a failure.
func TestARestartWhileTheVerdictWaits(t *testing.T) {
	for _, code := range []string{"0", "1"} {
		t.Run("exit "+code, func(t *testing.T) {
			f, dir, log, gate := reviewBeside(t, pitest.Rule{Reply: "VERDICT: ready"})
			f.Say("lead", "Make alpha", "")
			waitFor(t, "the held verdict", func() bool { return item(t, f, "T-1").Summary == verdictHeld })
			f.Close()
			f = open(t, dir)
			waitFor(t, "the held verdict again", func() bool {
				return briefs(t, log, "review") == 2 && item(t, f, "T-1").Summary == verdictHeld
			})
			openCheck(t, gate, code)
			d := cardAfterReview(t, f)
			if d.Check == nil || d.Check.OK != (code == "0") {
				t.Fatalf("the card's check %+v", d.Check)
			}
			want := 2
			if code == "1" {
				want = 3
			}
			if n := briefs(t, log, "review"); n != want || visits(f) != 1 {
				t.Fatalf("%d review briefs, want %d; %d visits", n, want, visits(f))
			}
		})
	}
}

// A task stopped or moved away while its verdict waits records none, and
// its next review runs with a check.
func TestAStopOrMoveWhileTheVerdictWaits(t *testing.T) {
	for _, how := range []string{"stop", "move"} {
		t.Run(how, func(t *testing.T) {
			f, _, log, gate := reviewBeside(t, pitest.Rule{Reply: "VERDICT: ready"})
			f.Say("lead", "Make alpha", "")
			waitFor(t, "the held verdict", func() bool { return item(t, f, "T-1").Summary == verdictHeld })
			// A move cuts the check once its command runs.
			waitFor(t, "the check's command", func() bool {
				f.mu.Lock()
				defer f.mu.Unlock()
				return f.checkStop["T-1"] != nil
			})
			if how == "stop" {
				if err := f.stopTask("T-1", "you", ""); err != nil {
					t.Fatal(err)
				}
				openCheck(t, gate, "0") // a stop leaves the check running
			} else {
				if _, err := f.MoveLaneByOwner("T-1", LaneStopped, HandMove{Seen: item(t, f, "T-1").Lane}); err != nil {
					t.Fatal(err)
				}
			}
			waitFor(t, "the run to let go", func() bool {
				f.mu.Lock()
				defer f.mu.Unlock()
				return !f.isActive("T-1") && f.checkJobs.Load() == 0
			})
			if it := item(t, f, "T-1"); it.Lane != LaneStopped || len(it.Run.Log) != 1 || pending(it) != nil {
				t.Fatalf("%s, stages %+v, card %v", it.Lane, it.Run.Log, pending(it))
			}
			if how == "move" {
				openCheck(t, gate, "0")
			}
			if _, err := f.MoveLaneByOwner("T-1", "review", HandMove{Seen: LaneStopped}); err != nil {
				t.Fatal(err)
			}
			cardAfterReview(t, f)
			if n := briefs(t, log, "review"); n != 2 {
				t.Fatalf("%d review briefs", n)
			}
		})
	}
}

// Without a check command the review's brief is as it was.
func TestAReviewWithoutACheckSaysSoAsBefore(t *testing.T) {
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "VERDICT: ready"},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	cardAfterReview(t, f)
	if n := promptsWith(t, log, `Stage "review"`, "This factory has no check command"); n != 1 {
		t.Fatalf("%d briefs", n)
	}
}

// A check still waiting for its folder when the task is moved away and back
// is the same check, and the page goes on saying it.
func TestAWaitingCheckIsStillSaidAfterAMoveAndBack(t *testing.T) {
	f, _, log, gate := reviewBeside(t, pitest.Rule{Reply: "VERDICT: ready", DelayMs: 600000})
	f.checkMu.Lock(true)
	held := true
	defer func() {
		if held {
			f.checkMu.Unlock()
		}
	}()
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the brief", func() bool { return briefs(t, log, "review") == 1 })
	move := func(to string) {
		t.Helper()
		if _, err := f.MoveLaneByOwner("T-1", to, HandMove{Seen: item(t, f, "T-1").Lane, Sure: true}); err != nil {
			t.Fatal(err)
		}
	}
	move(LaneStopped)
	waitFor(t, "the run to let go", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return !f.isActive("T-1")
	})
	move("review")
	waitFor(t, "the review again", func() bool { return briefs(t, log, "review") == 2 })
	if a := atWorkOn(f, "T-1"); a.Kind != "member" || a.Check != "waits" {
		t.Fatalf("at work %+v", a)
	}
	f.checkMu.Unlock()
	held = false
	openCheck(t, gate, "1")
	waitFor(t, "the third brief", func() bool { return promptsWith(t, log, `Stage "review"`, "FAILED with exit code 1") == 1 })
}

// A task taken off its review while the check still waits, by a move or by
// Stop, forgets that review: a failed result that comes later does not stop
// the next review from taking the base in and checking the new commit.
func TestATaskTakenOffItsReviewTakesTheBaseInNextTime(t *testing.T) {
	for _, how := range []string{"moved during the turn", "stopped during a question"} {
		t.Run(how, func(t *testing.T) {
			asks := how == "stopped during a question"
			asked := pitest.NewGate(t)
			turn := pitest.Rule{Reply: "VERDICT: ready", DelayMs: 600000}
			if asks {
				turn = pitest.Rule{Reply: "I asked.", Until: asked.File}
			}
			f, dir, log, gate := reviewBeside(t, turn)
			f.checkMu.Lock(true)
			held := true
			defer func() {
				if held {
					f.checkMu.Unlock()
				}
			}()
			f.Say("lead", "Make alpha", "")
			waitFor(t, "the brief", func() bool { return briefs(t, log, "review") == 1 })
			if asks {
				ask(t, f, "Which name?")
				asked.Open()
				waitFor(t, "the wait", func() bool { s, _ := askWaitOf(f, "T-1"); return s != "" })
				if err := f.stopTask("T-1", "you", ""); err != nil {
					t.Fatal(err)
				}
			} else if _, err := f.MoveLaneByOwner("T-1", LaneStopped, HandMove{Seen: item(t, f, "T-1").Lane, Sure: true}); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the run to let go", func() bool {
				f.mu.Lock()
				defer f.mu.Unlock()
				return !f.isActive("T-1")
			})
			openCheck(t, gate, "1")
			f.checkMu.Unlock()
			held = false
			waitFor(t, "the failed result", func() bool { c := item(t, f, "T-1").Check; return c != nil && !c.OK })
			openCheck(t, gate, "0")
			atClock(t, time.Now().Add(baseAge+time.Hour)) // the branch is far behind
			base := moveBase(t, dir, "other.txt", "other\n")
			var err error
			if asks {
				err = f.Continue("T-1")
			} else {
				_, err = f.MoveLaneByOwner("T-1", "review", HandMove{Seen: LaneStopped})
			}
			if err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the review again", func() bool { return briefs(t, log, "review") == 2 })
			if branch := item(t, f, "T-1").Branch; !worktree.Contains(dir, branch, base) {
				t.Fatalf("%s does not hold the base's %s", branch, base)
			}
			if n := promptsWith(t, log, `Stage "review"`, "FAILED with exit code"); n != 0 {
				t.Fatalf("%d briefs with the old result", n)
			}
		})
	}
}

// The review given again after a failed check brings what the dropped one was
// told, such as the owner's words.
func TestTheReviewAgainKeepsItsNotes(t *testing.T) {
	const words = "Keep the answer short."
	dir := project(t, buildReview, "builder:implement", "reviewer:review")
	build := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Until: build.File, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: "FAILED with exit code", Reply: "VERDICT: ready"},
		pitest.Rule{Match: notDone, Reply: "VERDICT: ready"},
	)
	f := open(t, dir)
	gate, command := codeCheck(t)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the build", func() bool { return briefs(t, log, "build") == 1 })
	f.mu.Lock()
	f.items["T-1"].Run.Notes = append(f.items["T-1"].Run.Notes, words)
	f.mu.Unlock()
	build.Open()
	waitFor(t, "the held verdict", func() bool { return item(t, f, "T-1").Summary == verdictHeld })
	openCheck(t, gate, "1")
	cardAfterReview(t, f)
	if n := promptsWith(t, log, `Stage "review"`, "FAILED with exit code", words); n != 1 {
		t.Fatalf("%d briefs with the failure and the words", n)
	}
}
