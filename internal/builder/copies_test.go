package builder

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

//go:fix inline
func num(n int) *int { return new(n) }

// tenWorkers is "a lead and 10 workers": one member that runs as copies. Its
// role is not implement, which alone used to set the tasks run at once.
func tenWorkers(folder string, highest int) Proposal {
	return Proposal{
		Name: "Ten", Folder: folder,
		Members: []MemberSpec{
			{Name: "lead", Role: "foreman", Job: "Hands work out.", Who: "You hand work out.", Does: "Hand each piece to a worker.", Never: "Do no piece yourself.", Report: "What is done.", Done: "Each piece is in."},
			{Name: "worker", Role: "custom", Job: "Does one piece of the work.", Who: "You do one piece.", Does: "Do the piece you are given.", Never: "Do no other piece.", Report: "What you did.", Done: "The piece can be read."},
		},
		Stages: []StageSpec{{Name: "work", Worker: "worker", Prompt: "Do the piece."}},
		Copies: []CopySpec{{Name: "worker", Highest: new(highest)}},
	}
}

func card(t *testing.T, b *Builder, id string) map[string]string {
	t.Helper()
	got, _ := b.Get(id)
	out := map[string]string{}
	for _, m := range got.Proposal.Members {
		out[m.Name] = fmt.Sprintf("%d-%d", m.Lowest, m.Highest)
	}
	return out
}

func TestACustomTeamWithCopies(t *testing.T) {
	b, h := newBuilder(t)
	c, _ := b.Open("factory")
	p := tenWorkers(filepath.Join(t.TempDir(), "ten"), 10)
	said, err := b.ProposeFactory(c.ID, p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "starts copies as work waits") {
		t.Errorf("the builder is not told to explain copies: %s", said)
	}
	if got := card(t, b, c.ID); got["lead"] != "1-1" || got["worker"] != "1-10" {
		t.Fatalf("card: %v", got)
	}
	if got, _ := b.Get(c.ID); got.Proposal.Cap != 11 {
		t.Fatalf("cap on the card: %d", got.Proposal.Cap)
	}
	if p.Members[1].Highest != 0 || p.Members[0].Does != "Hand each piece to a worker." {
		t.Fatalf("the caller's members were changed: %+v", p.Members)
	}
	made, err := b.Confirm(c.ID, "Ten", "")
	if err != nil {
		t.Fatal(err)
	}
	f := h.Factory(made.ID)
	if w := f.Def().Workers["worker"]; w.Lowest != 1 || w.Highest != 10 {
		t.Fatalf("launched with %d to %d", w.Lowest, w.Highest)
	}
	if cp := f.Config().TeamCap; cp == nil || *cp != 11 {
		t.Fatalf("team cap: %v", cp)
	}
	// The Lead is told once, by rig-roll: its own words are the proposal's.
	if does := factory.ParseSections(f.Def().Workers["lead"].Prompt)["does"]; does != "Hand each piece to a worker." {
		t.Fatalf("the Lead's own words: %s", does)
	}
	if _, err := f.SayWithMarks("lead", "hello", "", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(f.Project, ".rig-roll", "run", "lead.prompt.md")
	var prompt []byte
	for end := time.Now().Add(15 * time.Second); len(prompt) == 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		prompt, _ = os.ReadFile(file)
	}
	if !strings.Contains(string(prompt), "## Splitting work to go faster") {
		t.Fatalf("the Lead is not told to split work: %s", prompt)
	}
}

func TestATemplateWithOtherNumbers(t *testing.T) {
	b, h := newBuilder(t)
	c, _ := b.Open("factory")
	folder := filepath.Join(t.TempDir(), "x")
	if _, err := b.ProposeFactory(c.ID, Proposal{Name: "Ten builders", Folder: folder, Template: "starter",
		Copies: []CopySpec{{Name: "builder", Highest: new(10)}}}); err != nil {
		t.Fatal(err)
	}
	if got := card(t, b, c.ID); got["builder"] != "1-10" || got["analyst"] != "1-2" || got["lead"] != "1-1" {
		t.Fatalf("card: %v", got)
	}
	made, err := b.Confirm(c.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if cp := h.Factory(made.ID).Config().TeamCap; cp == nil || *cp != 15 {
		t.Fatalf("team cap: %v", cp)
	}
}

func TestSixCopiesOrFewerKeepTheDefaultCap(t *testing.T) {
	b, h := newBuilder(t)
	c, _ := b.Open("factory")
	if _, err := b.ProposeFactory(c.ID, tenWorkers(filepath.Join(t.TempDir(), "x"), 5)); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.Get(c.ID); got.Proposal.Cap != 0 {
		t.Fatalf("cap on the card: %d", got.Proposal.Cap)
	}
	made, err := b.Confirm(c.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if cp := h.Factory(made.ID).Config().TeamCap; cp != nil {
		t.Fatalf("team cap: %d", *cp)
	}
}

func TestRefusedNumbers(t *testing.T) {
	b, _ := newBuilder(t)
	c, _ := b.Open("factory")
	folder := filepath.Join(t.TempDir(), "x")
	for want, copies := range map[string][]CopySpec{
		`no member "tester"`:              {{Name: "tester", Highest: new(2)}},
		"twice":                           {{Name: "builder", Highest: new(2)}, {Name: "builder", Highest: new(3)}},
		"the Lead is always one":          {{Name: "lead", Highest: new(2)}},
		"highest must be at least 1":      {{Name: "builder", Highest: new(0)}},
		"lowest must be 0 or more":        {{Name: "builder", Lowest: new(-1)}},
		"highest must be at least lowest": {{Name: "builder", Lowest: new(5)}},
	} {
		_, err := b.ProposeFactory(c.ID, Proposal{Name: "X", Folder: folder, Template: "starter", Copies: copies})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if got, _ := b.Get(c.ID); got.Proposal != nil {
		t.Fatal("a refused proposal reached the card")
	}
}

// An earlier team's definition in the folder is used as it is, and the owner
// is told when its numbers are not the card's.
func TestAnEarlierTeamsNumbersAreSaid(t *testing.T) {
	b, h := newBuilder(t)
	c, _ := b.Open("factory")
	folder := filepath.Join(t.TempDir(), "x")
	if _, err := b.ProposeFactory(c.ID, tenWorkers(folder, 2)); err != nil {
		t.Fatal(err)
	}
	made, err := b.Confirm(c.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Remove(made.ID); err != nil {
		t.Fatal(err)
	}
	c, _ = b.Open("factory")
	if _, err := b.ProposeFactory(c.ID, tenWorkers(folder, 10)); err != nil {
		t.Fatal(err)
	}
	made, err = b.Confirm(c.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !made.Reused || !strings.Contains(strings.Join(made.Notes, " "), "differ from the card") {
		t.Fatalf("notes: %v", made.Notes)
	}
}

// A launched team of a Lead and one member with highest 10 runs ten copies
// when ten tasks wait.
func TestTenTasksStartTenCopies(t *testing.T) {
	b, h := newBuilder(t)
	c, _ := b.Open("factory")
	folder := filepath.Join(t.TempDir(), "ten")
	if _, err := b.ProposeFactory(c.ID, tenWorkers(folder, 10)); err != nil {
		t.Fatal(err)
	}
	pitest.Use(t, pitest.Rule{Match: `Stage "work"`, Reply: "Done.", DelayMs: 120000})
	made, err := b.Confirm(c.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folder, ".git")); err != nil {
		t.Fatal(err)
	}
	f := h.Factory(made.ID)
	for i := range 10 {
		if _, err := f.Say("lead", fmt.Sprintf("Make part %d", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	busy := 0
	for deadline := time.Now().Add(3 * time.Minute); busy < 10 && time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		busy = 0
		for copy, task := range f.BusyWith() {
			if strings.HasPrefix(copy, "worker-") && task != "" {
				busy++
			}
		}
	}
	if busy != 10 {
		t.Fatalf("%d of 10 workers busy: %v; scaling: %+v", busy, f.BusyWith(), f.Scale().Entries)
	}
}
