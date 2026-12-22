package hub

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

func TestMain(m *testing.M) { pitest.Main(m) }

const oneStage = `  start:
    to: build
  stages:
    build:
      worker: builder
      prompt: Build it.
      to: end
`

// defined makes a project folder with a one-stage factory definition; with
// git it is a repository with one commit.
func defined(t *testing.T, withGit bool) string {
	t.Helper()
	dir := t.TempDir()
	if withGit {
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git is not installed")
		}
		t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
		for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-q", "--allow-empty", "-m", "first"}} {
			cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
			cmd.Dir, cmd.Env = dir, worktree.Env()
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
	}
	def := factory.DefDir(dir)
	os.MkdirAll(def, 0o755)
	os.WriteFile(filepath.Join(def, "factory.yaml"), []byte("schemaVersion: \"0.1\"\nname: Test\nrepositories:\n  - owner: any\n    name: any\nworkerDefaults:\n  model: included\nblueprint:\n  worker: lead\n"+oneStage), 0o644)
	for _, w := range []string{"lead:foreman", "builder:implement"} {
		name, role, _ := strings.Cut(w, ":")
		os.MkdirAll(filepath.Join(def, "workers", name), 0o755)
		os.WriteFile(filepath.Join(def, "workers", name, "worker.md"), []byte("---\nworkerRole: "+role+"\n---\n## Role\n\nYou are "+name+".\n"), 0o644)
	}
	return dir
}

// twoFactories makes a hub with the factories A and B on their own folders.
func twoFactories(t *testing.T, withGit bool, rules ...pitest.Rule) (*Hub, *factory.Factory, *factory.Factory) {
	t.Helper()
	if rules == nil {
		rules = []pitest.Rule{
			{Match: "Work came in from", Reply: "Took it on."},
			{Match: `Stage "build"`, Reply: "Built it."},
			{Match: "Write a short report", Reply: "Report: the parser is done."},
		}
	}
	pitest.Use(t, rules...)
	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	for _, name := range []string{"A", "B"} {
		if _, err := h.Create(CreateRequest{Name: name, Project: defined(t, withGit)}); err != nil {
			t.Fatal(err)
		}
	}
	return h, h.Factory("a"), h.Factory("b")
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func item(t *testing.T, f *factory.Factory, id string) *factory.Item {
	t.Helper()
	it, ok := f.Item(id)
	if !ok {
		return &factory.Item{}
	}
	return it
}

func said(it *factory.Item, text string) bool {
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" && strings.Contains(b.Text, text) {
			return true
		}
	}
	return false
}

func link(t *testing.T, h *Hub, from, to string, ask bool) {
	t.Helper()
	if _, err := h.AddLink(from, to, "Write the docs for it.", ask); err != nil {
		t.Fatal(err)
	}
}

func TestDoneTaskGoesToTheLinkedLead(t *testing.T) {
	h, a, b := twoFactories(t, false)
	link(t, h, "a", "b", false)
	a.Say("lead", "Build the parser", "")
	waitFor(t, "the handover", func() bool { return said(item(t, a, "T-1"), "Sent to B's Lead as T-1.") })
	got := item(t, b, "T-1")
	if got.Origin == nil || got.Origin.Factory != "a" || got.Origin.FactoryName != "A" || got.Origin.Task != "T-1" || len(got.Origin.Chain) != 1 || got.Origin.Chain[0] != "a" {
		t.Fatalf("origin = %+v", got.Origin)
	}
	if got.Title != "From A T-1: Build the parser" {
		t.Fatalf("title = %q", got.Title)
	}
	first := got.Blocks[0].Text
	for _, want := range []string{"T-1", "Build the parser", "Write the docs for it.", "Report: the parser is done."} {
		if !strings.Contains(first, want) {
			t.Fatalf("the handover lacks %q:\n%s", want, first)
		}
	}
	if it := item(t, a, "T-1"); it.State != "done" || it.Result == nil {
		t.Fatalf("A's task = %s %+v", it.State, it.Result)
	}
	// Done is final (T-100): more words do not start it again, so nothing
	// is sent again.
	waitFor(t, "B's task to finish", func() bool { return item(t, b, "T-1").Result != nil })
	if _, err := a.Say("lead", "One more thing", "T-1"); err == nil || err.Error() != "T-1 is done. File a new task for more work." {
		t.Fatalf("a message to a done task: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	if _, ok := b.Item("T-2"); ok {
		t.Fatal("sent twice")
	}
}

func TestAskFirstWaitsForYes(t *testing.T) {
	h, a, b := twoFactories(t, false)
	link(t, h, "a", "b", true)
	a.Say("lead", "Build the parser", "")
	var card string
	waitFor(t, "the link card", func() bool {
		for _, w := range h.Overview().Waiting {
			if w.Factory == "a" && w.Item == "T-1" && w.Kind == "Pass work on" {
				card = w.Decision
				return true
			}
		}
		return false
	})
	it := item(t, a, "T-1")
	if it.State != "done" || !strings.HasPrefix(it.Decisions[len(it.Decisions)-1].Question, "Send T-1's result to B's Lead? Your instruction: Write the docs") {
		t.Fatalf("A's task = %s %+v", it.State, it.Decisions)
	}
	if _, ok := b.Item("T-1"); ok {
		t.Fatal("sent before the owner said Yes")
	}
	if err := a.Answer(card, "other", "Start with the README."); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the handover", func() bool { return said(item(t, a, "T-1"), "Sent to B's Lead as T-1.") })
	if first := item(t, b, "T-1").Blocks[0].Text; !strings.Contains(first, "Start with the README.") || !strings.Contains(first, "Report: the parser is done.") {
		t.Fatalf("handover:\n%s", first)
	}
	if it := item(t, a, "T-1"); it.State != "done" {
		t.Fatalf("A's task is %s after the answer", it.State)
	}
	if len(h.Overview().Waiting) != 0 {
		t.Fatalf("still waiting: %+v", h.Overview().Waiting)
	}
}

func TestAskFirstNoSendsNothing(t *testing.T) {
	h, a, b := twoFactories(t, false)
	link(t, h, "a", "b", true)
	a.Say("lead", "Build the parser", "")
	waitFor(t, "the link card", func() bool { return len(h.Overview().Waiting) == 1 })
	if err := a.Answer(h.Overview().Waiting[0].Decision, "no", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the note", func() bool { return said(item(t, a, "T-1"), "Not sent to B.") })
	time.Sleep(100 * time.Millisecond)
	if _, ok := b.Item("T-1"); ok {
		t.Fatal("sent after No")
	}
}

func TestNoLoopBetweenTwoLinks(t *testing.T) {
	h, a, b := twoFactories(t, false)
	link(t, h, "a", "b", false)
	link(t, h, "b", "a", false)
	a.Say("lead", "Build the parser", "")
	waitFor(t, "B's task to finish", func() bool { return said(item(t, b, "T-1"), "Not sent to A: the work came from there.") })
	if it := item(t, b, "T-1"); it.State != "done" {
		t.Fatalf("B's task is %s", it.State)
	}
	if _, ok := a.Item("T-2"); ok {
		t.Fatal("the work went back to A")
	}
}

func TestMissingFactoryDoesNotBlock(t *testing.T) {
	h, a, b := twoFactories(t, false)
	link(t, h, "a", "b", false)
	// B stops and its definition is gone, so it cannot start again.
	h.mu.Lock()
	delete(h.factories, "b")
	h.mu.Unlock()
	b.Close()
	os.RemoveAll(factory.DefDir(b.Project))
	a.Say("lead", "Build the parser", "")
	waitFor(t, "the message", func() bool {
		return said(item(t, a, "T-1"), "Could not send this to B: that factory is missing or could not start.")
	})
	if it := item(t, a, "T-1"); it.State != "done" || it.Result == nil {
		t.Fatalf("A's task = %s %+v", it.State, it.Result)
	}
}

func TestOtherWhenDoesNothing(t *testing.T) {
	h, a, b := twoFactories(t, false)
	l, err := h.AddLink("a", "b", "x", false)
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.links[h.linkIndexLocked(l.ID)].When = "something else" // from an older links.json
	h.mu.Unlock()
	a.Say("lead", "Build the parser", "")
	waitFor(t, "done", func() bool { return item(t, a, "T-1").Result != nil })
	time.Sleep(150 * time.Millisecond)
	if _, ok := b.Item("T-1"); ok {
		t.Fatal("a link that is not for done sent the work")
	}
}

func TestMergedWorkCarriesItsCommitAndMergeNoSendsNothing(t *testing.T) {
	h, a, b := twoFactories(t, true)
	pitest.Use(t,
		pitest.Rule{Match: "Work came in from", Reply: "Took it on."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: "Write a short report", Reply: "Report: the parser is done."},
	)
	link(t, h, "a", "b", false)
	merge := func(id, answer string) {
		a.Say("lead", "Build "+id, "")
		waitFor(t, "merge card on "+id, func() bool {
			for _, d := range item(t, a, id).Decisions {
				if d.Kind == "merge" && d.Answer == "" {
					return a.Answer(d.ID, answer, "") == nil
				}
			}
			return false
		})
		waitFor(t, id+" done", func() bool { return item(t, a, id).Result != nil })
	}
	merge("T-1", "no")
	time.Sleep(150 * time.Millisecond)
	if said(item(t, a, "T-1"), "Sent to") {
		t.Fatal("work the owner did not merge was sent on")
	}
	if _, ok := b.Item("T-1"); ok {
		t.Fatal("B got work the owner did not merge")
	}
	merge("T-2", "yes")
	waitFor(t, "the handover", func() bool { return said(item(t, a, "T-2"), "Sent to B's Lead as T-1.") })
	src := item(t, a, "T-2")
	first := item(t, b, "T-1").Blocks[0].Text
	if src.MergeCommit == "" || !strings.Contains(first, "Merged as "+src.MergeCommit) || !strings.Contains(first, "Branch: "+src.Branch) {
		t.Fatalf("commit %q, handover:\n%s", src.MergeCommit, first)
	}
}

// threeFactories adds C to twoFactories' A and B.
func threeFactories(t *testing.T) (*Hub, *factory.Factory, *factory.Factory, *factory.Factory) {
	t.Helper()
	h, a, b := twoFactories(t, false)
	if _, err := h.Create(CreateRequest{Name: "C", Project: defined(t, false)}); err != nil {
		t.Fatal(err)
	}
	return h, a, b, h.Factory("c")
}

func linkCard(t *testing.T, h *Hub, f, it string) string {
	t.Helper()
	var card string
	waitFor(t, "the link card on "+f+" "+it, func() bool {
		for _, w := range h.Overview().Waiting {
			if w.Factory == f && w.Item == it && w.Kind == "Pass work on" {
				card = w.Decision
				return true
			}
		}
		return false
	})
	return card
}

func TestARemovedLinkPassesNothing(t *testing.T) {
	h, a, b := twoFactories(t, false)
	l, err := h.AddLink("a", "b", "x", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.RemoveLink(l.ID); err != nil {
		t.Fatal(err)
	}
	a.Say("lead", "Build the parser", "")
	waitFor(t, "done", func() bool { return item(t, a, "T-1").Result != nil })
	time.Sleep(150 * time.Millisecond)
	if _, ok := b.Item("T-1"); ok || said(item(t, a, "T-1"), "Sent to") {
		t.Fatal("a removed link sent the work")
	}
}

func TestYesOnTheCardOfARemovedLinkSendsNothing(t *testing.T) {
	h, a, b := twoFactories(t, false)
	l, err := h.AddLink("a", "b", "x", true)
	if err != nil {
		t.Fatal(err)
	}
	a.Say("lead", "Build the parser", "")
	card := linkCard(t, h, "a", "T-1")
	if err := h.RemoveLink(l.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.Answer(card, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the note", func() bool { return said(item(t, a, "T-1"), "Not sent to B: the link was removed.") })
	time.Sleep(100 * time.Millisecond)
	if _, ok := b.Item("T-1"); ok {
		t.Fatal("sent along a removed link")
	}
}

func TestSwitchingToAutomaticLeavesTheOpenCard(t *testing.T) {
	h, a, b := twoFactories(t, false)
	l, err := h.AddLink("a", "b", "x", true)
	if err != nil {
		t.Fatal(err)
	}
	a.Say("lead", "Build the parser", "")
	card := linkCard(t, h, "a", "T-1")
	if err := h.SetLinkAsk(l.ID, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if _, ok := b.Item("T-1"); ok {
		t.Fatal("sent without an answer")
	}
	if err := a.Answer(card, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the handover", func() bool { return said(item(t, a, "T-1"), "Sent to B's Lead as T-1.") })
}

func TestTwoLinksFromOneTeamBothSend(t *testing.T) {
	h, a, b, c := threeFactories(t)
	link(t, h, "a", "b", false)
	link(t, h, "a", "c", false)
	a.Say("lead", "Build the parser", "")
	waitFor(t, "both handovers", func() bool {
		it := item(t, a, "T-1")
		return said(it, "Sent to B's Lead as T-1.") && said(it, "Sent to C's Lead as T-1.")
	})
	if _, ok := b.Item("T-1"); !ok {
		t.Fatal("B got nothing")
	}
	if _, ok := c.Item("T-1"); !ok {
		t.Fatal("C got nothing")
	}
}

func TestNoLoopAroundThreeTeams(t *testing.T) {
	h, a, b, c := threeFactories(t)
	link(t, h, "a", "b", false)
	link(t, h, "b", "c", false)
	link(t, h, "c", "a", false)
	a.Say("lead", "Build the parser", "")
	waitFor(t, "C's task to stop the loop", func() bool { return said(item(t, c, "T-1"), "Not sent to A: the work came from there.") })
	if got := item(t, c, "T-1").Origin; got == nil || len(got.Chain) != 2 || got.Chain[0] != "a" || got.Chain[1] != "b" {
		t.Fatalf("C's origin = %+v", got)
	}
	if !said(item(t, b, "T-1"), "Sent to C's Lead as T-1.") {
		t.Fatal("B did not pass it to C")
	}
	time.Sleep(150 * time.Millisecond)
	if _, ok := a.Item("T-2"); ok {
		t.Fatal("the work came back to A")
	}
}

// handoverRules are twoFactories' default script, with the log returned.
func handoverRules(t *testing.T) string {
	return pitest.Use(t,
		pitest.Rule{Match: "Work came in from", Reply: "Took it on."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it."},
		pitest.Rule{Match: "Write a short report", Reply: "Report: the parser is done."},
	)
}

func TestTheLinkedLeadsTurnCarriesTheOwnersPrompt(t *testing.T) {
	h, a, b := twoFactories(t, false)
	log := handoverRules(t)
	if _, err := h.AddLink("a", "b", "When A finishes a report, turn it into tasks.", false); err != nil {
		t.Fatal(err)
	}
	a.Say("lead", "Build the parser", "")
	waitFor(t, "the handover", func() bool { return said(item(t, a, "T-1"), "Sent to B's Lead as T-1.") })
	waitFor(t, "B's Lead's turn", func() bool {
		raw, _ := os.ReadFile(log)
		return strings.Contains(string(raw), "When A finishes a report, turn it into tasks.")
	})
	raw, _ := os.ReadFile(log)
	for _, want := range []string{"The owner linked these two teams with this instruction:", "Do nothing if the instruction does not apply to it.", "Their project folder: " + a.Project} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("the Lead's turn lacks %q:\n%s", want, raw)
		}
	}
	if first := item(t, b, "T-1").Blocks[0].Text; !strings.Contains(first, "When A finishes a report, turn it into tasks.") {
		t.Fatalf("handover:\n%s", first)
	}
}

func TestAChangedPromptGoesWithTheNextHandover(t *testing.T) {
	h, a, b := twoFactories(t, false)
	l, err := h.AddLink("a", "b", "First words.", false)
	if err != nil {
		t.Fatal(err)
	}
	a.Say("lead", "Build the parser", "")
	waitFor(t, "the first handover", func() bool { return said(item(t, a, "T-1"), "Sent to B's Lead as T-1.") })
	if err := h.SetLinkPrompt(l.ID, "  Second words.  "); err != nil {
		t.Fatal(err)
	}
	a.Say("lead", "Build the lexer", "")
	waitFor(t, "the second handover", func() bool { return said(item(t, a, "T-2"), "Sent to B's Lead as T-2.") })
	first, second := item(t, b, "T-1").Blocks[0].Text, item(t, b, "T-2").Blocks[0].Text
	if !strings.Contains(first, "First words.") || !strings.Contains(second, "Second words.") || strings.Contains(second, "First words.") {
		t.Fatalf("first:\n%s\nsecond:\n%s", first, second)
	}
}

// Work passed on over a link into the Backlog lands there and is not taken
// up by the other team.
func TestALinkIntoTheBacklogKeepsTheWorkForLater(t *testing.T) {
	h, a, b := twoFactories(t, false)
	if _, err := h.AddLinkInto("a", "b", "x", false, "later"); err == nil {
		t.Fatal("a link into later was made")
	}
	if _, err := h.AddLinkInto("a", "b", "Write the docs for it.", false, "backlog"); err != nil {
		t.Fatal(err)
	}
	a.Say("lead", "Build the parser", "")
	waitFor(t, "the handover", func() bool { return said(item(t, a, "T-1"), "Put in B's Backlog as T-1.") })
	time.Sleep(300 * time.Millisecond)
	got := item(t, b, "T-1")
	if got.Lane != factory.LaneBacklog || got.Active != "" || got.Run.Step != "start" || got.Origin == nil {
		t.Fatalf("lane %s, active %q, step %s", got.Lane, got.Active, got.Run.Step)
	}
}
