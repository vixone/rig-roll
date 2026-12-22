package ofs_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
)

// specVersions maps a declared schemaVersion to the folder of schemas
// rig-roll carries for it.
var specVersions = map[string]string{
	"0.1":   "schemas",
	"0.2.0": "schemas/0.2.0",
}

// TestTeamFoldersFollowTheSpec holds rig-roll's own team folders (the
// templates, factory/ and a folder written by hub.Export) to the Open
// Factory Spec: every resource file against the schema of the version the
// folder declares, and against 0.2.0 with only the version line changed.
func TestTeamFoldersFollowTheSpec(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	folders := map[string]string{"factory": filepath.Join(root, "factory")}
	templates, err := filepath.Glob(filepath.Join(root, "templates", "*", "factory.yaml"))
	if err != nil || len(templates) == 0 {
		t.Fatalf("no templates found: %v", err)
	}
	for _, file := range templates {
		dir := filepath.Dir(file)
		folders["templates/"+filepath.Base(dir)] = dir
	}

	// What `rig-roll export` writes: a project's team folder exported.
	project := t.TempDir()
	if err := os.CopyFS(factory.DefDir(project), os.DirFS(folders["factory"])); err != nil {
		t.Fatal(err)
	}
	exported := filepath.Join(t.TempDir(), "exported")
	if err := hub.Export(project, exported); err != nil {
		t.Fatal(err)
	}
	folders["export"] = exported

	schemas := make(map[string]map[string]*jsonschema.Schema)
	for version, dir := range specVersions {
		schemas[version] = compileSchemas(t, dir)
	}

	names := make([]string, 0, len(folders))
	for name := range folders {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			docs := readResources(t, folders[name])
			if docs["factory.yaml"] == nil {
				t.Fatalf("%s/factory.yaml is missing", name)
			}
			workers := 0
			for file := range docs {
				if specKind(file) == "worker" {
					workers++
				}
			}
			if workers == 0 {
				t.Fatalf("%s: no workers/<name>/worker.md read", name)
			}
			declared, _ := docs["factory.yaml"]["schemaVersion"].(string)
			if schemas[declared] == nil {
				t.Fatalf("%s/factory.yaml declares schemaVersion %q; rig-roll carries no schemas for it", name, declared)
			}
			checkAll(t, name, docs, schemas[declared], declared)

			// Only the version line changes; factory.yaml is the only file
			// that carries it.
			docs["factory.yaml"]["schemaVersion"] = "0.2.0"
			checkAll(t, name, docs, schemas["0.2.0"], "0.2.0")
		})
	}
}

func checkAll(t *testing.T, folder string, docs map[string]map[string]any, set map[string]*jsonschema.Schema, version string) {
	t.Helper()
	files := make([]string, 0, len(docs))
	for file := range docs {
		files = append(files, file)
	}
	sort.Strings(files)
	for _, file := range files {
		schema := set[specKind(file)]
		if schema == nil {
			t.Errorf("%s/%s: the %s schemas have no %s schema", folder, file, version, specKind(file))
			continue
		}
		// Validate a deep copy: the schemaVersion change above must not
		// leak between versions through shared maps.
		if err := schema.Validate(roundTrip(t, docs[file])); err != nil {
			failure, ok := err.(*jsonschema.ValidationError)
			if !ok {
				t.Errorf("%s/%s (%s): %v", folder, file, version, err)
				continue
			}
			for _, line := range leafErrors(failure.DetailedOutput()) {
				t.Errorf("%s/%s does not follow the spec %s: %s", folder, file, version, line)
			}
		}
	}
}

func leafErrors(unit *jsonschema.OutputUnit) []string {
	if len(unit.Errors) != 0 {
		var out []string
		for i := range unit.Errors {
			out = append(out, leafErrors(&unit.Errors[i])...)
		}
		return out
	}
	if unit.Error == nil {
		return nil
	}
	at := unit.InstanceLocation
	if at == "" {
		at = "/"
	}
	return []string{at + ": " + unit.Error.String()}
}

func compileSchemas(t *testing.T, dir string) map[string]*jsonschema.Schema {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	const base = "https://open-factory-spec.invalid/schemas/"
	var kinds []string
	for _, e := range entries {
		kind, ok := strings.CutSuffix(e.Name(), ".schema.json")
		if !ok || e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatalf("%s/%s: %v", dir, e.Name(), err)
		}
		if err := c.AddResource(base+e.Name(), doc); err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, kind)
	}
	out := make(map[string]*jsonschema.Schema)
	for _, kind := range kinds {
		s, err := c.Compile(base + kind + ".schema.json")
		if err != nil {
			t.Fatalf("%s/%s.schema.json: %v", dir, kind, err)
		}
		out[kind] = s
	}
	return out
}

// specKind names the schema a file of a team folder follows, or "" when the
// file is not a resource file (prompts, skills, other text).
func specKind(name string) string {
	if name == "factory.yaml" {
		return "factory"
	}
	if name == "warp-factory-component-exports.yaml" {
		return "component-exports"
	}
	yamlFile := func(s string) bool {
		stem := strings.TrimSuffix(strings.TrimSuffix(s, ".yaml"), ".yml")
		return stem != s && stem != ""
	}
	p := strings.Split(name, "/")
	switch len(p) {
	case 2:
		if yamlFile(p[1]) {
			switch p[0] {
			case "runners":
				return "runner"
			case "webhooks":
				return "webhook"
			case "imports":
				return "import"
			case "settings":
				return "settings"
			}
		}
	case 3:
		switch p[0] + "/" + p[2] {
		case "workers/worker.md":
			return "worker"
		case "automations/automation.md":
			return "automation"
		case "scorers/scorer.md":
			return "scorer"
		case "benchmarks/suite.yaml":
			return "benchmark-suite"
		}
	case 4:
		if p[0] == "benchmarks" && p[2] == "tasks" && yamlFile(p[3]) {
			return "benchmark-task"
		}
	}
	return ""
}

// readResources reads every resource file of a team folder: YAML files
// whole, Markdown files by their front matter.
func readResources(t *testing.T, dir string) map[string]map[string]any {
	t.Helper()
	docs := make(map[string]map[string]any)
	err := filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if specKind(rel) == "" {
			return nil
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		src := strings.ReplaceAll(string(data), "\r\n", "\n")
		if strings.HasSuffix(rel, ".md") {
			rest, ok := strings.CutPrefix(src, "---\n")
			if !ok {
				t.Errorf("%s: no --- front matter fence", rel)
				return nil
			}
			if strings.HasPrefix(rest, "---\n") {
				rest = ""
			} else if front, _, ok := strings.Cut(rest, "\n---\n"); ok {
				rest = front
			} else {
				t.Errorf("%s: the front matter is not closed", rel)
				return nil
			}
			src = rest
		}
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
			t.Errorf("%s: %v", rel, err)
			return nil
		}
		if doc == nil {
			doc = map[string]any{}
		}
		docs[rel] = doc
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return docs
}

// roundTrip turns YAML values into the JSON shapes the validator expects
// (float64 numbers, []any, map[string]any) and copies them.
func roundTrip(t *testing.T, doc map[string]any) any {
	t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
