//go:build unix

package pitest

import (
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// takeSlot waits for one of the machine's test places and returns what
// gives it back. Several runs at once (rig-roll's checks, the Builders'
// own runs) share the places, so together they start no more copies than
// the machine can carry; without this, five runs meant twenty-five copies
// and tests that wait on a clock failed.
//
// A place is a locked file in the temp folder. The lock ends with the
// process, so a run that is killed leaves nothing behind.
//
// A run that rig-roll started as a check (firstEnv is set) goes first: while
// one of its copies waits, it holds the file "first", and every other run
// leaves the places that come free to it. A task waits in Merging for its
// check; a Builder's own run can wait a minute longer.
func takeSlot() (release func()) { return takeSlotAs(os.Getenv(firstEnv) != "") }

func takeSlotAs(first bool) (release func()) {
	n := slots()
	dir := filepath.Join(os.TempDir(), "rigroll-test-slots")
	if os.MkdirAll(dir, 0o700) != nil {
		return func() {}
	}
	gate := filepath.Join(dir, "first")
	if first {
		if g, err := os.OpenFile(gate, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
			// Copies of checks queue here one behind the other.
			syscall.Flock(int(g.Fd()), syscall.LOCK_EX)
			defer g.Close()
		}
	}
	for {
		if !first && checkWaits(gate) {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		for i := 0; i < n; i++ {
			f, err := os.OpenFile(filepath.Join(dir, strconv.Itoa(i)), os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				// No places on this machine: run without one.
				return func() {}
			}
			if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
				return func() { f.Close() }
			}
			f.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// checkWaits reports whether a check's copy waits for a place right now.
func checkWaits(gate string) bool {
	g, err := os.OpenFile(gate, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false
	}
	defer g.Close()
	return syscall.Flock(int(g.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil
}
