package pitest

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Where GitHub keeps a summary of the run, a test over the limit is named
// there and does not fail the run; elsewhere it fails it.
func TestOnGitHubATestOverTheLimitIsOnlyNamed(t *testing.T) {
	ran := map[string]float64{"TestQuick": 0.2, "TestBusyComputer": 26.5}
	summary := filepath.Join(t.TempDir(), "summary")
	os.WriteFile(summary, []byte("before\n"), 0o644)

	var out bytes.Buffer
	if !judge(&out, ran, 3, 25, summary) {
		t.Fatal("the run failed on GitHub for a test over the limit")
	}
	line := "TestBusyComputer took 26.5s: no test may take longer than 25s (RIGROLL_TEST_CAP)\n"
	if out.String() != line {
		t.Fatalf("printed:\n%s\nwant:\n%s", out.String(), line)
	}
	if got, _ := os.ReadFile(summary); string(got) != "before\n- "+line {
		t.Fatalf("the summary is:\n%s", got)
	}

	out.Reset()
	if judge(&out, ran, 3, 25, "") {
		t.Fatal("the run passed, away from GitHub, with a test over the limit")
	}
	if out.String() != line {
		t.Fatalf("printed:\n%s\nwant:\n%s", out.String(), line)
	}
}

// With no test over the limit the summary stays as it was.
func TestOnGitHubAQuickRunAddsNothingToTheSummary(t *testing.T) {
	summary := filepath.Join(t.TempDir(), "summary")
	if !judge(&bytes.Buffer{}, map[string]float64{"TestSlow": 4}, 3, 25, summary) {
		t.Fatal("the run failed")
	}
	if _, err := os.Stat(summary); err == nil {
		t.Fatal("the summary was written to")
	}
}
