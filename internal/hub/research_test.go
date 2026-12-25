package hub

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A research team is made only when web search is there; until then the
// preview gives the install's row and Create writes nothing.
func TestAResearchTeamNeedsWebSearch(t *testing.T) {
	pi := t.TempDir()
	t.Setenv("RIGROLL_OWNER_PI", pi)
	models := filepath.Join(t.TempDir(), "models.json")
	offers(t, models, both...)
	t.Setenv("FAKEPI_MODELS", models)
	pitest.Use(t)
	h, err := New(Options{Home: t.TempDir(), Order: []string{"starter", "research"}, Templates: map[string]fs.FS{
		"starter": os.DirFS("../../templates/starter"), "research": os.DirFS("../../templates/research")}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	project := filepath.Join(t.TempDir(), "vacuum")
	req := CreateRequest{Name: "Vacuum", Template: "research", Project: project}

	p, err := h.Preview(req)
	if err != nil {
		t.Fatal(err)
	}
	if p.Web == nil || p.Web.Ready || p.Web.State != "none" {
		t.Fatalf("web row: %+v", p.Web)
	}
	if _, err := h.Create(req); err == nil || !strings.Contains(err.Error(), "web search is not installed") {
		t.Fatalf("made without web search: %v", err)
	}
	if _, err := os.Stat(project); !os.IsNotExist(err) {
		t.Fatal("the folder was made all the same")
	}
	if p, _ := h.Preview(CreateRequest{Template: "starter"}); p.Web != nil {
		t.Fatal("a code team asks for web search")
	}

	pkg := filepath.Join(pi, "npm", "node_modules", "pi-web-access")
	os.MkdirAll(pkg, 0o755)
	os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"pi-web-access","pi":{"extensions":["./index.js"]}}`), 0o644)
	os.WriteFile(filepath.Join(pkg, "index.js"), []byte("export default function () {}\n"), 0o644)
	os.WriteFile(filepath.Join(pi, "settings.json"), []byte(`{"packages":["npm:pi-web-access"]}`), 0o644)
	out, err := h.Create(req)
	if err != nil {
		t.Fatal(err)
	}
	f := h.Factory(out.ID)
	if f.Git() {
		t.Fatal("a research team works on a branch")
	}
	for _, m := range f.Summary().Members {
		want := "anthropic/claude-sonnet-5-5"
		if m.Name == "lead" {
			want = "anthropic/claude-opus-5-5"
		}
		if m.Model != want {
			t.Errorf("%s is on %s, want %s", m.Name, m.Model, want)
		}
	}
}
