package factory

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func stepsIn(c MemberChoices, id string) string {
	i := slices.IndexFunc(c.Members, func(m MemberChoice) bool { return m.ID == id })
	if i < 0 {
		return "not offered"
	}
	return c.Members[i].After
}

func TestAReadyMadeMemberJoinsWithItsStage(t *testing.T) {
	dir := fromTemplate(t, "../../templates/starter")
	f := open(t, dir)
	c := f.MemberChoices()
	if a, b, p := stepsIn(c, "tester"), stepsIn(c, "researcher"), stepsIn(c, "skeptic"); a != "build" || b != "" || p != "understand" || c.After != "build" {
		t.Fatalf("tester after %q, researcher after %q, skeptic after %q, own after %q", a, b, p, c.After)
	}
	id, err := f.AddMember(NewMember{Name: "Tester", Template: "tester", After: "build"})
	if err != nil || id != "tester" {
		t.Fatalf("%q %v", id, err)
	}
	if got := flow(f); got != "start>understand understand>build build>test test>review review>build" {
		t.Fatal(got)
	}
	m := f.Member("tester")
	if m == nil || m.Kind != "verify" {
		t.Fatalf("member %+v", m)
	}
	// The next one stands after the first, still before the review.
	if got := stepsIn(f.MemberChoices(), "security-reviewer"); got != "test" {
		t.Fatalf("security after %q", got)
	}
	if _, err := f.AddMember(NewMember{Name: "tester", Template: "tester", After: "build"}); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("twice: %v", err)
	}
	// One more of the same kind, with a job of its own and a number that is
	// not taken for a copy's.
	id, err = f.AddMember(NewMember{Name: "Tester 2", Template: "tester", Job: "Try it on a slow line", After: ""})
	if err != nil || id != "tester2" || f.MemberName(id) != "Tester 2" {
		t.Fatalf("%q %q %v", id, f.MemberName(id), err)
	}
	if got := flow(f); !strings.HasPrefix(got, "start>test-2 test-2>understand") {
		t.Fatal(got)
	}
	b, _ := os.ReadFile(filepath.Join(DefDir(dir), "workers", "tester2", "worker.md"))
	if !strings.Contains(string(b), "Try it on a slow line") || strings.Contains(string(b), "x-member") {
		t.Fatalf("%s", b)
	}

	if _, err := f.RemoveMember("tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.RemoveMember("tester2"); err != nil {
		t.Fatal(err)
	}
	if got := flow(f); got != "start>understand understand>build build>review review>build" || len(f.MemberNames()) != 4 {
		t.Fatal(got, f.MemberNames())
	}
	if _, err := f.AddMember(NewMember{Name: "Tester", Template: "tester", After: "build"}); err != nil {
		t.Fatalf("again: %v", err)
	}
}

func TestAMemberOfTheOwnersOwn(t *testing.T) {
	f := open(t, fromTemplate(t, "../../templates/starter"))
	for _, in := range []NewMember{{Name: "Poet", After: "build"}, {Job: "Rhymes", After: "build"}, {Name: "!!", Job: "x", After: "build"}, {Name: "Poet", Job: "x", After: "review"}, {Name: "Poet", Job: "x", After: "nowhere"}, {Name: "Poet", Template: "poet", After: "build"}} {
		before := definition(t, f.Project)
		if _, err := f.AddMember(in); err == nil {
			t.Fatalf("%+v was taken", in)
		}
		if definition(t, f.Project) != before || len(f.MemberNames()) != 4 {
			t.Fatalf("%+v left something", in)
		}
	}
	if _, err := f.AddMember(NewMember{Name: "Poet", Job: "Check the rhymes", After: "build"}); err != nil {
		t.Fatal(err)
	}
	if w := f.Def().Workers["poet"]; w.Role != "custom" || !strings.Contains(w.Prompt, "Check the rhymes") {
		t.Fatalf("%+v", w)
	}
	if _, err := f.AddMember(NewMember{Name: "Printer", Job: "Print it", After: "poet", Changes: true}); err != nil {
		t.Fatal(err)
	}
	if w := f.Def().Workers["printer"]; w.Role != "implement" {
		t.Fatalf("%+v", w)
	}
	if got := f.implementStage().Name; got != "build" {
		t.Fatalf("the build stage is now %s", got)
	}
}

// A research team changes no files, and its check stays the last stage.
func TestAResearchTeamGetsOnlyReaders(t *testing.T) {
	f := open(t, fromTemplate(t, "../../templates/research"))
	c := f.MemberChoices()
	for _, m := range c.Members {
		if m.Changes || slices.Contains(m.Extras, "shell") {
			t.Errorf("%s is offered", m.ID)
		}
	}
	if len(c.Members) == 0 || !c.Report {
		t.Fatalf("%+v", c)
	}
	root := f.Def().Blueprint.Root
	last := root.Stages[len(root.Stages)-1].Name
	if slices.ContainsFunc(c.Spots, func(s Spot) bool { return s.After == last }) {
		t.Fatalf("a member may come after %s", last)
	}
	if _, err := f.AddMember(NewMember{Name: "Tester", Template: "tester"}); err == nil {
		t.Fatal("a tester joined")
	}
	if _, err := f.AddMember(NewMember{Name: "Fact checker", Template: "fact-checker", After: stepsIn(c, "fact-checker")}); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveMemberTakesItsStageOrNothing(t *testing.T) {
	f := open(t, fromTemplate(t, "../../templates/starter"))
	before := definition(t, f.Project)
	for name, want := range map[string]string{"lead": "leads the team", "builder": "by condition", "nobody": "no member"} {
		if _, err := f.RemoveMember(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if definition(t, f.Project) != before {
		t.Fatal("a refusal changed the definition")
	}
	if _, err := f.RemoveMember("reviewer"); err != nil {
		t.Fatal(err)
	}
	if got := flow(f); got != "start>understand understand>build build>end" {
		t.Fatal(got)
	}
}

// Every ready-made member can join the teams rig-roll offers.
func TestEveryReadyMadeMemberFitsTheTemplates(t *testing.T) {
	for _, tpl := range []string{"starter", "workers", "debug", "solo", "research"} {
		f := open(t, fromTemplate(t, "../../templates/"+tpl))
		for _, m := range f.MemberChoices().Members {
			name := m.Name
			if f.Member(seatSlug(name)) != nil {
				name += " 2" // as the page offers it
			}
			if _, err := f.AddMember(NewMember{Name: name, Template: m.ID, After: m.After}); err != nil {
				t.Errorf("%s in %s: %v", m.ID, tpl, err)
				continue
			}
			if _, err := f.RemoveMember(seatSlug(name)); err != nil {
				t.Errorf("%s out of %s: %v", m.ID, tpl, err)
			}
		}
	}
}
