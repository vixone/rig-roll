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

// A team member's run that names its tests (-run) and is short does not
// wait for a check to end: it takes a short lane, one of half the places,
// and with a lane its copy goes to the front of the line, also before a
// check's. A run is short when the tests it names in a package took at
// most shortSeconds together when last run.
const (
	shortSeconds = 60.0
	// A copy that has had a turn lets the others try for a lane first, so
	// that one run does not take the same lane again and again.
	laneYield = 150 * time.Millisecond
)

// shortRun reports whether this run of a package is a member's short one.
func shortRun() bool {
	value := func(name string) string {
		if f := flag.Lookup(name); f != nil {
			return f.Value.String()
		}
		return ""
	}
	run := value("test.run")
	if rank() != rankMember || run == "" || value("test.bench") != "" || value("test.fuzz") != "" {
		return false
	}
	top, _, _ := strings.Cut(run, "/")
	names, err := listTests(top)
	if err != nil {
		return false
	}
	count, _ := strconv.Atoi(value("test.count"))
	return isShort(names, loadTimes(timesFile()), count)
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
		f, err := os.OpenFile(filepath.Join(dir, "short-"+strconv.Itoa(i)), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil
		}
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			return f
		}
		f.Close()
	}
	return nil
}
