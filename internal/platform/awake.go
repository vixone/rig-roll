package platform

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
)

// CanKeepAwake says whether KeepAwake does anything on this computer.
func CanKeepAwake() bool { return runtime.GOOS == "darwin" }

// KeepAwake keeps the computer from sleeping until stop is called. On a Mac
// it runs caffeinate: -i holds off the sleep of an idle Mac, -s the sleep
// of a Mac on mains power, lid closed too, and -w ends caffeinate when this
// program ends. The screen may still go dark. Elsewhere it does nothing.
func KeepAwake() (stop func()) {
	if !CanKeepAwake() {
		return func() {}
	}
	cmd := exec.Command("caffeinate", "-i", "-s", "-w", strconv.Itoa(os.Getpid()))
	if cmd.Start() != nil {
		return func() {}
	}
	return func() { cmd.Process.Kill(); cmd.Wait() }
}
