//go:build scaletest

package main

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// trigger is the script's output, noting when it first says line.
type trigger struct {
	syncBuffer
	line string
	at   atomic.Int64
}

func (w *trigger) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.line) {
		w.at.CompareAndSwap(0, time.Now().UnixNano())
	}
	return w.syncBuffer.Write(p)
}

// Memory runs short when one of two members is awake: found by the watch,
// and by the look before the next member is started.
func TestItStopsWhileMembersAreWaking(t *testing.T) {
	const keep = 1 << 30
	for name, c := range map[string]struct {
		left  uint64        // available from then on
		after time.Duration // after the second member's waking began
		why   string
	}{
		"the watch sees it":    {0, 100 * time.Millisecond, "under the 1.0 GB to keep free"},
		"no room for one more": {keep + 1<<20, 0, "too little to start 1 more"},
	} {
		t.Run(name, func(t *testing.T) {
			tmp := needPi(t)
			out := &trigger{line: "2 members: waking w2"}
			real := readMemory
			t.Cleanup(func() { readMemory = real })
			readMemory = func() (memory, error) {
				m, err := real()
				if at := out.at.Load(); at != 0 && time.Since(time.Unix(0, at)) >= c.after {
					m.available = c.left
				}
				return m, err
			}
			gone := follow(t, os.Getpid())
			if err := run(context.Background(), []string{"-stream", "2s", "-keep-free", strconv.Itoa(keep), "2"}, out); err != nil {
				t.Fatal(err)
			}
			nothingLeft(t, tmp)
			gone()
			got := out.String()
			want(t, got, "Stopped:", c.why, "1 of 2 members were awake", "at 2 memory ran out first", "Left behind: nothing")
			// No figures for members that are not all there.
			for _, l := range strings.Split(got, "\n") {
				if f := strings.Fields(l); len(f) > 1 && f[0] == "2" && f[1] == "resting" {
					t.Errorf("a row for two members of which one was awake: %s", l)
				}
			}
		})
	}
}

// top is gone, not only told to go, when the script says what it left.
func TestTopIsEndedAndWaitedFor(t *testing.T) {
	var busy atomic.Uint64
	stop := watchTop(&busy)
	stop()
	if out, _ := exec.Command("pgrep", "-P", strconv.Itoa(os.Getpid()), "-x", "top").Output(); len(out) > 0 {
		t.Errorf("top still runs: %s", out)
	}
	stop() // the script ends it before its last line, and again on the way out
}

func TestDirWithoutACommandIsRefused(t *testing.T) {
	if _, err := parse([]string{"-dir", t.TempDir(), "2"}); err == nil {
		t.Error("-dir without -run was taken, and nothing would use the folder")
	}
}
