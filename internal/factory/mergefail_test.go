package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// mergeCardUp opens a factory whose T-1 waits on its first merge card.
func mergeCardUp(t *testing.T) (dir, log string, f *Factory) {
	t.Helper()
	dir = project(t, linear, "analyst:spec", "builder:implement")
	log = pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Changed README.", Write: &pitest.Write{Path: "README.md", Text: "from the team\n"}},
	)
	f = open(t, dir)
	f.Say("lead", "Change the readme", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	return dir, log, f
}

func failedUp(t *testing.T, f *Factory) *Decision {
	t.Helper()
	waitFor(t, "failed card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Failed })
	return pending(item(t, f, "T-1"))
}

// A merge git refuses (here a lock left in the checkout) keeps the task in
// Merging with its branch and a card with git's words; Yes tries again and
// merges once git works.
func TestAMergeGitRefusesStaysInMerging(t *testing.T) {
	dir, _, f := mergeCardUp(t)
	head := git(t, dir, "rev-parse", "HEAD")
	lock := filepath.Join(dir, ".git", "index.lock")
	os.WriteFile(lock, nil, 0o644)
	f.Answer(pending(item(t, f, "T-1")).ID, "yes", "")
	d := failedUp(t, f)
	c := item(t, f, "T-1")
	if c.State == "done" || c.Ended != "" || c.Lane != LaneMerging || c.Run.Step != "merge" {
		t.Fatalf("state %q ended %q lane %q step %q", c.State, c.Ended, c.Lane, c.Run.Step)
	}
	// Git's own words: newer gits name the lock; git 2.39 says "Unable to
	// write index" and git 2.47 (the Linux test image) "could not write index".
	said := strings.ToLower(d.Evidence[0])
	words := strings.Contains(said, "index.lock") || strings.Contains(said, "write index")
	if d.Kind != "merge" || d.To != "" || !words {
		t.Fatalf("card %+v", d)
	}
	if !strings.Contains(strings.Join(d.Evidence, " "), "Yes tries the merge again") || !strings.Contains(strings.Join(d.Evidence, " "), "Other sends it back to Builder") {
		t.Fatalf("the card does not name the choices: %v", d.Evidence)
	}
	if git(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal("the checkout moved")
	}
	if git(t, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+c.Branch) == "" {
		t.Fatal("the branch is gone")
	}
	if w := f.Summary().Waiting; len(w) != 1 || w[0].Kind != "Merge failed" {
		t.Fatalf("waiting %+v", w)
	}
	os.Remove(lock)
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
	if c := item(t, f, "T-1"); c.Ended != EndMerged || c.Lane != LaneDone {
		t.Fatalf("ended %q lane %q: %s", c.Ended, c.Lane, c.Summary)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(got) != "from the team\n" {
		t.Fatalf("README.md = %q", got)
	}
}

// A checkout with core.bare = true is caught before the merge: the card
// says so in plain words and git is not asked to merge.
func TestABareCheckoutIsCaughtBeforeTheMerge(t *testing.T) {
	dir, _, f := mergeCardUp(t)
	head := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "config", "core.bare", "true")
	f.Answer(pending(item(t, f, "T-1")).ID, "yes", "")
	d := failedUp(t, f)
	const want = "The project folder's git setting core.bare is true, so git cannot merge. Set it back with: git config core.bare false"
	if d.Evidence[0] != want {
		t.Fatalf("card says %q", d.Evidence[0])
	}
	if c := item(t, f, "T-1"); !strings.Contains(c.Blocks[len(c.Blocks)-1].Text, want) || c.Lane != LaneMerging {
		t.Fatalf("lane %q block %q", c.Lane, c.Blocks[len(c.Blocks)-1].Text)
	}
	git(t, dir, "config", "core.bare", "false")
	if git(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal("a merge was made")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "ORIG_HEAD")); err == nil {
		t.Fatal("git tried a merge (ORIG_HEAD is there)")
	}
	f.Answer(d.ID, "yes", "")
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
	if c := item(t, f, "T-1"); c.Ended != EndMerged {
		t.Fatalf("ended %q", c.Ended)
	}
}

// No on the failed card ends the task unmerged; Other sends it back to the
// Builder with the words given.
func TestAFailedMergeCardNoAndOther(t *testing.T) {
	t.Run("no", func(t *testing.T) {
		dir, _, f := mergeCardUp(t)
		git(t, dir, "config", "core.bare", "true")
		f.Answer(pending(item(t, f, "T-1")).ID, "yes", "")
		d := failedUp(t, f)
		git(t, dir, "config", "core.bare", "false")
		f.Answer(d.ID, "no", "")
		waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
		if c := item(t, f, "T-1"); c.Ended != EndNotMerged || c.Summary != notMerged {
			t.Fatalf("ended %q summary %q", c.Ended, c.Summary)
		}
	})
	t.Run("other", func(t *testing.T) {
		dir, log, f := mergeCardUp(t)
		git(t, dir, "config", "core.bare", "true")
		f.Answer(pending(item(t, f, "T-1")).ID, "yes", "")
		d := failedUp(t, f)
		git(t, dir, "config", "core.bare", "false")
		f.Answer(d.ID, "other", "Check the readme once more.")
		waitFor(t, "back to the Builder with the words", func() bool { return count(t, log, "Check the readme once more.") > 0 })
		if v := item(t, f, "T-1").Run.Visits["build"]; v != 2 {
			t.Fatalf("build ran %d times", v)
		}
		waitFor(t, "a new merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" && !d.Failed })
	})
}

// In auto mode the failed card waits on the Lead: auto mode does not
// answer it, the Lead gets a turn about it and answers with card_answer.
func TestAFailedMergeCardGoesToTheLeadInAutoMode(t *testing.T) {
	dir, log, f := mergeCardUp(t)
	if err := f.PatchConfig(ConfigPatch{Auto: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, ".git", "index.lock")
	os.WriteFile(lock, nil, 0o644)
	f.Answer(pending(item(t, f, "T-1")).ID, "yes", "")
	d := failedUp(t, f)
	if d.To != "lead" || d.Answer != "" || d.Auto {
		t.Fatalf("card %+v", d)
	}
	if w := f.Summary().Waiting; len(w) != 0 {
		t.Fatalf("the owner's list shows the Lead's card: %+v", w)
	}
	waitFor(t, "the Lead's turn", func() bool {
		p, _ := leadPrompts(t, log)
		return countIn(p, "Card "+d.ID+" waits on you") == 1 && countIn(p, "Git refused the merge, so nothing was merged") == 1
	})
	if c := item(t, f, "T-1"); c.Lane != LaneMerging {
		t.Fatalf("lane %q", c.Lane)
	}
	os.Remove(lock)
	if _, err := f.CardAnswer("lead", d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
	if c := item(t, f, "T-1"); c.Ended != EndMerged {
		t.Fatalf("ended %q", c.Ended)
	}
}

// The mocks folder's git init cannot write to the project's .git/config,
// even with GIT_DIR pointing at a worktree's git folder: that is what
// sets core.bare = true in the shared config.
func TestTheMocksRepositoryLeavesTheProjectConfigAlone(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	wt := filepath.Join(t.TempDir(), "wt")
	git(t, dir, "worktree", "add", "-q", "-b", "side", wt)
	gitdir := git(t, wt, "rev-parse", "--absolute-git-dir")
	before, _ := os.ReadFile(filepath.Join(dir, ".git", "config"))
	f := open(t, dir)
	t.Setenv("GIT_DIR", gitdir)
	mocks, err := f.prepareMocks()
	os.Unsetenv("GIT_DIR")
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if string(after) != string(before) {
		t.Fatalf("the project's .git/config changed:\n%s", after)
	}
	if b, _ := os.ReadFile(filepath.Join(mocks, ".git", "config")); !strings.Contains(string(b), "bare = false") {
		t.Fatalf("the mocks repository: %s", b)
	}
	// A mocks folder inside a .git folder is refused.
	g := &Factory{dir: filepath.Join(dir, ".git", "rig-roll")}
	if _, err := g.prepareMocks(); err == nil {
		t.Fatal("prepareMocks made a repository inside .git")
	}
	if _, err := worktree.Head(dir, "HEAD"); err != nil {
		t.Fatal(err)
	}
}
