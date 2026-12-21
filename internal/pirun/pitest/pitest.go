// Package pitest builds the fake Pi for tests and points rig-roll at it.
package pitest

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

var bin string

// Main builds the fake Pi, runs the package's tests and removes it again.
// Call it from TestMain.
func Main(m *testing.M) {
	dir, err := os.MkdirTemp("", "rigroll-fakepi-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	bin = filepath.Join(dir, "fakepi")
	if out, err := exec.Command("go", "build", "-o", bin, "rigroll/internal/pirun/fakepi").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building the fake Pi failed: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	if os.Getenv("RIGROLL_OWNER_PI") == "" {
		// No test reads the owner's own Pi folder (his skills and packages).
		os.Setenv("RIGROLL_OWNER_PI", filepath.Join(dir, "no-owner-pi"))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// Rule is one line of the fake's script.
type Rule struct {
	Match   string           `json:"match"`
	Reply   string           `json:"reply"`
	Tools   []map[string]any `json:"tools,omitempty"`
	DelayMs int              `json:"delayMs,omitempty"`
	Exit    bool             `json:"exit,omitempty"`
	Once    bool             `json:"once,omitempty"`
	// Fail ends the turn on a failed model call with this message.
	Fail string `json:"fail,omitempty"`
	// Model, when set, is the only model (provider/id) the rule answers on.
	Model string `json:"model,omitempty"`
	Write *Write `json:"write,omitempty"`
}

// Write makes the fake write a file during its turn.
type Write struct {
	Path string `json:"Path"`
	Text string `json:"Text"`
}

// Use points RIGROLL_PI at the fake for this test, with this script. It
// returns the path of a log of every command the fakes received.
func Use(t testing.TB, rules ...Rule) string {
	t.Helper()
	if bin == "" {
		t.Fatal("pitest.Main was not called from TestMain")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "script.json")
	if rules == nil {
		rules = []Rule{}
	}
	b, _ := json.Marshal(rules)
	os.WriteFile(script, b, 0o644)
	log := filepath.Join(dir, "commands.log")
	t.Setenv("RIGROLL_PI", bin)
	t.Setenv("FAKEPI_SCRIPT", script)
	t.Setenv("FAKEPI_LOG", log)
	return log
}
