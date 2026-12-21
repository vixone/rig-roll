package ofs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tree writes a small factory: a lead and the workers given as name and
// the front matter lines after workerRole.
func tree(t *testing.T, workers map[string]string) string {
	t.Helper()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "factory.yaml"), []byte("schemaVersion: \"0.1\"\nname: Test\nrepositories:\n  - owner: any\n    name: any\nworkerDefaults:\n  model: included\nblueprint:\n  worker: lead\n  start:\n    to: build\n  stages:\n    build:\n      worker: builder\n      prompt: Build it.\n      to: end\n"), 0o644)
	if _, ok := workers["lead"]; !ok {
		workers["lead"] = "workerRole: foreman\n"
	}
	for name, front := range workers {
		os.MkdirAll(filepath.Join(root, "workers", name), 0o755)
		os.WriteFile(filepath.Join(root, "workers", name, "worker.md"), []byte("---\n"+front+"---\n## Role\n\nYou are "+name+".\n"), 0o644)
	}
	return root
}

func TestAWorkerWithoutScaleIsOneCopy(t *testing.T) {
	f, err := Load(tree(t, map[string]string{"builder": "workerRole: implement\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if w := f.Workers["builder"]; w.Lowest != 1 || w.Highest != 1 {
		t.Fatalf("builder %d..%d", w.Lowest, w.Highest)
	}
}

func TestScaleIsRead(t *testing.T) {
	f, err := Load(tree(t, map[string]string{"builder": "workerRole: implement\nx-rig-roll:\n  tier: strong\n  scale:\n    lowest: 0\n    highest: 3\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if w := f.Workers["builder"]; w.Lowest != 0 || w.Highest != 3 {
		t.Fatalf("builder %d..%d", w.Lowest, w.Highest)
	}
}

func TestBadScaleIsRefusedInPlainWords(t *testing.T) {
	for front, want := range map[string]string{
		"x-rig-roll:\n  scale:\n    lowest: 3\n    highest: 2\n": "Builder: highest must be at least lowest.",
		"x-rig-roll:\n  scale:\n    lowest: -1\n":                "Builder: lowest must be 0 or more.",
		"x-rig-roll:\n  scale:\n    highest: 0\n":                "Builder: highest must be at least 1.",
		"x-rig-roll:\n  scale:\n    lowest: two\n":               "Builder: lowest must be a whole number.",
	} {
		_, err := Load(tree(t, map[string]string{"builder": "workerRole: implement\n" + front}))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", front, err, want)
		}
	}
}

func TestAWorkerNameMayNotLookLikeACopy(t *testing.T) {
	_, err := Load(tree(t, map[string]string{"builder": "workerRole: implement\n", "builder-2": "workerRole: implement\n"}))
	if err == nil || !strings.Contains(err.Error(), "may not end in a dash and a number") {
		t.Fatalf("%v", err)
	}
}

func TestTheLeadIsAlwaysOne(t *testing.T) {
	f, err := Load(tree(t, map[string]string{"builder": "workerRole: implement\n", "lead": "workerRole: foreman\nx-rig-roll:\n  scale:\n    lowest: 2\n    highest: 4\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if w := f.Workers["lead"]; w.Lowest != 1 || w.Highest != 1 {
		t.Fatalf("lead %d..%d", w.Lowest, w.Highest)
	}
	if len(f.Warnings) != 1 || !strings.Contains(f.Warnings[0], "Lead leads the team") {
		t.Fatalf("warnings %q", f.Warnings)
	}
}

func TestSetScaleWritesTheBoundsAndKeepsTheRest(t *testing.T) {
	root := tree(t, map[string]string{"builder": "workerRole: implement\nx-rig-roll:\n  tier: strong\n"})
	if err := SetScale(root, "builder", 1, 2); err != nil {
		t.Fatal(err)
	}
	f, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	w := f.Workers["builder"]
	if w.Lowest != 1 || w.Highest != 2 || w.Role != "implement" || !strings.Contains(w.Prompt, "You are builder.") {
		t.Fatalf("builder %+v", w)
	}
	if tier, _ := object(w.Front["x-rig-roll"])["tier"].(string); tier != "strong" {
		t.Fatalf("the tier went: %v", w.Front)
	}
	before, _ := os.ReadFile(filepath.Join(root, "workers", "builder", "worker.md"))
	if err := SetScale(root, "builder", 3, 1); err == nil || !strings.Contains(err.Error(), "highest must be at least lowest") {
		t.Fatalf("bad bounds: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(root, "workers", "builder", "worker.md"))
	if string(before) != string(after) {
		t.Fatalf("the old file was not put back:\n%s", after)
	}
}
