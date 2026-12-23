package platform

import (
	"os/exec"
	"syscall"
)

// Detach makes a child outlive the terminal that started it.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// Group gives a child its own process group, so it and whatever it starts can
// be stopped together.
func Group(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// Terminate asks a child started with Group, and its children, to stop.
func Terminate(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
}

// Interrupt asks a child started with Group, and its children, to stop as
// Ctrl-C does. A go command removes its work folder from the temp folder on
// an interrupt; on Terminate or Kill it leaves it there.
func Interrupt(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)
}

// Kill stops a child started with Group, and its children, at once.
func Kill(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

// Alive reports whether a process with this id is running.
func Alive(pid int) bool {
	return pid > 0 && syscall.Kill(pid, 0) == nil
}
