//go:build scaletest

// The script's own test, with one and two members on the real Pi. Not part of
// go test ./...:
//
//	RIGROLL_TEST_CAP=0 go test -tags scaletest ./scripts/scaletest
package main

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"rigroll/internal/pirun/pitest"
)

// syncBuffer is output written by one goroutine and read by another.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// hogEnv makes this test program a command that takes that many bytes.
const hogEnv = "SCALETEST_HOG"

func TestMain(m *testing.M) { pitest.Main(m) }

func init() {
	if n, _ := strconv.Atoi(os.Getenv(hogEnv)); n > 0 {
		hog(n)
		os.Exit(0)
	}
}

// hog takes memory that cannot be compressed, a piece at a time, and keeps it.
func hog(n int) {
	random := rand.NewChaCha8([32]byte{})
	var held [][]byte
	for got := 0; got < n; got += 64 << 20 {
		b := make([]byte, 64<<20)
		random.Read(b)
		held = append(held, b)
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(time.Minute)
	runtime.KeepAlive(held)
}

// runScript runs the script in its own temp folder and reports what it left.
func runScript(t *testing.T, args ...string) (string, error) {
	t.Helper()
	tmp := needPi(t)
	var out syncBuffer
	gone := follow(t, os.Getpid())
	err := run(context.Background(), append([]string{"-stream", "2s", "-limit", "90s"}, args...), &out)
	nothingLeft(t, tmp)
	gone()
	return out.String(), err
}

func needPi(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("pi"); err != nil {
		t.Skip("no pi on PATH")
	}
	// The script marks its processes with the folder's real path.
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	return tmp
}

// follow notes every process under root while it runs; what it returns fails
// for one that is still there. Pi writes over its environment with its title,
// so the mark alone would not show a Pi left behind.
func follow(t *testing.T, root int) func() {
	seen := map[int]string{}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			ps, _ := processes()
			for pid, p := range ps {
				for q, i := p, 0; q.ppid > 1 && i < 64; q, i = ps[q.ppid], i+1 {
					if q.ppid == root {
						seen[pid] = p.start
						break
					}
				}
			}
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	}()
	return func() {
		t.Helper()
		close(stop)
		<-done
		time.Sleep(time.Second) // a killed process takes a moment to go
		ps, _ := processes()
		for pid, start := range seen {
			if p, ok := ps[pid]; ok && p.start == start && !p.zombie {
				t.Errorf("process %d is left", pid)
			}
		}
		if len(seen) < 2 {
			t.Errorf("only %d processes seen, so this check saw too little", len(seen))
		}
	}
}

// nothingLeft fails when the script's folder or a process of it remains.
func nothingLeft(t *testing.T, tmp string) {
	t.Helper()
	if left, _ := os.ReadDir(tmp); len(left) > 0 {
		t.Errorf("left in the temp folder: %v", left)
	}
	if pids := marked(tmp); len(pids) > 0 {
		out, _ := exec.Command("ps", "-o", "pid=,command=", "-p", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(pids)), ","), "[]")).Output()
		t.Errorf("processes left: %v\n%s", pids, out)
	}
}

func want(t *testing.T, out string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(out, p) {
			t.Errorf("no %q in:\n%s", p, out)
		}
	}
}

func TestTwoMembersWorkAtOnceAndNothingIsLeft(t *testing.T) {
	project := t.TempDir()
	os.WriteFile(filepath.Join(project, "mark.txt"), []byte("x"), 0o644)
	out, err := runScript(t, "-dir", project, "-run", "test -f mark.txt && sleep 1", "2")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(out)
	want(t, out, "1/1", "2/2", "members alone: 2 (measured", "worked out from memory, not measured",
		"each also running the command: 2 (measured", "Limits used:", "Left behind: nothing")
}

func TestACommandThatFailsDoesNotFit(t *testing.T) {
	out, err := runScript(t, "-run", "echo broken >&2; exit 3", "1")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want(t, out, "each also running the command: none", "it failed", "exit 3", "broken", "members alone: 1 (measured")
}

func TestItStopsBeforeMemoryRunsOut(t *testing.T) {
	mem, err := readMemory()
	if err != nil {
		t.Fatal(err)
	}
	const room = 3 << 29 // 1.5 GB above the margin: the command takes 3 GB
	if mem.available < 4<<30 {
		t.Skip("too little memory free to try")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out, err := runScript(t, "-keep-free", fmt.Sprint(mem.available-room),
		"-run", fmt.Sprintf("%s=%d '%s'", hogEnv, 3<<30, exe), "2")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(out)
	want(t, out, "memory ran out first", "Stopped:", "Left behind: nothing")
}

func TestInterruptLeavesNothing(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "scaletest")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	tmp := needPi(t)
	var out syncBuffer
	cmd := exec.Command(bin, "-stream", "60s", "2")
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// TERM, so that a failing test still has the script clean up.
	defer func() {
		cmd.Process.Signal(syscall.SIGTERM)
		cmd.Wait()
	}()
	// The second number's members are all in their turn.
	for end := time.Now().Add(3 * time.Minute); !strings.Contains(out.String(), "all 1 at once"); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no turn started:\n%s", out.String())
		}
	}
	gone := follow(t, cmd.Process.Pid)
	time.Sleep(time.Second)
	if len(marked(tmp)) == 0 {
		t.Fatal("the marked processes are not found, so nothingLeft would see nothing")
	}
	cmd.Process.Signal(syscall.SIGINT)
	err := cmd.Wait()
	if err == nil {
		t.Errorf("an interrupted run ended as a good one:\n%s", out.String())
	}
	want(t, out.String(), "Interrupted", "Left behind: nothing")
	nothingLeft(t, tmp)
	gone()
}

func TestLinuxFiguresAreRead(t *testing.T) {
	p, ok := parseStat("42 (a b) c) S 7 42 42 0 -1 4194560 100 0 0 0 250 50 30 20 20 0 1 0 9999 1000 300 18446744073709551615")
	if !ok || p.pid != 42 || p.ppid != 7 || p.pgid != 42 || p.cpu != 3 || p.kids != 0.5 || p.start != "9999" || p.rss != 300*uint64(os.Getpagesize()) {
		t.Errorf("stat: %+v %v", p, ok)
	}

	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	host := fstest.MapFS{
		"proc/meminfo":     file("MemTotal: 16777216 kB\nMemFree: 1 kB\nMemAvailable: 8388608 kB\n"),
		"proc/self/cgroup": file("0::/\n"),
	}
	m, cpus := linuxLimits(host, 8)
	if m.total != 16<<30 || m.available != 8<<30 || m.cgroup || cpus != 8 {
		t.Errorf("host: %+v %v", m, cpus)
	}

	v2 := fstest.MapFS{
		"proc/meminfo":                 host["proc/meminfo"],
		"proc/self/cgroup":             host["proc/self/cgroup"],
		"sys/fs/cgroup/memory.max":     file("4294967296\n"),
		"sys/fs/cgroup/memory.current": file("2147483648\n"),
		"sys/fs/cgroup/memory.stat":    file("anon 5\ninactive_file 1073741824\n"),
		"sys/fs/cgroup/cpu.max":        file("250000 100000\n"),
	}
	m, cpus = linuxLimits(v2, 8)
	if m.total != 4<<30 || m.available != 3<<30 || !m.cgroup || cpus != 2.5 {
		t.Errorf("cgroup v2: %+v %v", m, cpus)
	}

	v1 := fstest.MapFS{
		"proc/meminfo":     host["proc/meminfo"],
		"proc/self/cgroup": file("5:memory:/docker/abc\n4:cpu,cpuacct:/docker/abc\n"),
		"sys/fs/cgroup/memory/memory.limit_in_bytes": file("2147483648\n"),
		"sys/fs/cgroup/memory/memory.usage_in_bytes": file("1073741824\n"),
		"sys/fs/cgroup/memory/memory.stat":           file("total_inactive_file 0\n"),
		"sys/fs/cgroup/cpu/cpu.cfs_quota_us":         file("100000\n"),
		"sys/fs/cgroup/cpu/cpu.cfs_period_us":        file("100000\n"),
	}
	m, cpus = linuxLimits(v1, 8)
	if m.total != 2<<30 || m.available != 1<<30 || !m.cgroup || cpus != 1 {
		t.Errorf("cgroup v1: %+v %v", m, cpus)
	}
}

func TestMacFiguresAreRead(t *testing.T) {
	ps := parsePS("  12     1    12 S    2048   1:02.50 Thu Jan  1 10:00:00 2026\n")
	p := ps[12]
	if p.ppid != 1 || p.pgid != 12 || p.rss != 2<<20 || p.cpu != 62.5 || p.start != "Thu Jan 1 10:00:00 2026" {
		t.Errorf("ps: %+v", ps)
	}
	got := parseVMStat("Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free: 10.\nPages active: 99.\nPages inactive: 20.\nPages speculative: 2.\n")
	if got != 32*16384 {
		t.Errorf("vm_stat: %d", got)
	}
}

func TestSizes(t *testing.T) {
	for s, want := range map[string]uint64{"2G": 2 << 30, "500M": 500 << 20, "1.5g": 3 << 29, "1024": 1024, "2GB": 2 << 30} {
		if got, err := parseSize(s); err != nil || got != want {
			t.Errorf("%s: %d %v", s, got, err)
		}
	}
	if _, err := parseSize("lots"); err == nil {
		t.Error("lots was taken")
	}
	var b bytes.Buffer
	if err := run(context.Background(), []string{"five"}, &b); err == nil {
		t.Error("a word was taken as a number of members")
	}
}
