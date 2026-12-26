package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"rigroll/internal/platform"
	"rigroll/internal/sshlink"
)

// The fake ssh is this test binary, started by a script that names the folder
// it keeps its files in: mode (how it fails), log (what it was asked), run-N
// (one per tunnel, by process) and key (the server's known_hosts line).
func init() {
	dir := os.Getenv("RIGROLL_FAKE_SSH")
	if dir != "" && len(os.Args) > 1 && (os.Args[1] == "-G" || os.Args[1] == "-T") {
		os.Exit(fakeSSH(dir, os.Args[1:]))
	}
}

func fakeSSH(dir string, args []string) int {
	if args[0] == "-G" {
		fmt.Printf("hostname lab\nport 22\nuserknownhostsfile %s\n", filepath.Join(dir, "his_known_hosts"))
		return 0
	}
	log, _ := os.OpenFile(filepath.Join(dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	fmt.Fprintf(log, "%q\n", args)
	var forward, files string
	for i, a := range args {
		if a == "-L" {
			forward = args[i+1]
		}
		if v, ok := strings.CutPrefix(a, "UserKnownHostsFile="); ok {
			files = v
		}
	}
	key, _ := os.ReadFile(filepath.Join(dir, "key"))
	mode, _ := os.ReadFile(filepath.Join(dir, "mode"))
	say := func(words string) int { fmt.Fprintln(os.Stderr, words); return 255 }
	if forward == "" { // asked for the fingerprint: ssh writes the line down
		os.WriteFile(strings.Trim(files, `"`), key, 0o600)
		return say("me@lab: Permission denied (publickey).")
	}
	switch string(mode) {
	case "refused":
		return say("ssh: connect to host lab port 22: Connection refused")
	case "signin":
		return say("me@lab: Permission denied (publickey).")
	}
	known := ""
	for _, f := range strings.Split(files, `" "`) {
		b, _ := os.ReadFile(strings.Trim(f, `"`))
		known += string(b)
	}
	if !strings.Contains(known, string(key)) {
		if known == "" {
			return say("Host key verification failed.")
		}
		return say("REMOTE HOST IDENTIFICATION HAS CHANGED!\nHost key verification failed.")
	}
	parts := strings.Split(forward, ":") // 127.0.0.1:local:127.0.0.1:server
	ln, err := net.Listen("tcp", parts[0]+":"+parts[1])
	if err != nil {
		return say(err.Error())
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				to, err := net.Dial("tcp", parts[2]+":"+parts[3])
				if err != nil {
					fmt.Fprintln(os.Stderr, "channel 2: open failed: connect failed: Connection refused")
					return
				}
				defer to.Close()
				go func() { io.Copy(to, c); to.Close() }()
				io.Copy(c, to)
			}()
		}
	}()
	os.WriteFile(filepath.Join(dir, "run-"+strconv.Itoa(os.Getpid())), nil, 0o600)
	io.Copy(os.Stdout, os.Stdin)
	return 0
}

type fakeFar struct {
	t    *testing.T
	dir  string
	port int // the server's rig-roll
}

// sshLab is a laptop whose ssh is the fake one, and a keyed server it leads to.
func sshLab(t *testing.T) (laptop, server *env, far *fakeFar, key string) {
	t.Helper()
	server = start(t)
	key = keyed(t, server)
	laptop = start(t)
	laptop.srv.KeyDir, laptop.srv.RemoteRetry = t.TempDir(), 50*time.Millisecond
	far = &fakeFar{t: t, dir: t.TempDir(), port: server.ts.Listener.Addr().(*net.TCPAddr).Port}
	program := filepath.Join(far.dir, "ssh")
	os.WriteFile(program, []byte("#!/bin/sh\nRIGROLL_FAKE_SSH='"+far.dir+"' exec '"+os.Args[0]+"' \"$@\"\n"), 0o700)
	far.newKey("key")
	laptop.srv.SSH = sshlink.Client{Program: program, Config: filepath.Join(far.dir, "config")}
	t.Cleanup(laptop.srv.Close)
	if a, b := laptop.create("Team"), server.hubCreate("Team"); a != "team" || b != "team" {
		t.Fatal(a, b)
	}
	return laptop, server, far, key
}

// newKey gives the server a new fingerprint.
func (f *fakeFar) newKey(name string) {
	f.t.Helper()
	file := filepath.Join(f.dir, "gen-"+name)
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "", "-f", file).CombinedOutput(); err != nil {
		f.t.Skip("ssh-keygen: ", err, string(out))
	}
	pub, _ := os.ReadFile(file + ".pub")
	os.WriteFile(filepath.Join(f.dir, "key"), append([]byte("lab "), pub...), 0o600)
}

func (f *fakeFar) mode(m string) { os.WriteFile(filepath.Join(f.dir, "mode"), []byte(m), 0o600) }

func (f *fakeFar) asked() string {
	b, _ := os.ReadFile(filepath.Join(f.dir, "log"))
	return string(b)
}

// running is the ssh tunnels that are alive.
func (f *fakeFar) running() []int {
	files, _ := filepath.Glob(filepath.Join(f.dir, "run-*"))
	var out []int
	for _, file := range files {
		if pid, _ := strconv.Atoi(strings.TrimPrefix(filepath.Base(file), "run-")); platform.Alive(pid) {
			out = append(out, pid)
		}
	}
	return out
}

type serverAnswer struct{ ID, Error, Fingerprint string }

func (e *env) ask(method, path string, body map[string]any) (int, serverAnswer) {
	e.t.Helper()
	resp, b := e.do(method, path, e.origin(), body, nil)
	var out serverAnswer
	json.Unmarshal(b, &out)
	return resp.StatusCode, out
}

func (f *fakeFar) input(name, key string) map[string]any {
	return map[string]any{"name": name, "key": key, "ssh": map[string]any{"host": "lab", "serverPort": f.port}}
}

// add connects the server, saying yes to its fingerprint.
func (f *fakeFar) add(laptop *env, name, key string) {
	f.t.Helper()
	in := f.input(name, key)
	code, got := laptop.ask("POST", "/api/servers", in)
	if code != 200 || got.ID != "" || !strings.HasPrefix(got.Fingerprint, "ED25519 SHA256:") {
		f.t.Fatal("the fingerprint is asked about first:", code, got)
	}
	in["accept"] = got.Fingerprint
	if code, got = laptop.ask("POST", "/api/servers", in); code != 200 || got.ID == "" {
		f.t.Fatal(code, got)
	}
}

func (f *fakeFar) restart(laptop *env) *env {
	s := &Server{Hub: laptop.hub, KeyDir: laptop.srv.KeyDir, RemoteRetry: 50 * time.Millisecond, SSH: laptop.srv.SSH}
	ts := httptest.NewUnstartedServer(nil)
	s.Host = ts.Listener.Addr().String()
	ts.Config.Handler = s.Handler()
	ts.Start()
	f.t.Cleanup(ts.Close)
	f.t.Cleanup(s.Close)
	return &env{t: f.t, ts: ts, host: s.Host, hub: laptop.hub, srv: s}
}

func TestASavedSSHServerIsOpenedAtStartAndAfterADrop(t *testing.T) {
	laptop, server, far, key := sshLab(t)
	// Asking for the fingerprint saves nothing and forwards nothing.
	if code, got := laptop.ask("POST", "/api/servers", far.input("Lab", key)); code != 200 || got.Fingerprint == "" {
		t.Fatal(code, got)
	}
	if h, _ := laptop.hubView(key); len(h.Servers) != 0 || len(far.running()) != 0 {
		t.Fatal("saved before the yes:", h.Servers)
	}
	in := far.input("Lab", key)
	in["accept"] = "ED25519 SHA256:another"
	if code, got := laptop.ask("POST", "/api/servers", in); code != 400 || !strings.Contains(got.Error, "not the one you accepted") {
		t.Error("a yes to another fingerprint:", code, got)
	}

	far.add(laptop, "Lab", key)
	v := laptop.waitServer("ok")
	if v.Address != "SSH lab" || v.SSH == nil || !v.HasKey || len(v.Factories) != 1 {
		t.Fatalf("%+v", v)
	}
	if resp, b := laptop.do("GET", "/api/s/lab/f/team", "", nil, nil); resp.StatusCode != 200 {
		t.Fatal(resp.Status, string(b))
	}
	kept, _ := os.ReadFile(filepath.Join(laptop.srv.KeyDir, "servers.json"))
	if !bytes.Contains(kept, []byte("ssh-ed25519")) {
		t.Error("the fingerprint's line is not kept:", string(kept))
	}

	// The connection drops: a new ssh takes its place.
	first := far.running()
	if len(first) != 1 {
		t.Fatal(first)
	}
	exec.Command("kill", "-9", strconv.Itoa(first[0])).Run()
	for i := 0; ; i++ {
		if now := far.running(); len(now) == 1 && now[0] != first[0] {
			break
		} else if i > 500 {
			t.Fatal("no new ssh:", now)
		}
		time.Sleep(20 * time.Millisecond)
	}
	laptop.waitServer("ok")

	// Stopping leaves none, and the next start opens it by itself.
	laptop.srv.Close()
	if left := far.running(); len(left) != 0 {
		t.Fatal("ssh left after stop:", left)
	}
	again := far.restart(laptop)
	again.waitServer("ok")
	if n := len(far.running()); n != 1 {
		t.Fatal(n, "tunnels")
	}

	// Forgetting ends it and changes nothing on the server.
	if resp, _ := again.do("DELETE", "/api/servers/lab", again.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatal(resp.Status)
	}
	if left := far.running(); len(left) != 0 {
		t.Fatal("ssh left after forget:", left)
	}
	if server.hub.Factory("team") == nil {
		t.Error("forgetting changed the server")
	}
}

func TestATestOfAServerNamesThePartThatFailedAndSavesNothing(t *testing.T) {
	laptop, _, far, key := sshLab(t)
	test := func(in map[string]any) (int, serverAnswer) { return laptop.ask("POST", "/api/servers/test", in) }
	far.mode("refused")
	if code, got := test(far.input("", key)); code != 400 || !strings.HasPrefix(got.Error, "The address does not work") {
		t.Error(code, got)
	}
	far.mode("signin")
	in := far.input("", key)
	code, got := test(in)
	if code != 400 || !strings.HasPrefix(got.Error, "Sign-in failed") {
		t.Error(code, got)
	}
	far.mode("")
	_, got = test(in)
	in["accept"] = got.Fingerprint
	none := far.input("", key)
	// A port that refuses: only root may listen below 1024, so no test beside
	// this one can take it.
	none["accept"], none["ssh"] = got.Fingerprint, map[string]any{"host": "lab", "serverPort": 1}
	if code, got := test(none); code != 400 || !strings.HasPrefix(got.Error, "No rig-roll answers on port ") || !strings.Contains(got.Error, "rig-roll up") {
		t.Error(code, got)
	}
	if code, got := test(in); code != 200 || got.Error != "" {
		t.Error(code, got)
	}
	in["key"] = ""
	if code, got := test(in); code != 400 || !strings.Contains(got.Error, "asks for its key") {
		t.Error(code, got)
	}
	if h, _ := laptop.hubView(key); len(h.Servers) != 0 || len(far.running()) != 0 {
		t.Error("a test kept something:", h.Servers, far.running())
	}
}

func TestAChangedServerKeepsItsPlaceAndIsSavedOnlyWhenItWorks(t *testing.T) {
	laptop, _, far, key := sshLab(t)
	far.add(laptop, "Lab", key)
	laptop.waitServer("ok")
	before := far.running()

	// A new name: no new ssh, the same id, also with the server away.
	if code, got := laptop.ask("PATCH", "/api/servers/lab", map[string]any{"name": "Shed"}); code != 200 || got.ID != "lab" {
		t.Fatal(code, got)
	}
	if v := laptop.waitServer("ok"); v.ID != "lab" || v.Name != "Shed" || fmt.Sprint(far.running()) != fmt.Sprint(before) {
		t.Fatalf("%+v %v %v", v, before, far.running())
	}

	// A connection that does not work is not saved.
	far.mode("signin")
	change := far.input("Shed", "")
	change["ssh"] = map[string]any{"host": "lab", "user": "other", "serverPort": far.port}
	if code, got := laptop.ask("PATCH", "/api/servers/lab", change); code != 400 || !strings.HasPrefix(got.Error, "Sign-in failed") {
		t.Fatal(code, got)
	}
	if v := laptop.waitServer("ok"); v.SSH.User != "" {
		t.Fatalf("%+v", v.SSH)
	}
	// One that works is, with the key and the fingerprint it had.
	far.mode("")
	if code, got := laptop.ask("PATCH", "/api/servers/lab", change); code != 200 || got.ID != "lab" || got.Fingerprint != "" {
		t.Fatal(code, got)
	}
	if v := laptop.waitServer("ok"); v.ID != "lab" || v.SSH.User != "other" || v.Address != "SSH other@lab" {
		t.Fatalf("%+v", v)
	}
	if now := far.running(); len(now) != 1 {
		t.Fatal(now)
	}

	// The id stays with the renamed server; a new one of the old name gets another.
	other := far.input("Lab", key)
	other["ssh"] = map[string]any{"host": "second", "serverPort": far.port}
	_, got := laptop.ask("POST", "/api/servers", other)
	other["accept"] = got.Fingerprint
	if code, got := laptop.ask("POST", "/api/servers", other); code != 200 || got.ID != "lab-2" {
		t.Fatal(code, got)
	}
	if h, _ := laptop.hubView(key); h.Servers[0].ID != "lab" || h.Servers[1].ID != "lab-2" {
		t.Fatalf("%+v", h.Servers)
	}
	if code, got := laptop.ask("POST", "/api/servers", far.input("shed", key)); code != 409 || !strings.Contains(got.Error, "already") {
		t.Error("the same name:", code, got)
	}
	same := far.input("Third", key)
	same["ssh"] = map[string]any{"host": "second", "serverPort": far.port}
	if code, got := laptop.ask("POST", "/api/servers", same); code != 409 || !strings.Contains(got.Error, "already") {
		t.Error("the same server:", code, got)
	}
}

func TestAnotherFingerprintLaterIsRefused(t *testing.T) {
	laptop, _, far, key := sshLab(t)
	far.add(laptop, "Lab", key)
	laptop.waitServer("ok")
	laptop.srv.Close()
	far.newKey("other")
	sent := far.asked()
	again := far.restart(laptop)
	v := again.waitServer("fingerprint")
	if !strings.Contains(v.Error, "does not connect") || len(far.running()) != 0 {
		t.Fatal(v.Error, far.running())
	}
	// It never asks for the new one by itself, nor does Save.
	if code, got := again.ask("PATCH", "/api/servers/lab", map[string]any{"name": "Lab"}); code != 400 || got.Fingerprint != "" || !strings.Contains(got.Error, "does not connect") {
		t.Error(code, got)
	}
	for _, line := range strings.Split(strings.TrimPrefix(far.asked(), sent), "\n") {
		if strings.Contains(line, "accept-new") {
			t.Error("asked for a fingerprint:", line)
		}
	}
}

func TestNoFieldOfTheServerFormReachesSSHAsAnOption(t *testing.T) {
	laptop, _, far, key := sshLab(t)
	for _, bad := range []map[string]any{
		{"host": "-oProxyCommand=touch /tmp/x"}, {"host": "lab touch"}, {"host": "lab;touch"}, {"host": "me@lab"},
		{"host": "lab", "user": "-oProxyCommand=x"}, {"host": "lab", "user": "a b"},
		{"host": "lab", "keyFile": "-oProxyCommand=x"}, {"host": "lab", "keyFile": "/tmp/%h"}, {"host": "lab", "port": 70000},
		{"host": "lab", "port": "22 -oProxyCommand=x"}, {"host": "lab", "serverPort": -1},
	} {
		for _, path := range []string{"/api/servers", "/api/servers/test"} {
			if code, got := laptop.ask("POST", path, map[string]any{"name": "Lab", "key": key, "ssh": bad}); code != 400 {
				t.Error(path, bad, code, got)
			}
		}
	}
	if far.asked() != "" {
		t.Error("ssh was started:", far.asked())
	}
}

func TestSavedSSHSaysItDoesNotWorkInDocker(t *testing.T) {
	laptop, _, far, key := sshLab(t)
	os.WriteFile(laptop.srv.SSH.Config, []byte("Host lab box\n"), 0o600)
	hosts := func() string {
		_, b := laptop.do("GET", "/api/servers/ssh", "", nil, nil)
		return strings.TrimSpace(string(b))
	}
	if got := hosts(); got != `{"hosts":["lab","box"]}` {
		t.Error(got)
	}
	laptop.srv.Container = true
	if got := hosts(); !strings.Contains(got, `"hosts":[]`) || !strings.Contains(got, "Docker") {
		t.Error(got)
	}
	if code, got := laptop.ask("POST", "/api/servers", far.input("Lab", key)); code != 400 || !strings.Contains(got.Error, "Docker") || far.asked() != "" {
		t.Error(code, got, far.asked())
	}
}

// The fingerprint belongs to the SSH server, so another rig-roll port there
// does not make a new one askable.
func TestAnotherRigRollPortKeepsTheFingerprint(t *testing.T) {
	laptop, _, far, key := sshLab(t)
	far.add(laptop, "Lab", key)
	laptop.waitServer("ok")
	far.newKey("other")
	change := far.input("Lab", key)
	change["ssh"] = map[string]any{"host": "lab", "serverPort": far.port + 1}
	for _, call := range [][2]string{{"PATCH", "/api/servers/lab"}, {"POST", "/api/servers/test"}} {
		change["id"] = "lab"
		if call[0] == "PATCH" {
			delete(change, "id")
		}
		if code, got := laptop.ask(call[0], call[1], change); code != 400 || got.Fingerprint != "" || !strings.Contains(got.Error, "does not connect") {
			t.Error(call[0], code, got)
		}
	}
}
