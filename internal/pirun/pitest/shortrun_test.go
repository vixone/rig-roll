package pitest

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// ownPlaces gives a test places and a line of its own, this many places.
func ownPlaces(t *testing.T, n int) (dir string) {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv(slotsEnv, strconv.Itoa(n))
	dir = filepath.Join(os.TempDir(), "rigroll-test-slots")
	if err := os.MkdirAll(filepath.Join(dir, "line"), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// gets waits for a place from the channel.
func gets(t *testing.T, got chan func(), who string) func() {
	t.Helper()
	select {
	case release := <-got:
		return release
	case <-time.After(5 * time.Second):
		t.Fatalf("%s never got a place", who)
		return nil
	}
}

func asks(rank int, short bool) chan func() {
	got := make(chan func(), 1)
	go func() { got <- lineUp(rank, short) }()
	return got
}

// A check keeps every place busy and more of its copies wait: a run that
// names a few tests gets a place all the same, and one of a whole package
// stays out.
func TestAShortRunGetsAPlaceWhileACheckKeepsThemAllBusy(t *testing.T) {
	dir := ownPlaces(t, 2)
	done := make(chan struct{})
	var check sync.WaitGroup
	for range 4 {
		check.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				release := takeSlotAs(rankCheck)
				time.Sleep(100 * time.Millisecond)
				release()
			}
		})
	}
	for !checkWaits(filepath.Join(dir, "first")) {
		time.Sleep(5 * time.Millisecond)
	}
	wide := asks(rankMember, false)
	gets(t, asks(rankMember, true), "the short run")()
	select {
	case <-wide:
		t.Error("a run of a whole package got a place while a check waited")
	default:
	}
	close(done)
	check.Wait()
	gets(t, wide, "the run of a whole package")()
}

// A copy that has had no turn goes before one that has had one.
func TestACopyWithoutATurnGoesFirst(t *testing.T) {
	inTurn(t, []int{rankTurned, rankTurned, rankMember}, []int{2, 0, 1})
}

// While a check's copy waits, holding the gate, a member's run of a whole
// package takes no free place.
func TestOnlyAShortRunPassesTheGate(t *testing.T) {
	dir := ownPlaces(t, 2)
	gate, err := os.OpenFile(filepath.Join(dir, "first"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	syscall.Flock(int(gate.Fd()), syscall.LOCK_EX)
	fresh, turned := asks(rankMember, false), asks(rankTurned, false)
	select {
	case <-fresh:
		t.Fatal("a fresh copy passed the gate")
	case <-turned:
		t.Fatal("a copy that had a turn passed the gate")
	case <-time.After(300 * time.Millisecond):
	}
	gets(t, asks(rankTurned, true), "the short run")()
	syscall.Flock(int(gate.Fd()), syscall.LOCK_UN)
	gets(t, fresh, "the fresh copy")()
	gets(t, turned, "the other copy")()
}

// A test program built before the short lanes knows the gate and stands in
// the line as "2-": a check holds the gate as before and goes before it.
func TestARunBuiltBeforeStaysOutOfAChecksWay(t *testing.T) {
	dir := ownPlaces(t, 1)
	held := takeSlotAs(rankOwner)
	old, err := os.OpenFile(filepath.Join(dir, "line", "2-00000000000000000001-1-1"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	syscall.Flock(int(old.Fd()), syscall.LOCK_EX)
	check := asks(rankCheck, false)
	for end := time.Now().Add(5 * time.Second); !checkWaits(filepath.Join(dir, "first")); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the check does not hold the gate")
		}
	}
	held()
	gets(t, check, "the check")()
}

// Short runs hold at most half the places ahead of everyone.
func TestShortRunsTakeAtMostHalfThePlaces(t *testing.T) {
	dir := ownPlaces(t, 4)
	var held []func()
	for range 4 {
		held = append(held, takeSlotAs(rankOwner))
	}
	var got []chan func()
	for range 3 {
		got = append(got, asks(rankMember, true))
	}
	ahead := func() (n int) {
		entries, _ := os.ReadDir(filepath.Join(dir, "line"))
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), strconv.Itoa(rankShort)+"-") {
				n++
			}
		}
		return n
	}
	for end := time.Now().Add(5 * time.Second); ahead() < 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d short runs stand ahead, want 2", ahead())
		}
	}
	time.Sleep(200 * time.Millisecond)
	if n := ahead(); n != 2 {
		t.Errorf("%d short runs stand ahead, want 2", n)
	}
	for _, release := range held {
		release()
	}
	for _, g := range got {
		gets(t, g, "a short run")()
	}
}

func TestWhatCountsAsAShortRun(t *testing.T) {
	secs := map[string]float64{"TestSlow": 40, "TestQuick": 0.5}
	many := make([]string, 61)
	for i := range many {
		many[i] = "TestNew" + strconv.Itoa(i)
	}
	for _, c := range []struct {
		names []string
		count int
		want  bool
	}{
		{nil, 1, true},
		{[]string{"TestSlow", "TestQuick"}, 1, true},
		{[]string{"TestSlow"}, 2, false},
		{many[:60], 1, true},
		{many, 1, false}, // a test without a time counts as a second
	} {
		if got := isShort(c.names, secs, c.count); got != c.want {
			t.Errorf("%d tests (%.20q) %d times: short %v, want %v", len(c.names), c.names, c.count, got, c.want)
		}
	}
}

// The wait is the time in which the run held no place and wanted one.
func TestTheWaitIsTheTimeWithoutAnyPlace(t *testing.T) {
	var c waitClock
	c.add(0, 2)
	time.Sleep(100 * time.Millisecond)
	c.add(1, -1)
	time.Sleep(300 * time.Millisecond) // one holds a place: not counted
	c.add(-1, 0)
	time.Sleep(100 * time.Millisecond)
	if w := c.waited(); w < 200*time.Millisecond || w >= 450*time.Millisecond {
		t.Errorf("waited %s, want about 200ms", w)
	}
}

// lineChildEnv makes the two tests below do something in a run that a test
// here starts.
const lineChildEnv = "RIGROLL_TEST_LINE_CHILD"

func TestALineChild(t *testing.T) {
	switch os.Getenv(lineChildEnv) {
	case "fail":
		t.Error("asked to fail")
	case "limit":
		if v := flag.Lookup("test.timeout").Value.String(); v != "10m0s" {
			t.Errorf("the tests run with a limit of %s", v)
		}
	}
}

func TestALineChildToo(t *testing.T) { TestALineChild(t) }

// startChild starts a member's run of the two tests above, in one process
// or by two copies, and waits until it stands in the line.
func startChild(t *testing.T, mode string, procs int) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestALineChild", "-test.timeout=1h0m0s")
	cmd.Env = append(os.Environ(), lineChildEnv+"="+mode, shardEnv+"=", procsEnv+"="+strconv.Itoa(procs),
		memberEnv+"=builder", firstEnv+"=", summaryEnv+"=")
	out := &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill() })
	inLine(t, 1) // two quick tests make one batch, so one copy
	return cmd, out
}

// A run that waited and then failed says how long it waited, and one that
// got its long limit for the wait runs its tests with go's usual one, in
// one process and by copies.
func TestARunSaysHowLongItWaited(t *testing.T) {
	for _, procs := range []int{1, 2} {
		for _, mode := range []string{"fail", "limit"} {
			ownPlaces(t, 1)
			held := takeSlotAs(rankOwner)
			cmd, out := startChild(t, mode, procs)
			if mode == "fail" {
				time.Sleep(1100 * time.Millisecond)
			}
			held()
			err := cmd.Wait()
			if (err != nil) != (mode == "fail") {
				t.Errorf("%d procs, %s: %v\n%s", procs, mode, err, out)
			}
			said := out.String()
			if mode == "fail" && (!strings.Contains(said, "s for a test place") || strings.Contains(said, "waited 0s")) {
				t.Errorf("%d procs: the failed run does not say how long it waited:\n%s", procs, out)
			}
		}
	}
}

func TestARunStoppedWhileItWaitsSaysHowLong(t *testing.T) {
	for _, procs := range []int{1, 2} {
		for _, c := range []struct {
			signal os.Signal
			want   string
		}{{os.Interrupt, "interrupt"}, {stopSignal, "exit status 1"}} {
			// A line of its own: the ticket a stopped run left would count.
			ownPlaces(t, 1)
			held := takeSlotAs(rankOwner)
			cmd, out := startChild(t, "pass", procs)
			cmd.Process.Signal(c.signal)
			err := cmd.Wait()
			held()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%d procs, %s: the run ended with %v, want %s", procs, c.signal, err, c.want)
			}
			if !strings.Contains(out.String(), "s for a test place") {
				t.Errorf("%d procs, %s: the stopped run does not say how long it waited:\n%s", procs, c.signal, out)
			}
		}
	}
}

// A real run that names its tests with -run, in one process and by copies,
// finds out by itself that it is short and gets past a waiting check.
func TestARunThatNamesItsTestsGetsPastAWaitingCheck(t *testing.T) {
	for _, procs := range []int{1, 2} {
		dir := ownPlaces(t, 1)
		held := takeSlotAs(rankOwner)
		// The gate, as a check's copy holds it while it waits.
		gate, err := os.OpenFile(filepath.Join(dir, "first"), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer gate.Close()
		syscall.Flock(int(gate.Fd()), syscall.LOCK_EX)
		cmd, out := startChild(t, "pass", procs)
		held()
		// Inside the 30 seconds asked for, and the 25 a test may take.
		late := time.AfterFunc(20*time.Second, func() { cmd.Process.Kill() })
		err = cmd.Wait()
		late.Stop()
		if err != nil {
			t.Errorf("%d procs: the run got no place past the check: %v\n%s", procs, err, out)
		}
	}
}
