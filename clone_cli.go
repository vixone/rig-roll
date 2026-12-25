package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"rigroll/internal/hub"
	"rigroll/internal/worktree"
)

// rig-roll new --git: a new factory from a git address.

type gitFlags struct{ git, branch, tokenFile, keyFile string }

func (g *gitFlags) add(fl *flag.FlagSet) {
	fl.StringVar(&g.git, "git", "", "")
	fl.StringVar(&g.branch, "branch", "", "")
	fl.StringVar(&g.tokenFile, "token-file", "", "")
	fl.StringVar(&g.keyFile, "key-file", "", "")
}

// fill puts the address and what its files hold into req, names the team
// after the repository when it has no name, and says that the clone starts.
func (g gitFlags) fill(req *hub.CreateRequest) error {
	if req.Project != "" {
		return errors.New("Give --project or --git, not both.")
	}
	if g.tokenFile != "" && g.keyFile != "" {
		return errors.New("Give --token-file or --key-file, not both.")
	}
	a, err := worktree.ParseAddress(g.git)
	if err != nil {
		return err
	}
	req.Git, req.Branch = a.URL, g.branch
	if req.Token, err = secretFrom(g.tokenFile); err != nil {
		return err
	}
	if req.DeployKey, err = secretFrom(g.keyFile); err != nil {
		return err
	}
	if req.Name == "" {
		req.Name = a.Name
	}
	if g.tokenFile != "" || g.keyFile != "" {
		fmt.Println("Every member of every team on this computer can read this key. Use a key for this one repository only. Read access is enough to clone; sending merged work back needs write access.")
	}
	fmt.Printf("Cloning %s…\n", a.URL)
	return nil
}

// secretFrom reads a token or key from a file, or from stdin for "-". It is
// never an argument, which other programs on the computer can see.
func secretFrom(file string) (string, error) {
	if file == "" {
		return "", nil
	}
	in := os.Stdin
	if file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return "", err
		}
		defer f.Close()
		in = f
	}
	b, err := io.ReadAll(io.LimitReader(in, 1<<16))
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(b)) == "" {
		return "", fmt.Errorf("There is no token or key in %s.", file)
	}
	return string(b), nil
}

// stopOnInterrupt lets Ctrl-C end a clone this process runs, so nothing of it
// is left. The returned func ends the watching.
func stopOnInterrupt(h *hub.Hub, cloning bool) func() {
	if !cloning {
		return func() {}
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		if _, ok := <-sig; ok {
			h.StopClones()
		}
	}()
	return func() { signal.Stop(sig); close(sig) }
}
