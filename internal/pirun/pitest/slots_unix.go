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
func takeSlot() (release func()) {
	n := slots()
	dir := filepath.Join(os.TempDir(), "rigroll-test-slots")
	if os.MkdirAll(dir, 0o700) != nil {
		return func() {}
	}
	for {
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
