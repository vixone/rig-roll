// Package pitest runs the test program itself as the fake Pi and points rig-roll at it.
package pitest

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/fakepi/fake"
)

var bin string

// fakeArg, first on a test program's command line, makes it run as the fake
// Pi instead of running tests. RIGROLL_PI is the test program and this word.
const fakeArg = "-rigroll-fake-pi"

// Main runs the package's tests with the test program itself as the fake Pi.
// Call it from TestMain.
//
// The fake is package fake, part of the test program, so a change to it
// reruns the tests (Go's test cache knows it), and no fake is built while
// the tests run.
//
// A package's tests are run by several copies of the test program side by
// side, each with its own share of the tests (shards.go), and no test may
// take too long (guard.go).
func Main(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == fakeArg {
		fake.Main(os.Args[2:])
		os.Exit(0)
	}
	if len(os.Args) > 2 && os.Args[1] == watchArg {
		watch(os.Args[2])
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err == nil && strings.ContainsAny(exe, " \t") {
		err = fmt.Errorf("the test program's path %q has a space: RIGROLL_PI cannot name it", exe)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	bin = exe + " " + fakeArg
	// Taken away at once, so that no test or program it starts sees it.
	over := os.Getenv(overEnv)
	os.Unsetenv(overEnv)
	if os.Getenv(shardEnv) != "" {
		// A copy started by runSplit below, or one that only names the
		// tests: what Main sets is in its environment already.
		os.Exit(m.Run())
	}
	if !flag.Parsed() {
		flag.Parse()
	}
	dir, end, err := startRun(exe)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if os.Getenv("RIGROLL_OWNER_PI") == "" {
		// No test reads the owner's own Pi folder (his skills and packages).
		os.Setenv("RIGROLL_OWNER_PI", filepath.Join(dir, "no-owner-pi"))
	}
	// No test takes the owner's plan token, which would make rig-roll ask
	// the real provider for its limits.
	os.Unsetenv("ANTHROPIC_OAUTH_TOKEN")
	// Saves skip the flush to disk in tests: see store.NoSyncEnv. The copies
	// started below and any hub a test starts inherit it.
	os.Setenv(noSyncEnv, "1")
	usualLimit()
	code, split := runSplit(over)
	if !split {
		// A test that starts this program again (the store's does) gets a
		// copy that runs at once, under the place taken here.
		code = runSolo(m)
	}
	end()
	os.Exit(code)
}

// Rule is one line of the fake's script. Its Until and SettleUntil take a
// Gate's File.
type Rule = fake.Rule

// Gate holds the turns of a rule until the test lets them go on. It stands
// in for a delay where a test looks at what happens while a member works:
// the turn lasts as long as the test needs, on a busy machine too, and no
// longer.
type Gate struct{ File string }

func NewGate(t testing.TB) Gate { return Gate{filepath.Join(t.TempDir(), "gate")} }

// Next lets one turn go on: the one that waits there, or else the next to
// come. Two calls with no turn between them count as one.
func (g Gate) Next() { os.WriteFile(g.File, nil, 0o644) }

// Open lets every turn go on from now.
func (g Gate) Open() { os.WriteFile(g.File+".open", nil, 0o644) }

// Reached says whether a turn has come to the gate.
func (g Gate) Reached() bool { _, err := os.Stat(g.File + ".reached"); return err == nil }

// Write makes the fake write a file during its turn.
type Write = fake.Write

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
