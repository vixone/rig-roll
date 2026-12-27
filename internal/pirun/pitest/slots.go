package pitest

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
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
// Who waits stands in a line (ticket), and a place that comes free goes to
// the front of it. The line has these parts:
//
//   - a member's run that holds a short lane: a short one, or a longer one
//     that has waited (shortrun.go);
//   - a run that rig-roll started as a check (firstEnv is set): a task
//     waits in Merging for it;
//   - a run from outside a team: the owner's own;
//   - a team member's own run (memberEnv is set), which can wait a minute
//     longer: first its copies that have had no turn yet, then the others.
//
// Within a part, who has waited longest goes first. A copy gives its place
// back after every batch and joins the end, so the runs take turns.
func takeSlot() (release func()) { return takeSlotAs(rank()) }

// The numbers are the start of a ticket's name, so they are part of what
// runs built from different code agree on.
const (
	rankShort = iota - 1
	rankCheck
	rankOwner
	rankMember
	rankTurned // a member's copy that has had a turn
)

func rank() int {
	switch {
	case os.Getenv(firstEnv) != "":
		return rankCheck
	case os.Getenv(memberEnv) == "":
		return rankOwner
	}
	return rankMember
}

func takeSlotAs(rank int) (release func()) { return lineUp(rank, false, nil) }

// lineUp is takeSlotAs for a run that may take a short lane: a short one, or
// one whose late (lateRun) says it has waited long enough.
func lineUp(rank int, short bool, late func() bool) (release func()) {
	n := slots()
	dir := filepath.Join(os.TempDir(), "rigroll-test-slots")
	queue := filepath.Join(dir, "line")
	if os.MkdirAll(queue, 0o700) != nil {
		return func() {}
	}
	// A test program built before the line knows only this file: while a
	// check's copy holds it, such a program leaves the places alone.
	gate := filepath.Join(dir, "first")
	if rank == rankCheck {
		if g, err := os.OpenFile(gate, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
			syscall.Flock(int(g.Fd()), syscall.LOCK_EX)
			defer g.Close()
		}
	}
	mine, leave := ticket(dir, queue, rank)
	defer func() { leave() }()
	var lane, long *os.File
	start, yield := time.Now(), time.Duration(0)
	if rank == rankTurned {
		yield = laneYield
	}
	for {
		if lane == nil && time.Since(start) >= yield {
			if short {
				lane = takeLane(dir, n)
			} else if late != nil && late() {
				if long = lockFree(filepath.Join(dir, "long")); long != nil {
					if lane = takeLane(dir, n); lane == nil {
						long.Close()
						long = nil
					}
				}
			}
			if lane != nil {
				leave()
				rank = rankShort
				mine, leave = ticket(dir, queue, rank)
			}
		}
		if (rank > rankCheck && checkWaits(gate)) || !atFront(queue, mine) {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		for i := 0; i < n; i++ {
			f, err := os.OpenFile(filepath.Join(dir, strconv.Itoa(i)), os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				// No places on this machine: run without one.
				return func() {}
			}
			if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
				got := time.Now()
				return func() {
					f.Close()
					lane.Close()
					if long != nil {
						restLongLane(long, time.Since(got))
					}
				}
			}
			f.Close()
		}
		time.Sleep(50 * time.Millisecond)
	}
}

var tickets atomic.Int64

// ticket puts the caller in the line and returns its name there and what
// takes it out. A ticket is a locked file, as a place is: the name sorts
// by part and then by time, and one whose process was killed is unlocked,
// so the next in line removes it. Without a ticket ("") the caller takes
// any free place.
func ticket(dir, queue string, rank int) (name string, leave func()) {
	f, err := os.CreateTemp(dir, "ticket-")
	if err != nil {
		return "", func() {}
	}
	// Locked before it has its name in the line, so nobody sees it unlocked.
	syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
	name = fmt.Sprintf("%d-%020d-%d-%d", rank, time.Now().UnixNano(), os.Getpid(), tickets.Add(1))
	path := filepath.Join(queue, name)
	if os.Rename(f.Name(), path) != nil {
		os.Remove(f.Name())
		f.Close()
		return "", func() {}
	}
	return name, func() { os.Remove(path); f.Close() }
}

// atFront reports whether nobody stands in the line before this ticket.
func atFront(queue, mine string) bool {
	if mine == "" {
		return true
	}
	entries, _ := os.ReadDir(queue) // sorted by name
	for _, e := range entries {
		if e.Name() >= mine {
			break
		}
		path := filepath.Join(queue, e.Name())
		f, err := os.Open(path)
		if err != nil {
			continue // it left meanwhile
		}
		gone := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) == nil
		f.Close()
		if !gone {
			return false
		}
		os.Remove(path)
	}
	return true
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
