package factory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

// waitingMerges makes a team whose first task (T-1) holds the merge line
// with its card while the tasks named in files (T-2, T-3, ...) are built
// and wait behind it at the merge step. files maps each task's word to the
// file and text its Builder writes. Nothing is checked until then: the
// caller sets the check and answers T-1's card. The rules in first go before
// the others, for a turn the test holds.
func waitingMerges(t *testing.T, words []string, files map[string][2]string, first ...pitest.Rule) (*Factory, string) {
	t.Helper()
	// One Builder: the tasks reach the merge, and the line, in their order.
	dir := project(t, buildOnly, "builder:implement")
	git(t, dir, "checkout", "-q", "-b", "work") // auto mode never merges into main
	rules := append(first, pitest.Rule{Match: "Make blocker", Reply: "Built it.", Write: &pitest.Write{Path: "blocker.txt", Text: "b\n"}})
	for _, w := range words {
		f := files[w]
		rules = append(rules, pitest.Rule{Match: "Make " + w, Reply: "Built it.", Write: &pitest.Write{Path: f[0], Text: f[1]}})
	}
	pitest.Use(t, rules...)
	f := open(t, dir)
	f.Say("lead", "Make blocker", "")
	waitFor(t, "T-1's merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	for _, w := range words {
		f.Say("lead", "Make "+w, "")
	}
	waitFor(t, "every task waiting behind T-1", func() bool {
		for i := range words {
			it := item(t, f, tid(i+2))
			if it.Run == nil || it.Run.Step != "merge" || it.Summary != "Waiting for the merge of T-1 first." {
				return false
			}
		}
		return true
	})
	return f, dir
}

func tid(n int) string { return "T-" + string(rune('0'+n)) }

// countingCheck is a check that counts its runs in a file, fails while
// red.txt is in the checked files, and waits while hang exists.
func countingCheck(t *testing.T) (command, count, hang string) {
	marks := t.TempDir()
	count, hang = filepath.Join(marks, "count"), filepath.Join(marks, "hang")
	command = "echo run >> '" + count + "'; while [ -f '" + hang + "' ]; do sleep 0.1; done; test ! -f red.txt"
	return
}

func runs(count string) int {
	b, _ := os.ReadFile(count)
	return strings.Count(string(b), "run")
}

func fourFiles() map[string][2]string {
	return map[string][2]string{
		"alpha": {"alpha.txt", "a\n"}, "beta": {"beta.txt", "b\n"},
		"gamma": {"gamma.txt", "g\n"}, "delta": {"delta.txt", "d\n"},
	}
}

var four = []string{"alpha", "beta", "gamma", "delta"}

// startChecks sets the check, turns auto mode on when asked, and answers
// T-1's card, so T-2's turn to merge comes with the others behind it.
func startChecks(t *testing.T, f *Factory, command string, auto bool) {
	t.Helper()
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	if auto {
		setAuto(t, f, true)
	}
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
}

func merged(t *testing.T, f *Factory, ids ...string) func() bool {
	return func() bool {
		for _, id := range ids {
			if it := item(t, f, id); it.Ended != EndMerged || it.Result == nil {
				return false
			}
		}
		return true
	}
}

// sharedGroup is the tasks of the shared check on id's last merge card, in
// the order they merge; it fails unless they are the tasks in want, in any
// order, and each of them has a card with that check that names the others.
func sharedGroup(t *testing.T, f *Factory, want ...string) []string {
	t.Helper()
	d := lastKind(item(t, f, want[0]), "merge")
	if d == nil || d.Check == nil {
		t.Fatalf("%s has no merge card with a check", want[0])
	}
	group := d.Check.Together
	if len(group) != len(want) {
		t.Fatalf("the shared check holds %v, want %v", group, want)
	}
	for _, id := range want {
		if !slices.Contains(group, id) {
			t.Fatalf("the shared check holds %v, want %v", group, want)
		}
		it := item(t, f, id)
		d := lastKind(it, "merge")
		if d == nil || d.Check == nil || !d.Check.OK || !slices.Equal(d.Check.Together, group) {
			t.Fatalf("%s's merge card has check %+v, want the shared check of %v", id, d.Check, group)
		}
		words := "Checked together with " + strings.Join(others(group, id), ", ") + "."
		found := false
		for _, e := range d.Evidence {
			if strings.HasPrefix(e, words) {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s's card does not say %q: %v", id, words, d.Evidence)
		}
	}
	return group
}

// Four tasks ready to merge cost one check: it runs once on the base with
// all four merged in, every card carries it, and auto mode merges them in
// the line's order.
func TestFourWaitingMergesShareOneCheck(t *testing.T) {
	f, dir := waitingMerges(t, four, fourFiles())
	command, count, _ := countingCheck(t)
	startChecks(t, f, command, true)
	group := []string{"T-2", "T-3", "T-4", "T-5"}
	waitFor(t, "the four merged", merged(t, f, group...))
	if n := runs(count); n != 1 {
		t.Fatalf("the check ran %d times, want once", n)
	}
	group = sharedGroup(t, f, group...)
	// They merged in the line's order, which is the candidate's.
	log := git(t, dir, "log", "--first-parent", "--format=%s", "-4")
	for i, line := range strings.Split(log, "\n") {
		if want := group[3-i]; !strings.Contains(line, want+"-") {
			t.Fatalf("merge %d is %q, want %s's (log:\n%s)", 4-i, line, want, log)
		}
	}
	// Each task's folder keeps the shared check's output.
	b, _ := os.ReadFile(filepath.Join(f.convDir("T-4"), "check.txt"))
	if !strings.Contains(string(b), "# checked together: "+strings.Join(group, ", ")) {
		t.Fatalf("T-4's check.txt:\n%s", b)
	}
}

// A branch that conflicts in the candidate is left out: the other three
// merge after one check, and it then goes back to its Builder with the
// clash, as syncBase does.
func TestAClashingBranchLeavesTheSharedCheck(t *testing.T) {
	files := fourFiles()
	files["gamma"] = [2]string{"same.txt", "gamma\n"}
	files["delta"] = [2]string{"same.txt", "delta\n"}
	// The Builder's turn on the clash is held: the task stays with it, and
	// nothing is checked again, while the test looks. A fast machine had it
	// resolved and checked a second time by then.
	clash := pitest.NewGate(t)
	f, _ := waitingMerges(t, four, files, pitest.Rule{Match: clashBrief, Reply: "Kept both.", Until: clash.File})
	command, count, _ := countingCheck(t)
	startChecks(t, f, command, true)
	// gamma (T-4) and delta (T-5) clash: the later of them in the line is
	// left out.
	var first, out string
	waitFor(t, "one of T-4 and T-5 merged", func() bool {
		for _, p := range [][2]string{{"T-4", "T-5"}, {"T-5", "T-4"}} {
			if item(t, f, p[0]).Ended == EndMerged {
				first, out = p[0], p[1]
				return true
			}
		}
		return false
	})
	waitFor(t, "three merged", merged(t, f, "T-2", "T-3", first))
	waitFor(t, out+" back with its Builder", func() bool { return hasBlock(item(t, f, out), "Clash with work merged meanwhile") })
	if n := runs(count); n != 1 {
		t.Fatalf("the check ran %d times, want once", n)
	}
	if !hasBlock(item(t, f, out), "left out of it") {
		t.Fatalf("%s does not say it was left out of the shared check", out)
	}
	if it := item(t, f, out); it.Run.Conflict == nil || lastKind(it, "merge") != nil {
		t.Fatalf("%s: conflict %+v, card %+v", out, it.Run.Conflict, lastKind(it, "merge"))
	}
	sharedGroup(t, f, "T-2", "T-3", first)
}

// A red shared check falls back to one task at a time: the three green
// tasks merge, and the red one gets its failed check on its card and is
// sent back.
func TestARedSharedCheckGoesOneAtATime(t *testing.T) {
	files := fourFiles()
	files["delta"] = [2]string{"red.txt", "red\n"}
	// The Builder's turn on the owner's words is held, so the task is seen
	// with the team. A fast machine had it back at its merge card within
	// one look of waitFor.
	back := pitest.NewGate(t)
	f, _ := waitingMerges(t, four, files, pitest.Rule{Match: "Remove red.txt.", Reply: "Removed it.", Until: back.File})
	command, count, _ := countingCheck(t)
	startChecks(t, f, command, true)
	waitFor(t, "three merged", merged(t, f, "T-2", "T-3", "T-4"))
	waitFor(t, "T-5's card with its failed check", func() bool {
		d := pending(item(t, f, "T-5"))
		return d != nil && d.Kind == "merge" && d.Check != nil && !d.Check.OK
	})
	if n := runs(count); n != 9 {
		t.Fatalf("the check ran %d times, want 9 (one shared, then one each, the failed one also without the newer base, a failed one twice)", n)
	}
	if d := pending(item(t, f, "T-5")); len(d.Check.Together) != 0 {
		t.Fatalf("T-5's failed check is the shared one: %+v", d.Check)
	}
	if !hasBlock(item(t, f, "T-2"), "The shared check of ") || !hasBlock(item(t, f, "T-2"), "failed (exit 1). Each is checked on its own now") {
		t.Fatal("T-2 does not say the shared check failed")
	}
	if err := f.Answer(pending(item(t, f, "T-5")).ID, "other", "Remove red.txt."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "T-5 back with the team", func() bool { it := item(t, f, "T-5"); return it.Run.Step != "merge" && it.State != "done" })
}

// A single waiting task is checked as before: its own check, no shared
// words.
func TestASingleWaitingMergeIsCheckedAlone(t *testing.T) {
	f, _ := waitingMerges(t, []string{"alpha"}, fourFiles())
	command, count, _ := countingCheck(t)
	startChecks(t, f, command, true)
	waitFor(t, "T-2 merged", merged(t, f, "T-2"))
	if n := runs(count); n != 1 {
		t.Fatalf("the check ran %d times, want once", n)
	}
	d := lastKind(item(t, f, "T-2"), "merge")
	if d.Check == nil || len(d.Check.Together) != 0 || len(item(t, f, "T-2").Run.Together) != 0 {
		t.Fatalf("T-2's check %+v", d.Check)
	}
	for _, e := range d.Evidence {
		if strings.Contains(e, "Checked together") {
			t.Fatalf("evidence %v", d.Evidence)
		}
	}
}

// With auto mode off the owner gets one card per task, each naming the
// shared check; answered in any order, they merge in the line's order.
func TestTheOwnerGetsACardPerTaskOfASharedCheck(t *testing.T) {
	f, _ := waitingMerges(t, four, fourFiles())
	command, count, _ := countingCheck(t)
	startChecks(t, f, command, false)
	group := []string{"T-2", "T-3", "T-4", "T-5"}
	waitFor(t, "four merge cards", func() bool {
		for _, id := range group {
			if d := pending(item(t, f, id)); d == nil || d.Kind != "merge" {
				return false
			}
		}
		return true
	})
	group = sharedGroup(t, f, group...)
	// The last first: it waits for the ones before it.
	last := group[3]
	f.Answer(pending(item(t, f, last)).ID, "yes", "")
	waitFor(t, last+" waits for the others", func() bool {
		return item(t, f, last).Summary == "Checked together with "+strings.Join(group[:3], ", ")+"."
	})
	time.Sleep(200 * time.Millisecond)
	if it := item(t, f, last); it.State == "done" {
		t.Fatalf("%s merged before %s", last, group[0])
	}
	mergeAll(t, f, group...)
	if n := runs(count); n != 1 {
		t.Fatalf("the check ran %d times, want once", n)
	}
	for _, id := range group {
		if it := item(t, f, id); it.Ended != EndMerged {
			t.Fatalf("%s ended %q: %s", id, it.Ended, it.Summary)
		}
	}
}

// A restart in the middle of the shared check keeps no task without a
// result: nothing was saved, the check runs again, and every card has it.
func TestARestartInTheSharedCheckRunsItAgain(t *testing.T) {
	f, dir := waitingMerges(t, four, fourFiles())
	command, count, hang := countingCheck(t)
	os.WriteFile(hang, nil, 0o644)
	startChecks(t, f, command, true)
	waitFor(t, "the shared check running", func() bool {
		return runs(count) == 1 && strings.HasPrefix(item(t, f, "T-4").Summary, "Checked together with ")
	})
	f.Close()
	for _, id := range []string{"T-2", "T-3", "T-4", "T-5"} {
		var it Item
		if _, err := store.ReadJSON(filepath.Join(dir, ".rig-roll", "items", id+".json"), &it); err != nil {
			t.Fatal(err)
		}
		if it.Check != nil || lastKind(&it, "merge") != nil {
			t.Fatalf("%s saved a result or card from the cut check: %+v", id, it.Check)
		}
	}
	os.Remove(hang)
	f = open(t, dir)
	group := []string{"T-2", "T-3", "T-4", "T-5"}
	waitFor(t, "the four merged", merged(t, f, group...))
	if n := runs(count); n != 2 {
		t.Fatalf("the check ran %d times, want twice (cut, then again)", n)
	}
	sharedGroup(t, f, group...)
}

// After a restart the engine takes the first task waiting to merge at
// once; the others in line still join its shared check.
func TestWaitingMergesAfterARestartShareOneCheck(t *testing.T) {
	f, dir := waitingMerges(t, four[:3], fourFiles())
	command, count, _ := countingCheck(t)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	setAuto(t, f, true)
	f.Close()
	// T-1 ended while rig-roll was down: nothing holds the line now.
	path := filepath.Join(dir, ".rig-roll", "items", "T-1.json")
	var m map[string]any
	if _, err := store.ReadJSON(path, &m); err != nil {
		t.Fatal(err)
	}
	m["state"], m["ended"] = "done", EndNotMerged
	m["run"].(map[string]any)["step"] = "done"
	for _, d := range m["decisions"].([]any) {
		d.(map[string]any)["answer"], d.(map[string]any)["used"] = "no", true
	}
	if err := store.WriteJSON(path, m); err != nil {
		t.Fatal(err)
	}
	f = open(t, dir)
	waitFor(t, "the three merged", merged(t, f, "T-2", "T-3", "T-4"))
	if n := runs(count); n != 1 {
		t.Fatalf("the check ran %d times, want once", n)
	}
	sharedGroup(t, f, "T-2", "T-3", "T-4")
}
