package pitest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// leftEnv names the folder where the run under test says what it started;
// leftHow says how that run is to end.
const (
	leftEnv = "RIGROLL_TEST_LEFT"
	leftHow = "RIGROLL_TEST_LEFT_HOW"
)

// The two tests of the run under test. They do nothing in a run of the
// package's own tests. The second goes on until it is killed, if the run
// is to be killed.
func TestLeftLoopOne(t *testing.T) { leaveALoop(t) }

func TestLeftLoopTwo(t *testing.T) {
	leaveALoop(t)
	if how := os.Getenv(leftHow); how != "" && how != "ends" {
		time.Sleep(20 * time.Second) // killed long before
	}
}

// leaveALoop starts a loop that nothing stops, in a group of its own as
// rig-roll starts a check, and writes down it and the test program.
func leaveALoop(t *testing.T) {
	out := os.Getenv(leftEnv)
	if out == "" {
		return
	}
	cmd := exec.Command("sh", "-c", "while :; do sleep 0.05; done")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	said := filepath.Join(out, t.Name())
	os.WriteFile(said+".new", fmt.Appendf(nil, "%d %d", cmd.Process.Pid, os.Getpid()), 0o600)
	os.Rename(said+".new", said)
}

// ownRun is a run of this test program as go test starts it, with its own
// temp folder (and so its own test places).
func ownRun(tmp string, args []string, env ...string) *exec.Cmd {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append(os.Environ(), append([]string{"TMPDIR=" + tmp, shardEnv + "=",
		procsEnv + "=2", slotsEnv + "=2"}, env...)...)
	cmd.WaitDelay = time.Second
	return cmd
}

// No process a run started is left when the run is over: not one in a
// group of its own, and not after a kill in the middle.
func TestARunLeavesNoProcessBehind(t *testing.T) {
	loops := "-test.run=^TestLeftLoop(One|Two)$"
	exe := os.Args[0]
	for how, args := range map[string][]string{
		"ends":   {exe, loops},
		"killed": {exe, loops},
		// The shell stands for go test, which alone is killed.
		"its go test is killed": {"sh", "-c", `"$0" -test.paniconexit0 "$1"; true`, exe, loops},
	} {
		t.Run(how, func(t *testing.T) {
			tmp, out := t.TempDir(), t.TempDir()
			run := ownRun(tmp, args, leftEnv+"="+out, leftHow+"="+how)
			if err := run.Start(); err != nil {
				t.Fatal(err)
			}
			defer run.Process.Kill()
			var pids []int
			for _, name := range []string{"TestLeftLoopOne", "TestLeftLoopTwo"} {
				var loop, program int
				until(t, "a loop to start", func() bool {
					b, _ := os.ReadFile(filepath.Join(out, name))
					n, _ := fmt.Sscan(string(b), &loop, &program)
					return n == 2
				})
				defer syscall.Kill(loop, syscall.SIGKILL)
				pids = append(pids, loop, program)
			}
			if how != "ends" {
				run.Process.Kill()
			}
			run.Wait()
			until(t, "every process of the run to end", func() bool {
				for _, p := range pids {
					if running(p) {
						return false
					}
				}
				return true
			})
			until(t, "the run's folder to go", func() bool { return strings.Join(runFolders(tmp), " ") == "rigroll-test-slots" })
		})
	}
}

// A run removes the folders of runs that are gone, and none of a run that
// still works.
func TestTheNextRunRemovesFoldersOfRunsThatAreGone(t *testing.T) {
	tmp := t.TempDir()
	long := time.Now().Add(-2 * time.Hour)
	folder := func(name string, mark bool, age time.Time) string {
		dir := filepath.Join(tmp, "rigroll-test-"+name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if mark {
			os.WriteFile(filepath.Join(dir, markName), nil, 0o600)
		}
		os.Chtimes(dir, age, age)
		return dir
	}
	folder("1", true, time.Now())      // its run is gone
	working := folder("2", true, long) // its run still works
	folder("3", false, long)           // empty, from before runs left a mark
	folder("4", false, time.Now())     // may be one that is just starting
	folder("slots", false, long)       // the test places
	held, err := os.Open(filepath.Join(working, markName))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if out, err := ownRun(tmp, []string{os.Args[0], "-test.run=^$"}).CombinedOutput(); err != nil {
		t.Fatalf("the run: %v\n%s", err, out)
	}
	left := strings.Join(runFolders(tmp), " ")
	if want := "rigroll-test-2 rigroll-test-4 rigroll-test-slots"; left != want {
		t.Fatalf("left %q, want %q", left, want)
	}
}

// Only a process that inherited the mark is a holder, on the descriptor of
// this run or a higher one. One that only opened the file, as another run's
// sweep does, is never killed.
func TestOnlyWhoInheritedTheMarkIsItsHolder(t *testing.T) {
	dir := t.TempDir()
	start := func(files ...*os.File) int {
		cmd := exec.Command("sleep", "20")
		cmd.ExtraFiles = files
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
		return cmd.Process.Pid
	}
	mark, err := openMark(dir)
	if err != nil {
		t.Fatal(err)
	}
	heir := start()
	syscall.Close(mark)
	path, err := filepath.EvalSymlinks(filepath.Join(dir, markName))
	if err != nil {
		t.Fatal(err)
	}
	opened, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	looker := start(opened) // holds it on descriptor 3
	if got := holders(path); !slices.Equal(got, []int{heir}) {
		t.Fatalf("holders %v, want only %d, which inherited the mark; %d only opened it", got, heir, looker)
	}
}

// running reports whether the process still runs. On Linux one that has
// ended stays listed, as a zombie, until something reaps it.
func running(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return err != nil || !strings.Contains(string(stat), ") Z ")
}

// runFolders are the folders of runs in tmp, and the one of the test places.
func runFolders(tmp string) (names []string) {
	dirs, _ := filepath.Glob(filepath.Join(tmp, "rigroll-test-*"))
	for _, d := range dirs {
		names = append(names, filepath.Base(d))
	}
	return names
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still waiting for " + what)
		}
	}
}
