package builder

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

// newBuilder is a hub with one template, starter unless another is named, and
// its builder.
func newBuilder(t *testing.T, template ...string) (*Builder, *hub.Hub) {
	t.Helper()
	id := append(template, "starter")[0]
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	pitest.Use(t)
	h, err := hub.New(hub.Options{Home: t.TempDir(), Templates: map[string]fs.FS{id: os.DirFS("../../templates/" + id)}, Order: []string{id}})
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
		member("lead", "foreman"),
		{Name: "researcher", Role: "spec", Job: "Gathers facts with links.", Who: "Gathers facts with links.", Does: "Find five note apps and list what each does well.", Never: "Do not write the report.", Report: "A list with links.", Done: "Five apps, each with a link."},
		member("writer", "custom"),
	},
	Stages: []StageSpec{
		{Name: "research", Worker: "researcher", Prompt: "Gather the facts.", Ask: "Is this the right set of apps?"},
		{Name: "write", Worker: "writer", Prompt: "Write the report."},
	},
}

func TestCustomFactoryIsCheckedAndLaunched(t *testing.T) {
	b, h := newBuilder(t)
	c, err := b.Open("factory")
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
	if got.Proposal == nil || !got.Proposal.Custom || got.Folder != folder || len(got.Proposal.Members) != 3 {
		t.Fatalf("proposal: %+v", got.Proposal)
	}
	made, err := b.Confirm(c.ID, "Notes research", "")
	if err != nil {
		t.Fatal(err)
	}
	f := h.Factory(made.ID)
	if f == nil {
		t.Fatal("no factory launched")
	}
	def := f.Def()
	if def.Foreman != "lead" || def.Workers["writer"] == nil || len(def.Blueprint.Root.Stages) != 2 {
		t.Fatalf("definition: foreman %q, workers %v", def.Foreman, def.Workers)
	}
	data, err := os.ReadFile(filepath.Join(factory.DefDir(folder), "factory.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"schemaVersion: 0.2.0\n", "repositories: []\n", "workerDefaults: {}\n"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("factory.yaml lacks %q:\n%s", want, data)
		}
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
	c, _ := b.Open("factory")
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
	// A new role gets into a team only through a template or the team's spec
	// file: there is no Add member dialog.
	if _, err := b.Open("member"); err == nil {
		t.Fatal("an Add member dialog was opened")
	}
	c, _ := b.Open("factory")
	if _, err := b.ProposeFactory(c.ID, Proposal{Name: "Notes", Folder: t.TempDir(), Template: "starter"}); err != nil {
		t.Fatal(err)
	}
	got, _ := b.Get(c.ID)
	if got.Proposal.Custom || len(got.Proposal.Members) != 4 || got.Proposal.Members[0].Name != "lead" {
		t.Fatalf("proposal: %+v", got.Proposal)
	}
}

func TestBuilderStartsReadOnlyWithItsSkills(t *testing.T) {
	b, _ := newBuilder(t)
	c, _ := b.Open("factory")
	if got := say(t, b, c.ID, "A team to research note apps."); len(got.Messages) < 2 {
		t.Fatalf("no answer: %+v", got)
	}
	args, err := os.ReadFile(filepath.Join(b.dir, "sessions", "fake_builder-"+c.ID+".args.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := string(args)
	for _, want := range []string{`"--tools","read,grep,find,ls,list_templates,inspect_project,set_folder,propose_factory"`, `"--no-skills"`, `builder-tools.ts`, `skills/new-factory`, `"--agent-dir"`} {
		if !strings.Contains(a, want) {
			t.Errorf("the builder's Pi was started without %s: %s", want, a)
		}
	}
	if strings.Contains(a, "write") || strings.Contains(a, "bash") {
		t.Errorf("the builder can write or run commands: %s", a)
	}
}
