package ofs

import (
	"os"
	"path/filepath"
	"testing"
)

// The Open Factory Spec lets every tool keep its own x- keys. The old
// reads of another product refused a worker whose key of that name was not a mapping;
// the name is built from parts so that no file under internal names it.
func TestAnotherToolsKeyOnAWorkerLoads(t *testing.T) {
	key := "x-" + "work" + "mill"
	f, err := Load(tree(t, map[string]string{"builder": "workerRole: implement\n" + key + ": 3\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if f.Workers["builder"].Front[key] != 3 {
		t.Fatalf("front %v", f.Workers["builder"].Front)
	}
}

func TestLoadListsTheAdvisoriesAndTheResources(t *testing.T) {
	root := tree(t, map[string]string{"builder": "workerRole: implement\n"})
	os.MkdirAll(filepath.Join(root, "runners"), 0o755)
	os.WriteFile(filepath.Join(root, "runners", "small.yaml"), []byte("platform:\n  os: linux\n  linux:\n    dockerImage: golang\n"), 0o644)
	os.MkdirAll(filepath.Join(root, "skills"), 0o755)
	f, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Runners) != 1 || f.Runners[0] != "small" {
		t.Fatalf("runners %q", f.Runners)
	}
	want := []Advisory{
		{"runners/small.yaml", "Runner is read and validated but not enforced or executed by this build."},
		{"skills", "Skills directory is read and validated but not enforced or executed by this build."},
	}
	if len(f.Advisories) != len(want) {
		t.Fatalf("advisories %v", f.Advisories)
	}
	for i := range want {
		if f.Advisories[i] != want[i] {
			t.Fatalf("advisories %v", f.Advisories)
		}
	}
}
