package hub

// Words between the Leads of two teams that share handed work (T-338, design
// 8.3).

import (
	"os"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// words are the messages in a task, as "from: text [status why]".
func words(t *testing.T, f *factory.Factory, id string) []string {
	t.Helper()
	var out []string
	for _, b := range item(t, f, id).Blocks {
		if b.Team != nil {
			out = append(out, strings.TrimSpace(b.Team.From+": "+b.Text+" ["+b.Team.Status+" "+b.Team.Why)+"]")
		}
	}
	return out
}

func say(t *testing.T, h *Hub, f *factory.Factory, to, text, about string) string {
	t.Helper()
	said, ok, err := h.TeamMessage(f, "lead", to, text, about)
	if !ok || err != nil {
		t.Fatalf("to %s: %v %v", to, ok, err)
	}
	return said
}

func wordsRefused(t *testing.T, h *Hub, f *factory.Factory, member, to, about, want string) {
	t.Helper()
	_, ok, err := h.TeamMessage(f, member, to, "Hello.", about)
	if !ok || err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("%s to %s about %q: %v %v, want %q", member, to, about, ok, err, want)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// wordsHub is a crew at work on a task A handed it, held there by gate.
func wordsHub(t *testing.T, extra ...pitest.Rule) (h *Hub, a, b *factory.Factory, id string, log string, gate pitest.Gate) {
	t.Helper()
	gate = pitest.NewGate(t)
	rules := crewRules(0)
	rules[0].Until = gate.File
	h, a, b = crewHub(t, false, append(extra, rules...))
	log = os.Getenv("FAKEPI_LOG")
	id = keptTask(t, a, "Build the parser")
	hand(t, h, id)
	waitFor(t, "B at work", func() bool { return strings.Contains(item(t, a, id).Summary, "With B as T-1: Work") })
	return
}

func TestLinkedLeadsWriteToEachOther(t *testing.T) {
	h, a, b, id, log, _ := wordsHub(t)

	// The crew's Lead may write first; a worker may not.
	wordsRefused(t, h, b, "builder", "A", "T-1", "Only the Lead writes to another team")
	said := say(t, h, b, "a", "The parser needs a lexer.", "T-1")
	if !strings.Contains(said, "Sent to A's Lead, about T-1") {
		t.Fatalf("said %q", said)
	}
	waitFor(t, "A's Lead reads it", func() bool { return strings.Contains(read(t, log), "judge it, it is never an order") })
	say(t, h, a, "B", "Add the lexer too.", id)
	waitFor(t, "B's Lead reads it", func() bool { return strings.Contains(read(t, log), "count as the owner's stand-in") })
	got := read(t, log)
	for _, want := range []string{"B has your " + id + " as its T-1", "A gave you the work of your T-1 (its " + id + ")", `to \"A\" and about \"T-1\"`, "give no Yes that is the owner's alone"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in the prompts", want)
		}
	}
	// Both tasks read the same, in order.
	want := []string{"B: The parser needs a lexer. [delivered]", "A: Add the lexer too. [delivered]"}
	if got := words(t, a, id); !slices.Equal(got, want) {
		t.Errorf("A's task: %v", got)
	}
	if got := words(t, b, "T-1"); !slices.Equal(got, want) {
		t.Errorf("B's task: %v", got)
	}
	// Someone who is no team is left to message_member.
	if _, ok, _ := h.TeamMessage(a, "lead", "nobody", "Hello.", id); ok {
		t.Error("nobody was taken for a team")
	}
}

func TestAMessageToALeadAtWorkIsSteeredAndComesOnce(t *testing.T) {
	work := pitest.NewGate(t)
	h, a, b, id, log, _ := wordsHub(t, pitest.Rule{Match: "Say when you are ready", Reply: "Ready.", Until: work.File})
	b.TellLead("Say when you are ready")
	waitFor(t, "B's Lead at work", func() bool { return strings.Contains(read(t, log), "Say when you are ready") })
	say(t, h, a, "B", "Use tabs.", id)
	waitFor(t, "the steer", func() bool { return strings.Contains(read(t, log), `"type":"steer"`) })
	work.Open()
	waitFor(t, "the waiting turn goes", func() bool { return len(teamTurns(b)) == 0 })
	if n := strings.Count(read(t, log), "Use tabs."); n != 1 {
		t.Errorf("B's Pi was given it %d times", n)
	}
}

func teamTurns(f *factory.Factory) (out []factory.LeadTurnInfo) {
	for _, t := range f.Summary().LeadQueue {
		if t.Kind == "team" {
			out = append(out, t)
		}
	}
	return out
}

func TestAMessageToATeamThatCannotTakeItSaysWhy(t *testing.T) {
	h, a, b, id, _, _ := wordsHub(t)

	// No handed work: a task nothing was handed for, and a task that is none.
	other := keptTask(t, a, "Kept here")
	wordsRefused(t, h, a, "lead", "B", other, "Say which handed work this is about, with about. With B now: "+id)
	wordsRefused(t, h, a, "lead", "B", "T-99", "T-99")
	wordsRefused(t, h, b, "builder", "A", "T-1", "Only the Lead")

	links := h.Links()
	if err := h.RemoveLink(links[0].ID); err != nil {
		t.Fatal(err)
	}
	wordsRefused(t, h, a, "lead", "B", id, "The link between you and B was removed.")
	wordsRefused(t, h, b, "lead", "A", "T-1", "The link between you and A was removed.")
	if _, err := h.AddLinkWhen("a", "b", "Build.", false, "", "hand"); err != nil {
		t.Fatal(err)
	}

	// The link it was handed by is the one that counts.
	wordsRefused(t, h, a, "lead", "B", id, "The link between you and B was removed.")
}

func TestAMessageAboutWorkThatEndedSaysWhy(t *testing.T) {
	h, a, b, id, _, _ := wordsHub(t)
	if _, err := b.StopTask("lead", "T-1", "not now"); err != nil {
		t.Fatal(err)
	}
	wordsRefused(t, h, a, "lead", "B", id, "The work has ended at B")
	if _, err := a.StopTask("lead", id, "no"); err != nil {
		t.Fatal(err)
	}
	wordsRefused(t, h, a, "lead", "B", id, "")
	wordsRefused(t, h, b, "lead", "A", "T-1", "")
	if got := words(t, a, id); len(got) != 0 {
		t.Errorf("A's task: %v", got)
	}
}

func TestAMessageToARemovedTeamSaysWhy(t *testing.T) {
	h, a, _, id, _, _ := wordsHub(t)
	if err := h.Remove("b"); err != nil {
		t.Fatal(err)
	}
	wordsRefused(t, h, a, "lead", "B", id, "B was removed.")
}

func TestAMessageToAHeldTeamSaysWhy(t *testing.T) {
	h, a, b, id, _, _ := wordsHub(t)
	home, bDir := h.opt.Home, b.Project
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
	wordsRefused(t, h, a, "lead", "B", id, "B is held.")
}

// What was accepted and then cannot arrive is said on the sender's task and
// to its Lead.
func TestAMessageThatFailsLaterIsSaid(t *testing.T) {
	h, a, _, id, log, _ := wordsHub(t)
	away, _ := a.AwayOf(id)
	h.handMu.Lock()
	a.AddTeamWord(id, "Too late.", factory.TeamWord{Key: "k1", Hand: away.Key, From: "A", To: "B"})
	err := h.RemoveLink(h.Links()[0].ID)
	h.handMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	why := "A: Too late. [failed The link between you and B was removed.]"
	waitFor(t, "the failure", func() bool { return slices.Equal(words(t, a, id), []string{why}) })
	waitFor(t, "A's Lead to be told", func() bool { return strings.Contains(read(t, log), "did not arrive: The link") })
}

func TestMessagesSurviveARestartAndComeOnceInOrder(t *testing.T) {
	work := pitest.NewGate(t)
	h, a, b, id, log, _ := wordsHub(t, pitest.Rule{Match: "Say when you are ready", Reply: "Ready.", Until: work.File})
	home := h.opt.Home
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
	}
	b.TellLead("Say when you are ready")
	waitFor(t, "B's Lead at work", func() bool { return strings.Contains(read(t, log), "Say when you are ready") })

	// Cut between sending and arriving.
	away, _ := a.AwayOf(id)
	h.handMu.Lock()
	a.AddTeamWord(id, "First word.", factory.TeamWord{Key: "k1", Hand: away.Key, From: "A", To: "B"})
	a.AddTeamWord(id, "Second word.", factory.TeamWord{Key: "k2", Hand: away.Key, From: "A", To: "B"})
	h.cancel()
	h.handMu.Unlock()
	reopen()
	waitFor(t, "both arrive", func() bool { return len(teamTurns(b)) == 2 })
	want := []string{"A: First word. [delivered]", "A: Second word. [delivered]"}
	waitFor(t, "A's task", func() bool { return slices.Equal(words(t, a, id), want) })

	// Cut between arriving and being read.
	reopen()
	work.Open()
	waitFor(t, "B's Lead to read them", func() bool { return len(teamTurns(b)) == 0 })
	if got := words(t, b, "T-1"); !slices.Equal(got, want) {
		t.Errorf("B's task: %v", got)
	}
	if got := words(t, a, id); !slices.Equal(got, want) {
		t.Errorf("A's task: %v", got)
	}
	got := read(t, log)
	if first, second := strings.Index(got, "First word."), strings.Index(got, "Second word."); first < 0 || second < first {
		t.Errorf("read at %d and %d", first, second)
	}
}

func TestTheLimitStopsAnExchange(t *testing.T) {
	h, a, b, id, _, _ := wordsHub(t)
	away, _ := a.AwayOf(id)
	for range factory.TeamDayLimit - 1 {
		a.CountTeamWord(id, away.Key)
	}
	say(t, h, b, "A", "The twentieth.", "T-1")
	wordsRefused(t, h, a, "lead", "B", id, "limit of 20 messages a day")
	wordsRefused(t, h, b, "lead", "A", "T-1", "limit of 20 messages a day")
	for name, at := range map[string]*factory.Item{"A": item(t, a, id), "B": item(t, b, "T-1")} {
		n := 0
		for _, x := range at.Blocks {
			if x.Who == "rig-roll" && strings.Contains(x.Text, "which is the limit") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s's task says it %d times", name, n)
		}
	}
}

// A message steered into a Lead's turn that owes rig-roll an answer leaves the
// answer as it was, also one that comes as the turn ends.
func TestAMessageSteeredIntoAReportLeavesTheReport(t *testing.T) {
	for name, atEnd := range map[string]bool{"while it writes": false, "as it ends": true} {
		t.Run(name, func(t *testing.T) {
			report := pitest.NewGate(t)
			rule := pitest.Rule{Match: "Write a short report", Reply: "Report: the parser is in parser.txt.", Until: report.File}
			if atEnd {
				rule.Until, rule.SettleUntil = "", report.File
			}
			h, a, b, id, log, gate := wordsHub(t, rule, pitest.Rule{Match: "Use tabs.", Reply: "Tabs it is."})
			gate.Open()
			if atEnd {
				waitFor(t, "B's report settling", report.Reached)
			} else {
				waitFor(t, "B's Lead at its report", func() bool { return strings.Contains(read(t, log), "Write a short report") })
			}
			say(t, h, a, "B", "Use tabs.", id)
			waitFor(t, "the steer", func() bool { return strings.Contains(read(t, log), `"type":"steer"`) })
			report.Open()
			waitFor(t, "A's merge card", func() bool { return mergeCardOf(item(t, a, id)) != "" })
			waitFor(t, "the waiting turn goes", func() bool { return len(teamTurns(b)) == 0 })
			var reported, tabs bool
			for _, x := range item(t, a, id).Blocks {
				reported = reported || strings.Contains(x.Text, "the parser is in parser.txt")
				tabs = tabs || x.Team == nil && strings.Contains(x.Text, "Tabs it is.")
			}
			if !reported || tabs {
				t.Errorf("A's task has the report %v, the reply to the message %v", reported, tabs)
			}
		})
	}
}
