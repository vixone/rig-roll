package update

import (
	"os"
	"path/filepath"
	"testing"
)

// T-273: a build that worked waits for the members before it replaces the
// binary; a failed build asks nobody to wait.

func TestARestartWaitsAfterTheBuildAndBeforeTheSwap(t *testing.T) {
	dir, _ := source(t, "package main\n\nfunc main() {}\n")
	exe := filepath.Join(t.TempDir(), "rig-roll")
	os.WriteFile(exe, []byte("old binary"), 0o755)
	restarted := make(chan struct{}, 1)
	u := New(exe, filepath.Join(dir, "main.go"), func() { restarted <- struct{}{} })
	answer := make(chan bool)
	u.Wait = func() bool { return <-answer }
	if err := u.Rebuild(); err != nil {
		t.Fatal(err)
	}
	wait(t, u, "waiting")
	if b, _ := os.ReadFile(exe); string(b) != "old binary" {
		t.Fatal("the binary was replaced before the wait ended")
	}
	if err := u.Rebuild(); err != ErrBusy {
		t.Fatalf("a build while one waits: %v", err)
	}
	// No: nothing is replaced and nothing restarts.
	answer <- false
	wait(t, u, "idle")
	if b, _ := os.ReadFile(exe); string(b) != "old binary" {
		t.Fatal("the binary was replaced")
	}
	if _, err := os.Stat(exe + ".next"); err == nil {
		t.Fatal("the build was left beside it")
	}
	if len(restarted) != 0 {
		t.Fatal("restarted")
	}
	// Yes: the swap, then the restart.
	if err := u.Rebuild(); err != nil {
		t.Fatal(err)
	}
	wait(t, u, "waiting")
	answer <- true
	wait(t, u, "restarting")
	<-restarted
	if b, _ := os.ReadFile(exe); string(b) == "old binary" {
		t.Fatal("the binary was not replaced")
	}
}

func TestAFailedBuildAsksNobodyToWait(t *testing.T) {
	dir, _ := source(t, "package main\n\nfunc main() { this is not go }\n")
	exe := filepath.Join(t.TempDir(), "rig-roll")
	os.WriteFile(exe, []byte("old binary"), 0o755)
	u := New(exe, filepath.Join(dir, "main.go"), nil)
	u.Wait = func() bool {
		t.Error("asked to wait for a failed build")
		return true
	}
	if err := u.Rebuild(); err != nil {
		t.Fatal(err)
	}
	wait(t, u, "failed")
}
