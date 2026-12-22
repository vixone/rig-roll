package ofs

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// ownFolder is a folder that goes through the converter (it is
// "v1alpha1"), with rig-roll's own settings on the factory and on workers.
func ownFolder(leadRoutes, scale string) map[string]string {
	return map[string]string{
		"factory.yaml": "schemaVersion: v1alpha1\nname: own\nrepositories: []\nworkerDefaults:\n  model: m\n" +
			"hooks:\n  - name: h\n" +
			"blueprint:\n  worker: lead\n  start:\n    to: build\n  stages:\n    build:\n      worker: builder\n      prompt: p\n      to: end\n" +
			"x-rig-roll:\n  leadRoutes: " + leadRoutes + "\n  modelFallbacks:\n    - model: anthropic/a\n      fallback: anthropic/b\n      percent: 90\n" +
			"x-other:\n  keep: no\n",
		"workers/lead/worker.md": "---\nworkerRole: foreman\nx-rig-roll:\n  extras: [shell]\n---\nLead.\n",
		"workers/builder/worker.md": "---\nworkerRole: implement\nhooks: []\nx-rig-roll:\n  scale: " + scale +
			"\n  extras: [browser, checks]\n---\nBuild.\n",
	}
}

func TestImportKeepsRigRollsOwnSettings(t *testing.T) {
	src := t.TempDir()
	writeFiles(t, src, ownFolder("ask", "{lowest: 2, highest: 4}"))
	dst := filepath.Join(t.TempDir(), "out")
	r, err := ImportWithoutHooks(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if r.Dialect != DialectV1Alpha1 {
		t.Fatalf("dialect %q", r.Dialect)
	}
	f, err := Load(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !f.AskLead || len(f.ModelFallbacks) != 1 || f.ModelFallbacks[0].Percent != 90 {
		t.Fatalf("factory's x-rig-roll lost: AskLead %v, fallbacks %+v", f.AskLead, f.ModelFallbacks)
	}
	b := f.Workers["builder"]
	if b.Lowest != 2 || b.Highest != 4 {
		t.Fatalf("builder scale %d..%d", b.Lowest, b.Highest)
	}
	if got := object(b.Front["x-rig-roll"])["extras"]; !reflect.DeepEqual(got, []any{"browser", "checks"}) {
		t.Fatalf("builder extras %v", got)
	}
	if got := object(f.Workers["lead"].Front["x-rig-roll"])["extras"]; !reflect.DeepEqual(got, []any{"shell"}) {
		t.Fatalf("lead extras %v", got)
	}
	for _, line := range r.Dropped {
		if strings.Contains(line, "x-rig-roll") {
			t.Errorf("the report names x-rig-roll: %s", line)
		}
	}
	// What was truly left out is still named.
	wantDropped(t, r, `The hook "h"`, `Worker "builder" settings (hooks)`, `"x-other"`)
	if _, ok := f.Raw["x-other"]; ok {
		t.Fatal("another tool's x- key was kept")
	}
}

func TestImportKeepsAliasesWrittenOut(t *testing.T) {
	src := t.TempDir()
	files := ownFolder("ask", "*s")
	files["workers/builder/worker.md"] = "---\nworkerRole: implement\nhooks: []\nanchor: &s {lowest: 1, highest: 3}\nx-rig-roll:\n  scale: *s\n---\nBuild.\n"
	writeFiles(t, src, files)
	dst := filepath.Join(t.TempDir(), "out")
	if _, err := ImportWithoutHooks(src, dst); err != nil {
		t.Fatal(err)
	}
	f, err := Load(dst)
	if err != nil {
		t.Fatal(err)
	}
	if b := f.Workers["builder"]; b.Lowest != 1 || b.Highest != 3 {
		t.Fatalf("builder scale %d..%d", b.Lowest, b.Highest)
	}
}

// loadSentences is what Load itself says about a folder.
func loadSentences(t *testing.T, files map[string]string) []string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, files)
	_, err := Load(dir)
	var inv *InvalidError
	if !errors.As(err, &inv) {
		t.Fatalf("Load did not refuse the folder: %v", err)
	}
	var out []string
	for _, p := range inv.Problems {
		out = append(out, p.Message)
	}
	return out
}

func TestImportStopsOnAnOwnSettingLoadRefuses(t *testing.T) {
	cases := map[string]map[string]string{
		"leadRoutes": ownFolder("sometimes", "{lowest: 1, highest: 2}"),
		"scale":      ownFolder("ask", "{lowest: 3, highest: 1}"),
	}
	for name, folder := range cases {
		t.Run(name, func(t *testing.T) {
			// Load's own sentence, from the same settings in a 0.1 folder.
			plain := map[string]string{}
			for k, v := range folder {
				v = strings.Replace(v, "schemaVersion: v1alpha1", "schemaVersion: \"0.1\"", 1)
				v = strings.Replace(v, "hooks:\n  - name: h\n", "", 1)
				v = strings.Replace(v, "repositories: []", "repositories:\n  - owner: any\n    name: any", 1)
				v = strings.Replace(v, "hooks: []\n", "", 1)
				v = strings.Replace(v, "x-other:\n  keep: no\n", "", 1)
				plain[k] = v
			}
			want := loadSentences(t, plain)
			if len(want) != 1 {
				t.Fatalf("Load gave %d sentences: %v", len(want), want)
			}

			for _, files := range []map[string]string{folder, plain} {
				src := t.TempDir()
				writeFiles(t, src, files)
				parent := t.TempDir()
				_, err := ImportWithoutHooks(src, filepath.Join(parent, "out"))
				if err == nil {
					t.Fatal("Import succeeded")
				}
				if !strings.Contains(err.Error(), want[0]) {
					t.Fatalf("Import said %q, not Load's %q", err, want[0])
				}
				if left, _ := os.ReadDir(parent); len(left) != 0 {
					t.Fatalf("Import left %v", left)
				}
			}
		})
	}
}
