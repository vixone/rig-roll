// Package sshlink opens a local port to a server's rig-roll, and runs
// commands there, with the computer's own ssh (design §6.1), so the owner's config, agent and keychain
// work as in his terminal. It never waits for typed input, and nothing typed
// on the page can reach ssh as an option or a command.
package sshlink

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"rigroll/internal/platform"
)

// DefaultServerPort is where a server's rig-roll listens.
const DefaultServerPort = 4600

// Dest is a server as the owner gave it. Empty fields are left to his ssh
// config.
type Dest struct {
	Host       string `json:"host"` // a Host of his ssh config, a name or an address
	User       string `json:"user,omitempty"`
	Port       int    `json:"port,omitempty"`
	KeyFile    string `json:"keyFile,omitempty"` // where the key is, never the key
	ServerPort int    `json:"serverPort,omitempty"`
}

// Client runs the computer's ssh. The zero value is the owner's own; the
// fields are for tests.
type Client struct {
	Program string // "" means ssh on the PATH
	Config  string // "" means his own ssh config
}

// The parts of a connection that can fail.
const (
	Address  = "address"
	SignIn   = "signin"
	Unknown  = "unknown" // no fingerprint is known for the server
	Changed  = "changed" // the fingerprint is not the one it had
	NoServer = "server"  // signed in, but no rig-roll answers
)

// Error is why a connection failed, in words for the owner.
type Error struct{ Part, Words string }

func (e *Error) Error() string { return e.Words }

// A name ssh cannot read as an option, and a shell that his config starts
// (ProxyCommand with %h or %r) cannot read as a command.
func plainName(s string) bool {
	if s == "" || len(s) > 253 || s[0] == '-' || s[0] == '.' {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-')
	}) < 0
}

func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}

// Clean trims what was typed and checks every field.
func (d Dest) Clean() (Dest, error) {
	d.Host, d.User, d.KeyFile = strings.TrimSpace(d.Host), strings.TrimSpace(d.User), strings.TrimSpace(d.KeyFile)
	if h, ok := strings.CutPrefix(d.Host, "["); ok {
		d.Host = strings.TrimSuffix(h, "]")
	}
	ip := net.ParseIP(d.Host)
	switch {
	case d.Host == "":
		return d, &Error{Address, "Give the host: a name from your ssh config, or the server's address."}
	case !plainName(d.Host) && !(ip != nil && strings.Contains(d.Host, ":")):
		return d, &Error{Address, "The host is a name or an address alone: letters, digits, dots, - and _. The user and the port have fields of their own."}
	case d.User != "" && !plainName(d.User):
		return d, &Error{SignIn, "The user name has letters, digits, dots, - and _ only."}
	case d.Port < 0 || d.Port > 65535 || d.ServerPort < 0 || d.ServerPort > 65535:
		return d, &Error{Address, "A port is a number from 1 to 65535."}
	}
	if d.ServerPort == 0 {
		d.ServerPort = DefaultServerPort
	}
	if d.KeyFile == "" {
		return d, nil
	}
	full := expandHome(d.KeyFile)
	// ssh expands % and ${…} in a key file's path.
	if !filepath.IsAbs(full) || strings.ContainsAny(full, "%$") || strings.IndexFunc(full, unicode.IsControl) >= 0 {
		return d, &Error{SignIn, "Give the key file as a full path or one that starts with ~/, without % or $."}
	}
	if fi, err := os.Stat(full); err != nil || !fi.Mode().IsRegular() {
		return d, &Error{SignIn, "There is no key file at " + d.KeyFile + "."}
	}
	return d, nil
}

// String is the server in one line, for the page.
func (d Dest) String() string {
	s := d.Host
	if d.User != "" {
		s = d.User + "@" + s
	}
	if d.Port != 0 {
		s += " port " + strconv.Itoa(d.Port)
	}
	return s
}

func (c Client) path() (string, error) {
	name := c.Program
	if name == "" {
		name = "ssh"
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", &Error{"", "This computer has no ssh program. Install OpenSSH, or connect the server by its address."}
	}
	return p, nil
}

// dest is the arguments that name the server's fields.
func (c Client) dest(d Dest) []string {
	var a []string
	if c.Config != "" {
		a = append(a, "-F", c.Config)
	}
	if d.User != "" {
		a = append(a, "-l", d.User)
	}
	if d.Port != 0 {
		a = append(a, "-p", strconv.Itoa(d.Port))
	}
	if d.KeyFile != "" {
		a = append(a, "-i", expandHome(d.KeyFile), "-o", "IdentitiesOnly=yes")
	}
	return a
}

// options are set whatever his config says: ssh asks nothing, does nothing
// but forward one port, ends when the connection is dead and leaves no
// process of its own.
func options() []string {
	ignore, extra := "SessionType,StdinNull,ForkAfterAuthentication", []string(nil)
	if runtime.GOOS == "darwin" {
		ignore, extra = ignore+",UseKeychain", []string{"UseKeychain=yes"}
	}
	var a []string
	for _, o := range append([]string{"IgnoreUnknown=" + ignore,
		"BatchMode=yes", "LogLevel=INFO", "UpdateHostKeys=no", "CheckHostIP=no",
		"ExitOnForwardFailure=yes", "ServerAliveInterval=15", "ServerAliveCountMax=3", "ConnectTimeout=15",
		"ControlMaster=no", "ControlPath=none", "RemoteCommand=none", "PermitLocalCommand=no",
		"ForwardAgent=no", "ForwardX11=no", "Tunnel=no",
		"SessionType=default", "StdinNull=no", "ForkAfterAuthentication=no"}, extra...) {
		a = append(a, "-o", o)
	}
	return a
}

func command(path string, args ...string) *exec.Cmd {
	cmd := exec.Command(path, args...)
	cmd.Env = append(os.Environ(), "SSH_ASKPASS_REQUIRE=never", "LC_ALL=C")
	// A session of its own: ssh finds no terminal, and the whole group stops.
	platform.Detach(cmd)
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// output runs a command to its end, or until ctx ends.
func output(ctx context.Context, path string, args ...string) (string, error) {
	cmd := command(path, args...)
	var out tail
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return "", err
	}
	stop := context.AfterFunc(ctx, func() { platform.Kill(cmd) })
	defer stop()
	err := cmd.Wait()
	return out.String(), err
}

// config is what ssh would use for d (ssh -G).
func (c Client) config(ctx context.Context, path string, d Dest) (map[string][]string, error) {
	out, err := output(ctx, path, append(append([]string{"-G"}, c.dest(d)...), "--", d.Host)...)
	if err != nil {
		return nil, &Error{"", "Your ssh config cannot be read: " + lastLine(out)}
	}
	conf := map[string][]string{}
	for _, line := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), " ")
		conf[k] = append(conf[k], v)
	}
	return conf, nil
}

func first(conf map[string][]string, key string) string {
	if v := conf[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// tail keeps the last 16 kB written to it.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if n := len(t.b) - 16<<10; n > 0 {
		t.b = t.b[n:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.ToValidUTF8(string(t.b), "") // Write may have cut a letter
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// Tunnel is a running ssh that forwards Local to the server's rig-roll.
type Tunnel struct {
	Local string // 127.0.0.1:port

	cmd   *exec.Cmd
	stdin io.Closer
	said  tail
	done  chan struct{}
	once  sync.Once
}

// Done is closed when ssh has ended.
func (t *Tunnel) Done() <-chan struct{} { return t.done }

// Close ends ssh and whatever it started, and waits for it.
func (t *Tunnel) Close() {
	t.once.Do(func() {
		t.stdin.Close()
		platform.Kill(t.cmd)
	})
	<-t.done
}

// Why says why nothing came back through the tunnel.
func (t *Tunnel) Why(d Dest) *Error {
	// ssh says why a forwarded call failed about when the call ends.
	for i := 0; i < 20 && !strings.Contains(t.said.String(), "open failed"); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	said := t.said.String()
	switch {
	case strings.Contains(said, "administratively prohibited"):
		return &Error{NoServer, "The server " + d.Host + " does not allow SSH port forwarding (AllowTcpForwarding), which rig-roll needs."}
	case strings.Contains(said, "open failed"):
		return &Error{NoServer, fmt.Sprintf("No rig-roll answers on port %d of %s. Start it there with: rig-roll up", d.ServerPort, d.Host)}
	}
	return &Error{Address, "The SSH connection to " + d.Host + " was lost."}
}

const marker = "rig-roll-ready"

// Open signs in to d and forwards a free port of this computer to the
// server's rig-roll. known is the known_hosts line rig-roll keeps for it, ""
// when the owner's own files know it. The tunnel runs until Close.
func (c Client) Open(ctx context.Context, d Dest, known string) (*Tunnel, error) {
	path, err := c.path()
	if err != nil {
		return nil, err
	}
	if d, err = d.Clean(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	conf, err := c.config(ctx, path, d)
	if err != nil {
		return nil, err
	}
	check, drop, err := hostCheck(conf, known)
	if err != nil {
		return nil, err
	}
	defer drop() // ssh reads it as it connects
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	local := ln.Addr().String()
	ln.Close()

	args := append([]string{"-T", "-L", fmt.Sprintf("%s:127.0.0.1:%d", local, d.ServerPort)}, options()...)
	args = append(args, check...)
	// cat ends when its input does, so ssh ends too if rig-roll dies.
	args = append(append(args, c.dest(d)...), "--", d.Host, "cat")
	t := &Tunnel{Local: local, cmd: command(path, args...), done: make(chan struct{})}
	stdin, err := t.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := t.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	t.stdin, t.cmd.Stderr = stdin, &t.said
	if err := t.cmd.Start(); err != nil {
		return nil, &Error{"", "ssh could not be started: " + err.Error()}
	}
	ready := make(chan bool, 1)
	go func() {
		ok := false
		for r := bufio.NewReader(stdout); !ok; {
			line, err := r.ReadString('\n')
			ok = strings.Contains(line, marker) // a login script may speak first
			if err != nil {
				break
			}
		}
		ready <- ok
		io.Copy(io.Discard, stdout)
		t.cmd.Wait()
		close(t.done)
	}()
	io.WriteString(stdin, marker+"\n")
	select {
	case ok := <-ready:
		if ok {
			return t, nil
		}
		t.Close()
		return nil, c.explain(ctx, path, d, conf, t.said.String())
	case <-ctx.Done():
		t.Close()
		return nil, &Error{Address, "The address does not work: " + d.Host + " did not answer in time."}
	}
}

// hostCheck is the options that let ssh connect only to a fingerprint the
// owner's files hold or the one in known. drop removes the file made for it.
func hostCheck(conf map[string][]string, known string) (opts []string, drop func(), err error) {
	files := strings.Fields(first(conf, "userknownhostsfile"))
	drop = func() {}
	if known != "" {
		dir, err := os.MkdirTemp("", "rigroll-ssh")
		if err != nil {
			return nil, nil, err
		}
		drop = func() { os.RemoveAll(dir) }
		file := filepath.Join(dir, "known")
		if err := os.WriteFile(file, []byte(known), 0o600); err != nil {
			drop()
			return nil, nil, err
		}
		files = append(files, file)
	}
	opts = []string{"-o", "StrictHostKeyChecking=yes"}
	if len(files) > 0 {
		opts = append(opts, "-o", "UserKnownHostsFile="+quoteFiles(files))
	}
	return opts, drop, nil
}

// quoteFiles writes paths as one value of an ssh option.
func quoteFiles(files []string) string {
	q := make([]string, len(files))
	for i, f := range files {
		q[i] = `"` + f + `"`
	}
	return strings.Join(q, " ")
}

// knownName is the name ssh looks the server up by in known_hosts.
func knownName(d Dest, conf map[string][]string) string {
	if a := first(conf, "hostkeyalias"); a != "" {
		return a
	}
	host, port := first(conf, "hostname"), first(conf, "port")
	if host == "" {
		host = d.Host
	}
	if port != "" && port != "22" {
		return "[" + host + "]:" + port
	}
	return host
}

func shellWord(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// ChangedWords is what a server with another fingerprint than before means.
func ChangedWords(d Dest, name string) string {
	return "The fingerprint of " + d.Host + " is not the one it had, so rig-roll does not connect. Someone may be in between, or the server was set up again. " +
		"If you know why, run ssh-keygen -R " + shellWord(name) + ", then forget the server here and connect it again."
}

// explain turns what ssh said as it failed into the part that failed.
func (c Client) explain(ctx context.Context, path string, d Dest, conf map[string][]string, said string) *Error {
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(said, w) {
				return true
			}
		}
		return false
	}
	port := first(conf, "port")
	switch {
	case has("REMOTE HOST IDENTIFICATION HAS CHANGED"):
		return &Error{Changed, ChangedWords(d, knownName(d, conf))}
	case has("Host key verification failed"):
		return &Error{Unknown, "Your ssh does not know the fingerprint of " + d.Host + " yet."}
	case has("Could not resolve hostname"):
		return &Error{Address, "The address does not work: " + d.Host + " cannot be found. Check the name and your network."}
	case has("UNPROTECTED PRIVATE KEY FILE"):
		return &Error{SignIn, "Sign-in failed: others on this computer can read the key file, so ssh does not use it. Run chmod 600 on it."}
	case has("Permission denied (", "Too many authentication failures", "no mutual signature"):
		if key := c.lockedKey(ctx, d, conf); key != "" {
			add := "ssh-add "
			if runtime.GOOS == "darwin" {
				add = "ssh-add --apple-use-keychain "
			}
			return &Error{SignIn, "Sign-in failed: the key " + key + " needs its passphrase, and your ssh agent does not have it. Run this once in a terminal: " + add + shellWord(key)}
		}
		return &Error{SignIn, "Sign-in failed: " + d.Host + " refused your key. Check the user and the key file, and that the key's public half is in ~/.ssh/authorized_keys on the server."}
	case has("cannot listen to port", "Could not request local forwarding"):
		return &Error{"", "ssh could not open a local port for " + d.Host + ". A LocalForward in your ssh config for it may be in use: " + lastLine(said)}
	case has("Connection refused"):
		return &Error{Address, "The address does not work: nothing answers SSH at " + d.Host + " port " + port + "."}
	case has("timed out", "No route to host", "Network is unreachable", "Host is down"):
		return &Error{Address, "The address does not work: " + d.Host + " did not answer."}
	case has("Connection closed", "Connection reset", "kex_exchange_identification", "banner exchange"):
		return &Error{Address, "The address does not work: " + d.Host + " closed the connection before the sign-in."}
	}
	return &Error{"", "SSH to " + d.Host + " failed: " + lastLine(said)}
}

// lockedKey is a key ssh would use that needs a passphrase the agent does
// not have, or "".
func (c Client) lockedKey(ctx context.Context, d Dest, conf map[string][]string) string {
	files := conf["identityfile"]
	if d.KeyFile != "" {
		files = []string{d.KeyFile}
	}
	loaded, _ := output(ctx, "ssh-add", "-l")
	for _, f := range files {
		f = expandHome(f)
		if _, err := os.Stat(f); err != nil {
			continue
		}
		out, err := output(ctx, "ssh-keygen", "-y", "-P", "", "-f", f)
		if err == nil || !strings.Contains(out, "passphrase") {
			continue
		}
		line, err := output(ctx, "ssh-keygen", "-lf", f)
		if fields := strings.Fields(line); err != nil || len(fields) < 2 || !strings.Contains(loaded, fields[1]) {
			return f
		}
	}
	return ""
}

// Fingerprint asks a server the owner's ssh does not know for its
// fingerprint, without signing in. known is the known_hosts line to keep once
// he accepts it.
func (c Client) Fingerprint(ctx context.Context, d Dest) (fingerprint, known string, err error) {
	path, err := c.path()
	if err != nil {
		return "", "", err
	}
	if d, err = d.Clean(); err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conf, err := c.config(ctx, path, d)
	if err != nil {
		return "", "", err
	}
	dir, err := os.MkdirTemp("", "rigroll-ssh")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "known")
	args := append([]string{"-T", "-N"}, options()...)
	args = append(args, "-o", "StrictHostKeyChecking=accept-new", "-o", "UserKnownHostsFile="+quoteFiles([]string{file}),
		"-o", "GlobalKnownHostsFile=/dev/null", "-o", "PreferredAuthentications=none")
	said, _ := output(ctx, path, append(append(args, c.dest(d)...), "--", d.Host)...)
	line, _ := os.ReadFile(file)
	if len(line) == 0 {
		e := c.explain(ctx, path, d, conf, said)
		if j := first(conf, "proxyjump"); strings.Contains(said, "Host key verification failed") && j != "" && j != "none" {
			e = &Error{Unknown, "Your ssh does not know the jump host on the way to " + d.Host + " yet. Connect to " + d.Host + " once in a terminal, then try again."}
		}
		return "", "", e
	}
	out, err := output(ctx, "ssh-keygen", "-lf", file)
	f := strings.Fields(out)
	if err != nil || len(f) < 4 {
		return "", "", errors.New("The server's fingerprint cannot be read: " + lastLine(out))
	}
	return strings.Trim(f[len(f)-1], "()") + " " + f[1], string(line), nil
}

// Hosts are the names of the owner's ssh config that a connection can be made
// to: every Host that is not a pattern, also from the files it includes.
func (c Client) Hosts() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	file := c.Config
	if file == "" {
		file = filepath.Join(home, ".ssh", "config")
	}
	var out []string
	seen := map[string]bool{}
	var read func(string, int)
	read = func(file string, depth int) {
		b, err := os.ReadFile(file)
		if err != nil || depth > 8 {
			return
		}
		for _, line := range strings.Split(string(b), "\n") {
			words := strings.Fields(strings.NewReplacer(`"`, "", "=", " ").Replace(line))
			if len(words) < 2 {
				continue
			}
			switch strings.ToLower(words[0]) {
			case "host":
				for _, h := range words[1:] {
					if strings.HasPrefix(h, "#") {
						break
					}
					if plainName(h) && !seen[h] {
						seen[h] = true
						out = append(out, h)
					}
				}
			case "include":
				for _, p := range words[1:] {
					p = expandHome(p)
					if !filepath.IsAbs(p) {
						p = filepath.Join(home, ".ssh", p)
					}
					found, _ := filepath.Glob(p)
					for _, f := range found {
						read(f, depth+1)
					}
				}
			}
		}
	}
	read(file, 0)
	return out
}
