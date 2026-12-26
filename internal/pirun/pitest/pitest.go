// Package pitest runs the test program itself as the fake Pi and points rig-roll at it.
package pitest

import (
	"encoding/json"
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
	exe, err := os.Executable()
	if err == nil && strings.ContainsAny(exe, " \t") {
		err = fmt.Errorf("the test program's path %q has a space: RIGROLL_PI cannot name it", exe)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	bin = exe + " " + fakeArg
	if os.Getenv(shardEnv) != "" {
		// A copy started by runSplit below, or one that only names the
		// tests: what Main sets is in its environment already.
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "rigroll-test-")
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
	code, split := runSplit()
	if !split {
		// A test that starts this program again (the store's does) gets a
		// copy that runs at once, under the place taken here.
		os.Setenv(shardEnv, "solo")
		release := takeSlot()
		// What a test starts of this program again runs in this place, as a
		// copy's does: with one place it would wait for its own parent.
		os.Setenv(shardEnv, "1")
		code = m.Run()
		release()
	}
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
	// Parallel runs the tool calls at once.
	Parallel bool `json:"parallel,omitempty"`
	Once     bool `json:"once,omitempty"`
	// Fail ends the turn on a failed model call with this message.
	Fail string `json:"fail,omitempty"`
	// Model, when set, is the only model (provider/id) the rule answers on.
	Model string `json:"model,omitempty"`
	Write *Write `json:"write,omitempty"`
	// LingerMs holds the moment at a turn's end in which Pi refuses a steer
	// ("not running") and a prompt ("already") alike.
	LingerMs int `json:"lingerMs,omitempty"`
	// Context makes the turn report a model call that used this many
	// tokens and called tools, before the turn's delay.
	Context int `json:"context,omitempty"`
	// Cost is dollars the session has spent when the turn's delay starts.
	Cost float64 `json:"cost,omitempty"`
	// SignIn is the file that stands for Pi's sign-in: a fake started
	// without it refuses prompts that hold Match, and only those.
	SignIn string `json:"signIn,omitempty"`
	// Until is a Gate's File: the turn waits there, in place of DelayMs.
	Until string `json:"until,omitempty"`
	// SettleUntil is a Gate's File: the turn is over and waits there before
	// agent_settled, taking steers no run will read.
	SettleUntil string `json:"settleUntil,omitempty"`
}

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
