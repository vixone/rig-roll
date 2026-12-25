package main

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"rigroll/internal/serversetup"
	"rigroll/internal/sshlink"
	"rigroll/internal/store"
)

// fakeSSH stands for ssh and a fresh server: it says what the check says and
// keeps every command in the file it returns.
func fakeSSH(t *testing.T) (ran func() string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "ran")
	program := filepath.Join(dir, "ssh")
	os.WriteFile(program, []byte(`#!/bin/sh
[ "$1" = -G ] && exit 0
echo "$*" >>'`+log+`'
case "$*" in
*os-release*) printf 'id=ubuntu\nname=Ubuntu 24.04 LTS\narch=x86_64\nsystemd=yes\nuid=0\nfree=40000\n' ;;
*) cat >/dev/null ;;
esac
`), 0o755)
	old := serverSSH
	serverSSH = sshlink.Client{Program: program}
	t.Cleanup(func() { serverSSH = old })
	return func() string { b, _ := os.ReadFile(log); return string(b) }
}

// answer types line at the next question.
func answer(t *testing.T, line string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.WriteString(line)
	w.Close()
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old; r.Close() })
}

// A source of rig-roll that builds at once.
func smallSource(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module rigroll\n\ngo 1.27\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	t.Setenv("RIGROLL_SOURCE", dir)
}

func TestServerSetupAsksOnceThenInstallsAndSavesTheServerOnce(t *testing.T) {
	removeEnv(t)
	t.Setenv("RIGROLL_URL", "")
	addr, asked := standIn(t, "127.0.0.1:0")
	store.WriteJSON(infoPath(), serverInfo{PID: os.Getpid(), Addr: addr})
	smallSource(t)
	ran := fakeSSH(t)

	answer(t, "n\n")
	if err := serverCmd([]string{"setup", "root@box.example"}); !errors.Is(err, serversetup.ErrNo) {
		t.Fatal(err)
	}
	if strings.Contains(ran(), "apt-get") || len(*asked) != 0 {
		t.Fatal("a no changed something:", ran(), *asked)
	}

	answer(t, "y\n")
	if err := serverCmd([]string{"setup", "root@box.example", "--name", "Box"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"apt-get install", "systemctl enable rig-roll", "-l root", "-- box.example"} {
		if !strings.Contains(ran(), want) {
			t.Errorf("ssh never got %q", want)
		}
	}
	if !slices.Contains(*asked, "POST /api/servers") {
		t.Fatal("not saved:", *asked)
	}

	// Run again once it is saved: the steps, and no second entry.
	store.WriteJSON(filepath.Join(os.Getenv("RIGROLL_HOME"), "servers.json"), map[string]any{"servers": []any{
		map[string]any{"id": "box", "name": "Box", "ssh": sshlink.Dest{Host: "box.example", User: "root", ServerPort: 4600}},
	}})
	*asked = nil
	answer(t, "y\n")
	if err := serverCmd([]string{"setup", "root@box.example"}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(*asked, "POST /api/servers") {
		t.Fatal("saved twice:", *asked)
	}
	if err := serverCmd([]string{"setup", "root@other.example", "--name", "box"}); err == nil || !strings.Contains(err.Error(), "--name") {
		t.Fatal("a name that is taken:", err)
	}
}

func TestServerUpdateAndRemoveNeedASavedSSHServer(t *testing.T) {
	removeEnv(t)
	t.Setenv("RIGROLL_URL", "")
	ran := fakeSSH(t)
	for _, verb := range []string{"update", "remove"} {
		if err := serverCmd([]string{verb, "box"}); err == nil || !strings.Contains(err.Error(), "none is saved") {
			t.Error(verb, err)
		}
	}
	store.WriteJSON(filepath.Join(os.Getenv("RIGROLL_HOME"), "servers.json"), map[string]any{"servers": []any{
		map[string]any{"id": "web", "name": "Web one", "url": "https://web.example"},
	}})
	if err := serverCmd([]string{"update", "box"}); err == nil || !strings.Contains(err.Error(), "Web one") {
		t.Error(err)
	}
	if err := serverCmd([]string{"remove", "web one"}); err == nil || !strings.Contains(err.Error(), "not over SSH") {
		t.Error(err)
	}
	if err := serverCmd([]string{"start"}); err == nil || !strings.Contains(err.Error(), "rig-roll server setup") {
		t.Error(err)
	}
	if ran() != "" {
		t.Error("ssh ran:", ran())
	}
}

func TestServerCommandsAreRefusedInAMembersShell(t *testing.T) {
	removeEnv(t)
	addr, asked := standIn(t, "127.0.0.1:0")
	store.WriteJSON(infoPath(), serverInfo{PID: os.Getpid(), Addr: addr})
	t.Setenv("RIGROLL_URL", "http://"+addr)
	ran := fakeSSH(t)
	for _, args := range [][]string{{"setup", "root@box.example"}, {"update", "box"}, {"remove", "box"}} {
		err := serverCmd(args)
		if err == nil || !strings.Contains(err.Error(), "rig-roll server "+args[0]+" changed nothing") {
			t.Error(args, err)
		}
	}
	if ran() != "" || len(*asked) != 0 {
		t.Error(ran(), *asked)
	}
}

// A real Ctrl-C while the command waits for its answer.
func TestCtrlCAtAQuestionEndsTheCommandAndIsNoAnswer(t *testing.T) {
	removeEnv(t)
	t.Setenv("RIGROLL_URL", "")
	smallSource(t)
	ran := fakeSSH(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old; w.Close() })

	// What the command says is read, to send Ctrl-C only once it asks.
	out, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut := os.Stdout
	os.Stdout = outW
	t.Cleanup(func() { os.Stdout = oldOut; outW.Close() })

	done := make(chan error, 1)
	go func() { done <- serverCmd([]string{"setup", "root@box.example"}) }()
	out.SetReadDeadline(time.Now().Add(30 * time.Second))
	br := bufio.NewReader(out)
	if said, err := br.ReadString('?'); err != nil || !strings.HasSuffix(said, "Install?") {
		t.Fatal("no question:", said, err)
	}
	out.SetReadDeadline(time.Time{})
	go io.Copy(io.Discard, br)
	syscall.Kill(os.Getpid(), syscall.SIGINT)
	select {
	case err = <-done:
	case <-time.After(10 * time.Second):
		w.Close()
		t.Fatal("Ctrl-C did not end the command: it waits for Enter")
	}
	if !errors.Is(err, serversetup.ErrNo) || strings.Contains(ran(), "apt-get") {
		t.Fatal(err, ran())
	}
}

// A real Ctrl-C while ssh still looks at the server, before any question.
func TestCtrlCWhileTheServerIsLookedAtSaysNothingChanged(t *testing.T) {
	removeEnv(t)
	t.Setenv("RIGROLL_URL", "")
	smallSource(t)
	fakeSSH(t)
	started := filepath.Join(t.TempDir(), "started")
	os.WriteFile(serverSSH.Program, []byte("#!/bin/sh\n[ \"$1\" = -G ] && exit 0\n: >'"+started+"'\nexec sleep 30\n"), 0o755)

	done := make(chan error, 1)
	go func() { done <- serverCmd([]string{"setup", "root@box.example"}) }()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ssh never ran")
		}
	}
	syscall.Kill(os.Getpid(), syscall.SIGINT)
	select {
	case err := <-done:
		if !errors.Is(err, serversetup.ErrNo) {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Ctrl-C did not end the command")
	}
}

func TestAKeyPathWithASpaceStaysOneWordInTheSignInCommand(t *testing.T) {
	for path, want := range map[string]string{
		"~/.ssh/id_ed25519":  "~/.ssh/id_ed25519",
		"/Users/a b/key":     "'/Users/a b/key'",
		"~/My Keys/it's one": `~/'My Keys/it'\''s one'`,
	} {
		if got := shellWord(path); got != want {
			t.Errorf("%q: %s", path, got)
		}
	}
}
