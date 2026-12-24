package pitest

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every package with tests calls Main from TestMain. Without it a
// package's tests run outside the machine's test places and past the guard.
func TestEveryPackageWithTestsCallsMain(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	calls := regexp.MustCompile(`(?m)^func TestMain\(m \*testing\.M\) \{ (pitest\.)?Main\(m\) \}$`)
	with := map[string]bool{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); path != root && (n[0] == '.' || n[0] == '_' || n == "testdata") {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			with[filepath.Dir(path)] = with[filepath.Dir(path)] || calls.Match(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(with) < 10 {
		t.Fatalf("found tests in %d folders under %s: the walk is wrong", len(with), root)
	}
	for dir, ok := range with {
		if !ok {
			rel, _ := filepath.Rel(root, dir)
			t.Errorf("%s has tests and no \"func TestMain(m *testing.M) { pitest.Main(m) }\"", rel)
		}
	}
}

// A test over the budget is named, longest first, and the run stands.
func TestATestOverTheBudgetIsNamed(t *testing.T) {
	var out bytes.Buffer
	ran := map[string]float64{"TestQuick": 0.2, "TestSlow": 4.25, "TestSlower": 12, "TestAtTheBudget": 3}
	if !guard(&out, ran, 3, 30) {
		t.Fatalf("the run failed with no test over the limit:\n%s", out.String())
	}
	want := "tests over 3s (RIGROLL_TEST_BUDGET):\n" +
		"      12.0s TestSlower\n" +
		"       4.2s TestSlow\n"
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

// A test over the limit fails the run and is named with the limit.
func TestATestOverTheLimitFailsTheRun(t *testing.T) {
	var out bytes.Buffer
	if guard(&out, map[string]float64{"TestQuick": 0.2, "TestEndless": 31.5}, 3, 30) {
		t.Fatal("the run passed with a test of 31.5s and a limit of 30s")
	}
	want := "TestEndless took 31.5s: no test may take longer than 30s (RIGROLL_TEST_CAP)\n"
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

// 0 switches the budget or the limit off, and a run of quick tests says
// nothing.
func TestTheGuardIsSwitchedOffByZero(t *testing.T) {
	var out bytes.Buffer
	ran := map[string]float64{"TestSlow": 5, "TestEndless": 99}
	if !guard(&out, ran, 0, 0) || out.Len() != 0 {
		t.Fatalf("switched off, the guard said:\n%s", out.String())
	}
	if !guard(&out, map[string]float64{"TestQuick": 0.2}, 3, 30) || out.Len() != 0 {
		t.Fatalf("of a quick test the guard said:\n%s", out.String())
	}
	t.Setenv(capEnv, "0")
	if got := seconds(capEnv, capSeconds); got != 0 {
		t.Fatalf("%s=0 gives a limit of %gs", capEnv, got)
	}
	t.Setenv(capEnv, "12.5")
	if got := seconds(capEnv, capSeconds); got != 12.5 {
		t.Fatalf("%s=12.5 gives a limit of %gs", capEnv, got)
	}
	t.Setenv(capEnv, "soon")
	if got := seconds(capEnv, capSeconds); got != capSeconds {
		t.Fatalf("%s=soon gives a limit of %gs, want %gs", capEnv, got, capSeconds)
	}
}
