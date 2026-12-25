package ofs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withOwn(t *testing.T, add string) (string, string) {
	t.Helper()
	root := tree(t, map[string]string{"builder": "workerRole: implement\n"})
	path := filepath.Join(root, "factory.yaml")
	b, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(b, add...), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, path
}

func TestSwitchesAreRead(t *testing.T) {
	for add, want := range map[string][2]bool{
		"":                                      {true, false},
		"x-rig-roll:\n  leadRoutes: rig-roll\n": {true, false},
		"x-rig-roll:\n  smallRoute: false\n  auto: true\n": {false, true},
		"x-rig-roll:\n  smallRoute: true\n  auto: false\n": {true, false},
	} {
		root, _ := withOwn(t, add)
		f, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		if f.SmallRoute != want[0] || f.Auto != want[1] {
			t.Errorf("%q: small route %v, auto %v", add, f.SmallRoute, f.Auto)
		}
	}
	for add, want := range map[string]string{
		"x-rig-roll:\n  smallRoute: sometimes\n": "Set x-rig-roll.smallRoute to true or false",
		"x-rig-roll:\n  auto: 1\n":               "Set x-rig-roll.auto to true or false",
	} {
		root, _ := withOwn(t, add)
		if _, err := Load(root); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", add, err)
		}
	}
}

// Only the two values change: in every shipped folder the other lines stay
// byte for byte, and switching back gives the file it was.
func TestSetSwitchesKeepsTheRestOfTheFile(t *testing.T) {
	yes, no := true, false
	for _, src := range []string{"../../templates/starter", "../../templates/debug", "../../templates/solo", "../../templates/workers", "../../factory"} {
		root := filepath.Join(t.TempDir(), "factory")
		if err := os.CopyFS(root, os.DirFS(src)); err != nil {
			t.Fatal(err)
		}
		if f, err := Load(root); err != nil || object(f.Raw["x-rig-roll"])["leadRoutes"] != "rig-roll" {
			t.Fatalf("%s does not write out leadRoutes: %v", src, err)
		}
		path := filepath.Join(root, "factory.yaml")
		before, _ := os.ReadFile(path)
		if err := SetSwitches(root, &no, &yes); err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(strings.Replace(string(before), "smallRoute: true", "smallRoute: false", 1), "auto: false", "auto: true", 1)
		if got, _ := os.ReadFile(path); string(got) != want {
			t.Errorf("%s became:\n%s", src, got)
		}
		if err := SetSwitches(root, &yes, &no); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != string(before) {
			t.Errorf("%s did not come back:\n%s", src, got)
		}
	}
}

func TestSetSwitchesOnOtherFiles(t *testing.T) {
	yes, no := true, false
	// No x-rig-roll yet, and only the one that is given.
	root, path := withOwn(t, "")
	if err := SetSwitches(root, nil, &yes); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.HasSuffix(string(b), "x-rig-roll:\n  auto: true\n") {
		t.Fatalf("%s", b)
	}
	info, _ := os.Stat(path)
	if err := SetSwitches(root, nil, &yes); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.Stat(path); !os.SameFile(info, again) {
		t.Error("a file that already says so was written")
	}
	// Settings behind an alias are written out, not lost.
	root, path = withOwn(t, "x-other: &own\n  leadRoutes: ask\nx-rig-roll: *own\n")
	if err := SetSwitches(root, &no, nil); err != nil {
		t.Fatal(err)
	}
	f, err := Load(root)
	b, _ := os.ReadFile(path)
	if err != nil || !f.AskLead || f.SmallRoute || strings.Count(string(b), "smallRoute") != 1 {
		t.Fatalf("%v\n%s", err, b)
	}
	// A folder that does not load is put back.
	root, path = withOwn(t, "x-rig-roll:\n  leadRoutes: sometimes\n")
	before, _ := os.ReadFile(path)
	if err := SetSwitches(root, &no, &yes); err == nil || !strings.Contains(err.Error(), "leadRoutes") {
		t.Fatalf("%v", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("not put back:\n%s", after)
	}
}
