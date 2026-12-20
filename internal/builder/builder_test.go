package builder

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

func newBuilder(t *testing.T) (*Builder, *hub.Hub) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	pitest.Use(t)
	h, err := hub.New(hub.Options{Home: t.TempDir(), Templates: map[string]fs.FS{"starter": os.DirFS("../../templates/starter")}, Order: []string{"starter"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	b, err := New(Options{Hub: h, URL: "http://127.0.0.1:1", Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return b, h
}

var research = Proposal{
	Name: "Notes research", Description: "Compare note apps and write up what to copy.",
	Members: []MemberSpec{
		{Name: "lead", Role: "foreman", Job: "Plans the research and reports to the owner.", Does: "Hand the research to the researcher, then the write-up to the writer."},
		{Name: "researcher", Role: "spec", Job: "Gathers facts with links.", Does: "Find five note apps and list what each does well.", Report: "A list with links."},
		{Name: "writer", Role: "custom", Job: "Writes the report.", Does: "Turn the findings into a one-page report."},
	},
	Stages: []StageSpec{
		{Name: "research", Worker: "researcher", Prompt: "Gather the facts.", Ask: "Is this the right set of apps?"},
		{Name: "write", Worker: "writer", Prompt: "Write the report."},
	},
}

func TestCustomFactoryIsCheckedAndLaunched(t *testing.T) {
	b, h := newBuilder(t)
	c, err := b.Open("factory", "")
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(t.TempDir(), "notes-research")
	p := research
	p.Folder = folder
	if _, err := b.ProposeFactory(c.ID, p); err != nil {
		t.Fatal(err)
	}
	got, _ := b.Get(c.ID)
	if got.Proposal == nil || !got.Proposal.Custom || !got.Proposal.NewFolder || len(got.Proposal.Members) != 3 {
		t.Fatalf("proposal: %+v", got.Proposal)
	}
	id, err := b.Confirm(c.ID, "Notes research", "")
	if err != nil {
		t.Fatal(err)
	}
	f := h.Factory(id)
	if f == nil {
		t.Fatal("no factory launched")
	}
	def := f.Def()
	if def.Foreman != "lead" || def.Workers["writer"] == nil || len(def.Blueprint.Root.Stages) != 2 {
		t.Fatalf("definition: foreman %q, workers %v", def.Foreman, def.Workers)
	}
	sec := factory.ParseSections(def.Workers["researcher"].Prompt)
	if sec["role"] != "Gathers facts with links." || sec["report"] != "A list with links." {
		t.Fatalf("sections: %v", sec)
	}
	if _, err := b.ProposeFactory(c.ID, p); err == nil || !strings.Contains(err.Error(), "already works in") {
		t.Fatalf("a second factory on the same folder: %v", err)
	}
}

func TestProposalProblemsGoBackToTheBuilder(t *testing.T) {
	b, _ := newBuilder(t)
	c, _ := b.Open("factory", "")
	p := research
	p.Folder = t.TempDir()
	p.Members = []MemberSpec{{Name: "Writer", Role: "boss", Does: "x"}}
	p.Stages = []StageSpec{{Name: "write", Worker: "nobody", Prompt: ""}}
	_, err := b.ProposeFactory(c.ID, p)
	if err == nil {
		t.Fatal("a broken team was accepted")
	}
	for _, want := range []string{"foreman", "role: one of", "not one of the members", "needs a prompt", "job"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the problems do not mention %q:\n%v", want, err)
		}
	}
	if got, _ := b.Get(c.ID); got.Proposal != nil {
		t.Fatal("a broken proposal reached the card")
	}
	if _, err := b.ProposeFactory(c.ID, Proposal{Name: "X", Folder: "relative/path", Template: "starter"}); err == nil {
		t.Fatal("a relative folder was accepted")
	}
	if _, err := b.ProposeFactory(c.ID, Proposal{Name: "X", Folder: t.TempDir(), Template: "nope"}); err == nil {
		t.Fatal("an unknown template was accepted")
	}
}

func TestTemplateProposal(t *testing.T) {
	b, _ := newBuilder(t)
	c, _ := b.Open("factory", "")
	if _, err := b.ProposeFactory(c.ID, Proposal{Name: "Notes", Folder: t.TempDir(), Template: "starter"}); err != nil {
		t.Fatal(err)
	}
	got, _ := b.Get(c.ID)
	if got.Proposal.Custom || len(got.Proposal.Members) != 4 || got.Proposal.Members[0].Name != "lead" {
		t.Fatalf("proposal: %+v", got.Proposal)
	}
}

func TestMemberIsAddedToTheFactory(t *testing.T) {
	b, h := newBuilder(t)
	dir := t.TempDir()
	exec.Command("git", "-C", dir, "init", "-q", "-b", "main").Run()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644)
	exec.Command("git", "-C", dir, "add", ".").Run()
	exec.Command("git", "-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "a").Run()
	out, err := h.Create(hub.CreateRequest{Name: "Notes", Project: dir, Template: "starter"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.Open("member", out.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ProposeMember(c.ID, MemberSpec{Name: "builder", Role: "verify", Job: "x", Does: "x"}); err == nil {
		t.Fatal("a member with a taken name was accepted")
	}
	if _, err := b.ProposeMember(c.ID, MemberSpec{Name: "boss", Role: "foreman", Job: "x", Does: "x"}); err == nil {
		t.Fatal("a second foreman was accepted")
	}
	tester := MemberSpec{Name: "tester", Role: "verify", Job: "Writes and runs tests for each change.", Does: "Run the tests and report what fails."}
	if _, err := b.ProposeMember(c.ID, tester); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Confirm(c.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	f := h.Factory(out.ID)
	found := false
	for _, n := range f.MemberNames() {
		found = found || n == "tester"
	}
	if !found {
		t.Fatalf("members: %v", f.MemberNames())
	}
	if _, err := f.Say("tester", "hello", ""); err != nil {
		t.Fatalf("the new member cannot be messaged: %v", err)
	}
}

func TestBuilderStartsReadOnlyWithItsSkills(t *testing.T) {
	b, _ := newBuilder(t)
	c, _ := b.Open("factory", "")
	if err := b.Say(c.ID, "A team to research note apps."); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ := b.Get(c.ID); !got.Thinking {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	got, _ := b.Get(c.ID)
	if got.Thinking || len(got.Messages) < 2 {
		t.Fatalf("no answer: %+v", got)
	}
	args, err := os.ReadFile(filepath.Join(b.dir, "sessions", "fake_builder-"+c.ID+".args.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := string(args)
	for _, want := range []string{`"--tools","read,grep,find,ls,list_templates,inspect_project,propose_factory,propose_member"`, `"--no-skills"`, `builder-tools.ts`, `skills/new-factory`, `skills/new-member`, `"--agent-dir"`} {
		if !strings.Contains(a, want) {
			t.Errorf("the builder's Pi was started without %s: %s", want, a)
		}
	}
	if strings.Contains(a, "write") || strings.Contains(a, "bash") {
		t.Errorf("the builder can write or run commands: %s", a)
	}
}
