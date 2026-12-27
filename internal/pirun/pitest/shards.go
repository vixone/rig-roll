package pitest

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// The tests of a package run one after another: each sets the fake Pi's
// script in the environment and some swap package-wide values, so they
// cannot share one process. Instead the test program starts copies of
// itself side by side, each with a batch of the tests (times.go), and
// passes on what they print. A test needs nothing for this, and a new test
// is included as it is. A run of one test alone stays in the test program,
// which prints as the test goes.
//
// RIGROLL_TEST_PROCS sets how many copies run side by side; 1 switches the
// split off. Without it, half the processors are used, at most 8.
//
// Every copy takes one of the machine's test places first (slots.go) and
// gives it back after its batch, so several runs at once take turns
// instead of overloading the machine, and a package with few tests does
// not wait for one with many. RIGROLL_TEST_SLOTS sets the number of
// places; without it, as above, and half of that while a Mac runs on its
// battery.

const (
	procsEnv = "RIGROLL_TEST_PROCS"
	slotsEnv = "RIGROLL_TEST_SLOTS"
	// firstEnv marks a run rig-roll started as a check: its copies get the
	// places before any other run's (slots.go). FirstEnv in
	// internal/factory/check.go is the same name.
	firstEnv = "RIGROLL_TEST_FIRST"
	// memberEnv is set for a team member's Pi and all it starts (memberEnv
	// in internal/factory/member.go): a member's own test run.
	memberEnv = "RIGROLL_ROLE"
	shardEnv  = "RIGROLL_TEST_SHARD" // "list" or the number of a copy

	// noSyncEnv is store.NoSyncEnv, repeated here: the store's own tests
	// call Main, so this package cannot import the store.
	noSyncEnv = "RIGROLL_NO_SYNC"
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
	n := max(min(runtime.NumCPU()/2, 8), 1)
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
// itself. over is the file of a check's second run (guard.go), or "".
func runSplit(over string) (code int, split bool) {
	n := procs()
	if n < 2 || os.Getenv(shardEnv) != "" {
		return 0, false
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
	if err != nil || len(names) < 2 {
		return 0, false
	}
	file := timesFile()
	queue := batches(names, loadTimes(file))
	if n > len(queue) {
		n = len(queue)
	}
	args := argsWithout(os.Args[1:], "test.run", "test.testlogfile")
	if f := flag.Lookup("test.timeout"); f != nil {
		args = append(args, "-test.timeout="+f.Value.String()) // usualLimit
	}
	// go test keeps a result for as long as what the tests read stays the
	// same, and learns what they read from a log the test program writes.
	// Every copy writes a log of its own, and the run puts them together.
	read := inputs{seen: map[string]bool{}}
	if f := flag.Lookup("test.testlogfile"); f != nil {
		read.file = f.Value.String()
	}
	read.home, _ = os.Getwd()
	// What the guard reads is read here and not by a copy: named in the
	// log, a change to one runs the tests again.
	read.lines = append(read.lines, "getenv "+budgetEnv, "getenv "+capEnv, "getenv "+summaryEnv)
	// The copies always say how long each test took. Without -v or -json
	// in the run, only what go test would show of it is passed on.
	loud := false
	if f := flag.Lookup("test.v"); f != nil {
		loud = f.Value.String() != "false" && f.Value.String() != ""
	}
	if !loud {
		args = append(args, "-test.v=test2json")
	}

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex // the queue; and one copy's output is printed whole
		failed bool
		copies int
		ran    = map[string]float64{}
		clock  waitClock
		short  = shortRun()
		late   = lateRun(&clock, short)
	)
	defer clock.sayOnStop(stops...)()
	next := func() (batch []string, number int) {
		mu.Lock()
		defer mu.Unlock()
		if len(queue) == 0 {
			return nil, 0
		}
		batch, queue = queue[0], queue[1:]
		copies++
		return batch, copies
	}
	left := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(queue)
	}
	for i := 0; i < n; i++ {
		wg.Go(func() {
			mine := rank()
			for left() > 0 {
				clock.add(0, 1)
				taken := lineUp(mine, short, late)
				clock.add(1, -1)
				release := func() { taken(); clock.add(-1, 0) }
				if mine == rankMember {
					mine = rankTurned
				}
				batch, number := next()
				if batch == nil {
					release()
					return
				}
				pattern := "^(" + strings.Join(batch, "|") + ")$" + rest
				cmd := exec.Command(os.Args[0], append(args[:len(args):len(args)], "-test.run="+pattern)...)
				log := ""
				if read.file != "" {
					log = read.file + "." + strconv.Itoa(number)
					cmd.Args = append(cmd.Args, "-test.testlogfile="+log)
				}
				cmd.Env = append(os.Environ(), shardEnv+"="+strconv.Itoa(number))
				var out bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &out
				err := cmd.Run()
				release()
				parts := parse(out.Bytes())
				shown := out.Bytes()
				if !loud {
					shown = quiet(parts)
				}
				mu.Lock()
				read.add(log)
				os.Stdout.Write(withoutVerdict(shown))
				for _, p := range parts {
					if p.verdict == "PASS" || p.verdict == "FAIL" {
						ran[p.test] = p.secs
					}
				}
				if err != nil {
					failed = true
					if _, exited := err.(*exec.ExitError); !exited {
						fmt.Fprintf(os.Stdout, "copy %d of the tests did not run: %v\n", number, err)
					}
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	saveTimes(file, ran)
	limit, summary := seconds(capEnv, capSeconds), os.Getenv(summaryEnv)
	// A check's file takes the place of GitHub's summary. One that cannot be
	// written is left out, and the limit fails the run.
	if f, err := os.OpenFile(over, os.O_WRONLY, 0); err == nil {
		f.Close()
		summary = over
		if !guard(io.Discard, ran, 0, limit) {
			// go test would keep the package as passed and not time it
			// again; the file's name is new for each check.
			read.lines = append(read.lines, "getenv "+overEnv)
		}
	}
	read.save()
	if !judge(os.Stdout, ran, seconds(budgetEnv, budgetSeconds), limit, summary) {
		failed = true
	}
	if failed {
		clock.say()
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
	for line := range strings.SplitSeq(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Test") && !strings.ContainsAny(line, " \t") {
			names = append(names, line)
		}
	}
	return names, nil
}

// argsWithout drops these flags from the arguments, in both their forms.
func argsWithout(args []string, flags ...string) []string {
	var out []string
next:
	for i := 0; i < len(args); i++ {
		a := strings.TrimPrefix(args[i], "-")
		a = strings.TrimPrefix(a, "-")
		for _, f := range flags {
			if a == f {
				i++ // its value is the next word
				continue next
			}
			if strings.HasPrefix(a, f+"=") {
				continue next
			}
		}
		out = append(out, args[i])
	}
	return out
}

// inputs is the run's log of what its tests read (-test.testlogfile), put
// together from the copies' logs.
type inputs struct {
	file  string // "" when go test asked for none
	home  string // the package's folder, where every copy starts
	seen  map[string]bool
	lines []string
}

// add takes in a copy's log and removes the file. A line is kept once,
// except in a log with a change of folder: there the order says which
// folder a name is in, so it is kept whole and ends back in the package's.
func (in *inputs) add(log string) {
	if log == "" {
		return
	}
	b, _ := os.ReadFile(log)
	os.Remove(log)
	moved := bytes.Contains(b, []byte("\nchdir "))
	for l := range strings.SplitSeq(string(b), "\n") {
		if l == "" || strings.HasPrefix(l, "#") || (!moved && in.seen[l]) {
			continue
		}
		in.seen[l] = !moved
		in.lines = append(in.lines, l)
	}
	if moved {
		in.lines = append(in.lines, "chdir "+in.home)
	}
}

func (in *inputs) save() {
	if in.file != "" {
		os.WriteFile(in.file, []byte("# test log\n"+strings.Join(in.lines, "\n")+"\n"), 0o644)
	}
}

// withoutVerdict drops a copy's own last line PASS or FAIL: the whole run
// says it once.
func withoutVerdict(out []byte) []byte {
	lines := bytes.SplitAfter(out, []byte("\n"))
	kept := lines[:0]
	for _, l := range lines {
		switch string(bytes.TrimRight(bytes.TrimPrefix(l, []byte{framing}), "\r\n")) {
		case "PASS", "FAIL":
			continue
		}
		kept = append(kept, l)
	}
	return bytes.Join(kept, nil)
}
