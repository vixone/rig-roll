package pitest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A check's second run names a file: the tests over the limit are written
// there and do not fail the run, so rig-roll can tell that the time was all
// that was wrong.

// overChildEnv makes the test below slow in a run that a test here starts.
const overChildEnv = "RIGROLL_TEST_OVER_CHILD"

func TestAnOverChild(t *testing.T) {
	if os.Getenv(overChildEnv) == "" {
		return
	}
	time.Sleep(200 * time.Millisecond)
	// Not os.Getenv: go test logs what that reads, and the test below looks
	// for the name in the log.
	if v, _ := syscall.Getenv(overEnv); v != "" {
		t.Errorf("the tests see %s=%s", overEnv, v)
	}
}

func TestAnOverChildToo(t *testing.T) {}

func TestATestOverTheLimitIsWrittenForTheCheck(t *testing.T) {
	ownPlaces(t, 2)
	dir := t.TempDir()
	file, log := filepath.Join(dir, "over"), filepath.Join(dir, "testlog")
	run := func(over, limit string) (out, written, read string, err error) {
		os.WriteFile(file, nil, 0o600)
		cmd := exec.Command(os.Args[0], "-test.run=^TestAnOverChild", "-test.testlogfile="+log)
		cmd.Env = append(os.Environ(), overChildEnv+"=1", overEnv+"="+over, capEnv+"="+limit,
			shardEnv+"=", procsEnv+"=2", summaryEnv+"=", "GOCOVERDIR=")
		b, err := cmd.CombinedOutput()
		w, _ := os.ReadFile(file)
		l, _ := os.ReadFile(log)
		return string(b), string(w), string(l), err
	}

	out, written, read, err := run(file, "0.1")
	if err != nil || !strings.Contains(out, "TestAnOverChild took ") {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.HasPrefix(written, "- TestAnOverChild took ") || strings.Count(written, "\n") != 1 {
		t.Fatalf("written: %q", written)
	}
	// Named in go test's log, so that it does not keep the package as passed.
	if !strings.Contains(read, "getenv "+overEnv+"\n") {
		t.Fatalf("the log of what was read:\n%s", read)
	}

	// With nothing over the limit the result is one go test may keep.
	out, written, read, err = run(file, "100")
	if err != nil || written != "" || strings.Contains(read, "getenv "+overEnv+"\n") {
		t.Fatalf("%v %q\n%s\n%s", err, written, read, out)
	}

	// A file that cannot be written leaves the limit as it was.
	if out, _, _, err = run(filepath.Join(dir, "gone", "over"), "0.1"); err == nil {
		t.Fatalf("the run passed:\n%s", out)
	}
}
