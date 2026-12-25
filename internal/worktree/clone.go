package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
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
				return Address{}, errors.New("Leave the user name and password out of the address. Give an access token in its own field.")
			}
			a.Host = u.Host
		} else {
			if password {
				return Address{}, errors.New("Leave the password out of the address. For ssh, give a deploy key.")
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
	gitPath, err := exec.LookPath("git")
	if err != nil {
		return errors.New("git is not installed or not on the PATH.")
	}
	// A transfer that stands still for a minute is given up.
	args := []string{"-c", "core.hooksPath=" + os.DevNull, "-c", "http.lowSpeedLimit=1000", "-c", "http.lowSpeedTime=60"}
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
		args = append(args, "-c", "credential.helper=", "-c", "credential.https://"+a.Host+".helper="+tokenHelper)
		env = append(env, "RIGROLL_GIT_TOKEN_FILE="+acc.TokenFile)
	}
	if acc.KeyFile != "" {
		env = append(env, "GIT_SSH_COMMAND=ssh -F none -i "+shellQuote(acc.KeyFile)+
			" -o IdentitiesOnly=yes -o IdentityAgent=none -o BatchMode=yes -o StrictHostKeyChecking=accept-new"+
			" -o "+shellQuote(`UserKnownHostsFile="`+acc.KnownHosts+`"`)+
			" -o ConnectTimeout=30 -o ServerAliveInterval=15 -o ServerAliveCountMax=4", "GIT_SSH_VARIANT=ssh")
	}
	args = append(args, "clone")
	if branch != "" {
		args = append(args, "--branch="+branch)
	}
	cmd := exec.CommandContext(ctx, gitPath, append(args, "--", a.URL, dir)...)
	// A session of its own: ssh finds no terminal, and the whole group stops.
	platform.Detach(cmd)
	cmd.Cancel = func() error { return platform.Kill(cmd) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Dir, cmd.Env = filepath.Dir(dir), env
	var errb bytes.Buffer
	cmd.Stderr = &errb
	err = cmd.Run()
	if ctx.Err() != nil {
		return errors.New("The clone was stopped because rig-roll is stopping.")
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		said := errb.String()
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

// cloneWords is why git could not clone, in the owner's words.
func cloneWords(a Address, branch, dir, said string, acc Access) error {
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
	case has("no space left on device", "disk quota exceeded"):
		return fmt.Errorf("There is no room left on the disk to clone into %s.", dir)
	case branch != "" && has("remote branch "+strings.ToLower(branch)+" not found"):
		return fmt.Errorf("The repository has no branch %q.", branch)
	case has("host key verification failed", "remote host identification has changed"):
		return fmt.Errorf("ssh does not trust the server of %s: it is not known on this computer, or its key has changed. Connect to it once with ssh, or give a deploy key.", a.URL)
	case has("authentication failed", "could not read username", "could not read password", "permission denied (", "access denied", "returned error: 401", "returned error: 403"):
		switch {
		case acc.TokenFile != "":
			return fmt.Errorf("No access to %s. The access token was refused.", a.URL)
		case acc.KeyFile != "":
			return fmt.Errorf("No access to %s. The deploy key was refused.", a.URL)
		case a.SSH:
			return fmt.Errorf("No access to %s. For a private repository, give a deploy key.", a.URL)
		}
		return fmt.Errorf("No access to %s. For a private repository, give an access token.", a.URL)
	case has("repository not found", "does not appear to be a git repository") || regexp.MustCompile(`repository '.*' not found`).MatchString(low):
		return fmt.Errorf("There is no repository at %s, or the token or key has no access to it.", a.URL)
	}
	// git's last word of its own, without the token.
	last := ""
	for _, l := range strings.Split(strings.TrimSpace(said), "\n") {
		if l = strings.TrimSpace(l); last == "" || strings.HasPrefix(l, "fatal:") || strings.HasPrefix(l, "error:") {
			last = l
		}
	}
	if token, err := os.ReadFile(acc.TokenFile); err == nil && len(token) > 0 {
		last = strings.ReplaceAll(last, strings.TrimSpace(string(token)), "…")
	}
	if has("could not resolve", "connection refused", "timed out", "failed to connect", "network is unreachable", "no route to host", "connection closed by", "operation too slow") {
		return fmt.Errorf("rig-roll cannot reach the server of %s. Check the address and the network. Git said: %s", a.URL, last)
	}
	return fmt.Errorf("git could not clone %s: %s", a.URL, last)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
