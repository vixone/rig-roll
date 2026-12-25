package builder

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/ofs"
)

// member is a proposed member with every section filled.
func member(name, role string) MemberSpec {
	return MemberSpec{Name: name, Role: role, Job: "Does its part.", Who: "You are the " + name + ".", Does: "Do the " + name + "'s part.",
		Never: "Do not do another's part.", Report: "What was done.", Done: "It can be checked."}
}

// codeTeam is a team for the code folder dir: a researcher, a builder and a
// reviewer who can send the work back.
func codeTeam(t *testing.T) Proposal {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module shop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return Proposal{Name: "Shop", Folder: dir, Facts: "Go. Test with `go test ./...`.",
		Members: []MemberSpec{member("lead", "foreman"), member("researcher", "spec"), member("builder", "implement"), member("reviewer", "review")},
		Stages: []StageSpec{
			{Name: "plan", Worker: "researcher", Prompt: "Plan it."},
			{Name: "build", Worker: "builder", Prompt: "Build it."},
			{Name: "review", Worker: "reviewer", Prompt: "Review it.", Back: "build"},
		}}
}

// propose puts p on a new dialog's card and loads the written folder.
func propose(t *testing.T, b *Builder, p Proposal) (*Proposal, *ofs.Factory) {
	t.Helper()
	c, _ := b.Open("factory")
	if _, err := b.ProposeFactory(c.ID, p); err != nil {
		t.Fatal(err)
	}
	got, _ := b.Get(c.ID)
	spec, _ := b.Proposed(c.ID)
	def, err := ofs.Load(spec)
	if err != nil {
		t.Fatal(err)
	}
	return got.Proposal, def
}

func seatIs(t *testing.T, def *ofs.Factory, name, tools, extras, tier string) {
	t.Helper()
	gotTools, gotExtras := factory.Seat(def.Workers[name])
	have := "all"
	if gotTools != nil {
		have = strings.Join(gotTools, " ")
	}
	ext, _ := def.Workers[name].Front["x-rig-roll"].(map[string]any)
	gotTier, _ := ext["tier"].(string)
	if have != tools || strings.Join(gotExtras, " ") != extras || gotTier != tier {
		t.Errorf("%s: tools %q, extras %q, tier %q; want %q, %q, %q", name, have, gotExtras, gotTier, tools, extras, tier)
	}
}

const reads = "read grep find ls"

func TestEachSeatGetsItsToolsAndAReviewSendsBack(t *testing.T) {
	b, h := newBuilder(t)
	p := codeTeam(t)
	card, def := propose(t, b, p)
	seatIs(t, def, "lead", reads, "writing web shell", "strong")
	seatIs(t, def, "researcher", reads, "git web", "")
	seatIs(t, def, "builder", "all", "web", "")
	seatIs(t, def, "reviewer", reads, "git web shell", "review")
	review := def.Blueprint.Root.Stages[2]
	var to []string
	for _, e := range review.To {
		to = append(to, e.Stage+": "+e.When)
	}
	if len(to) != 2 || !strings.HasPrefix(to[0], "build: ") || !strings.HasPrefix(to[1], "end: ") || !strings.Contains(to[0], "changes needed") {
		t.Fatalf("review goes to %q", to)
	}
	if !strings.Contains(review.Prompt, "`VERDICT: changes needed`") {
		t.Errorf("the review stage asks for no verdict: %s", review.Prompt)
	}
	for name, w := range def.Workers {
		if got := factory.ParseSections(w.Prompt)["facts"]; got != p.Facts {
			t.Errorf("%s's project facts: %q", name, got)
		}
	}
	if got := factory.ParseSections(def.Workers["reviewer"].Prompt)["role"]; got != "You are the reviewer." {
		t.Errorf("role: %q", got)
	}
	// The card holds what the owner opens and reads.
	r := card.Members[3]
	if r.Name != "reviewer" || r.Job != "Does its part." || r.Prompt != def.Workers["reviewer"].Prompt || !slices.Equal(r.Tools, factory.ReadOnlyTools) ||
		!slices.Equal(r.Extras, []string{"git", "web", "shell"}) || len(r.Steps) != 1 || r.Steps[0].Name != "review" || r.Steps[0].Back != "build" || r.Steps[0].Prompt != review.Prompt {
		t.Errorf("the card's reviewer: %+v", r)
	}
	if card.Members[2].Tools != nil {
		t.Errorf("a member with all tools has a list on the card: %q", card.Members[2].Tools)
	}

	c, _ := b.Open("factory")
	if _, err := b.ProposeFactory(c.ID, p); err != nil {
		t.Fatal(err)
	}
	made, err := b.Confirm(c.ID, "Shop", "")
	if err != nil {
		t.Fatal(err)
	}
	launched := h.Factory(made.ID).Def()
	seatIs(t, launched, "reviewer", reads, "git web shell", "review")
	if len(launched.Blueprint.Root.Stages[2].To) != 2 || factory.ParseSections(launched.Workers["builder"].Prompt)["facts"] != p.Facts {
		t.Fatal("the launched team lacks the way back or the facts")
	}
}

func TestToolsAndExtrasAsGiven(t *testing.T) {
	b, _ := newBuilder(t)
	p := codeTeam(t)
	p.Members[0].Extras = []string{"git"}
	p.Members[1].Extras = []string{}
	p.Members[1].Tools = []string{"read", "bash"}
	p.Members[2].Extras = []string{"web", "checks"}
	_, def := propose(t, b, p)
	seatIs(t, def, "lead", reads, "git writing web shell", "strong")
	seatIs(t, def, "researcher", "read bash", "", "")
	seatIs(t, def, "builder", "all", "checks web", "")
}

func TestAResultTeamEndsInAReport(t *testing.T) {
	b, h := newBuilder(t)
	lead := member("lead", "foreman")
	lead.Done = "The result answers the question.\n\n- Always: every line has its link."
	p := Proposal{Name: "Prices", Folder: t.TempDir(), Result: true,
		Members:  []MemberSpec{lead, member("researcher", "custom"), member("checker", "review")},
		Stages:   []StageSpec{{Name: "search", Worker: "researcher", Prompt: "Search."}, {Name: "check", Worker: "checker", Prompt: "Check.", Back: "search"}},
		Schedule: &Schedule{Schedule: factory.Schedule{Text: "Find it.", Kind: "daily", At: "08:00"}},
	}
	_, def := propose(t, b, p)
	if !def.Report || !def.Auto || def.SmallRoute || def.AskLead {
		t.Fatalf("report %v, auto %v, small route %v, ask lead %v", def.Report, def.Auto, def.SmallRoute, def.AskLead)
	}
	seatIs(t, def, "lead", reads, "", "strong")
	seatIs(t, def, "researcher", reads, "web", "")
	seatIs(t, def, "checker", reads, "web", "review")

	p.Schedule = nil
	p.Folder = t.TempDir()
	if _, def = propose(t, b, p); def.Auto {
		t.Fatal("auto mode with no schedule")
	}
	if h.WebReady() {
		return
	}
	c, _ := b.Open("factory")
	if said, _ := b.ProposeFactory(c.ID, p); !strings.Contains(said, "Install web search") {
		t.Errorf("web search is not asked for: %s", said)
	}
}

func TestATemplateGetsTheFactsAndShowsItsPrompts(t *testing.T) {
	b, _ := newBuilder(t)
	card, def := propose(t, b, Proposal{Name: "Notes", Folder: t.TempDir(), Template: "starter", Facts: "A Python program."})
	for name, w := range def.Workers {
		if got := factory.ParseSections(w.Prompt)["facts"]; got != "A Python program." {
			t.Errorf("%s's project facts: %q", name, got)
		}
	}
	for _, m := range card.Members {
		if m.Prompt != def.Workers[m.Name].Prompt || (m.Name != "lead" && len(m.Steps) == 0) {
			t.Errorf("the card's %s: %+v", m.Name, m)
		}
	}
}

func TestInspectShowsHowTheProjectIsBuilt(t *testing.T) {
	b, _ := newBuilder(t)
	dir := t.TempDir()
	for name, text := range map[string]string{
		"README.md":    "A shop.\n",
		"AGENTS.md":    "Run make check.\n",
		"package.json": `{"scripts": {"test": "vitest run", "build": "vite build"}}`,
		"Makefile":     "X := 1\n.PHONY: check\ncheck: lint\n\tgo test ./...\nlint:\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := b.Inspect(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"A shop.", "Run make check.", "test: vitest run", "build: vite build", "Makefile targets: check, lint\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("inspect does not show %q:\n%s", want, got)
		}
	}
}
