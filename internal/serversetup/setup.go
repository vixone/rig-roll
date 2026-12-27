// Package serversetup puts rig-roll on an Ubuntu or Debian server over SSH,
// updates it and removes it. There it runs directly, as a systemd service of
// a user of its own, on 127.0.0.1 only.
package serversetup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"rigroll/internal/platform"
	"strconv"
	"strings"
	"time"
)

// Run runs a command on the server.
type Run func(ctx context.Context, command string, stdin io.Reader, stdout io.Writer) error

// Options are what a command on a server needs.
type Options struct {
	Run Run
	Out io.Writer
	// Ask puts a yes or no question; otherwise is the answer of Enter alone.
	// An error is no answer at all: the command ends.
	Ask func(question string, otherwise bool) (bool, error)
	// Build makes the rig-roll that goes to the server, for arch.
	Build func(ctx context.Context, arch string) (file string, done func(), err error)
	// Source is where Build builds from, and Note what the owner reads before
	// the question (a fingerprint he does not know yet).
	Source, Note      string
	GitName, GitEmail string
}

// ErrNo is the owner's no.
var ErrNo = errors.New("Nothing was changed.")

// stopped is ErrNo for a Ctrl-C that came while nothing on the server had
// changed yet.
func stopped(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ErrNo
	}
	return err
}

// facts are what the check found on the server.
type facts struct {
	name, arch                  string
	sudo, installed, ours, user bool
}

// sh runs a script in sh, as root when root is set.
func (o Options) sh(ctx context.Context, f facts, script string, stdin io.Reader, stdout io.Writer) error {
	command := "sh -c " + platform.ShellQuote("set -e\numask 022\nexec 2>&1\n"+script)
	if f.sudo {
		command = "sudo -n " + command
	}
	return o.Run(ctx, command, stdin, stdout)
}

// read is what a script wrote.
func (o Options) read(ctx context.Context, f facts, script string) (string, error) {
	var out bytes.Buffer
	if err := o.sh(ctx, f, script, nil, &out); err != nil {
		return "", fmt.Errorf("%w\n%s", err, end(out.String()))
	}
	return out.String(), nil
}

// end is the last lines of what a command said.
func end(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(0, len(lines)-15):], "\n")
}

// check reads the server and refuses one that setup cannot work on.
func (o Options) check(ctx context.Context) (facts, error) {
	var out bytes.Buffer
	if err := o.Run(ctx, "sh -c "+platform.ShellQuote(checkScript), nil, &out); err != nil {
		return facts{}, stopped(ctx, err)
	}
	said, taken := map[string]string{}, ""
	for _, line := range strings.Split(out.String(), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			said[k] = v
			if k == "taken" {
				taken = v
			}
		}
	}
	f := facts{name: said["name"], installed: said["installed"] == "yes", ours: said["ours"] == "yes", user: said["user"] == "yes", sudo: said["uid"] != "0"}
	switch said["arch"] {
	case "x86_64", "amd64":
		f.arch = "amd64"
	case "aarch64", "arm64":
		f.arch = "arm64"
	}
	free, _ := strconv.Atoi(said["free"])
	switch {
	case said["id"] != "ubuntu" && said["id"] != "debian":
		name := f.name
		if name == "" {
			name = "something else"
		}
		return f, fmt.Errorf("The server runs %s. rig-roll can be set up on Ubuntu and Debian only.", name)
	case f.arch == "":
		return f, fmt.Errorf("The server's processor is %s. rig-roll can be set up on x86-64 and 64-bit ARM only.", said["arch"])
	case said["systemd"] != "yes":
		return f, errors.New("The server does not run systemd, which starts rig-roll again after a crash and a reboot.")
	case f.sudo && said["sudo"] != "yes":
		return f, errors.New("You sign in there as a user who is not root, and sudo asks for a password. Sign in as root, or let that user run sudo without a password.")
	case f.user && !f.ours:
		return f, errors.New("There is already a user named rigroll on the server that rig-roll did not make, so nothing is set up there.")
	case taken != "":
		return f, fmt.Errorf("There is already a program at %s on the server that rig-roll did not put there, so nothing is set up there.", taken)
	case said["port"] == "taken" && !f.installed:
		return f, errors.New("Something already listens on port 4600 of the server, which rig-roll uses.")
	case free < 5000 && !f.ours:
		return f, fmt.Errorf("The server has %d MB of disk free. rig-roll needs about 5 GB.", free)
	}
	return f, nil
}

// Setup shows what it will install, asks once and installs it.
func Setup(ctx context.Context, o Options) error {
	f, err := o.check(ctx)
	if err != nil {
		return err
	}
	arch := map[string]string{"amd64": "x86-64", "arm64": "ARM 64-bit"}[f.arch]
	fmt.Fprintf(o.Out, "\nThe server runs %s (%s).", f.name, arch)
	if f.installed {
		fmt.Fprint(o.Out, " rig-roll is on it already: every step is gone through again, and rig-roll restarts.")
	}
	fmt.Fprintf(o.Out, `

rig-roll server setup installs there:
  - Debian packages: %s
  - Node %s, Go %s, Pi %s, playwright-cli %s and Chromium with its libraries, in /opt/rig-roll
  - a user "rigroll" without sudo, which rig-roll and its members run as, with your git name and e-mail
  - rig-roll, built on this computer from %s, as a service that starts at boot and after a crash
  - the commands rig-roll and pi in /usr/local/bin

rig-roll listens on 127.0.0.1:4600 there only. No port is opened, and SSH and the firewall stay as they are.
It takes about 3 GB of disk.
%s
`, packages, NodeVersion, GoVersion, PiVersion, PlaywrightVersion, o.Source, o.Note)
	if yes, err := o.Ask("Install?", false); err != nil {
		return err
	} else if !yes {
		return ErrNo
	}
	return o.install(ctx, f)
}

// Update goes through the steps of a server that is set up, with the rig-roll
// built now. Its teams, tasks and sign-ins are in the user's home, which no
// step touches.
func Update(ctx context.Context, o Options) error {
	f, err := o.check(ctx)
	if err != nil {
		return err
	}
	if !f.installed {
		return errors.New("rig-roll is not set up on this server. Set it up with: rig-roll server setup [user@]host")
	}
	fmt.Fprintln(o.Out, "Updating. The teams, their tasks and the model sign-in stay. Members at work stop, and go on after the restart.")
	return o.install(ctx, f)
}

func (o Options) install(ctx context.Context, f facts) error {
	// Built first: a build that fails changes nothing on the server.
	fmt.Fprintf(o.Out, "Building rig-roll for the server...\n")
	file, done, err := o.Build(ctx, f.arch)
	if err != nil {
		return stopped(ctx, fmt.Errorf("rig-roll could not be built for the server:\n%w", err))
	}
	defer done()
	bin, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	all := steps(f.arch, o.GitName, o.GitEmail, fmt.Sprintf("%x", sha256.Sum256(bin)))
	for i, s := range all {
		fmt.Fprintf(o.Out, "Step %d of %d: %s\n", i+1, len(all), s.name)
		var in io.Reader
		if s.name == binaryStep {
			in = bytes.NewReader(bin)
		}
		var out bytes.Buffer
		if err := o.sh(ctx, f, s.script, in, &out); err != nil {
			return fmt.Errorf("The step %q failed: %w\n%s\n\nNothing needs to be undone: run the same command again and it goes on from there.", s.name, err, end(out.String()))
		}
	}
	return nil
}

type team struct{ ID, Name, Project string }

const saved = "/home/rigroll/rig-roll-save.tar.gz"

// Remove names the server's teams and, only on a yes, offers to save them into
// dir and removes rig-roll from the server. gone says that it did. name is the
// server's, for the files.
func Remove(ctx context.Context, o Options, name, dir string) (gone bool, err error) {
	f, err := o.check(ctx)
	if f.name == "" && err != nil {
		return false, err
	}
	// A server that setup would refuse can still be cleared of what it left.
	if !f.ours && !f.installed {
		return false, errors.New("rig-roll is not set up on this server, so there is nothing to remove.")
	}
	said, err := o.read(ctx, f, "cat /home/rigroll/.rig-roll/registry.json 2>/dev/null || echo '[]'")
	if err != nil {
		return false, stopped(ctx, err)
	}
	var teams []team
	if err := json.Unmarshal([]byte(said), &teams); err != nil {
		return false, fmt.Errorf("The server's list of teams cannot be read, so nothing was removed: %v", err)
	}
	if len(teams) == 0 {
		fmt.Fprintln(o.Out, "The server has no teams.")
	} else {
		fmt.Fprintln(o.Out, "The server's teams:")
		for _, t := range teams {
			fmt.Fprintf(o.Out, "  %s (%s), on %s\n", t.Name, t.ID, t.Project)
		}
	}
	fmt.Fprintln(o.Out, `
Removing takes away the service, /opt/rig-roll, the commands rig-roll and pi, and the user rigroll with everything in
/home/rigroll: the teams, the model sign-in and the project folders there. Merged work that is only on the server is
lost with them. The Debian packages stay.`)
	if yes, err := o.Ask("Remove rig-roll from the server?", false); err != nil {
		return false, err
	} else if !yes {
		return false, ErrNo
	}
	save := false
	if len(teams) > 0 {
		if save, err = o.Ask("Save the teams to this computer first?", true); err != nil {
			return false, err
		}
	}
	if save {
		// Stopped first, so that nothing is done after a team is saved.
		if _, err := o.read(ctx, f, "systemctl stop rig-roll"); err != nil {
			return false, fmt.Errorf("Nothing was removed. rig-roll on the server could not be stopped: %w", err)
		}
		for _, t := range teams {
			if err := o.save(ctx, f, t, filepath.Join(dir, fmt.Sprintf("rig-roll-%s-%s-%s.tar.gz", name, t.ID, time.Now().Format("20060102-150405")))); err != nil {
				// Also when Ctrl-C ended the save.
				_, serr := o.read(context.WithoutCancel(ctx), f, "systemctl start rig-roll")
				return false, errors.Join(fmt.Errorf("Nothing was removed: the team %s could not be saved.\n%w", t.Name, err), serr)
			}
		}
	}
	if _, err := o.read(ctx, f, removeScript); err != nil {
		return false, fmt.Errorf("The removal failed part way. Run the same command again.\n%w", err)
	}
	return true, nil
}

// save saves a team on the server and copies the file here, readable by the
// owner only.
func (o Options) save(ctx context.Context, f facts, t team, file string) error {
	said, err := o.read(ctx, f, "rm -f "+saved+"\n/usr/local/bin/rig-roll save "+platform.ShellQuote(t.ID)+" "+saved)
	if err != nil {
		return err
	}
	fmt.Fprintln(o.Out, strings.TrimSpace(said))
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	// Not through sh: its error output would go into the file.
	command := "cat " + saved
	if f.sudo {
		command = "sudo -n " + command
	}
	err = errors.Join(o.Run(ctx, command, nil, out), out.Close())
	if err != nil {
		os.Remove(file)
		return err
	}
	fmt.Fprintf(o.Out, "Copied to %s\n", file)
	_, err = o.read(ctx, f, "rm -f "+saved)
	return err
}
