package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A damaged settings.json does not stop rig-roll, which says so in the terminal.
func TestADamagedSettingsFileIsSaidAndRigRollStarts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("RIGROLL_HOME", home)
	p := filepath.Join(home, "settings.json")
	if err := os.WriteFile(p, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	h, err := newHub("")
	os.Stderr = old
	w.Close()
	said, _ := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	h.Close()
	if !strings.Contains(string(said), p) || !strings.Contains(string(said), "without the models named in it") {
		t.Fatalf("said %q", said)
	}
	if b, _ := os.ReadFile(p); string(b) != "{" {
		t.Fatalf("written over: %s", b)
	}
}
