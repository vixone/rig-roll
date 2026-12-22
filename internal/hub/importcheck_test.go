package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// specFolder writes a 0.1 spec folder with a Lead and a Builder and the
// given blueprint lines (none for no blueprint).
func specFolder(t *testing.T, blueprint string) string {
	t.Helper()
	dir := t.TempDir()
	yaml := "schemaVersion: \"0.1\"\nname: Spec\nrepositories:\n  - owner: any\n    name: any\nworkerDefaults:\n  model: included\n" + blueprint
	if err := os.WriteFile(filepath.Join(dir, "factory.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"lead:foreman", "builder:implement"} {
		name, role, _ := strings.Cut(w, ":")
		os.MkdirAll(filepath.Join(dir, "workers", name), 0o755)
		os.WriteFile(filepath.Join(dir, "workers", name, "worker.md"), []byte("---\nworkerRole: "+role+"\n---\n## Role\n\nYou are "+name+".\n"), 0o644)
	}
	return dir
}

func TestImportRefusesATeamThatCannotStart(t *testing.T) {
	pitest.Use(t, pitest.Rule{Match: "", Reply: "ok"})
	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	nested, _ := filepath.Abs(filepath.Join("..", "ofs", "testdata", "import", "v1alpha1"))
	for _, c := range []struct{ name, spec, want string }{
		{"no blueprint", specFolder(t, ""), "The factory has no blueprint with a start, so rig-roll does not know who goes first."},
		{"nested stage", nested, `The stage "deliver" has stages inside it. rig-roll cannot run nested stages; flatten them into one list.`},
	} {
		t.Run(c.name, func(t *testing.T) {
			project := t.TempDir()
			out, err := h.Create(CreateRequest{Name: "Warp", Project: project, SpecDir: c.spec})
			if out != nil || err == nil || err.Error() != c.want {
				t.Fatalf("got %+v, %v; want the sentence %q", out, err, c.want)
			}
			if n := len(h.Entries()); n != 0 {
				t.Fatalf("%d teams registered", n)
			}
			if left, _ := os.ReadDir(project); len(left) != 0 {
				t.Fatalf("the project holds %v", left)
			}
		})
	}

	t.Run("hooks and shared parts", func(t *testing.T) {
		shared, _ := filepath.Abs(filepath.Join("..", "ofs", "testdata", "import", "v020"))
		project := t.TempDir()
		_, err := h.Create(CreateRequest{Name: "Hooks", Project: project, SpecDir: shared})
		if err == nil {
			t.Fatal("the team was made")
		}
		for _, want := range []string{"/etc/factory/hooks", "acme/checker", "imports/acme.yaml", "acme/reviewer"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%q is not named: %v", want, err)
			}
		}
		if left, _ := os.ReadDir(project); len(left) != 0 || len(h.Entries()) != 0 {
			t.Fatalf("the project holds %v, %d teams registered", left, len(h.Entries()))
		}
	})

	// A folder that can start imports as it does today.
	project := t.TempDir()
	out, err := h.Create(CreateRequest{Name: "Good", Project: project, SpecDir: specFolder(t, "blueprint:\n  worker: lead\n"+oneStage)})
	if err != nil || out == nil || out.ID != "good" {
		t.Fatalf("got %+v, %v", out, err)
	}
	if n := len(h.Entries()); n != 1 {
		t.Fatalf("%d teams registered", n)
	}
	if _, err := os.Stat(filepath.Join(factory.DefDir(project), "factory.yaml")); err != nil {
		t.Fatal(err)
	}
	if h.Factory("good") == nil {
		t.Fatal("the team did not open")
	}
}

// A definition already in the project is used as it is, so one that cannot
// start is registered and keeps the sentence that says so.
func TestAReusedDefinitionThatCannotStartKeepsTheRegisteredSentence(t *testing.T) {
	pitest.Use(t, pitest.Rule{Match: "", Reply: "ok"})
	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	project := t.TempDir()
	def := factory.DefDir(project)
	os.MkdirAll(filepath.Dir(def), 0o755)
	if err := os.Rename(specFolder(t, ""), def); err != nil {
		t.Fatal(err)
	}
	out, err := h.Create(CreateRequest{Name: "Old", Project: project})
	if err == nil || !strings.HasPrefix(err.Error(), "The factory was registered, but it cannot start: ") || out == nil || !out.Reused {
		t.Fatalf("got %+v, %v", out, err)
	}
}
