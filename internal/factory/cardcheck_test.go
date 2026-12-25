package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// T-268: the Lead's turn says when a failed check's output was cut, and
// names the file with it.
func TestTheLeadIsToldAFailedChecksOutputWasCut(t *testing.T) {
	f, _ := checked(t, "echo FIRST-FAILURE; yes padding | head -n 2000; echo LAST-FAILURE; exit 1")
	d := pending(item(t, f, "T-1"))
	f.mu.Lock()
	prompt := f.cardPrompt(f.items["T-1"], d)
	f.mu.Unlock()
	file := filepath.Join(f.convDir("T-1"), "check.txt")
	for _, want := range []string{"Only the end", "earlier failures may be missing", file, "LAST-FAILURE"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the turn lacks %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "FIRST-FAILURE\n") {
		t.Errorf("the output was not cut:\n%s", prompt)
	}
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), "FIRST-FAILURE\npadding") {
		t.Errorf("%s lacks the first failure: %v", file, err)
	}
}

func TestCheckWordsNameTheFile(t *testing.T) {
	for _, c := range []struct {
		output string
		cut    bool
	}{
		{"--- FAIL: TestSomething", false},
		{"", false},
		{strings.Repeat("x", 2001), true},
		// cut by check.go, then short once its blank end is trimmed
		{"…--- FAIL: TestSomething" + strings.Repeat("\n", 4000), true},
	} {
		got := checkWordsOf(&Item{}, &Decision{Check: &CheckResult{Command: "go test", Code: 1, Output: c.output}}, "go test", "/conv/T-1/check.txt")
		if !strings.Contains(got, "/conv/T-1/check.txt") || strings.Contains(got, "may be missing") != c.cut {
			t.Errorf("output of %d bytes, cut %v:\n%s", len(c.output), c.cut, got)
		}
	}
}
