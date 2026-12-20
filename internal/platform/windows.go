//go:build windows

package platform

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

const (
	createNewProcessGroup = 0x00000200
	detachedProcess       = 0x00000008
)

// Detach makes a child outlive the console that started it.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup | detachedProcess}
}

// Group gives a child its own process group.
func Group(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup}
}

// Terminate stops a child and its children. Windows has no polite signal for
// a console program in another group, so this is the same as Kill.
func Terminate(cmd *exec.Cmd) error { return Kill(cmd) }

// Kill stops a child and its children at once.
func Kill(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}

// Alive reports whether a process with this id is running.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	p.Release()
	out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH").Output()
	return err == nil && len(out) > 0 && !containsInfo(out)
}

func containsInfo(out []byte) bool {
	// tasklist answers "INFO: No tasks are running..." when nothing matches.
	return len(out) >= 5 && string(out[:5]) == "INFO:"
}

// Reveal shows a file in Explorer.
func Reveal(path string) error {
	return exec.Command("explorer", "/select,", path).Start()
}
