package factory

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// needsTrial skips a test on a git that cannot make a trial merge.
func needsTrial(t *testing.T) {
	t.Helper()
	var major, minor int
	out, _ := exec.Command("git", "version").Output()
	fmt.Sscanf(string(out), "git version %d.%d", &major, &minor)
	if major < 2 || major == 2 && minor < 38 {
		t.Skip("git merge-tree --write-tree needs git 2.38")
	}
}

// commitIn commits a file in a folder, as its Builder or the owner would.
func commitIn(t *testing.T, dir, file, text, msg string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", file)
	git(t, dir, "commit", "-q", "-m", msg)
}

// gitLogged puts a git on PATH that notes each start in a file, after the
// shell lines in first. count gives the starts of one command.
func gitLogged(t *testing.T, first string) (count func(command string) int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in git is a shell script")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	script := "#!/bin/sh\necho \" $* \" >> '" + log + "'\n" + first + "\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func(command string) int {
		b, _ := os.ReadFile(log)
		return strings.Count(string(b), " "+command+" ")
	}
}

// Two tasks change the same files as a clashed one. The one that changed
// other lines takes hub in, is checked and merges while the clash is still
// being fixed; the one that changed the same lines waits, and its words name
// only the file that would clash.
func TestOnlyATaskThatWouldClashWaits(t *testing.T) {
	needsTrial(t)
	text := func(first, last string) string { return first + "\n2\n3\n4\n5\n6\n7\n8\n" + last + "\n" }
	dir := project(t, buildOnly, "builder:implement")
	git(t, dir, "checkout", "-q", "-b", "work")
	commitIn(t, dir, "a.txt", text("1", "9"), "a")
	commitIn(t, dir, "b.txt", text("1", "9"), "b")
	fix := pitest.NewGate(t)
	pitest.Use(t,
		pitest.Rule{Match: fixBrief, Reply: "a.txt: kept both.", Until: fix.File, Write: &pitest.Write{Path: "a.txt", Text: text("owner alpha", "9")}},
		pitest.Rule{Match: "Make blocker", Reply: "Built it.", Write: &pitest.Write{Path: "blocker.txt", Text: "b\n"}},
		pitest.Rule{Match: "Make alpha", Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: text("alpha", "9")}},
		pitest.Rule{Match: "Make beta", Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: text("1", "beta")}},
		pitest.Rule{Match: "Make gamma", Reply: "Built it.", Write: &pitest.Write{Path: "a.txt", Text: text("gamma", "9")}},
	)
	f := open(t, dir)
	f.Say("lead", "Make blocker", "")
	waitFor(t, "T-1's merge card", func() bool { return pending(item(t, f, "T-1")) != nil })
	for _, w := range []string{"alpha", "beta", "gamma"} {
		f.Say("lead", "Make "+w, "")
	}
	waitFor(t, "all at the merge", func() bool {
		for _, id := range []string{"T-2", "T-3", "T-4"} {
			if it := item(t, f, id); it.Run == nil || it.Run.Step != "merge" {
				return false
			}
		}
		return true
	})
	// b.txt is shared by T-2 and T-4 too, and merges cleanly.
	work := func(id string) string { return filepath.Join(dir, ".rig-roll", "tasks", id) }
	commitIn(t, work("T-2"), "b.txt", text("alpha", "9"), "b")
	commitIn(t, work("T-4"), "b.txt", text("1", "gamma"), "b")
	commitIn(t, dir, "a.txt", text("owner", "9"), "owner")
	// The check notes the a.txt it ran on, outside the project.
	seen := filepath.Join(t.TempDir(), "seen")
	command := "cat a.txt >> '" + seen + "'"
	f.PatchConfig(ConfigPatch{Check: &command})
	clashedAgo(f, "T-2", time.Minute) // before the others were ready
	yes(t, f, "T-1")
	words := "T-2 merges first: it clashed, and merging both would clash in a.txt."
	waitFor(t, "T-4 waiting for T-2", func() bool { return item(t, f, "T-4").Summary == words })
	waitFor(t, "T-3's merge card", func() bool { return pending(item(t, f, "T-3")) != nil })
	git(t, dir, "merge-base", "--is-ancestor", "work", item(t, f, "T-3").Branch) // hub is in
	if got := aheadOf(f, "T-3"); got != "" {
		t.Fatalf("T-3 waits for %q", got)
	}
	if d := pending(item(t, f, "T-3")); d.Check == nil || !d.Check.OK {
		t.Fatalf("T-3's card has no passed check: %+v", d.Check)
	}
	if ran, _ := os.ReadFile(seen); !strings.Contains(string(ran), text("owner", "beta")) {
		t.Fatalf("no check ran with hub brought in: %q", ran)
	}
	yes(t, f, "T-3")
	mergedOne(t, f, "T-3")
	if it := item(t, f, "T-2"); it.Ended != "" || it.Run.Conflict == nil {
		t.Fatalf("T-2's clash is no longer open: %q", it.Ended)
	}
	if it := item(t, f, "T-4"); it.Summary != words || pending(it) != nil {
		t.Fatalf("T-4: %q", it.Summary)
	}
}

// The trial is made again after a new commit on either branch or on hub, and
// a look at the line or the Board without one starts no git command for it.
func TestTheTrialIsMadeAgainAfterANewCommit(t *testing.T) {
	needsTrial(t)
	f, dir := heldLine(t, "blocker.txt", "same.txt", "same.txt") // T-2 T-3
	count := gitLogged(t, "")
	trials := func() [3]int { return [3]int{count("merge-base"), count("commit-tree"), count("merge-tree")} }
	clashedAgo(f, "T-3", time.Minute)
	look := func(step, want string, made int) {
		t.Helper()
		if got := aheadOf(f, "T-2"); got != want {
			t.Fatalf("%s: T-2 waits for %q, want %q", step, got, want)
		}
		if got := count("merge-tree"); got != made {
			t.Fatalf("%s: %d trials, want %d", step, got, made)
		}
		before := trials()
		for range 3 {
			f.Board()
			f.Items()
			aheadOf(f, "T-2")
		}
		if got := trials(); got != before {
			t.Fatalf("%s: a second look started git: %v, then %v", step, before, got)
		}
	}
	work := func(id string) string { return filepath.Join(dir, ".rig-roll", "tasks", id) }
	look("at first", "T-3", 1)
	commitIn(t, work("T-3"), "same.txt", "alpha\n", dir) // now as T-2 has it
	look("after a commit on the clashed task", "", 2)
	commitIn(t, work("T-2"), "same.txt", "delta\n", dir)
	look("after a commit on the waiting task", "T-3", 3)
	commitIn(t, dir, "new.txt", "n\n", dir)
	look("after a commit on hub", "T-3", 4)
}

// Where git cannot make the trial, a task waits when both change a file, as
// before, and says so.
func TestWithoutATrialMergeSharedFilesMakeATaskWait(t *testing.T) {
	f, dir := heldLine(t, "blocker.txt", "same.txt", "same.txt")
	count := gitLogged(t, `case " $* " in *" merge-tree "*) exit 129 ;; esac`)
	// The same text on both: a trial would let T-2 go. The message makes the
	// commit one no other test has a kept answer for.
	commitIn(t, filepath.Join(dir, ".rig-roll", "tasks", "T-3"), "same.txt", "alpha\n", dir)
	clashedAgo(f, "T-3", time.Minute)
	f.wakeEngine()
	want := "T-3 merges first: it clashed and both change same.txt."
	waitFor(t, "T-2 held", func() bool { return item(t, f, "T-2").Summary == want })
	for _, c := range f.Board().Tasks {
		if c.ID == "T-2" && (c.Held == nil || *c.Held != (Held{ID: "T-3", Place: "Merging and check", Clash: true, Files: "same.txt", Shared: true})) {
			t.Fatalf("held: %+v", c.Held)
		}
	}
	made := count("merge-tree")
	f.Board()
	aheadOf(f, "T-2")
	if got := count("merge-tree"); made == 0 || got != made {
		t.Fatalf("an old git is asked again: %d, then %d", made, got)
	}
}
