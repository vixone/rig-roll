package hub

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
)

// An exported team imported into a new project keeps rig-roll's own
// settings: copies per role on a worker and leadRoutes on the factory.
func TestAnExportedTeamComesBackWithItsOwnSettings(t *testing.T) {
	pitest.Use(t)
	project := defined(t, false)
	def := factory.DefDir(project)
	if err := ofs.SetScale(def, "builder", 2, 4); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(def, "factory.yaml")
	data, _ := os.ReadFile(manifest)
	os.WriteFile(manifest, append(data, "x-rig-roll:\n  leadRoutes: ask\n"...), 0o644)

	out := filepath.Join(t.TempDir(), "team")
	if err := Export(project, out); err != nil {
		t.Fatal(err)
	}

	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	fresh := t.TempDir()
	got, err := h.Create(CreateRequest{Name: "Again", Project: fresh, SpecDir: out})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range got.Dropped {
		if strings.Contains(line, "x-rig-roll") {
			t.Errorf("the import report names x-rig-roll: %s", line)
		}
	}
	f, err := ofs.Load(factory.DefDir(fresh))
	if err != nil {
		t.Fatal(err)
	}
	if !f.AskLead {
		t.Error("x-rig-roll.leadRoutes: ask was lost")
	}
	if b := f.Workers["builder"]; b.Lowest != 2 || b.Highest != 4 {
		t.Errorf("builder's x-rig-roll.scale is %d..%d, want 2..4", b.Lowest, b.Highest)
	}
}

// A folder whose x-rig-roll Load refuses stops the import with Load's own
// sentence, and the project is left as it was.
func TestAnImportWithABadOwnSettingWritesNothing(t *testing.T) {
	pitest.Use(t)
	src := factory.DefDir(defined(t, false))
	manifest := filepath.Join(src, "factory.yaml")
	data, _ := os.ReadFile(manifest)
	os.WriteFile(manifest, append(data, "x-rig-roll:\n  leadRoutes: sometimes\n"...), 0o644)
	_, err := ofs.Load(src)
	var inv *ofs.InvalidError
	if !errors.As(err, &inv) || len(inv.Problems) != 1 {
		t.Fatalf("Load: %v", err)
	}
	sentence := inv.Problems[0].Message

	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	fresh := t.TempDir()
	_, err = h.Create(CreateRequest{Name: "Bad", Project: fresh, SpecDir: src})
	if err == nil || !strings.Contains(err.Error(), sentence) {
		t.Fatalf("Create said %v, not Load's %q", err, sentence)
	}
	if left, _ := os.ReadDir(fresh); len(left) != 0 {
		t.Fatalf("the project holds %v", left)
	}
	if len(h.Entries()) != 0 {
		t.Fatal("the factory was registered")
	}
}

// The small route, auto mode and leadRoutes go out with an export and come
// back with the import, which says that auto mode is on.
func TestAnExportedTeamKeepsItsSwitches(t *testing.T) {
	pitest.Use(t)
	project := defined(t, false)
	manifest := filepath.Join(factory.DefDir(project), "factory.yaml")
	data, _ := os.ReadFile(manifest)
	os.WriteFile(manifest, append(data, "x-rig-roll:\n  leadRoutes: ask\n"...), 0o644)
	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	made, err := h.Create(CreateRequest{Name: "First", Project: project})
	if err != nil {
		t.Fatal(err)
	}
	if len(made.Notes) != 0 {
		t.Fatalf("notes without auto mode: %q", made.Notes)
	}
	route, auto := false, true
	if err := h.Factory(made.ID).PatchConfig(factory.ConfigPatch{Route: &route, Auto: &auto}); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "team")
	if err := Export(project, out); err != nil {
		t.Fatal(err)
	}
	fresh := t.TempDir()
	got, err := h.Create(CreateRequest{Name: "Again", Project: fresh, SpecDir: out})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Notes) != 1 || !strings.HasPrefix(got.Notes[0], "Auto mode is on") {
		t.Fatalf("notes: %q", got.Notes)
	}
	f := h.Factory(got.ID)
	if s, def := f.Summary(), f.Def(); s.Route || !s.Auto || def.SmallRoute || !def.Auto || !def.AskLead {
		t.Fatalf("team: small route %v, auto %v; folder: %v, %v, ask %v", s.Route, s.Auto, def.SmallRoute, def.Auto, def.AskLead)
	}
}
