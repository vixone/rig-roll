package pitest

import (
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A team member's run that is short does not wait for a check to end: it
// takes a short lane, one of half the places, and with a lane its copy goes
// to the front of the line, also before a check's. A run is short when the
// tests it runs in a package (those -run picks, or all) took at most
// shortSeconds together when last run.
//
// A member's longer run that has waited longWait does the same, one such
// copy at a time on the computer: it holds the file "long" beside its lane,
// so short runs keep the other lanes.
const (
	shortSeconds = 60.0
	// A copy that has had a turn lets the others try for a lane first, so
	// that one run does not take the same lane again and again.
	laneYield = 150 * time.Millisecond
)

var longWait = 2 * time.Minute

// restLongLane keeps the longer runs out of their lane for half as long as
// one of them held a place. Held all the time, one of five places costs a
// check a quarter more time; this way it loses less than a fifth.
func restLongLane(long *os.File, held time.Duration) {
	time.AfterFunc(held/2, func() { long.Close() })
}

// lateRun returns what says that this run has waited long enough for a lane:
// nil for all but a member's longer run.
func lateRun(clock *waitClock, short bool) func() bool {
	if short || rank() != rankMember {
		return nil
	}
	return func() bool { return clock.waited() >= longWait }
}

// shortRun reports whether this run of a package is a member's short one.
func shortRun() bool {
	value := func(name string) string {
		if f := flag.Lookup(name); f != nil {
			return f.Value.String()
		}
		return ""
	}
	if rank() != rankMember || value("test.bench") != "" || value("test.fuzz") != "" {
		return false
	}
	count, _ := strconv.Atoi(value("test.count"))
	return shortTests(value("test.run"), count)
}

// shortTests reports whether the tests the -run pattern picks ("": all of
// the package) are short.
func shortTests(run string, count int) bool {
	top, _, _ := strings.Cut(run, "/")
	names, err := listTests(top)
	return err == nil && isShort(names, loadTimes(timesFile()), count)
}

func isShort(names []string, secs map[string]float64, count int) bool {
	sum := 0.0
	for _, name := range names {
		s, ok := secs[name]
		if !ok {
			s = newSeconds
		}
		sum += s
	}
	return sum*float64(max(count, 1)) <= shortSeconds
}

// takeLane takes a short lane that is free, or returns nil.
func takeLane(dir string, places int) *os.File {
	for i := range max(places/2, 1) {
		if f := lockFree(filepath.Join(dir, "short-"+strconv.Itoa(i))); f != nil {
			return f
		}
	}
	return nil
}

// lockFree locks the file when nobody holds it, or returns nil.
func lockFree(path string) *os.File {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil
	}
	return f
}
