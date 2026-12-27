package worktree

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"rigroll/internal/platform"
)

// A new factory's project folder can be cloned from a git address.

// Address is a git address rig-roll can clone.
type Address struct {
	URL  string // as given, without spaces around it
	Name string // the folder it is cloned into
	Host string // https only: host[:port], the one place a token is sent to
	SSH  bool
}

// Access is what a private repository is cloned with: the file that holds
// the access token (https), or the deploy key (ssh) and the file ssh notes
// the server in.
type Access struct{ TokenFile, KeyFile, KnownHosts string }

var (
	scpRE    = regexp.MustCompile(`^([A-Za-z0-9._-]+)@([A-Za-z0-9._-]+):(.+)$`)
	hostRE   = regexp.MustCompile(`^[A-Za-z0-9._:\[\]-]+$`)
	unsafeRE = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
)

// keyError is a refusal that a key, a token or a server ssh trusts would end.
type keyError struct{ error }

// NeedsKey says whether err is one: the owner gives those on the page only.
func NeedsKey(err error) bool {
	var k keyError
	return errors.As(err, &k)
}

func needsKey(format string, a ...any) error { return keyError{fmt.Errorf(format, a...)} }

// ParseAddress takes an https or ssh git address and no other. Its errors
// never repeat the address: it may hold a password.
func ParseAddress(s string) (Address, error) {
	s = strings.TrimSpace(s)
	bad := errors.New("That is not a git address rig-roll can use. Give one that starts with https:// or ssh://, or looks like git@host:owner/repository.")
	if s == "" || strings.HasPrefix(s, "-") || strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return Address{}, bad
	}
	a := Address{URL: s}
	folder := ""
	switch {
	case strings.HasPrefix(s, "https://"), strings.HasPrefix(s, "ssh://"):
		u, err := url.Parse(s)
		if err != nil || !hostRE.MatchString(u.Host) || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") || u.RawQuery != "" || u.Fragment != "" {
			return Address{}, bad
		}
		password := false
		if u.User != nil {
			_, password = u.User.Password()
		}
		if u.Scheme == "https" {
			if u.User != nil {
				return Address{}, needsKey("Leave the user name and password out of the address. Give an access token in its own field.")
			}
			a.Host = u.Host
		} else {
			if password {
				return Address{}, needsKey("Leave the password out of the address. For ssh, give a deploy key.")
			}
			if strings.HasPrefix(u.User.Username(), "-") {
				return Address{}, bad
			}
			a.SSH = true
		}
		folder = u.Path
	default:
		m := scpRE.FindStringSubmatch(s)
		if m == nil || strings.HasPrefix(m[1], "-") || strings.HasPrefix(m[2], "-") {
			return Address{}, bad
		}
		a.SSH, folder = true, m[3]
	}
	name := strings.TrimSuffix(path.Base(strings.TrimRight(folder, "/")), ".git")
	a.Name = strings.TrimRight(strings.TrimLeft(unsafeRE.ReplaceAllString(name, "-"), ".-"), "-")
	if a.Name == "" {
		return Address{}, errors.New("That address names no repository.")
	}
	return a, nil
}

// tokenHelper is a git credential helper that reads the token from its file,
// so the token is on no command line and in no config.
const tokenHelper = `!f() { if test "$1" = get; then echo username=x-access-token; printf 'password=%s\n' "$(cat "$RIGROLL_GIT_TOKEN_FILE")"; fi; }; f`

// Clone clones a into dir, on branch or else the default one. A failure says
// why in plain words; what it left in dir is for the caller to remove.
func Clone(ctx context.Context, a Address, branch, dir string, acc Access) error {
	args := []string{"clone"}
	if branch != "" {
		args = append(args, "--branch="+branch)
	}
	said, err := remoteGit(ctx, filepath.Dir(dir), a, acc, append(args, "--", a.URL, dir)...)
	if ctx.Err() != nil {
		return errors.New("The clone was stopped because rig-roll is stopping.")
	}
	if err != nil {
		if said == "" {
			said = err.Error()
		}
		return cloneWords(a, branch, dir, said, acc)
	}
	if _, _, err := gitRaw(dir, "rev-parse", "--verify", "-q", "HEAD"); err != nil {
		return fmt.Errorf("The repository at %s has nothing to check out: it is empty, or its default branch has no commit. Push one first, or name a branch.", a.URL)
	}
	if _, _, err := gitRaw(dir, "symbolic-ref", "-q", "HEAD"); err != nil {
		if branch == "" {
			return fmt.Errorf("The repository at %s has no default branch. Name a branch.", a.URL)
		}
		return fmt.Errorf("%q is a tag, not a branch. Name a branch.", branch)
	}
	return nil
}

// CloneLocal clones the repository in the folder src into dir, on branch, for
// a crew. The clone keeps no remote: nothing is sent or pushed from it into
// src. A failure leaves what it made in dir for the caller to remove.
func CloneLocal(ctx context.Context, src, branch, dir string) error {
	path, err := exec.LookPath("git")
	if err != nil {
		return errors.New(noGit + ".")
	}
	cmd := exec.CommandContext(ctx, path, "-c", "core.hooksPath="+os.DevNull, "clone", "--quiet", "--branch="+branch, "--", src, dir)
	platform.Detach(cmd)
	cmd.Cancel = func() error { return platform.Kill(cmd) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = Env()
	said, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return errors.New("The clone was stopped because rig-roll is stopping.")
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return &gitError{what: "git clone failed", output: string(said), err: err}
	}
	_, err = git(dir, "remote", "remove", "origin")
	return err
}

// Tracks says whether the commit checked out in project holds path.
func Tracks(project, path string) bool {
	out, err := git(project, "ls-tree", "--name-only", "HEAD", "--", path)
	return err == nil && trim(out) != ""
}

// What git and ssh say, for cloneWords and remoteKind (remote.go).
var (
	hostKeyWords = []string{"host key verification failed", "remote host identification has changed"}
	authWords    = []string{"authentication failed", "could not read username", "could not read password", "access denied", "returned error: 401", "returned error: 403"}
	downWords    = []string{"could not resolve", "connection refused", "timed out", "failed to connect", "network is unreachable", "no route to host", "connection closed by", "operation too slow"}
)

func containsAny(s string, words ...string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(s, w) })
}

// hideToken takes the access token out of what git said.
func hideToken(said string, acc Access) string {
	if token, err := os.ReadFile(acc.TokenFile); err == nil && len(token) > 0 {
		said = strings.ReplaceAll(said, strings.TrimSpace(string(token)), "…")
	}
	return said
}

// cloneWords is why git could not clone, in the owner's words.
func cloneWords(a Address, branch, dir, said string, acc Access) error {
	low := strings.ToLower(said)
	switch {
	case containsAny(low, "no space left on device", "disk quota exceeded"):
		return fmt.Errorf("There is no room left on the disk to clone into %s.", dir)
	case branch != "" && containsAny(low, "remote branch "+strings.ToLower(branch)+" not found"):
		return fmt.Errorf("The repository has no branch %q.", branch)
	case containsAny(low, hostKeyWords...):
		return needsKey("ssh does not trust the server of %s: it is not known on this computer, or its key has changed. Connect to it once with ssh, or give a deploy key.", a.URL)
	// With its bracket: a local folder can be refused too.
	case containsAny(low, authWords...) || containsAny(low, "permission denied ("):
		switch {
		case acc.TokenFile != "":
			return needsKey("No access to %s. The access token was refused.", a.URL)
		case acc.KeyFile != "":
			return needsKey("No access to %s. The deploy key was refused.", a.URL)
		case a.SSH:
			return needsKey("No access to %s. For a private repository, give a deploy key.", a.URL)
		}
		return needsKey("No access to %s. For a private repository, give an access token.", a.URL)
	case containsAny(low, "repository not found", "does not appear to be a git repository") || regexp.MustCompile(`repository '.*' not found`).MatchString(low):
		return needsKey("There is no repository at %s, or the token or key has no access to it.", a.URL)
	}
	// git's last word of its own, without the token.
	last := ""
	for _, l := range strings.Split(strings.TrimSpace(said), "\n") {
		if l = strings.TrimSpace(l); last == "" || strings.HasPrefix(l, "fatal:") || strings.HasPrefix(l, "error:") {
			last = l
		}
	}
	last = hideToken(last, acc)
	if containsAny(low, downWords...) {
		return fmt.Errorf("rig-roll cannot reach the server of %s. Check the address and the network. Git said: %s", a.URL, last)
	}
	return fmt.Errorf("git could not clone %s: %s", a.URL, last)
}
