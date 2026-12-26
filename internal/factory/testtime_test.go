package factory

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// On a project that runs its tests in rig-roll's test places, a member's go
// test gets an hour, so that waiting for a place does not use up go's limit.
// Elsewhere go's limit stands, and so does one the environment already has.
func TestAMembersGoTestDoesNotCountTheWaitForAPlace(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	env := func() (flags []string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, e := range f.memberEnv(f.member("builder")) {
			if v, ok := strings.CutPrefix(e, "GOFLAGS="); ok {
				flags = append(flags, v)
			}
		}
		return flags
	}
	t.Setenv("GOFLAGS", "")
	if got := env(); got != nil {
		t.Errorf("a project without test places: GOFLAGS=%q", got)
	}
	places := filepath.Join(f.Project, "internal", "pirun", "pitest")
	os.MkdirAll(places, 0o755)
	os.WriteFile(filepath.Join(places, "slots.go"), []byte("package pitest\n"), 0o644)
	for have, want := range map[string]string{
		"":              "-timeout=1h0m0s",
		"-mod=mod":      "-mod=mod -timeout=1h0m0s",
		"-timeout=5m":   "",
		"-v -timeout=0": "",
	} {
		t.Setenv("GOFLAGS", have)
		if got := strings.Join(env(), "|"); got != want {
			t.Errorf("GOFLAGS=%q gives a member %q, want %q", have, got, want)
		}
	}
}

// fakeGo puts a shell script named go first in PATH for this test and
// returns the name of the log it may write, its own with ".log".
func fakeGo(t *testing.T, script string) (log string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return filepath.Join(dir, "go.log")
}

// A run_checks run that is stopped first gets SIGUSR1, so that the test
// program can still say how long it waited, and that is kept. go ignores the
// signal; the script stands for both.
func TestAStoppedRunOfRunChecksKeepsWhatItSaid(t *testing.T) {
	log := fakeGo(t, `trap 'echo waited 9s for a test place; exit 1' USR1
echo >> "$0.log"
while :; do sleep 0.05; done`)
	got := extRun(t, "checks", `
const { existsSync } = await import("node:fs");
const stop = new AbortController();
const ready = setInterval(() => { if (existsSync(`+strconv.Quote(log)+`)) { clearInterval(ready); stop.abort(); } }, 20);
const r = await tools.run_checks.execute("1", { which: "all" }, stop.signal);
console.log(r.content[0].text);`)
	// The shell may add a line about its own sleep, which the signal ends.
	if !strings.HasPrefix(got, "go vet ./... was stopped.\n") || !strings.HasSuffix(got, "waited 9s for a test place") || strings.Contains(got, "go test") {
		t.Fatalf("answer: %q", got)
	}
}
