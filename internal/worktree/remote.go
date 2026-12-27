package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"rigroll/internal/platform"
)

// Merged work goes to a branch at the project's git address, and new commits
// come back from it. Nothing is ever forced or deleted there.

// remoteRef is where the branch at the address is fetched to.
const remoteRef = "refs/rig-roll/remote"

// remoteGit runs a git command that talks to a: no hooks, no prompts, no
// trace of the key, and given up when it stands still. It returns what git
// wrote to its standard error.
func remoteGit(ctx context.Context, dir string, a Address, acc Access, args ...string) (string, error) {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		return "", errors.New("git is not installed or not on the PATH.")
	}
	// A transfer that stands still for a minute is given up.
	opts := []string{"-c", "core.hooksPath=" + os.DevNull, "-c", "http.lowSpeedLimit=1000", "-c", "http.lowSpeedTime=60"}
	var env []string
	for _, kv := range gitEnv() {
		// A trace would write the token or the key's use to a log.
		if k, _, _ := strings.Cut(kv, "="); !strings.HasPrefix(k, "GIT_TRACE") && k != "GIT_CURL_VERBOSE" {
			env = append(env, kv)
		}
	}
	// No window or terminal may ask for anything: nobody is there to answer.
	env = append(env, "GIT_ALLOW_PROTOCOL=https:ssh", "GIT_ASKPASS=", "SSH_ASKPASS=", "SSH_ASKPASS_REQUIRE=never", "LC_ALL=C")
	if acc.TokenFile != "" {
		// The empty helper drops the owner's own, so none of them keeps the token.
		opts = append(opts, "-c", "credential.helper=", "-c", "credential.https://"+a.Host+".helper="+tokenHelper)
		env = append(env, "RIGROLL_GIT_TOKEN_FILE="+acc.TokenFile)
	}
	if acc.KeyFile != "" {
		env = append(env, "GIT_SSH_COMMAND=ssh -F none -i "+platform.ShellQuote(acc.KeyFile)+
			" -o IdentitiesOnly=yes -o IdentityAgent=none -o BatchMode=yes -o StrictHostKeyChecking=accept-new"+
			" -o "+platform.ShellQuote(`UserKnownHostsFile="`+acc.KnownHosts+`"`)+
			" -o ConnectTimeout=30 -o ServerAliveInterval=15 -o ServerAliveCountMax=4", "GIT_SSH_VARIANT=ssh")
	}
	cmd := exec.CommandContext(ctx, gitPath, append(opts, args...)...)
	// A session of its own: ssh finds no terminal, and the whole group stops.
	platform.Detach(cmd)
	cmd.Cancel = func() error { return platform.Kill(cmd) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Dir, cmd.Env = dir, env
	var errb bytes.Buffer
	cmd.Stderr = &errb
	err = cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	return errb.String(), err
}

// RemoteKind is why the address did not take or give a branch.
type RemoteKind int

const (
	Unreachable RemoteKind = iota + 1 // no connection: tried again later
	Refused                           // the key, a permission or a rule of the server
	Rejected                          // the branch there has commits this one has not
)

// RemoteError is a failed fetch or push; Said is what git wrote, without the token.
type RemoteError struct {
	Kind RemoteKind
	Said string
}

func (e *RemoteError) Error() string { return "Git said: " + e.Said }

func remoteKind(said string) RemoteKind {
	low := strings.ToLower(said)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(low, w) {
				return true
			}
		}
		return false
	}
	switch {
	// Before the network words: ssh says "could not read from remote" either way.
	case has("authentication failed", "could not read username", "could not read password", "permission denied", "access denied", "returned error: 401", "returned error: 403", "read only", "read-only", "[remote rejected]", "host key verification failed", "remote host identification has changed"):
		return Refused
	case has("[rejected]"):
		return Rejected
	case has("could not resolve", "connection refused", "timed out", "failed to connect", "couldn't connect", "network is unreachable", "no route to host", "connection closed by", "connection reset", "operation too slow", "remote end hung up", "returned error: 5"):
		return Unreachable
	}
	return Refused
}

func remoteFailed(ctx context.Context, acc Access, said string, err error) error {
	if said = strings.TrimSpace(said); said == "" {
		said = err.Error()
	}
	if token, e := os.ReadFile(acc.TokenFile); e == nil && len(token) > 0 {
		said = strings.ReplaceAll(said, strings.TrimSpace(string(token)), "…")
	}
	kind := remoteKind(said)
	if ctx.Err() != nil {
		kind = Unreachable // stopped or out of time, not refused
	}
	if r := []rune(said); len(r) > 600 {
		said = string(r[:600]) + "…"
	}
	return &RemoteError{Kind: kind, Said: said}
}

// OriginAddress is the git address of the checkout's origin.
func OriginAddress(dir string) (Address, error) {
	out, err := git(dir, "remote", "get-url", "origin")
	if err != nil {
		return Address{}, errors.New("The project folder has no git address: git there has no remote called origin.")
	}
	return ParseAddress(trim(out))
}

// Fetch brings branch at the address into a ref of rig-roll's own and returns
// its commit, or "" when the address has no such branch.
func Fetch(ctx context.Context, dir string, a Address, acc Access, branch string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	// The + is for rig-roll's own ref here; nothing is written at the address.
	var said string
	// A fetch reads the worktrees' records too (records.go).
	again(func() string {
		if said, err = remoteGit(ctx, dir, a, acc, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--", a.URL, "+refs/heads/"+branch+":"+remoteRef); err != nil {
			return said
		}
		return ""
	})
	if err != nil {
		if strings.Contains(said, "couldn't find remote ref") {
			return "", nil
		}
		return "", remoteFailed(ctx, acc, said, err)
	}
	return Head(dir, remoteRef)
}

// Push sends commit to branch at the address, as a plain fast forward.
func Push(ctx context.Context, dir string, a Address, acc Access, commit, branch string) error {
	said, err := remoteGit(ctx, dir, a, acc, "push", "--quiet", "--no-follow-tags", "--no-recurse-submodules", "--", a.URL, commit+":refs/heads/"+branch)
	if err != nil {
		return remoteFailed(ctx, acc, said, err)
	}
	return nil
}

// Forward moves the checkout's branch up to commit when that is all it takes;
// else it changes nothing.
func Forward(project, commit string) error {
	if err := CheckoutError(project); err != nil {
		return err
	}
	if merging(project) {
		return errors.New("your checkout is already in the middle of a merge; finish or abort it first")
	}
	_, err := git(project, "merge", "--ff-only", "--no-autostash", "--quiet", commit)
	return err
}

// MergeCommit merges a commit into the branch the checkout is on, as Merge
// does a task's branch; name is what it is called.
func MergeCommit(project, commit, name string) error {
	if err := CheckoutError(project); err != nil {
		return err
	}
	return merge(project, commit, name, "-m", "Merge "+name)
}

// CheckBranchName says why name cannot be a branch at the address.
func CheckBranchName(name string) error {
	bad := fmt.Errorf("%q is not a branch name.", name)
	if name == "" || name == "HEAD" || name == "@" || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "+") || strings.HasPrefix(name, "refs/") {
		return bad
	}
	if _, _, err := gitRaw(os.TempDir(), "check-ref-format", "refs/heads/"+name); err != nil {
		return bad
	}
	return nil
}
