package main

import (
	"io/fs"
	"strings"
	"testing"

	"rigroll/internal/ofs"
)

// The template "Lead and workers" stands right after Starter team, with a
// Lead that has no tool to edit files and one Worker that scales 1 to 2.
func TestTheLeadAndWorkersTemplate(t *testing.T) {
	t.Setenv("RIGROLL_HOME", t.TempDir())
	h, err := newHub("")
	if err != nil {
		t.Fatal(err)
	}
	list := h.Templates()
	if len(list) < 2 || list[1].ID != "workers" || list[1].Name != "Lead and workers" {
		t.Fatalf("templates: %+v", list)
	}
	if got := strings.Join(list[1].Roles, " "); got != "lead worker" {
		t.Fatalf("seats: %q", got)
	}
	def, err := ofs.Load(h.TemplateDir("workers"))
	if err != nil {
		t.Fatal(err)
	}
	if w := def.Workers["worker"]; w.Lowest != 1 || w.Highest != 2 || w.Role != "implement" {
		t.Fatalf("worker: %d to %d, %s", w.Lowest, w.Highest, w.Role)
	}
	if def.Workers["lead"].Role != "foreman" || len(def.Blueprint.Root.Stages) != 1 || def.Blueprint.Root.Stages[0].Worker != "worker" {
		t.Fatalf("lead or stages: %+v", def.Blueprint.Root)
	}
	b, err := fs.ReadFile(templatesFS, "templates/workers/workers/lead/worker.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "tools: [read, grep, find, ls]\n") || !strings.Contains(string(b), "extras: [writing, web, shell]\n") {
		t.Fatalf("the Lead's tools:\n%s", b)
	}
	if !strings.Contains(usage, "workers (Lead and workers)") {
		t.Fatal("the help text does not offer the template")
	}
}
