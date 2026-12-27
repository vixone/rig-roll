package pitest

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Waiting for a test place must not use up a run's time, and a run that
// fails or is stopped says how long it waited.

// go test kills a test program a little after -timeout, waiting included,
// and a program cannot move that limit. So a member's environment, and
// run_checks with it, asks for longLimit (testtime.go in internal/factory),
// and the tests get go's usual limit once they have their place.
const (
	longLimit = time.Hour
	goLimit   = 10 * time.Minute
)

func usualLimit() {
	f := flag.Lookup("test.timeout")
	if os.Getenv(memberEnv) != "" && f != nil && f.Value.String() == longLimit.String() {
		flag.Set(f.Name, goLimit.String())
	}
}

// waitClock counts the time in which a run held no place and wanted one.
type waitClock struct {
	mu            sync.Mutex
	held, waiting int
	at            time.Time
	total         time.Duration
}

// add changes how many of the run's copies hold a place and how many wait.
func (c *waitClock) add(held, waiting int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.held == 0 && c.waiting > 0 {
		c.total += now.Sub(c.at)
	}
	c.held, c.waiting, c.at = c.held+held, c.waiting+waiting, now
}

func (c *waitClock) waited() time.Duration {
	c.add(0, 0)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.total
}

func (c *waitClock) say() {
	fmt.Printf("waited %s for a test place\n", c.waited().Round(time.Second))
}

// stopSignal is how run_checks (rigroll-tools.ts) stops a run first. An
// interrupt reaches go too, which then drops what a package said about half
// the time; go and every other Go program ignore this one.
const stopSignal = syscall.SIGUSR1

// sayOnStop has a run that one of these signals stops say how long it
// waited. stopSignal ends it; another one then stops it as it would have.
// off ends the listening.
func (c *waitClock) sayOnStop(signals ...os.Signal) (off func()) {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, signals...)
	done := make(chan struct{})
	go func() {
		select {
		case s := <-stop:
			c.say()
			if s == stopSignal {
				os.Exit(1)
			}
			signal.Reset(s)
			syscall.Kill(os.Getpid(), s.(syscall.Signal))
		case <-done:
		}
	}()
	return func() { signal.Stop(stop); close(done) }
}

// stops are the signals a run that waits or runs copies answers.
var stops = []os.Signal{stopSignal, syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT}

// runSolo runs the tests in this one process, once it has a place.
func runSolo(m *testing.M) (code int) {
	short := shortRun()
	var clock waitClock
	// Only while it waits: a test may send this process a signal of its own.
	off := clock.sayOnStop(stops...)
	clock.add(0, 1)
	release := lineUp(rank(), short, lateRun(&clock, short))
	clock.add(1, -1)
	off()
	// A member's run says it now, as it cannot when it is stopped later.
	said := os.Getenv(memberEnv) != "" || clock.waited() >= time.Second
	if said {
		clock.say()
	}
	// What a test starts of this program again runs in this place, as a
	// copy's does: with one place it would wait for its own parent.
	os.Setenv(shardEnv, "1")
	defer clock.sayOnStop(stopSignal)()
	code = m.Run()
	release()
	if code != 0 && !said {
		clock.say()
	}
	return code
}
