package ofs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const head020 = "schemaVersion: \"0.2.0\"\nname: t\nrepositories: []\n"

// refused020 loads and imports a "0.2.0" folder that both must refuse, and
// gives the sentences, file first.
func refused020(t *testing.T, files map[string]string) []string {
	t.Helper()
	src := t.TempDir()
	writeFiles(t, src, files)
	return refusedFolder(t, src)
}

func refusedFolder(t *testing.T, src string) []string {
	t.Helper()
	_, err := Load(src)
	var inv *InvalidError
	if !errors.As(err, &inv) || !inv.Unsupported {
		t.Fatalf("Load said %v", err)
	}
	if !strings.HasPrefix(err.Error(), "This folder asks for things rig-roll cannot do") {
		t.Errorf("not in plain words: %v", err)
	}
	parent := t.TempDir()
	_, ierr := Import(src, filepath.Join(parent, "out"))
	if ierr == nil || ierr.Error() != err.Error() {
		t.Errorf("Import said %v, Load %v", ierr, err)
	}
	if left, _ := os.ReadDir(parent); len(left) != 0 {
		t.Errorf("Import left %v", left)
	}
	var out []string
	for _, p := range inv.Problems {
		out = append(out, p.File+": "+p.Message)
	}
	return out
}

func wantLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	all := strings.Join(got, "\n")
	for _, w := range want {
		if !strings.Contains(all, w) {
			t.Errorf("not named: %q in\n%s", w, all)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d things named, want %d:\n%s", len(got), len(want), all)
	}
}

func TestAStrictHookIsRefusedByName(t *testing.T) {
	got := refused020(t, map[string]string{
		"factory.yaml":           head020 + "workerDefaults: {}\nhooks:\n  - format: cursor\n    path: /etc/guard/hooks\n    strict: true\n",
		"workers/lead/worker.md": "---\nworkerRole: foreman\n---\nLead.\n",
	})
	wantLines(t, got, `factory.yaml: The strict hook "/etc/guard/hooks" (format cursor) is for every worker, and rig-roll does not run hooks.`)
}

func TestAFolderWithSeveralNamesThemAll(t *testing.T) {
	wantLines(t, refusedFolder(t, filepath.Join("testdata", "import", "v020")),
		`factory.yaml: The hook "/etc/factory/hooks" (format cursor) is for every worker`,
		`factory.yaml: The hook ".cursor/hooks" (format cursor) in agentDefaults is for the workers without hooks of their own (reviewer, writer)`,
		`factory.yaml: Stage "check" names the shared worker "acme/checker"`,
		`imports/acme.yaml: This file in imports/`,
		`workers/@acme: This folder changes shared workers of acme`,
		`workers/foreman/worker.md: The hook ".cursor/foreman-hooks"`,
		`workers/reviewer/worker.md: This worker extends the shared part "acme/reviewer"`)
}

func TestEverySharedPartIsNamed(t *testing.T) {
	got := refused020(t, map[string]string{
		"factory.yaml": head020 + "extends: [acme/base, acme/more]\nworkerDefaults:\n  runner: acme/linux\n  model: router:acme/cheap\n" +
			"blueprint:\n  worker: acme/boss\n  start:\n    to: outer\n  stages:\n    outer:\n      worker: w\n      start:\n        to: inner\n      stages:\n        inner:\n          extends: {source: acme/parts@v1, name: loop}\n          to: end\n      to: end\n",
		"workers/w/worker.md":         "---\nspawnableBy: [acme/boss]\nharness:\n  model: router:acme/deep\n---\n",
		"automations/a/automation.md": "---\nextends: acme/nightly\nworker: acme/cleaner\n---\n",
		"runners/r.yaml":              "extends: acme/mac\n",
		"scorers/s/scorer.md":         "---\nextends: acme/score\nworkers: [acme/x]\n---\nrubric\n",
		"benchmarks/b/suite.yaml":     "worker: acme/y\ncorrectnessScorer:\n  runner: acme/z\nconfigurations:\n  - name: c\n    workers:\n      - worker: w\n        model: router:acme/q\n",
	})
	wantLines(t, got,
		`The factory extends the shared part "acme/base"`, `The factory extends the shared part "acme/more"`,
		`workerDefaults.runner names the shared runner "acme/linux"`, `workerDefaults.model names the shared model router "acme/cheap"`,
		`The blueprint names the shared worker "acme/boss"`, `Stage "inner" extends the shared part "acme/parts@v1 loop"`,
		`spawnableBy names the shared worker "acme/boss"`, `workers/w/worker.md: model names the shared model router "acme/deep"`,
		`This automation extends the shared part "acme/nightly"`, `This automation names the shared worker "acme/cleaner"`,
		`This runner extends the shared part "acme/mac"`,
		`This scorer extends the shared part "acme/score"`, `This scorer names the shared worker "acme/x"`,
		`This benchmark names the shared worker "acme/y"`, `correctnessScorer.runner names the shared runner "acme/z"`,
		`configurations.model names the shared model router "acme/q"`)
}

// Another fault in the folder must not hide a hook from Import, whose
// converter would leave it out.
func TestAFaultDoesNotHideAHook(t *testing.T) {
	lead := "---\nworkerRole: foreman\n---\nLead.\n"
	for name, yaml := range map[string]string{
		"a duplicate key": "workerDefaults: {}\nhooks: []\nhooks:\n  - {format: cursor, path: /h}\n",
		"a YAML merge":    "x-a: &a\n  hooks:\n    - {format: cursor, path: /h}\nworkerDefaults:\n  <<: *a\n",
		"not a list":      "workerDefaults: {}\nhooks: {format: cursor, path: /h}\n",
		"unknown field":   "workerDefaults: {}\nnonsense: 1\nhooks:\n  - {format: cursor, path: /h}\n",
	} {
		t.Run(name, func(t *testing.T) {
			got := refused020(t, map[string]string{"factory.yaml": head020 + yaml, "workers/lead/worker.md": lead})
			wantLines(t, got, `hook "/h" (format cursor)`)
		})
	}
}

func TestHooksThatNoWorkerTakesDoNotStopTheFolder(t *testing.T) {
	src := t.TempDir()
	writeFiles(t, src, map[string]string{
		"factory.yaml":           head020 + "hooks: []\nworkerDefaults:\n  hooks:\n    - {format: cursor, path: /h, strict: true}\n",
		"workers/lead/worker.md": "---\nworkerRole: foreman\nhooks: []\n---\nLead.\n",
	})
	orig, err := Load(src)
	if err != nil {
		t.Fatal(err)
	}
	r, f, _ := importFolder(t, src)
	if r.Dialect != Dialect020 || len(r.Dropped) != 0 || f.Revision != orig.Revision {
		t.Fatalf("a loadable 0.2.0 folder was not copied byte for byte: %+v", r)
	}
}

// Each folder is checked against the schemas of the version it declares:
// what only "0.2.0" has is refused in a "0.1" folder.
func TestEachVersionHasItsOwnSchemas(t *testing.T) {
	folder := func(version, defaults string) map[string]string {
		return map[string]string{
			"factory.yaml":           "schemaVersion: \"" + version + "\"\nname: t\nrepositories: []\n" + defaults,
			"workers/lead/worker.md": "---\nworkerRole: foreman\n---\nLead.\n",
		}
	}
	for _, c := range []struct {
		version, defaults string
		loads             bool
	}{
		{"0.1", "workerDefaults: {model: m}\n", true},
		{"0.1", "workerDefaults: {}\n", false},
		{"0.1", "agentDefaults: {model: m}\n", false},
		{"0.2.0", "workerDefaults: {}\n", true},
		{"0.2.0", "agentDefaults: {model: m}\n", true},
		{"0.2.0", "", false},
		{"0.3.0", "workerDefaults: {}\n", false},
	} {
		dir := t.TempDir()
		writeFiles(t, dir, folder(c.version, c.defaults))
		_, err := Load(dir)
		if (err == nil) != c.loads {
			t.Errorf("%s with %q: %v", c.version, c.defaults, err)
		}
		if c.version == "0.3.0" && !strings.Contains(err.Error(), "Set schemaVersion to the string \"0.2.0\"") {
			t.Errorf("0.3.0: %v", err)
		}
	}
}

// Hooks stop the import in every dialect. ImportWithoutHooks goes on, and
// its report names each hook once, wherever it was declared.
func TestHooksStopTheImportUntilTheOwnerAgrees(t *testing.T) {
	lead := "---\nworkerRole: foreman\n---\nLead.\n"
	hook := func(path string) string { return "hooks: [{format: cursor, path: " + path + ", strict: true}]\n" }
	for name, c := range map[string]struct {
		top, lead string
		want      []string
	}{
		"factory":  {"workerDefaults: {model: m}\n" + hook("/a"), lead, []string{`factory.yaml: The strict hook "/a"`}},
		"defaults": {"workerDefaults:\n  model: m\n  " + hook("/b"), lead, []string{`factory.yaml: The strict hook "/b"`}},
		"worker":   {"workerDefaults: {model: m}\n", "---\nworkerRole: foreman\n" + hook("/c") + "---\nLead.\n", []string{`workers/lead/worker.md: The strict hook "/c"`}},
		"all": {"workerDefaults:\n  model: m\n  " + hook("/b") + hook("/a"), "---\nworkerRole: foreman\n" + hook("/c") + "---\nLead.\n",
			[]string{`The strict hook "/a"`, `The strict hook "/b"`, `The strict hook "/c"`}},
	} {
		for _, version := range []string{`"0.1"`, `"0.2.0"`, "v1alpha1"} {
			t.Run(name+" "+version, func(t *testing.T) {
				src := t.TempDir()
				files := map[string]string{
					"factory.yaml":           "schemaVersion: " + version + "\nname: t\nrepositories: []\n" + c.top,
					"workers/lead/worker.md": c.lead,
				}
				if name == "all" { // someone has to take the defaults' hook
					files["workers/b/worker.md"] = "---\nworkerRole: implement\n---\nBuild.\n"
				}
				writeFiles(t, src, files)
				parent := t.TempDir()
				_, err := Import(src, filepath.Join(parent, "out"))
				var inv *InvalidError
				if !errors.As(err, &inv) || !inv.HooksOnly() {
					t.Fatalf("Import said %v", err)
				}
				if strings.Contains(err.Error(), sharedAdvice) {
					t.Errorf("advice on shared parts for hooks: %v", err)
				}
				if left, _ := os.ReadDir(parent); len(left) != 0 {
					t.Errorf("Import left %v", left)
				}
				r, f, _ := importWithoutHooks(t, src)
				var named []string
				for _, line := range r.Dropped {
					if strings.Contains(strings.ToLower(line), "hook") {
						named = append(named, line)
					}
				}
				wantLines(t, named, c.want...)
				if strings.Contains(strings.Join(named, "\n"), "(hooks)") || f.Foreman != "lead" {
					t.Errorf("report %q, foreman %q", named, f.Foreman)
				}
			})
		}
	}
}

// Shared parts stop both ways of importing, and the message says what to do.
func TestSharedPartsStopEvenAnImportWithoutHooks(t *testing.T) {
	lead := "---\nworkerRole: foreman\n---\nLead.\n"
	for name, c := range map[string]struct {
		top   string
		files map[string]string
		want  string
	}{
		"extends":          {"extends: acme/base\n", nil, `The factory extends the shared part "acme/base"`},
		"imports":          {"", map[string]string{"imports/acme.yaml": "source: x\n"}, "imports/acme.yaml: This file in imports/"},
		"shared reference": {"", map[string]string{"workers/w/worker.md": "---\nrunner: acme/linux\n---\nW.\n"}, `the shared runner "acme/linux"`},
		"with a hook":      {"extends: acme/base\nhooks: [{format: cursor, path: /h}]\n", nil, `The hook "/h"`},
	} {
		for _, version := range []string{`"0.1"`, `"0.2.0"`, "v1alpha1"} {
			t.Run(name+" "+version, func(t *testing.T) {
				src := t.TempDir()
				files := map[string]string{
					"factory.yaml":           "schemaVersion: " + version + "\nname: t\nrepositories: []\nworkerDefaults: {model: m}\n" + c.top,
					"workers/lead/worker.md": lead,
				}
				for k, v := range c.files {
					files[k] = v
				}
				writeFiles(t, src, files)
				for _, do := range []func(src, dst string) (*ImportReport, error){Import, ImportWithoutHooks} {
					parent := t.TempDir()
					_, err := do(src, filepath.Join(parent, "out"))
					var inv *InvalidError
					if !errors.As(err, &inv) || inv.HooksOnly() {
						t.Fatalf("said %v", err)
					}
					if !strings.Contains(err.Error(), c.want) || !strings.HasSuffix(err.Error(), sharedAdvice) {
						t.Errorf("not named, or no advice: %v", err)
					}
					if left, _ := os.ReadDir(parent); len(left) != 0 {
						t.Errorf("left %v", left)
					}
				}
			})
		}
	}
}

// What did not stop the import is still reported: a defaults' hook that no
// worker takes, next to one that was agreed to.
func TestAHookNoWorkerTakesIsStillReported(t *testing.T) {
	src := t.TempDir()
	writeFiles(t, src, map[string]string{
		"factory.yaml":           head020 + "hooks: [{format: cursor, path: /a}]\nworkerDefaults:\n  hooks: [{format: cursor, path: /b}]\n",
		"workers/lead/worker.md": "---\nworkerRole: foreman\nhooks: []\n---\nLead.\n",
	})
	r, _, _ := importWithoutHooks(t, src)
	wantDropped(t, r, `The hook "/a"`, "Worker defaults (hooks)")
}
