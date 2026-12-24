package platform

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"testing"
)

// On a Mac caffeinate runs from KeepAwake until its stop, as a child of
// this program.
func TestKeepAwakeRunsCaffeinateUntilStopped(t *testing.T) {
	if runtime.GOOS != "darwin" {
		stop := KeepAwake()
		stop()
		t.Skip("caffeinate is a Mac's")
	}
	held := func() bool {
		out, _ := exec.Command("pgrep", "-P", strconv.Itoa(os.Getpid()), "caffeinate").Output()
		return len(bytes.TrimSpace(out)) > 0
	}
	stop := KeepAwake()
	if !held() {
		t.Fatal("no caffeinate runs")
	}
	stop()
	if held() {
		t.Fatal("caffeinate still runs after the stop")
	}
}
