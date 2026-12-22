package pitest

import (
	"reflect"
	"testing"
)

func TestArgsWithoutRunDropsBothForms(t *testing.T) {
	got := argsWithoutRun([]string{"-test.v=true", "-test.run=TestA", "-test.timeout=10m", "--test.run", "TestB", "-test.count=1"})
	want := []string{"-test.v=true", "-test.timeout=10m", "-test.count=1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestWithoutVerdictKeepsEverythingElse(t *testing.T) {
	in := "--- FAIL: TestA (0.01s)\n    a_test.go:3: PASS is a word here\nFAIL\n"
	want := "--- FAIL: TestA (0.01s)\n    a_test.go:3: PASS is a word here\n"
	if got := string(withoutVerdict([]byte(in))); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := string(withoutVerdict([]byte("PASS\n"))); got != "" {
		t.Fatalf("got %q, want nothing", got)
	}
}

func TestProcsReadsTheEnvironment(t *testing.T) {
	t.Setenv(procsEnv, "3")
	if procs() != 3 {
		t.Fatalf("procs() = %d, want 3", procs())
	}
	t.Setenv(procsEnv, "none")
	if procs() < 1 {
		t.Fatal("procs() must be at least 1")
	}
}
