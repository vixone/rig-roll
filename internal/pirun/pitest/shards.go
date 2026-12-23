package pitest

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// The tests of a package run one after another: each sets the fake Pi's
// script in the environment and some swap package-wide values, so they
// cannot share one process. Instead the test program starts several copies
// of itself, each with its own share of the tests, and passes on what they
// print. A test needs nothing for this, and a new test is included as it is.
//
// RIGROLL_TEST_PROCS sets the number of copies; 1 switches the split off.
// Without it, half the processors are used, at most 8.
//
// Every copy takes one of the machine's test places first (slots.go),
// so several runs at once queue instead of overloading the machine.
// RIGROLL_TEST_SLOTS sets the number of places; without it, as above, and
// half of that while a Mac runs on its battery.

const (
	procsEnv = "RIGROLL_TEST_PROCS"
	slotsEnv = "RIGROLL_TEST_SLOTS"
	// firstEnv marks a run rig-roll started as a check: its copies get the
	// places before any other run's (slots.go). FirstEnv in
	// internal/factory/check.go is the same name.
	firstEnv = "RIGROLL_TEST_FIRST"
	shardEnv = "RIGROLL_TEST_SHARD" // "list", or the number of a copy

	// noSyncEnv is store.NoSyncEnv, repeated here so that the store's own
	// tests need not depend on this package's.
	noSyncEnv = "RIGROLL_NO_SYNC"

	// Fewer tests than this per copy are not worth a split.
	splitAtLeast = 8
)

// procs is the number of copies to run.
func procs() int { return countFrom(procsEnv) }

// slots is the number of test copies the machine runs at once, over every
// run on it. On battery it is half, rounded up, unless RIGROLL_TEST_SLOTS
// says: the runs take longer, and the machine draws less while they do.
func slots() int {
	n := countFrom(slotsEnv)
	if os.Getenv(slotsEnv) == "" && onBattery() {
		n = (n + 1) / 2
	}
	return n
}

// onBattery reports whether a Mac runs on its battery, asked once per test
// program. Another system, or a Mac that does not say, counts as plugged in.
var onBattery = sync.OnceValue(func() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	out, _ := exec.Command("pmset", "-g", "batt").Output()
	return bytes.Contains(out, []byte("'Battery Power'"))
})

func countFrom(env string) int {
	if v := os.Getenv(env); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			return n
		}
	}
	n := runtime.NumCPU() / 2
	if n > 8 {
		n = 8
	}
	if n < 1 {
		n = 1
	}
	return n
}

// soloFlags are test flags whose output is one file or one figure for the
// whole run, or which pick something other than tests: with any of them
// set the tests run in this one process.
var soloFlags = []string{
	"test.list", "test.bench", "test.fuzz", "test.coverprofile", "test.gocoverdir",
	"test.cpuprofile", "test.memprofile", "test.blockprofile", "test.mutexprofile",
	"test.trace", "test.shuffle", "test.failfast", "test.fuzzworker",
}

// runSplit runs the tests in several copies of this program and returns
// the exit code. split is false when it did not: the caller then runs them
// itself.
func runSplit() (code int, split bool) {
	n := procs()
	if n < 2 || os.Getenv(shardEnv) != "" {
		return 0, false
	}
	if !flag.Parsed() {
		flag.Parse()
	}
	for _, name := range soloFlags {
		if f := flag.Lookup(name); f != nil && f.Value.String() != f.DefValue {
			return 0, false
		}
	}
	if os.Getenv("GOCOVERDIR") != "" {
		// Built with coverage: each copy's figure would be for its share only.
		return 0, false
	}
	run := ""
	if f := flag.Lookup("test.run"); f != nil {
		run = f.Value.String()
	}
	top, rest := run, ""
	if i := strings.Index(run, "/"); i >= 0 {
		top, rest = run[:i], run[i:]
	}
	names, err := listTests(top)
	if err != nil || len(names) < 2*splitAtLeast {
		return 0, false
	}
	if most := len(names) / splitAtLeast; n > most {
		n = most
	}
	shares := make([][]string, n)
	for i, name := range names {
		shares[i%n] = append(shares[i%n], name)
	}
	args := argsWithoutRun(os.Args[1:])

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex // one copy's output is printed whole
		failed bool
	)
	for i, share := range shares {
		wg.Add(1)
		go func(i int, share []string) {
			defer wg.Done()
			pattern := "^(" + strings.Join(share, "|") + ")$" + rest
			cmd := exec.Command(os.Args[0], append(args[:len(args):len(args)], "-test.run="+pattern)...)
			cmd.Env = append(os.Environ(), shardEnv+"="+strconv.Itoa(i+1))
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			release := takeSlot()
			err := cmd.Run()
			release()
			mu.Lock()
			defer mu.Unlock()
			os.Stdout.Write(withoutVerdict(out.Bytes()))
			if err != nil {
				failed = true
				if _, exited := err.(*exec.ExitError); !exited {
					fmt.Fprintf(os.Stdout, "copy %d of the tests did not run: %v\n", i+1, err)
				}
			}
		}(i, share)
	}
	wg.Wait()
	if failed {
		fmt.Println("FAIL")
		return 1, true
	}
	fmt.Println("PASS")
	return 0, true
}

// listTests asks a copy of this program for the names of the tests that
// match the pattern.
func listTests(pattern string) ([]string, error) {
	if pattern == "" {
		pattern = "."
	}
	cmd := exec.Command(os.Args[0], "-test.list="+pattern)
	cmd.Env = append(os.Environ(), shardEnv+"=list")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Test") && !strings.ContainsAny(line, " \t") {
			names = append(names, line)
		}
	}
	return names, nil
}

// argsWithoutRun drops -test.run from the arguments, in both its forms.
func argsWithoutRun(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := strings.TrimPrefix(args[i], "-")
		a = strings.TrimPrefix(a, "-")
		if a == "test.run" {
			i++ // its value is the next word
			continue
		}
		if strings.HasPrefix(a, "test.run=") {
			continue
		}
		out = append(out, args[i])
	}
	return out
}

// withoutVerdict drops a copy's own last line PASS or FAIL: the whole run
// says it once.
func withoutVerdict(out []byte) []byte {
	lines := bytes.SplitAfter(out, []byte("\n"))
	kept := lines[:0]
	for _, l := range lines {
		switch string(bytes.TrimRight(l, "\r\n")) {
		case "PASS", "FAIL":
			continue
		}
		kept = append(kept, l)
	}
	return bytes.Join(kept, nil)
}
