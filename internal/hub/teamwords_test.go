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

// words are the messages in a task, as "from: text [state why]".
func words(t *testing.T, f *factory.Factory, id string) []string {
	t.Helper()
	var out []string
	for _, b := range item(t, f, id).Blocks {
		if b.Team != nil {
			out = append(out, strings.TrimSpace(b.Team.From+": "+b.Text+" ["+b.Team.State+" "+b.Team.Why)+"]")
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
