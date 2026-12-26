//go:build unix

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What rig-roll opens a link or a folder with is waited for, so no dead
// process stays behind.
func TestAnOpenerLeavesNoDeadProcess(t *testing.T) {
	dir := t.TempDir()
	said := filepath.Join(dir, "pid")
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho $$ >'"+said+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for name, open := range map[string]func() error{
		"a link":   func() error { return OpenURL("example") },
		"a folder": func() error { return Reveal(dir) },
	} {
		os.Remove(said)
		if err := open(); err != nil {
			t.Fatal(err)
		}
		var pid, stat string
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if b, _ := os.ReadFile(said); strings.HasSuffix(string(b), "\n") {
				pid = strings.TrimSpace(string(b))
				out, err := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
				if err != nil {
					break // no such process any more
				}
				stat = strings.TrimSpace(string(out))
			}
			if time.Now().After(end) {
				t.Fatalf("%s: process %q is still there, state %q", name, pid, stat)
			}
		}
	}
}
