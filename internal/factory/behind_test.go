package factory

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// atClock sets the clock of the rules about old tasks, for one test.
func atClock(t *testing.T, at time.Time) {
	t.Helper()
	old := staleNow
	staleNow = func() time.Time { return at }
	t.Cleanup(func() { staleNow = old })
}

// branched is a held team with one task at its build stage, on a branch and
// in a folder of its own.
func branched(t *testing.T) (f *Factory, dir string, it *Item, work string) {
	t.Helper()
	f, dir = held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	id := newTask(f, "Change the readme")
	f.mu.Lock()
	defer f.mu.Unlock()
	it = f.items[id]
	it.Branch, it.Work = "rig-roll/"+id, taskWork(id)
	it.Run.Base, it.Run.Stage = "main", "build"
	it.Run.BaseCommit, _ = worktree.Head(dir, "main")
	if err := f.prepareWork(it); err != nil {
		t.Fatal(err)
	}
	return f, dir, it, f.workOf(it)
}

// emptyCommits puts n commits that change nothing on main, with one start
// of git.
func emptyCommits(t *testing.T, dir string, n int) {
	t.Helper()
	if n < 1 {
		return
	}
	var in strings.Builder
	for i := 1; i <= n; i++ {
		msg := fmt.Sprint(i)
		fmt.Fprintf(&in, "commit refs/heads/main\ncommitter t <t@t> %d +0000\ndata %d\n%s\n", time.Now().Unix(), len(msg), msg)
		if i == 1 {
			in.WriteString("from refs/heads/main^0\n")
		}
		in.WriteString("\n")
	}
	cmd := exec.Command("git", "fast-import", "--quiet")
	cmd.Dir = dir
	cmd.Env = append(worktree.Env(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	cmd.Stdin = strings.NewReader(in.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git fast-import: %v\n%s", err, out)
	}
}

func syncAt(f *Factory, it *Item, when string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.syncBase(it, when)
}

func lastSaid(it *Item) string {
	if len(it.Blocks) == 0 {
		return ""
	}
	return it.Blocks[len(it.Blocks)-1].Text
}

// S6: at the start of a stage a branch past the limits (50 commits, 3 days,
// or a file both changed) takes its base in; one within them is left alone.
//
// At the guard's 3 s line: twelve cases, each with a team and a branch of
// its own, some 18 starts of git each.
func TestS6ABranchFarBehindTakesItsBaseInAtAStageStart(t *testing.T) {
	for _, c := range []struct {
		name    string
		commits int
		later   time.Duration
		file    string // what the team changed and did not commit
		says    string // "" for no merge
	}{
		{"one commit today", 1, 0, "mine.txt", ""},
		{"49 commits today", 49, 0, "mine.txt", ""},
		{"50 commits", 50, 0, "mine.txt", "main is 50 commits ahead of the task's branch."},
		{"2 days", 1, 48 * time.Hour, "mine.txt", ""},
		{"4 days", 1, 96 * time.Hour, "mine.txt", "main moved on more than 3 days ago."},
		{"the same file", 1, 0, "list.txt", "main changed list.txt meanwhile, as this task does."},
	} {
		for _, when := range []string{"stage", "review"} {
			t.Run(c.name+", "+when, func(t *testing.T) {
				f, dir, it, work := branched(t)
				atClock(t, time.Now().Add(c.later))
				os.WriteFile(filepath.Join(work, "done.txt"), []byte("done\n"), 0o644)
				git(t, work, "add", "-A")
				git(t, work, "commit", "-q", "-m", "a part")
				os.WriteFile(filepath.Join(work, c.file), []byte("same\n"), 0o644)
				emptyCommits(t, dir, c.commits-1)
				base := moveBase(t, dir, "list.txt", "same\n")
				blocks := len(it.Blocks)
				if syncAt(f, it, when) {
					t.Fatal("a clean merge went back to the Builder")
				}
				if got := worktree.Contains(dir, it.Branch, base); got != (c.says != "") {
					t.Fatalf("the branch has the base: %v; %q", got, lastSaid(it))
				}
				loose, _ := worktree.Uncommitted(work)
				if c.says == "" {
					if len(loose) != 1 || len(it.Blocks) != blocks {
						t.Fatalf("not left alone: uncommitted %v, said %q", loose, lastSaid(it))
					}
					return
				}
				if !strings.HasPrefix(lastSaid(it), c.says) {
					t.Fatalf("the task says %q", lastSaid(it))
				}
				if b, _ := os.ReadFile(filepath.Join(work, c.file)); string(b) != "same\n" || len(loose) != 0 {
					t.Fatalf("uncommitted work lost: %q, left %v", b, loose)
				}
			})
		}
	}
}

// S6: a branch with nothing built on it moves up to its base with no merge
// commit, so a task that builds nothing still has nothing to merge.
func TestS6ABranchWithNoCommitsMovesUpToItsBase(t *testing.T) {
	f, dir, it, _ := branched(t)
	atClock(t, time.Now().Add(96*time.Hour))
	base := moveBase(t, dir, "list.txt", "new\n")
	if syncAt(f, it, "stage") || git(t, dir, "rev-parse", it.Branch) != git(t, dir, "rev-parse", base) {
		t.Fatalf("not at the base: %q", lastSaid(it))
	}
	if n, _, _ := worktree.Ahead(dir, it.Branch, "main"); n != 0 {
		t.Fatalf("%d commits of its own", n)
	}
}

// S6: work that cannot be committed is not merged over.
func TestS6NoMergeWhenTheWorkCannotBeSaved(t *testing.T) {
	f, dir, it, work := branched(t)
	atClock(t, time.Now().Add(96*time.Hour))
	os.WriteFile(filepath.Join(work, "mine.txt"), []byte("mine\n"), 0o644)
	base := moveBase(t, dir, "list.txt", "new\n")
	lock := filepath.Join(strings.TrimSpace(git(t, work, "rev-parse", "--absolute-git-dir")), "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if syncAt(f, it, "stage") || worktree.Contains(dir, it.Branch, base) {
		t.Fatal("merged over work that was not saved")
	}
	os.Remove(lock)
	if b, _ := os.ReadFile(filepath.Join(work, "mine.txt")); string(b) != "mine\n" {
		t.Fatalf("mine.txt: %q", b)
	}
}

// clashRun runs a task whose plan stage left README.md changed and not
// committed, while main changed the same line; fix is what the Builder does
// about it.
func clashRun(t *testing.T, fix pitest.Rule) (*Factory, string, pitest.Gate) {
	t.Helper()
	// The plan is held until the caller opens the gate, after what it does first.
	plan := pitest.NewGate(t)
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	fix.Match = "Before the stage build, rig-roll found that main changed files this task changes too"
	log := pitest.Use(t, fix,
		pitest.Rule{Match: `Stage "understand"`, Reply: "PLAN: change the readme.", Until: plan.File, Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "built.txt", Text: "built\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"},
		pitest.Rule{Match: "Write a short report", Reply: "Changed the readme."},
	)
	f := open(t, dir)
	f.PatchConfig(ConfigPatch{Route: ptr(false)})
	f.Say("lead", "Change the readme", "")
	waitFor(t, "the plan", func() bool { return f.BusyWith()["analyst-1"] == "T-1" })
	moveBase(t, dir, "README.md", "from the owner\n")
	return f, log, plan
}

// S6: a clash found at a stage start goes to the Builder once, with the work
// that was not committed in it, and the stage then starts from the hand-over
// it was due.
func TestS6AClashAtAStageStartGoesToTheBuilderOnce(t *testing.T) {
	f, log, plan := clashRun(t, pitest.Rule{Reply: "README.md: kept both lines.", Write: &pitest.Write{Path: "README.md", Text: both}})
	plan.Open()
	mergeCard(t, f, "T-1")
	c := item(t, f, "T-1")
	if n := count(t, log, fixBrief); n != 1 || c.Run.Fixes != 1 {
		t.Fatalf("%d fix briefs, %d fixes", n, c.Run.Fixes)
	}
	if line := lastClash(c); !strings.Contains(line, "Sending it back to Builder to resolve before the stage build") {
		t.Fatalf("clash line %q", line)
	}
	if count(t, log, "Handed to you by Analyst\\n\\nPLAN: change the readme.") != 1 || count(t, log, "Before this stage, main changed the same files as this task") != 1 {
		t.Fatal("the build stage did not start from the plan, with the clash named")
	}
	if got := git(t, f.Project, "show", c.Branch+":README.md"); got != strings.TrimSpace(both) && got != both {
		t.Fatalf("README.md on the branch: %q", got)
	}
}

// S6: what the owner said for the stage that was due, before the clash or
// while it was fixed, is in that stage's brief once.
func TestS6AClashKeepsTheOwnersWordsForTheStageThatWasDue(t *testing.T) {
	for _, when := range []string{"stage", "review"} {
		t.Run(when, func(t *testing.T) {
			f, dir, it, work := branched(t)
			if when == "review" {
				it.Run.Stage = "review"
			}
			due := it.Run.Stage
			os.WriteFile(filepath.Join(work, "README.md"), []byte("from the team\n"), 0o644)
			moveBase(t, dir, "README.md", "from the owner\n")
			it.Run.Notes = []string{"The owner said: use blue."}
			if !syncAt(f, it, when) {
				t.Fatalf("no clash: %q", lastSaid(it))
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			r := it.Run
			// Two turns of the fix, the second after a restart.
			for _, more := range []string{"The answer came late.", interrupted} {
				r.Notes = append(r.Notes, more)
				r.keepNotes()
				r.Notes = []string{"The owner said: use blue."}
			}
			r.Notes = []string{"The owner says:\nand round."}
			f.resumeStage(it, "The clash is fixed.")
			if got, want := strings.Join(r.Notes, "|"), "The owner said: use blue.|The answer came late.|The owner says:\nand round.|The clash is fixed."; got != want || r.Stage != due {
				t.Fatalf("%s starts with %q, want %q", r.Stage, got, want)
			}
		})
	}
}

// S6: a task moved by hand out of a clash fix keeps those words too.
func TestS6AMoveOutOfAClashFixKeepsTheOwnersWords(t *testing.T) {
	r := &Run{Conflict: &ConflictFix{When: "stage", Resume: "build"}, Notes: []string{"The owner said: use blue."}}
	r.keepNotes()
	r.Notes = nil
	r.dropConflict()
	if r.Conflict != nil || len(r.Notes) != 1 {
		t.Fatalf("notes %q", r.Notes)
	}
}

// S6: through the whole run, the words are in the fix and in the build.
func TestS6TheBuildAfterAClashReadsTheOwnersWords(t *testing.T) {
	f, log, plan := clashRun(t, pitest.Rule{Reply: "README.md: kept both lines.", Write: &pitest.Write{Path: "README.md", Text: both}})
	f.mu.Lock()
	f.items["T-1"].Run.Notes = append(f.items["T-1"].Run.Notes, "The owner said: use blue.")
	f.mu.Unlock()
	plan.Open()
	mergeCard(t, f, "T-1")
	if n := promptsWith(t, log, `Stage "build" of the blueprint`, "Handed to you by Analyst", "The owner said: use blue."); n != 1 {
		t.Fatalf("%d build briefs with the owner's words", n)
	}
}

// S6: a clash the Builder could not fix holds nothing up, and the same one
// is not tried again at the next stage.
func TestS6AClashThatWasGivenUpIsNotTriedAgainAtTheNextStage(t *testing.T) {
	f, log, plan := clashRun(t, pitest.Rule{Reply: "I could not."})
	plan.Open()
	waitFor(t, "the review", func() bool { return count(t, log, `Stage \"review\"`) == 1 })
	c := item(t, f, "T-1")
	if n := count(t, log, "Before the stage build, rig-roll found"); n != ConflictRounds+1 || c.Run.GaveUp == "" {
		t.Fatalf("%d fix briefs, gave up on %q", n, c.Run.GaveUp)
	}
	// Run.Fixes may be 2 by now: the merge card, right after the review,
	// tries once more.
	if n := count(t, log, "Before the review, rig-roll found"); n != 0 {
		t.Fatalf("%d fix briefs before the review", n)
	}
	if count(t, log, "Handed to you by Analyst\\n\\nPLAN: change the readme.") != 1 {
		t.Fatal("the build stage did not start from the plan")
	}
}
