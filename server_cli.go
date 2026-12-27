package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"rigroll/internal/hub"
	"rigroll/internal/platform"
	"rigroll/internal/serversetup"
	"rigroll/internal/sshlink"
	"rigroll/internal/update"
	"rigroll/internal/web"
)

// rig-roll server: rig-roll on a server of the owner's, over SSH.

const serverUse = "rig-roll server setup [user@]host [--port N] [--key-file FILE] [--name NAME], " +
	"rig-roll server update NAME or rig-roll server remove NAME"

// serverSSH is the ssh these commands run; a test puts its own.
var serverSSH sshlink.Client

func serverCmd(args []string) error {
	verb := ""
	if len(args) > 0 {
		verb, args = args[0], args[1:]
	}
	if verb != "setup" && verb != "update" && verb != "remove" {
		return errors.New("Use: " + serverUse)
	}
	if err := ownServer("server " + verb); err != nil {
		return err
	}
	if inContainer() {
		return errors.New("rig-roll runs in Docker here, where your SSH config and keys are not. Run rig-roll server on your computer itself.")
	}
	// Ctrl-C also ends the ssh, which has a session of its own.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if verb == "setup" {
		return serverSetup(ctx, args)
	}
	return serverChange(ctx, verb, args)
}

// serverOptions are setup's for the server d, whose fingerprint is pin.
func serverOptions(ctx context.Context, d sshlink.Dest, pin string) serversetup.Options {
	in := bufio.NewReader(os.Stdin)
	return serversetup.Options{
		Out: os.Stdout,
		Run: func(ctx context.Context, command string, stdin io.Reader, stdout io.Writer) error {
			return serverSSH.Run(ctx, d, pin, command, stdin, stdout)
		},
		Ask: func(question string, otherwise bool) (bool, error) {
			hint := "[y/N]"
			if otherwise {
				hint = "[Y/n]"
			}
			fmt.Printf("%s %s ", question, hint)
			// Ctrl-C does not end a read, so the read is waited for beside it.
			got := make(chan string, 1)
			go func() {
				line, _ := in.ReadString('\n')
				got <- line
			}()
			var line string
			select {
			case line = <-got:
			case <-ctx.Done():
			}
			// A Ctrl-C is no answer, also when an Enter came with it.
			if ctx.Err() != nil {
				fmt.Println()
				return false, serversetup.ErrNo
			}
			a := strings.ToLower(strings.TrimSpace(line))
			if otherwise {
				return a != "n" && a != "no", nil
			}
			return a == "y" || a == "yes", nil
		},
	}
}

// serverBuild is what builds the rig-roll for a server, from this one's
// source.
func serverBuild() (source string, build func(context.Context, string) (string, func(), error), err error) {
	_, mainFile, _, _ := runtime.Caller(0)
	source = update.SourceFrom(os.Getenv("RIGROLL_SOURCE"), filepath.Join(filepath.Dir(mainFile), "main.go"))
	if source == "" {
		return "", nil, errors.New("This rig-roll does not know where its source is, so it cannot build one for the server. " +
			"Build it from a clone of rig-roll (go build -o ~/.local/bin/rig-roll .) and run the command again.")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		return "", nil, errors.New("Go is not installed, or not on your PATH, so rig-roll cannot be built for the server.")
	}
	return source, func(ctx context.Context, arch string) (string, func(), error) {
		dir, err := os.MkdirTemp("", "rigroll-server")
		if err != nil {
			return "", nil, err
		}
		file := filepath.Join(dir, "rig-roll")
		cmd := exec.CommandContext(ctx, goBin, "build", "-trimpath", "-o", file, ".")
		cmd.Dir = source
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
		if out, err := cmd.CombinedOutput(); err != nil {
			os.RemoveAll(dir)
			return "", nil, fmt.Errorf("%v\n%s", err, out)
		}
		return file, func() { os.RemoveAll(dir) }, nil
	}, nil
}

// gitSetting is the owner's own, or fallback.
func gitSetting(name, fallback string) string {
	out, err := exec.Command("git", "config", "--global", name).Output()
	if v := strings.TrimSpace(string(out)); err == nil && v != "" {
		return v
	}
	return fallback
}

// gitIdentity is the name and email a server's git is given.
func gitIdentity() (name, email string) {
	return gitSetting("user.name", "rig-roll"), gitSetting("user.email", "rig-roll@localhost")
}

// myHub is the owner's running rig-roll, which keeps the list of servers. It
// is started when it is not running.
func myHub() (*serverInfo, error) {
	si, err := changingServer()
	if err != nil || si != nil {
		return si, err
	}
	if err := up([]string{"--no-open"}); err != nil {
		return nil, err
	}
	if si, ok := running(); ok {
		return si, nil
	}
	return nil, errors.New("rig-roll does not answer on this computer. Start it with: rig-roll up")
}

func serverSetup(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("server setup", flag.ContinueOnError)
	port := fl.Int("port", 0, "")
	keyFile := fl.String("key-file", "", "")
	name := fl.String("name", "", "")
	in, err := words(fl, args, 1, serverUse)
	if err != nil {
		return err
	}
	d := sshlink.Dest{Host: in[0], Port: *port, KeyFile: *keyFile}
	if i := strings.LastIndex(d.Host, "@"); i >= 0 {
		d.User, d.Host = d.Host[:i], d.Host[i+1:]
	}
	if d.KeyFile != "" && !strings.HasPrefix(d.KeyFile, "~") {
		if d.KeyFile, err = filepath.Abs(d.KeyFile); err != nil {
			return err
		}
	}
	if d, err = d.Clean(); err != nil {
		return err
	}
	if *name == "" {
		*name = d.Host
	}
	// A server already in the list is not saved twice.
	list, err := web.SavedServers(hub.Home())
	if err != nil {
		return err
	}
	var here *web.SavedServer
	for _, s := range list {
		if s.SSH != nil && s.SSH.Host == d.Host && s.SSH.Port == d.Port && s.SSH.ServerPort == d.ServerPort {
			here = &s
		}
	}
	for _, s := range list {
		if here == nil && hub.Slug(s.Name) == hub.Slug(*name) {
			return fmt.Errorf("You already have a server named %s. Give this one another name with --name.", s.Name)
		}
	}
	source, build, err := serverBuild()
	if err != nil {
		return err
	}

	pin, accept, note := "", "", ""
	if here != nil {
		pin = here.Pin
	}
	err = serverSSH.Run(ctx, d, pin, "true", nil, nil)
	// A Ctrl-C here changed nothing.
	if ctx.Err() != nil {
		return serversetup.ErrNo
	}
	var se *sshlink.Error
	if errors.As(err, &se) && se.Part == sshlink.Unknown && pin == "" {
		if accept, pin, err = serverSSH.Fingerprint(ctx, d); err != nil {
			if ctx.Err() != nil {
				return serversetup.ErrNo
			}
			return err
		}
		note = "\nYour computer does not know this server yet. Its fingerprint is " + accept +
			". Compare it with the one your provider shows, if it shows one: a yes accepts it.\n"
	} else if err != nil {
		return err
	}

	o := serverOptions(ctx, d, pin)
	o.Source, o.Build, o.Note = source, build, note
	o.GitName, o.GitEmail = gitIdentity()
	if err := serversetup.Setup(ctx, o); err != nil {
		return err
	}

	si, err := myHub()
	if err == nil && here == nil {
		var out struct{ ID string }
		err = call(si, "POST", "/api/servers", map[string]any{"name": *name, "ssh": d, "accept": accept}, &out)
		if err == nil && out.ID == "" {
			err = errors.New("The server's fingerprint was not accepted.")
		}
	}
	if err != nil {
		return fmt.Errorf("rig-roll is installed and runs on the server, but it could not be saved on your page: %w\nRun the same command again.", err)
	}
	if here != nil {
		*name = here.Name
	}
	ssh := "ssh -t"
	if d.Port != 0 {
		ssh += " -p " + strconv.Itoa(d.Port)
	}
	if d.KeyFile != "" {
		ssh += " -i " + shellWord(d.KeyFile)
	}
	if d.User != "" {
		ssh += " " + d.User + "@" + d.Host
	} else {
		ssh += " " + d.Host
	}
	fmt.Printf("\n%s is on your page: %s\n\nSign in to a model there, once:\n  %s pi --agent-dir /home/rigroll/.rig-roll/pi-agent\nthen type /login. After that, press New factory on the page and pick %s under Where.\n",
		*name, si.page(), ssh, *name)
	return nil
}

var plainWord = regexp.MustCompile(`^[\w./~-]+$`)

// shellWord is a path as it is typed in a shell, where ~/ still means home.
func shellWord(path string) string {
	if plainWord.MatchString(path) {
		return path
	}
	home := ""
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, path = "~/", rest
	}
	return home + platform.ShellQuote(path)
}

// serverChange updates or removes a server of the list.
func serverChange(ctx context.Context, verb string, args []string) error {
	if len(args) != 1 {
		return errors.New("Use: " + serverUse)
	}
	list, err := web.SavedServers(hub.Home())
	if err != nil {
		return err
	}
	var s *web.SavedServer
	var names []string
	for _, e := range list {
		names = append(names, e.Name)
		if e.ID == args[0] || hub.Slug(e.Name) == hub.Slug(args[0]) {
			s = &e
		}
	}
	switch {
	case s == nil && len(names) == 0:
		return fmt.Errorf("You have no server named %q: none is saved. Set one up with: rig-roll server setup [user@]host", args[0])
	case s == nil:
		return fmt.Errorf("You have no server named %q. Saved: %s.", args[0], strings.Join(names, ", "))
	case s.SSH == nil:
		return fmt.Errorf("%s was connected by its address, not over SSH, which rig-roll server %s needs.", s.Name, verb)
	}
	o := serverOptions(ctx, *s.SSH, s.Pin)
	if verb == "update" {
		if o.Source, o.Build, err = serverBuild(); err != nil {
			return err
		}
		o.GitName, o.GitEmail = gitIdentity()
		if err := serversetup.Update(ctx, o); err != nil {
			return err
		}
		fmt.Printf("rig-roll on %s is updated and runs.\n", s.Name)
		return nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if _, err := serversetup.Remove(ctx, o, s.ID, dir); err != nil {
		return err
	}
	si, err := myHub()
	if err == nil {
		err = call(si, "DELETE", "/api/servers/"+s.ID, nil, nil)
	}
	if err != nil {
		return fmt.Errorf("rig-roll is removed from the server, but the server is still on your page: %w\nPress Forget there.", err)
	}
	fmt.Printf("rig-roll is removed from %s, and your page has forgotten it. To stop paying for the server, delete it at your provider.\n", s.Name)
	return nil
}
