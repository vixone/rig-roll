package factory

import (
	"fmt"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func rankLog(t *testing.T, entries ...LogIn) *Factory {
	t.Helper()
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	for _, in := range entries {
		if in.Kind == "" {
			in.Kind = "finding"
		}
		if _, err := f.logAdd("lead", in); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// found is the ids log_search answers with, in its order.
func found(t *testing.T, f *Factory, words string) string {
	t.Helper()
	out, err := f.LogSearchTool(LogQuery{Words: words})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(line, "E-") {
			ids = append(ids, strings.Fields(line)[0])
		}
	}
	return strings.Join(ids, " ")
}

func TestARankedSearchPutsTheBestFitFirst(t *testing.T) {
	f := rankLog(t,
		LogIn{Title: "The kettle is filled by the porter"}, // E-1
		LogIn{Title: "The porter starts at dawn"},          // E-2
		LogIn{Title: "The porter keeps the keys"},          // E-3
		LogIn{Title: "Lamps go out at ten"},                // E-4
	)
	// Any word may match, a rare word counts more than a common one, and an
	// equal fit goes to the newest.
	if got := found(t, f, "PORTER kettle"); got != "E-1 E-3 E-2" {
		t.Fatalf("found %q", got)
	}
	out, _ := f.LogSearchTool(LogQuery{Words: "porter kettle"})
	if !strings.HasPrefix(out, "3 entries match, best first:") || strings.Count(out, "lacks: kettle") != 2 || strings.Contains(out, "lacks: porter") {
		t.Fatalf("lacks: %s", out)
	}
}

func TestARankedSearchFindsAPartOfAName(t *testing.T) {
	f := rankLog(t,
		LogIn{Title: "TestOnlyGreenDoors is slow", Task: "T-12"}, // E-1
		LogIn{Title: "Good doors stay shut", Why: "as in (T-7)"}, // E-2
		LogIn{Title: "We go by the back door"},                   // E-3
	)
	for words, want := range map[string]string{
		"GreenDoors": "E-1",
		"door":       "E-1 E-3 E-2", // the shorter entry fits better
		"go":         "E-3",         // two letters: only the whole word
		"t-12":       "E-1",         // an id stays whole
		"(T-7),":     "E-2",
	} {
		if got := found(t, f, words); got != want {
			t.Errorf("%q found %q, want %q", words, got, want)
		}
	}
	// Only little words: they are searched as written.
	if got := found(t, f, "by"); got != "E-3" {
		t.Errorf("by found %q", got)
	}
}

func TestARankedSearchShowsTextForTheBestEight(t *testing.T) {
	long := strings.Repeat("padding before ", 30) + "the\nwalrus sat " + strings.Repeat("padding after ", 30)
	var in []LogIn
	for i := 1; i <= 25; i++ {
		in = append(in, LogIn{Title: fmt.Sprintf("entry %d", i), Why: long})
	}
	f := rankLog(t, in...)
	out, err := f.LogSearchTool(LogQuery{Words: "walrus"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "25 entries match; the best 20, best first:") || strings.Count(out, "[finding]") != 20 || strings.Count(out, "the walrus sat") != 8 {
		t.Fatalf("out: %s", out)
	}
	lines := strings.Split(out, "\n")
	if text := lines[3]; !strings.HasPrefix(text, "  …") || !strings.HasSuffix(text, "…") || len([]rune(text)) > 170 {
		t.Fatalf("the text: %q", text)
	}
	if !strings.HasSuffix(out, "Ask for an id to read an entry in full.") {
		t.Fatalf("the end: %s", out)
	}
	if out, _ := f.LogSearchTool(LogQuery{Words: "walrus", Limit: 3}); strings.Count(out, "[finding]") != 3 || strings.Count(out, "the walrus sat") != 3 {
		t.Fatalf("limit: %s", out)
	}
	// An id gives the whole entry, with or without words.
	if out, _ := f.LogSearchTool(LogQuery{ID: "E-2", Words: "walrus"}); !strings.Contains(out, strings.TrimSpace(strings.Repeat("padding after ", 30))) {
		t.Fatalf("id: %s", out)
	}
}

func TestASearchWithoutWordsAnswersAsBefore(t *testing.T) {
	why := strings.Repeat("y", 301)
	f := rankLog(t, LogIn{Title: "one"}, LogIn{Title: "two", Why: why})
	day := dayOf(t, f)
	out, _ := f.LogSearchTool(LogQuery{Words: "  "})
	want := "2 entries match, newest first:\n\nE-2 [finding] " + day + ": two (by lead)\n  " + why[:300] +
		"… (ask for the id E-2 to read all of it)\n\nE-1 [finding] " + day + ": one (by lead)"
	if out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
}

func dayOf(t *testing.T, f *Factory) string {
	t.Helper()
	p, err := f.logSearch(LogQuery{})
	if err != nil || len(p.Entries) == 0 {
		t.Fatal(err)
	}
	return p.Entries[0].At[:10]
}

// The retro's search for the owner's refusals is not ranked.
func TestTheRefusalsAreStillEveryWordNewestFirst(t *testing.T) {
	f := rankLog(t,
		// The older one fits the words far better than the newer one.
		LogIn{Kind: "decision", Title: retroNo + "proposal retro", Why: "No to a retro proposal, no retro proposal."},
		LogIn{Kind: "decision", Title: retroNo + "a longer review", Why: strings.Repeat("Reasons given at length. ", 40)},
		LogIn{Kind: "decision", Title: "A proposal to keep the retro"},
		LogIn{Kind: "decision", Title: "Elsewhere", Why: retroNo + "not a refusal"},
	)
	p, err := f.logSearch(LogQuery{Words: strings.TrimSpace(retroNo), Kind: "decision"})
	if err != nil || p.Total != 3 || p.Entries[0].ID != "E-4" {
		t.Fatalf("every word, newest first: %+v %v", p.Entries, err)
	}
	got := f.retroRefusals()
	a, b := strings.Index(got, "(E-2)"), strings.Index(got, "(E-1)")
	if a < 0 || b < a || strings.Contains(got, "E-3") || strings.Contains(got, "E-4") {
		t.Fatalf("refusals: %s", got)
	}
}

func TestARankedSearchOfNotes(t *testing.T) {
	pitest.Use(t)
	f := open(t, project(t, buildOnly, "builder:implement"))
	long := "The kettle and the porter. " + strings.Repeat("More words. ", 20)
	for _, text := range []string{long, "The porter keeps keys."} {
		if _, err := f.AddNote("lead", text); err != nil {
			t.Fatal(err)
		}
	}
	ns := f.SearchNotes("lead", "kettle porter")
	if got := noteIDs(ns); got != "N-1 N-2" {
		t.Fatalf("found %q", got)
	}
	if got := NoteLine(ns[0]); got != "N-1: "+strings.TrimSpace(long) {
		t.Fatalf("whole: %q", got)
	}
	if got := NoteLine(ns[1]); got != "N-2 (lacks: kettle): The porter keeps keys." {
		t.Fatalf("lacks: %q", got)
	}
	if got := noteIDs(f.SearchNotes("lead", "")); got != "N-2 N-1" {
		t.Fatalf("no words: %q", got)
	}
}
