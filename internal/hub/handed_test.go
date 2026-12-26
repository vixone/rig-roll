package hub

// A task handed to a linked team (T-266, design 8.3).

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// crewRules let the crew (Lead and workers) write a file and report, after
// delay milliseconds in its one stage.
func crewRules(delay int) []pitest.Rule {
	return []pitest.Rule{
		{Match: `Stage "work"`, Reply: "Built it.", DelayMs: delay, Write: &pitest.Write{Path: "parser.txt", Text: "parser\n"}},
		{Match: `Stage "build"`, Reply: "Built it."},
		{Match: "Write a short report", Reply: "Report: the parser is in parser.txt."},
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "--", name)
	gitIn(t, dir, "commit", "-q", "-m", "add "+name)
}

// crewHub is a hub with team A, the team B (Lead and workers) on a clone of
// A's repository that is one commit behind, and a link of the kind "hand".
func crewHub(t *testing.T, ask bool, rules []pitest.Rule) (*Hub, *factory.Factory, *factory.Factory) {
	t.Helper()
	pitest.Use(t, rules...)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	opt := crewOptions(t.TempDir())
	h, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	h.Start()
	project := defined(t, true)
	clone := filepath.Join(t.TempDir(), "crew")
	gitIn(t, project, "clone", "-q", project, clone)
	commitFile(t, project, "newer.txt", "newer than the clone\n")
	if _, err := h.Create(CreateRequest{Name: "A", Project: project}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(CreateRequest{Name: "B", Project: clone, Template: "workers"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddLinkWhen("a", "b", "Build what you are given.", ask, "", "hand"); err != nil {
		t.Fatal(err)
	}
	return h, h.Factory("a"), h.Factory("b")
}

func crewOptions(home string) Options {
	return Options{Home: home, Order: []string{"workers"}, Templates: map[string]fs.FS{"workers": os.DirFS("../../templates/workers")}}
}

// keptTask makes a task of A that nothing starts.
func keptTask(t *testing.T, a *factory.Factory, title string) string {
	t.Helper()
	said, err := a.CreateTaskIn("lead", title, title+" in full.", "", factory.LaneBacklog)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(strings.Fields(said)[1], ".")
}

func hand(t *testing.T, h *Hub, ids ...string) string {
	t.Helper()
	said, err := h.Hand("a", "B", ids, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return said
}

func mergeCardOf(it *factory.Item) string {
	for _, d := range it.Decisions {
		if d.Kind == "merge" && d.Answer == "" && !d.Withdrawn {
			return d.ID
		}
	}
	return ""
}

func TestHandedTaskComesBackToOneMergeCard(t *testing.T) {
	work := pitest.NewGate(t)
	rules := crewRules(0)
	rules[0].Until = work.File
	h, a, b := crewHub(t, false, rules)
	id := keptTask(t, a, "Build the parser")
	need := keptTask(t, a, "Use the parser")
	if _, err := a.EditTaskWith("lead", need, factory.TaskEdit{Needs: &[]string{id}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.MoveLane("lead", need, factory.LaneWaiting, factory.HandMove{Seen: factory.LaneBacklog}); err != nil {
		t.Fatal(err)
	}
	mainThere := gitIn(t, b.Project, "rev-parse", "HEAD")

	said := hand(t, h, id)
	if !strings.Contains(said, id+" is with B as T-1") {
		t.Fatalf("said %q", said)
	}
	it := item(t, a, id)
	if it.Lane != factory.LaneHanded || it.Away == nil || it.Away.Task != "T-1" || !strings.HasPrefix(it.Summary, "With B as T-1") {
		t.Fatalf("A's task = %s %+v %q", it.Lane, it.Away, it.Summary)
	}
	if got := item(t, a, need); got.Lane != factory.LaneBlocked {
		t.Fatalf("the task that needs it is in %s", got.Lane)
	}
	// The Board has the lane only while a task is in it.
	lane := func(l factory.BoardLane) bool { return l.ID == factory.LaneHanded && l.Name == "With another team" }
	if !slices.ContainsFunc(a.Board().Lanes, lane) || slices.ContainsFunc(b.Board().Lanes, lane) {
		t.Fatalf("lanes of A %v, of B %v", a.Board().Lanes, b.Board().Lanes)
	}
	got := item(t, b, "T-1")
	if got.Origin == nil || !got.Origin.Handed || got.Origin.Task != id {
		t.Fatalf("origin = %+v", got.Origin)
	}
	if first := got.Blocks[0].Text; !strings.Contains(first, "Build the parser in full.") || !strings.Contains(first, "Build what you are given.") {
		t.Fatalf("B's Lead got:\n%s", first)
	}
	waitFor(t, "how far it is there", func() bool { return strings.Contains(item(t, a, id).Summary, "With B as T-1: Work") })
	work.Open()

	waitFor(t, "A's merge card", func() bool { return mergeCardOf(item(t, a, id)) != "" })
	it = item(t, a, id)
	if show := gitIn(t, a.Project, "show", it.Branch+":parser.txt"); show != "parser" {
		t.Fatalf("parser.txt on %s = %q", it.Branch, show)
	}
	// B started from A's newest commit, not from what its clone held.
	gitIn(t, a.Project, "show", it.Branch+":newer.txt")
	if theirs := item(t, b, "T-1"); theirs.Ended != factory.EndHandedBack || mergeCardOf(theirs) != "" {
		t.Fatalf("B's task = %s %s", theirs.Lane, theirs.Ended)
	}
	for _, d := range item(t, b, "T-1").Decisions {
		if d.Kind == "merge" || d.Kind == "link" {
			t.Fatalf("B raised a %s card", d.Kind)
		}
	}
	if head := gitIn(t, b.Project, "rev-parse", "HEAD"); head != mainThere {
		t.Fatal("something was merged in B's folder")
	}
	waitFor(t, "B's branches to go", func() bool { return gitIn(t, b.Project, "branch", "--list", "rig-roll/*") == "" })
	if err := a.Answer(mergeCardOf(it), "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the merge", func() bool { return item(t, a, id).Ended == factory.EndMerged })
	if _, err := os.Stat(filepath.Join(a.Project, "parser.txt")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the task that needed it to go on", func() bool { return item(t, a, need).Lane != factory.LaneBlocked })
}

func TestHandLinkPassesNoFinishedWork(t *testing.T) {
	_, a, b := crewHub(t, false, crewRules(0))
	a.Say("lead", "Write the notes", "")
	waitFor(t, "A's task to finish", func() bool { return item(t, a, "T-1").Result != nil })
	if _, ok := b.Item("T-1"); ok {
		t.Fatal("a finished task went along a hand link")
	}
}

func TestHandSeveralAndAGoal(t *testing.T) {
	h, a, b := crewHub(t, false, crewRules(60000))
	one, two := keptTask(t, a, "First"), keptTask(t, a, "Second")
	hand(t, h, one, two)
	if _, err := h.Hand("a", "b", nil, "The goal", "Make the whole tool fast."); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"T-1", "T-2", "T-3"} {
		if it := item(t, a, id); it.Lane != factory.LaneHanded || it.Away.Task == "" {
			t.Fatalf("A's %s = %s %+v", id, it.Lane, it.Away)
		}
		if item(t, b, id).Origin == nil {
			t.Fatalf("B has no %s", id)
		}
	}
	if first := item(t, b, "T-3").Blocks[0].Text; !strings.Contains(first, "Make the whole tool fast.") {
		t.Fatalf("goal:\n%s", first)
	}
}

func TestHandAsksFirst(t *testing.T) {
	h, a, b := crewHub(t, true, crewRules(60000))
	one, two := keptTask(t, a, "First"), keptTask(t, a, "Second")
	told := hand(t, h, one, two)
	if !strings.Contains(told, "A card asks the owner") {
		t.Fatalf("said %q", told)
	}
	card := func(id string) string {
		var c string
		waitFor(t, "the card of "+id, func() bool {
			for _, d := range item(t, a, id).Decisions {
				if d.Kind == "link" && d.Answer == "" && !d.Withdrawn {
					c = d.ID
				}
			}
			return c != ""
		})
		return c
	}
	c1, c2 := card(one), card(two)
	if _, ok := b.Item("T-1"); ok {
		t.Fatal("sent before the owner said Yes")
	}
	if err := a.Answer(c1, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "B's task", func() bool { return item(t, a, one).Away != nil && item(t, a, one).Away.Task == "T-1" })
	if err := a.Answer(c2, "no", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the No", func() bool { it := item(t, a, two); return it.Away == nil && it.Lane != factory.LaneHanded })
	if it := item(t, a, two); it.Lane != factory.LaneBacklog || !said(it, "Not handed to B") {
		t.Fatalf("after No: %s %+v", it.Lane, it.Blocks)
	}
	if _, ok := b.Item("T-2"); ok {
		t.Fatal("sent after No")
	}
}

func TestHandRefusals(t *testing.T) {
	h, a, b := crewHub(t, false, crewRules(60000))
	one := keptTask(t, a, "First")
	needs := keptTask(t, a, "Needs the first")
	if _, err := a.EditTaskWith("lead", needs, factory.TaskEdit{Needs: &[]string{one}}); err != nil {
		t.Fatal(err)
	}
	refused := func(from, team string, ids []string, want string) {
		t.Helper()
		if _, err := h.Hand(from, team, ids, "", ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("hand %v: %v, want %q", ids, err, want)
		}
	}
	refused("a", "b", []string{needs}, "needs "+one)
	refused("a", "b", []string{one, needs}, "needs "+one)
	if it := item(t, a, one); it.Lane != factory.LaneBacklog {
		t.Fatalf("one refused id still handed the other: %s", it.Lane)
	}
	refused("a", "nobody", []string{one}, "no link")
	refused("a", "b", nil, "Name the tasks")
	hand(t, h, one)
	refused("a", "b", []string{one}, "is with B")

	// Not on again: what was handed to B, B cannot hand on.
	if _, err := h.AddLinkWhen("b", "a", "Back.", false, "", "hand"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.MoveLane("lead", "T-1", factory.LaneStopped, factory.HandMove{Seen: item(t, b, "T-1").Lane, Sure: true}); err != nil {
		t.Fatal(err)
	}
	refused("b", "a", []string{"T-1"}, "handed to this team")

	// Started work cannot be handed.
	a.Say("lead", "Write the notes", "")
	waitFor(t, "the start", func() bool { return item(t, a, "T-3").Branch != "" })
	refused("a", "b", []string{"T-3"}, "has started")

	// A folder that is not a clone is refused in plain words.
	if _, err := h.Create(CreateRequest{Name: "C", Project: defined(t, false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddLinkWhen("a", "c", "Build it.", false, "", "hand"); err == nil || !strings.Contains(err.Error(), "git") {
		t.Fatalf("a team without git: %v", err)
	}
	other := defined(t, true) // every one of these is the same commit
	os.RemoveAll(filepath.Join(other, ".git"))
	gitIn(t, other, "init", "-q")
	commitFile(t, other, "other.txt", "another repository\n")
	if _, err := h.Create(CreateRequest{Name: "D", Project: other}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AddLinkWhen("a", "d", "Build it.", false, "", "hand"); err == nil || !strings.Contains(err.Error(), "not a clone") {
		t.Fatalf("another repository: %v", err)
	}
}

func TestHandedTaskTroubleIsSaidAndCanBeTriedAgain(t *testing.T) {
	h, a, b := crewHub(t, false, crewRules(60000))
	id := keptTask(t, a, "First")
	hand(t, h, id)
	trouble := func(want string) {
		t.Helper()
		waitFor(t, "the trouble "+want, func() bool {
			it := item(t, a, id)
			return it.Away != nil && strings.Contains(it.Away.Trouble, want) && said(it, want)
		})
		if it := item(t, a, id); it.Lane != factory.LaneHanded {
			t.Fatalf("A's task is in %s", it.Lane)
		}
	}
	waitFor(t, "B at work", func() bool { return item(t, b, "T-1").Lane == "work" })
	if _, err := b.StopTask("lead", "T-1", "not now"); err != nil {
		t.Fatal(err)
	}
	trouble("B T-1 was stopped")

	hand(t, h, id) // try again
	if it := item(t, a, id); it.Away.Task != "T-2" || it.Away.Trouble != "" {
		t.Fatalf("after the retry: %+v", it.Away)
	}
	if it := item(t, b, "T-1"); it.Lane == "work" {
		t.Fatalf("the old task is in %s", it.Lane)
	}
	waitFor(t, "B at work again", func() bool { return item(t, b, "T-2").Lane == "work" })
	if err := b.SetItemState("T-2", "done"); err != nil {
		t.Fatal(err)
	}
	trouble("B T-2")
}

func TestHandedTaskOfAHeldTeamIsSaidUntilItIsReleased(t *testing.T) {
	h, a, b := crewHub(t, false, crewRules(60000))
	home, bDir := h.opt.Home, b.Project
	id := keptTask(t, a, "First")
	hand(t, h, id)
	waitFor(t, "B at work", func() bool { return item(t, b, "T-1").Lane == "work" })
	h.Close()
	if _, err := factory.SetHeld(bDir, true); err != nil {
		t.Fatal(err)
	}
	h, err := New(crewOptions(home))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	h.Start()
	a = h.Factory("a")
	waitFor(t, "the held team", func() bool {
		it := item(t, a, id)
		return it.Away != nil && strings.Contains(it.Away.Trouble, "is held") && said(it, "is held")
	})
	if err := h.Release("b"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the trouble to go", func() bool {
		it := item(t, a, id)
		return it.Away != nil && it.Away.Trouble == "" && it.Away.Task == "T-1"
	})
}

func TestHandedTaskThatFailsThereIsSaid(t *testing.T) {
	h, a, b := crewHub(t, false, []pitest.Rule{{Match: `Stage "work"`, Fail: "401 authentication_error: invalid x-api-key"}})
	id := keptTask(t, a, "First")
	hand(t, h, id)
	// A refused sign-in is not tried again, so it fails at once.
	waitFor(t, "the failure", func() bool {
		it := item(t, a, id)
		return it.Away != nil && it.Away.Trouble != "" && said(it, "B T-1")
	})
	if it := item(t, a, id); it.Lane != factory.LaneHanded {
		t.Fatalf("A's task is in %s", it.Lane)
	}
	if it := item(t, b, "T-1"); !it.Failed {
		t.Fatalf("B's task did not fail: %s", it.Lane)
	}
}

func TestHandedTaskWithNothingToDo(t *testing.T) {
	rules := []pitest.Rule{
		{Match: `Stage "work"`, Reply: "Nothing to change."},
		{Match: "Write a short report", Reply: "Report: it was there already."},
	}
	h, a, _ := crewHub(t, false, rules)
	id := keptTask(t, a, "First")
	hand(t, h, id)
	waitFor(t, "nothing to do", func() bool {
		it := item(t, a, id)
		return it.Away != nil && strings.Contains(it.Away.Trouble, "nothing")
	})
	it := item(t, a, id)
	if it.Lane != factory.LaneHanded {
		t.Fatalf("A's task is in %s", it.Lane)
	}
	// Their branch holds nothing, so it goes, and the trouble stays as said.
	said := it.Away.Trouble
	b := h.Factory("b")
	if left := gitIn(t, b.Project, "branch", "--list", "rig-roll/T-*"); left != "" {
		t.Fatalf("B keeps a branch with nothing on it: %s", left)
	}
	h.handMu.Lock()
	h.handStep(a, id)
	h.handMu.Unlock()
	if got := item(t, a, id).Away.Trouble; got != said {
		t.Fatalf("the trouble became %q", got)
	}
}

func TestTakeBackAndStopEndTheirWork(t *testing.T) {
	h, a, b := crewHub(t, false, crewRules(60000))
	one, two := keptTask(t, a, "First"), keptTask(t, a, "Second")
	hand(t, h, one, two)
	waitFor(t, "B at work", func() bool { return item(t, b, "T-1").Lane == "work" })
	if _, err := a.MoveLaneByOwner(one, factory.LaneWaiting, factory.HandMove{Seen: factory.LaneHanded}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "B to stop the first", func() bool { return item(t, b, "T-1").Lane == factory.LaneStopped })
	waitFor(t, "A to be done with B", func() bool { return item(t, a, one).Away == nil })
	if lane := item(t, a, one).Lane; lane == factory.LaneHanded {
		t.Fatal("still with B")
	}
	if _, err := a.StopTask("lead", two, "no"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "B to stop the second", func() bool { return item(t, b, "T-2").Lane == factory.LaneStopped })
	if it := item(t, a, two); it.Lane != factory.LaneStopped {
		t.Fatalf("A's task is in %s", it.Lane)
	}
}

func TestHandedTaskClashesAsAnyBranch(t *testing.T) {
	work := pitest.NewGate(t)
	rules := crewRules(0)
	rules[0].Until = work.File
	h, a, _ := crewHub(t, false, rules)
	id := keptTask(t, a, "Build the parser")
	hand(t, h, id)
	commitFile(t, a.Project, "parser.txt", "another parser\n")
	work.Open()
	waitFor(t, "the clash", func() bool {
		it := item(t, a, id)
		return it.Run != nil && (it.Run.Conflict != nil || said(it, "clash"))
	})
}

func TestHandedTaskSurvivesARestart(t *testing.T) {
	work := pitest.NewGate(t)
	rules := crewRules(0)
	rules[0].Until = work.File
	h, a, b := crewHub(t, false, rules)
	home := h.opt.Home
	id := keptTask(t, a, "Build the parser")
	aDir, bDir := a.Project, b.Project
	reopen := func() {
		t.Helper()
		h.Close()
		var err error
		if h, err = New(crewOptions(home)); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(h.Close)
		h.Start()
		a, b = h.Factory("a"), h.Factory("b")
		if a == nil || b == nil || a.Project != aDir || b.Project != bDir {
			t.Fatal("the teams did not come back")
		}
	}
	// Before the work goes: B cannot be opened, so it waits.
	def := filepath.Join(factory.DefDir(bDir), "factory.yaml")
	good, err := os.ReadFile(def)
	if err != nil {
		t.Fatal(err)
	}
	h.Close()
	os.WriteFile(def, []byte("broken: ["), 0o644)
	if h, err = New(crewOptions(home)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	h.Start()
	a = h.Factory("a")
	hand(t, h, id)
	if it := item(t, a, id); it.Away.Status != "sending" || it.Away.Trouble == "" {
		t.Fatalf("before the work goes: %+v", it.Away)
	}
	h.Close()
	os.WriteFile(def, good, 0o644)
	reopen()
	waitFor(t, "it to go", func() bool { return item(t, a, id).Away != nil && item(t, a, id).Away.Task == "T-1" })
	// While it is there.
	reopen()
	work.Open()
	// While it comes back: B finished, A not yet told.
	waitFor(t, "B to finish", func() bool { return item(t, b, "T-1").Ended == factory.EndHandedBack })
	reopen()
	waitFor(t, "A's merge card", func() bool { return mergeCardOf(item(t, a, id)) != "" })
	if _, ok := b.Item("T-2"); ok {
		t.Fatal("handed over twice")
	}
	if show := gitIn(t, a.Project, "show", item(t, a, id).Branch+":parser.txt"); show != "parser" {
		t.Fatalf("parser.txt = %q", show)
	}
}

// The Lead is not told which teams it has a link to, so a wrong or empty name
// answers with them. A task named twice goes once.
func TestHandNamesTheTeamsAndTakesATaskOnce(t *testing.T) {
	h, a, _ := crewHub(t, false, crewRules(60000))
	one := keptTask(t, a, "First")
	for _, c := range []struct{ from, team, want string }{
		{"a", "the crew", `no link that hands work from this team to "the crew". It can hand work to: B.`},
		{"a", "", "Say which team. This team can hand work to: B."},
		{"b", "", "This team has no link that hands work over."},
	} {
		if _, err := h.Hand(c.from, c.team, []string{one}, "", ""); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("to %q: %v, want %q", c.team, err, c.want)
		}
	}
	told, err := h.Hand("a", "B", []string{one, " " + one}, "", "")
	if err != nil || strings.Count(told, one+" is") != 1 {
		t.Fatalf("handed twice: %q %v", told, err)
	}
}
