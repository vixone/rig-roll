package pitest

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A run of a whole package is short when its tests took at most a minute.
func TestAWholePackageIsShortByItsTimes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home) // where a Mac keeps the times
	t.Setenv("XDG_CACHE_HOME", home)
	saveTimes(timesFile(), map[string]float64{"TestAWholePackageIsShortByItsTimes": 1})
	// Every other test of this package counts a second, or what stands here.
	if !shortTests("", 1) {
		t.Error("a quick package is not short")
	}
	saveTimes(timesFile(), map[string]float64{"TestAWholePackageIsShortByItsTimes": 61})
	if shortTests("", 1) {
		t.Error("a package of over a minute is short")
	}
}

// waitsLong is what a member's longer run hands to lineUp.
func waitsLong(t *testing.T, wait time.Duration) func() bool {
	t.Helper()
	t.Setenv(memberEnv, "builder")
	t.Setenv(firstEnv, "")
	was := longWait
	longWait = wait
	t.Cleanup(func() { longWait = was })
	clock := &waitClock{}
	clock.add(0, 1)
	return lateRun(clock, false)
}

func asksLate(late func() bool) chan func() {
	got := make(chan func(), 1)
	go func() { got <- lineUp(rankMember, false, late) }()
	return got
}

// checkInLine stands in the line as a check's copy that waits, until open.
func checkInLine(t *testing.T, dir string) (open func()) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, "line", "0-00000000000000000001-1-1"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
	return func() { f.Close() }
}

// stays fails when the run gets a place within a while.
func stays(t *testing.T, got chan func(), who string) {
	t.Helper()
	select {
	case release := <-got:
		release()
		t.Errorf("%s got a place", who)
	case <-time.After(300 * time.Millisecond):
	}
}

// While checks wait, a longer run gets a short lane after its wait, only
// one such run at a time, and short runs keep the other lanes.
func TestALongRunThatWaitedGetsOneLane(t *testing.T) {
	dir := ownPlaces(t, 4) // two short lanes
	open := checkInLine(t, dir)
	first := asksLate(waitsLong(t, 600*time.Millisecond))
	stays(t, first, "a longer run before its wait")
	release := gets(t, first, "the longer run after its wait")
	second := asksLate(waitsLong(t, 0))
	stays(t, second, "a second longer run")
	gets(t, asks(rankMember, true), "the short run")()
	release()
	gets(t, second, "the second longer run, once the first gave the lane back")()
	open()
}

// With every short lane taken, a longer run leaves the lane of its own kind
// alone, and takes both once a lane is free.
func TestALongRunWaitsForAFreeLane(t *testing.T) {
	dir := ownPlaces(t, 2) // one short lane
	checkInLine(t, dir)
	short := gets(t, asks(rankMember, true), "the short run")
	long := asksLate(waitsLong(t, 0))
	stays(t, long, "a longer run while the lane is taken")
	f := lockFree(filepath.Join(dir, "long"))
	if f == nil {
		t.Fatal("a longer run without a lane holds the lock of the longer runs")
	}
	f.Close()
	short()
	gets(t, long, "the longer run")()
}

// The lane of the longer runs rests after one of them, so that a check beside
// it has every place for part of the time.
func TestTheLongLaneRestsAfterAHold(t *testing.T) {
	dir := ownPlaces(t, 2)
	release := gets(t, asksLate(waitsLong(t, 0)), "the longer run")
	time.Sleep(time.Second)
	release()
	path := filepath.Join(dir, "long")
	if f := lockFree(path); f != nil {
		f.Close()
		t.Fatal("the lane was free at once")
	}
	Wait(t, "the lane to be free again", func() bool {
		f := lockFree(path)
		if f == nil {
			return false
		}
		f.Close()
		return true
	})
}

// Only a member's longer run is ever late.
func TestOnlyAMembersLongerRunIsLate(t *testing.T) {
	if longWait != 2*time.Minute {
		t.Errorf("a longer run waits %s", longWait)
	}
	var clock waitClock
	t.Setenv(firstEnv, "")
	t.Setenv(memberEnv, "builder")
	if lateRun(&clock, true) != nil {
		t.Error("a short run has a wait")
	}
	t.Setenv(memberEnv, "")
	if lateRun(&clock, false) != nil {
		t.Error("the owner's run has a wait")
	}
	t.Setenv(memberEnv, "builder")
	t.Setenv(firstEnv, "1")
	if lateRun(&clock, false) != nil {
		t.Error("a check has a wait")
	}
}
