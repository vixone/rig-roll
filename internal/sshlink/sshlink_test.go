package sshlink

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestNoFieldCanPassAnOptionOrACommandToSSH(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	os.WriteFile(key, nil, 0o600)
	bad := []string{"-oProxyCommand=x", "a b", "a;x", "$(x)", "`x`", "a\nb", "a|b", "a&b", "a'b", `a"b`, "a%h", "a@b", "a/b", "a:b", ".."}
	for _, v := range bad {
		if _, err := (Dest{Host: v}).Clean(); err == nil {
			t.Errorf("host %q passes", v)
		}
		if _, err := (Dest{Host: "lab", User: v}).Clean(); err == nil {
			t.Errorf("user %q passes", v)
		}
		if _, err := (Dest{Host: "lab", KeyFile: v}).Clean(); err == nil {
			t.Errorf("key file %q passes", v)
		}
	}
	for _, v := range []string{key + "%h", key + "${X}", key + "\nx", "-i" + key, "key", key + ".missing", filepath.Dir(key)} {
		if _, err := (Dest{Host: "lab", KeyFile: v}).Clean(); err == nil {
			t.Errorf("key file %q passes", v)
		}
	}
	for _, p := range []int{-1, 65536} {
		if _, err := (Dest{Host: "lab", Port: p}).Clean(); err == nil {
			t.Error("port passes", p)
		}
		if _, err := (Dest{Host: "lab", ServerPort: p}).Clean(); err == nil {
			t.Error("server port passes", p)
		}
	}
	for _, v := range []string{"lab", "my-host.example.com", "10.0.0.7", "::1", "[fe80::1]", " lab "} {
		d, err := (Dest{Host: v, User: "me_2", KeyFile: key}).Clean()
		if err != nil || d.ServerPort != DefaultServerPort || strings.ContainsAny(d.Host, "[ ") {
			t.Errorf("%q: %+v %v", v, d, err)
		}
	}
}

func TestHostsAreReadFromTheSSHConfigAndWhatItIncludes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".ssh", "more"), 0o700)
	os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte("# x\nInclude more/*\nHost lab other *.example.com !no # not this\n  HostName 10.0.0.1\nhost=third\nHost *\n  Include ~/.ssh/last\nHost -x lab\n"), 0o600)
	os.WriteFile(filepath.Join(home, ".ssh", "more", "a"), []byte("Host \"inc\"\n"), 0o600)
	os.WriteFile(filepath.Join(home, ".ssh", "last"), []byte("Host end\nInclude last\n"), 0o600)
	if got, want := (Client{}).Hosts(), []string{"inc", "lab", "other", "third", "end"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestWhatSSHSaidNamesThePartThatFailed(t *testing.T) {
	conf := map[string][]string{"port": {"2222"}, "hostname": {"10.0.0.1"}}
	for said, want := range map[string][2]string{
		"ssh: Could not resolve hostname lab: nodename nor servname provided":             {Address, "cannot be found"},
		"ssh: connect to host lab port 2222: Connection refused":                          {Address, "port 2222"},
		"ssh: connect to host lab port 2222: Operation timed out":                         {Address, "did not answer"},
		"Connection closed by 10.0.0.1 port 2222":                                         {Address, "closed the connection"},
		"me@lab: Permission denied (publickey).":                                          {SignIn, "refused your key"},
		"@ WARNING: UNPROTECTED PRIVATE KEY FILE! @":                                      {SignIn, "chmod 600"},
		"Host key verification failed.":                                                   {Unknown, "fingerprint"},
		"WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!\nHost key verification failed.": {Changed, "ssh-keygen -R '[10.0.0.1]:2222'"},
		"something odd": {"", "something odd"},
	} {
		e := Client{}.explain(context.Background(), "ssh", Dest{Host: "lab", KeyFile: "/nothing"}, conf, said)
		if e.Part != want[0] || !strings.Contains(e.Words, want[1]) {
			t.Errorf("%q: %q %s", said, e.Part, e.Words)
		}
	}
	if _, err := (Client{Program: "/no/ssh"}).Open(context.Background(), Dest{Host: "lab"}, ""); err == nil || !strings.Contains(err.Error(), "no ssh program") {
		t.Error(err)
	}
}

// sshd is a real SSH server of this user alone. The test holds its port from
// the start and hands each connection to an "sshd -i", so no other program
// can take the port first.
type sshd struct {
	t      *testing.T
	dir    string
	port   int
	client Client
}

func run(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Skip(name, err, string(out))
	}
	return string(out)
}

// noServer is a port that refuses: only root may listen below 1024, so no
// test running beside this one can take it.
const noServer = 1

func startSSHD(t *testing.T) *sshd {
	t.Helper()
	if !exists("/usr/sbin/sshd") {
		t.Skip("no sshd")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &sshd{t: t, dir: t.TempDir(), port: ln.Addr().(*net.TCPAddr).Port}
	t.Cleanup(func() { ln.Close() })
	run(t, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", s.file("host"))
	run(t, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", s.file("key"))
	run(t, "ssh-keygen", "-q", "-t", "ed25519", "-N", "secret words", "-f", s.file("locked"))
	pub, _ := os.ReadFile(s.file("key.pub"))
	os.WriteFile(s.file("authorized"), pub, 0o600)
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	os.WriteFile(s.file("sshd_config"), []byte(fmt.Sprintf("HostKey %s\nAuthorizedKeysFile %s\nStrictModes no\nPasswordAuthentication no\nKbdInteractiveAuthentication no\nUsePAM no\n",
		s.file("host"), s.file("authorized"))), 0o600)
	os.WriteFile(s.file("config"), []byte(fmt.Sprintf("Host lab\n  HostName 127.0.0.1\n  Port %d\n  User %s\nHost *\n  UserKnownHostsFile %s\n  GlobalKnownHostsFile /dev/null\n  IdentityAgent none\n",
		s.port, me.Username, s.file("known"))), 0o600)
	s.client = Client{Config: s.file("config")}
	if out, err := exec.Command("/usr/sbin/sshd", "-t", "-f", s.file("sshd_config")).CombinedOutput(); err != nil {
		t.Skip("sshd does not start: ", err, string(out))
	}
	go s.serve(ln)
	return s
}

func exists(p string) bool           { _, err := os.Stat(p); return err == nil }
func (s *sshd) file(n string) string { return filepath.Join(s.dir, n) }

func (s *sshd) serve(ln net.Listener) {
	log, _ := os.Create(s.file("log"))
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		f, err := c.(*net.TCPConn).File()
		c.Close()
		if err != nil {
			continue
		}
		cmd := exec.Command("/usr/sbin/sshd", "-i", "-e", "-f", s.file("sshd_config"))
		cmd.Stdin, cmd.Stdout, cmd.Stderr = f, f, log
		if cmd.Start() == nil {
			go cmd.Wait() // it ends with its connection
		}
		f.Close()
	}
}

func part(err error) string {
	if e, ok := err.(*Error); ok {
		return e.Part
	}
	return fmt.Sprint(err)
}

func TestARealSSHServer(t *testing.T) {
	s := startSSHD(t)
	ctx := context.Background()
	rig := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "rig-roll here") }))
	defer rig.Close()
	d := Dest{Host: "lab", KeyFile: s.file("key"), ServerPort: rig.Listener.Addr().(*net.TCPAddr).Port}

	if _, err := s.client.Open(ctx, d, ""); part(err) != Unknown {
		t.Fatal("a server it does not know:", err)
	}
	fp, known, err := s.client.Fingerprint(ctx, d)
	if want := strings.Fields(run(t, "ssh-keygen", "-lf", s.file("host.pub")))[1]; err != nil || fp != "ED25519 "+want {
		t.Fatal(fp, want, err)
	}
	if exists(s.file("known")) {
		t.Error("asking for the fingerprint wrote to the owner's known_hosts")
	}

	tun, err := s.client.Open(ctx, d, known)
	if err != nil {
		t.Fatal(err)
	}
	get := func(tun *Tunnel) string {
		c := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
		resp, err := c.Get("http://" + tun.Local)
		if err != nil {
			return err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if got := get(tun); got != "rig-roll here" {
		t.Fatal(got)
	}
	tun.Close()
	if err := syscall.Kill(-tun.cmd.Process.Pid, 0); err != syscall.ESRCH {
		t.Error("an ssh process is left:", err)
	}
	if got := get(tun); got == "rig-roll here" {
		t.Error("the port is still open")
	}

	// No rig-roll on the server's port.
	none := d
	none.ServerPort = noServer
	tun, err = s.client.Open(ctx, none, known)
	if err != nil {
		t.Fatal(err)
	}
	get(tun)
	if e := tun.Why(none); e.Part != NoServer || !strings.Contains(e.Words, "rig-roll up") {
		t.Error(e)
	}
	// ssh that ends by itself is noticed.
	syscall.Kill(tun.cmd.Process.Pid, syscall.SIGKILL)
	select {
	case <-tun.Done():
	case <-time.After(10 * time.Second):
		t.Error("the end of ssh is not noticed")
	}
	tun.Close()

	locked := d
	locked.KeyFile = s.file("locked")
	if _, err := s.client.Open(ctx, locked, known); part(err) != SignIn || !strings.Contains(err.Error(), "ssh-add") || !strings.Contains(err.Error(), s.file("locked")) {
		t.Error("a key with a passphrase:", err)
	}
	wrong := d
	wrong.User = "nobody-here"
	if _, err := s.client.Open(ctx, wrong, known); part(err) != SignIn || !strings.Contains(err.Error(), "refused your key") {
		t.Error("a wrong user:", err)
	}
	away := Dest{Host: "127.0.0.1", Port: noServer}
	if _, err := s.client.Open(ctx, away, known); part(err) != Address {
		t.Error("nothing there:", err)
	}

	// The server comes back with another key.
	os.Remove(s.file("host"))
	os.Remove(s.file("host.pub"))
	run(t, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", s.file("host"))
	if _, err := s.client.Open(ctx, d, known); part(err) != Changed || !strings.Contains(err.Error(), "does not connect") {
		t.Error("another fingerprint:", err)
	}
}
