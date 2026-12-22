package ofs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func importFixture(t *testing.T, name string) (*ImportReport, *Factory, string) {
	t.Helper()
	return importFolder(t, filepath.Join("testdata", "import", name))
}

func importFolder(t *testing.T, name string) (*ImportReport, *Factory, string) {
	t.Helper()
	return importedBy(t, Import, name)
}

func importWithoutHooks(t *testing.T, name string) (*ImportReport, *Factory, string) {
	t.Helper()
	return importedBy(t, ImportWithoutHooks, name)
}

func importedBy(t *testing.T, do func(src, dst string) (*ImportReport, error), name string) (*ImportReport, *Factory, string) {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "out")
	report, err := do(name, dst)
	if err != nil {
		t.Fatalf("Import(%s): %v", name, err)
	}
	f, err := Load(dst)
	if err != nil {
		t.Fatalf("Load of imported %s: %v", name, err)
	}
	return report, f, dst
}

func stageNames(s *Scope) []string {
	var out []string
	for _, st := range s.Stages {
		out = append(out, st.Name)
	}
	return out
}

func stageByName(s *Scope, name string) *Stage {
	for _, st := range s.Stages {
		if st.Name == name {
			return st
		}
		if st.Nested != nil {
			if found := stageByName(st.Nested, name); found != nil {
				return found
			}
		}
	}
	return nil
}

func roles(f *Factory) map[string]string {
	out := map[string]string{}
	for n, w := range f.Workers {
		out[n] = w.Role
	}
	return out
}

func wantDropped(t *testing.T, r *ImportReport, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !slices.ContainsFunc(r.Dropped, func(s string) bool { return strings.Contains(s, part) }) {
			t.Errorf("Dropped does not mention %q:\n%s", part, strings.Join(r.Dropped, "\n"))
		}
	}
}

func TestImport01CopiesAsIs(t *testing.T) {
	src := filepath.Join("testdata", "import", "v01")
	orig, err := Load(src)
	if err != nil {
		t.Fatal(err)
	}
	r, f, dst := importFixture(t, "v01")
	if r.Dialect != "0.1" || len(r.Dropped) != 0 {
		t.Fatalf("report = %+v", r)
	}
	if f.Revision != orig.Revision {
		t.Fatal("a loadable 0.1 folder was not copied byte for byte")
	}
	if _, err := os.Stat(filepath.Join(dst, "stages", "build.md")); err != nil {
		t.Fatal("prompt file was not copied")
	}
	if f.Foreman != "lead" || f.Blueprint.Root.Stages[0].Gates[0].Name != "approve" {
		t.Fatalf("foreman %q, blueprint %+v", f.Foreman, f.Blueprint.Root.Stages[0])
	}
}

// With the owner's word the hooks are left out, each named in the report,
// next to everything else rig-roll does not use. The fixture is freed of its
// shared parts first, as the refusal asks.
func TestImportLeavesOutWhatItCannotUse(t *testing.T) {
	src := t.TempDir()
	if err := os.CopyFS(src, os.DirFS(filepath.Join("testdata", "import", "v020"))); err != nil {
		t.Fatal(err)
	}
	manifest := strings.Replace(read(t, src, "factory.yaml"), `"0.2.0"`, "v1alpha1", 1)
	write(t, src, "factory.yaml", strings.Replace(manifest, "worker: acme/checker", "worker: checker", 1))
	write(t, src, "workers/reviewer/worker.md", strings.Replace(read(t, src, "workers/reviewer/worker.md"), "extends: acme/reviewer\n", "", 1))
	os.RemoveAll(filepath.Join(src, "imports"))
	os.RemoveAll(filepath.Join(src, "workers", "@acme"))
	r, f, _ := importWithoutHooks(t, src)
	if r.Dialect != "v1alpha1" || f.SchemaVersion != "0.2.0" {
		t.Fatalf("dialect %q, written as %q", r.Dialect, f.SchemaVersion)
	}
	if f.Name != "Release notes" || text(f.Raw["description"]) == "" {
		t.Fatalf("name %q description %v", f.Name, f.Raw["description"])
	}
	if got := object(f.Raw["workerDefaults"])["model"]; got != "auto" {
		t.Fatalf("agentDefaults.model was not kept: %v", got)
	}
	want := map[string]string{"foreman": "foreman", "writer": "implement", "reviewer": "review", "checker": "custom"}
	if got := roles(f); !mapsEqual(got, want) {
		t.Fatalf("workers %v, want %v", got, want)
	}
	if f.Workers["writer"].Front["model"] != "auto-efficient" || strings.TrimSpace(f.Workers["writer"].Prompt) != "You write release notes." {
		t.Fatalf("writer = %+v", f.Workers["writer"])
	}
	if _, ok := f.Workers["foreman"].Front["hooks"]; ok {
		t.Fatal("worker hooks were kept")
	}
	if f.Foreman != "foreman" || f.Blueprint.Worker != "foreman" {
		t.Fatalf("foreman %q, blueprint worker %q", f.Foreman, f.Blueprint.Worker)
	}
	root := f.Blueprint.Root
	if got := stageNames(root); !slices.Equal(got, []string{"draft", "check"}) {
		t.Fatalf("stages %v", got)
	}
	draft, check := root.Stages[0], root.Stages[1]
	if !strings.Contains(draft.Prompt, "at most 40 words") {
		t.Fatalf("prompt file was not inlined: %q", draft.Prompt)
	}
	if check.Worker != "checker" || len(check.Gates) != 1 || check.Gates[0] != (Gate{"sign-off", "The draft passes the check.", "Show the note and ask the requester to sign it off.", "approved or changes requested"}) {
		t.Fatalf("check = %+v", check)
	}
	if len(check.To) != 2 || check.To[0] != (Edge{"draft", "The requester asks for changes."}) || check.To[1].Stage != "end" {
		t.Fatalf("edges %+v", check.To)
	}
	wantDropped(t, r,
		"Integrations (slack)", "Secrets (GITHUB_TOKEN)", `The hook "/etc/factory/hooks"`, `The hook ".cursor/hooks"`, `The hook ".cursor/foreman-hooks"`,
		`Worker "reviewer" settings (params)`, `stand-in worker "checker"`,
		"Runners (linux)", "Skills (style)")
	for _, line := range r.Dropped {
		if strings.HasPrefix(line, "Hooks") || strings.Contains(line, "(hooks)") {
			t.Errorf("a hook is reported twice: %s", line)
		}
	}
}

func TestImportV1Alpha1(t *testing.T) {
	r, f, dst := importFixture(t, "v1alpha1")
	if r.Dialect != "v1alpha1" {
		t.Fatalf("dialect %q", r.Dialect)
	}
	want := map[string]string{"foreman": "foreman", "triage": "triage", "implementer": "implement", "reviewer": "review", "tester": "custom"}
	if got := roles(f); !mapsEqual(got, want) {
		t.Fatalf("workers %v, want %v", got, want)
	}
	if f.Workers["triage"].Front["model"] != "gpt-6-1-sol-high" || f.Workers["triage"].Front["description"] != "Reproduces and scopes issues." {
		t.Fatalf("triage front matter %v", f.Workers["triage"].Front)
	}
	if _, ok := f.Workers["implementer"].Front["harness"]; ok {
		t.Fatal("harness was kept")
	}
	if f.Foreman != "foreman" {
		t.Fatalf("foreman %q", f.Foreman)
	}
	repos := array(f.Raw["repositories"])
	if len(repos) != 1 || object(repos[0])["name"] != "api-service" || object(repos[0])["codeForge"] != nil {
		t.Fatalf("repositories %v", repos)
	}
	root := f.Blueprint.Root
	if got := stageNames(root); !slices.Equal(got, []string{"triage", "deliver"}) {
		t.Fatalf("stages %v", got)
	}
	if len(root.Start) != 2 || root.Start[1] != (Edge{"deliver", "The issue is ready to implement."}) {
		t.Fatalf("start %+v", root.Start)
	}
	if triage := root.Stages[0]; len(triage.To) != 1 || triage.To[0] != (Edge{Stage: "deliver"}) {
		t.Fatalf("a lone edge without when should become unconditional: %+v", triage.To)
	}
	deliver := root.Stages[1]
	if deliver.Nested == nil || !slices.Equal(stageNames(deliver.Nested), []string{"implement", "review"}) {
		t.Fatalf("nested scope %+v", deliver.Nested)
	}
	review := stageByName(root, "review")
	if review.Worker != "reviewer" || len(review.Gates) != 1 || review.Gates[0].Name != "merge-approval" || len(review.To) != 2 || review.To[0].When != "merge-approval is revise" {
		t.Fatalf("review %+v", review)
	}
	data, err := os.ReadFile(filepath.Join(dst, "factory.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "displayName: Implement and review") || !strings.Contains(string(data), "inputs: The issue and linked work.") {
		t.Fatalf("stage fields 0.1 accepts were not kept:\n%s", data)
	}
	wantDropped(t, r,
		"Integrations (slack, linear)", "The factory alias (Acme)", "The credential strategy (EXECUTOR)",
		"Code forges (GITHUB)", "Repository details", "Worker defaults (runner)",
		`Worker "implementer" settings (runner, harness)`, `Worker "tester" has role "QA"`,
		"Automations (issue-labeled)", "Runners (linux-small)")
}

func TestImportAddsForeman(t *testing.T) {
	src := t.TempDir()
	writeFiles(t, src, map[string]string{
		"factory.yaml": "schemaVersion: v1alpha1\nname: no-lead\nrepositories: []\nworkerDefaults:\n  model: auto\n" +
			"blueprint:\n  worker: builder\n  start:\n    to: build\n  stages:\n    build:\n      worker: builder\n      prompt: Build it.\n      to: end\n",
		"workers/builder/worker.md": "---\nworkerRole: IMPLEMENT\n---\nBuild.\n",
	})
	dst := filepath.Join(t.TempDir(), "out")
	r, err := Import(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Load(dst)
	if err != nil {
		t.Fatal(err)
	}
	if f.Foreman != "lead" || f.Blueprint.Worker != "lead" || f.Workers["builder"].Role != "implement" {
		t.Fatalf("foreman %q, blueprint %q, roles %v", f.Foreman, f.Blueprint.Worker, roles(f))
	}
	if strings.TrimSpace(f.Workers["lead"].Prompt) == "" {
		t.Fatal("the added foreman has no prompt")
	}
	if repos, ok := f.Raw["repositories"].([]any); !ok || len(repos) != 0 {
		t.Fatalf("repositories %v", f.Raw["repositories"])
	}
	wantDropped(t, r, `foreman worker "lead" was added`, `driven by "builder"`)
}

func TestImportLoose01IsConverted(t *testing.T) {
	src := t.TempDir()
	writeFiles(t, src, map[string]string{
		"factory.yaml":           "schemaVersion: \"0.1\"\nname: loose\nalias: x\nrepositories: []\nworkerDefaults:\n  model: m\n",
		"workers/boss/worker.md": "---\nworkerRole: Foreman\n---\nLead.\n",
	})
	dst := filepath.Join(t.TempDir(), "out")
	r, err := Import(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if f, err := Load(dst); err != nil || f.Foreman != "boss" || f.SchemaVersion != "0.2.0" || r.Dialect != "0.1" {
		t.Fatalf("load %v, report %+v", err, r)
	}
}

func TestImportFailureLeavesNothing(t *testing.T) {
	cases := map[string]map[string]string{
		"unknown version": {"factory.yaml": "schemaVersion: \"9\"\nname: x\n"},
		"no manifest":     {"workers/a/worker.md": "---\n---\n"},
		"invalid result": {
			// "start" is reserved in 0.1, so the imported folder cannot load.
			"factory.yaml": "schemaVersion: v1alpha1\nname: x\nrepositories: []\nworkerDefaults:\n  model: m\n" +
				"blueprint:\n  worker: f\n  start:\n    to: start\n  stages:\n    start:\n      worker: f\n      prompt: p\n      to: end\n",
			"workers/f/worker.md": "---\nworkerRole: FOREMAN\n---\n",
		},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			src := t.TempDir()
			writeFiles(t, src, files)
			dst := filepath.Join(t.TempDir(), "out")
			if _, err := Import(src, dst); err == nil {
				t.Fatal("Import succeeded")
			} else if strings.HasPrefix(err.Error(), "open ") || strings.HasPrefix(err.Error(), "stat ") {
				t.Fatalf("error is not a plain sentence: %v", err)
			}
			if _, err := os.Lstat(dst); !os.IsNotExist(err) {
				t.Fatalf("something was left at dst: %v", err)
			}
		})
	}
}

func TestImportRefusesExistingDestination(t *testing.T) {
	dst := t.TempDir()
	if _, err := Import(filepath.Join("testdata", "import", "v1alpha1"), dst); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v", err)
	}
}

func TestImportDoesNotFollowSymlinks(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(secret, []byte("---\nworkerRole: custom\n---\nTOP SECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	writeFiles(t, src, map[string]string{
		"factory.yaml": "schemaVersion: v1alpha1\nname: links\nrepositories: []\nworkerDefaults:\n  model: m\n" +
			"blueprint:\n  worker: boss\n  start:\n    to: s\n  stages:\n    s:\n      worker: boss\n      prompt:\n        file: stages/s.md\n      to: end\n",
		"workers/boss/worker.md": "---\nworkerRole: FOREMAN\n---\nLead.\n",
	})
	if err := os.MkdirAll(filepath.Join(src, "workers", "spy"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(src, "workers", "spy", "worker.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "stages")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "s.md"), []byte("TOP SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "out")
	r, err := Import(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Load(dst)
	if err != nil {
		t.Fatal(err)
	}
	if f.Workers["spy"] != nil || f.Blueprint != nil {
		t.Fatalf("followed a symlink: workers %v, blueprint %+v", roles(f), f.Blueprint)
	}
	wantDropped(t, r, "Symlinks (stages, workers/spy/worker.md)", "blueprint was left out")
}

// TestImportExamples imports every Warp example when RIGROLL_EXAMPLES points
// at a clone of github.com/warpdotdev/warp-factory-examples.
func TestImportExamples(t *testing.T) {
	clone := os.Getenv("RIGROLL_EXAMPLES")
	if clone == "" {
		t.Skip("set RIGROLL_EXAMPLES to a clone of warp-factory-examples")
	}
	dir := filepath.Join(clone, "examples")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	loaded := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dst := filepath.Join(out, e.Name())
		r, err := Import(filepath.Join(dir, e.Name()), dst)
		if err == nil {
			_, err = Load(dst)
		}
		if err != nil {
			t.Logf("%s: does not import: %v", e.Name(), err)
			continue
		}
		loaded[e.Name()] = true
		t.Logf("%s: imported from %s, %d things left out", e.Name(), r.Dialect, len(r.Dropped))
	}
	t.Logf("%d of %d examples import and load", len(loaded), len(entries))
	for _, must := range []string{"blueprint-linear", "blueprint-human-gate", "blueprint-revision-loop"} {
		if !loaded[must] {
			t.Errorf("%s must import and load", must)
		}
	}
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
