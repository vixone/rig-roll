package factory

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The check worktree is one folder for the whole team. Two checks at once
// (tasks side by side) must not check out over each other while one runs:
// each check sees only its own commit from start to end.
func TestTwoChecksAtOnceEachSeeTheirOwnCommit(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f := open(t, dir)
	var commits []string
	for _, v := range []string{"A", "B"} {
		os.WriteFile(filepath.Join(dir, "v.txt"), []byte(v+"\n"), 0o644)
		git(t, dir, "add", "v.txt")
		git(t, dir, "commit", "-q", "-m", v)
		commits = append(commits, git(t, dir, "rev-parse", "HEAD"))
	}
	var wg sync.WaitGroup
	outs := make([]string, 2)
	for i, c := range commits {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := f.runCheck("T-"+string(rune('1'+i)), "cat v.txt; sleep 0.5; cat v.txt", c, false)
			outs[i] = strings.Join(strings.Fields(r.Output), "")
		}()
	}
	wg.Wait()
	if outs[0] != "AA" || outs[1] != "BB" {
		t.Fatalf("the checks saw %q and %q, want AA and BB", outs[0], outs[1])
	}
}

// A merge's check goes before a review's when both wait for the check
// worktree: a merge frees the tasks waiting behind it (T-126).
func TestAMergeCheckGoesBeforeAReviewCheck(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f := open(t, dir)
	head := git(t, dir, "rev-parse", "HEAD")
	order := filepath.Join(t.TempDir(), "order")
	f.checkMu.Lock(true) // another check runs
	var wg sync.WaitGroup
	run := func(conv, word string, merge bool) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.runCheck(conv, "echo "+word+" >> '"+order+"'", head, merge)
		}()
	}
	run("T-1", "review", false)
	waitFor(t, "the review check waiting", func() bool { return f.checkMu.queued() == 1 })
	run("T-2", "merge", true)
	waitFor(t, "the merge check waiting", func() bool { return f.checkMu.queued() == 2 })
	f.checkMu.Unlock()
	wg.Wait()
	got, _ := os.ReadFile(order)
	if s := strings.Fields(string(got)); len(s) != 2 || s[0] != "merge" || s[1] != "review" {
		t.Fatalf("the checks ran in the order %q, want merge then review", got)
	}
}
