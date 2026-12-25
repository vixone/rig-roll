package sshlink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"rigroll/internal/platform"
)

// RemoteError is a command that ran on the server and failed there.
type RemoteError struct {
	Code int
	Said string // the end of what it wrote to its error output
}

func (e *RemoteError) Error() string {
	if e.Said == "" {
		return fmt.Sprintf("The command on the server ended with code %d.", e.Code)
	}
	return fmt.Sprintf("The command on the server ended with code %d:\n%s", e.Code, e.Said)
}

// Run signs in to d as Open does and runs command in the server's shell, to
// its end or until ctx ends. A failure to connect is an *Error, a command
// that failed a *RemoteError. The command is ours: nothing typed on the page
// reaches it.
func (c Client) Run(ctx context.Context, d Dest, known, script string, stdin io.Reader, stdout io.Writer) error {
	path, err := c.path()
	if err != nil {
		return err
	}
	if d, err = d.Clean(); err != nil {
		return err
	}
	conf, err := c.config(ctx, path, d)
	if err != nil {
		return err
	}
	check, drop, err := hostCheck(conf, known)
	if err != nil {
		return err
	}
	defer drop()
	args := append([]string{"-T", "-o", "ClearAllForwardings=yes"}, options()...)
	args = append(append(args, check...), c.dest(d)...)
	cmd := command(path, append(args, "--", d.Host, script)...)
	var said tail
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, &said
	if err := cmd.Start(); err != nil {
		return &Error{"", "ssh could not be started: " + err.Error()}
	}
	stop := context.AfterFunc(ctx, func() { platform.Kill(cmd) })
	defer stop()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &exit) && exit.ExitCode() == 255: // ssh's own
		return c.explain(ctx, path, d, conf, said.String())
	case errors.As(err, &exit):
		return &RemoteError{exit.ExitCode(), strings.TrimSpace(said.String())}
	}
	return &Error{"", "ssh to " + d.Host + " failed: " + err.Error()}
}
