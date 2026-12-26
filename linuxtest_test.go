package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeDocker stands in for Docker: run n prints the file run-n of its
// folder and fails, or passes when there is none.
const fakeDocker = `#!/bin/sh
case $1 in
run)
	cat >/dev/null
	n=$(($(cat "$FAKE/n" 2>/dev/null || echo 0) + 1))
	echo $n >"$FAKE/n"
	echo "$@" >>"$FAKE/args"
	if [ -f "$FAKE/run-$n" ]; then cat "$FAKE/run-$n"; exit 1; fi
	printf 'ok  \trigroll\t0.1s\n' ;;
esac
`

// linuxTest runs a copy of scripts/linux-test.sh, in a folder with little to
// copy, against the fake Docker in fake.
func linuxTest(t *testing.T, fake, path string, args ...string) (string, error) {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"scripts/linux-test.sh", "go.mod"} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755)
		if err := os.WriteFile(filepath.Join(root, name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("/bin/sh", append([]string{filepath.Join(root, "scripts/linux-test.sh")}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+path, "FAKE="+fake, "RIGROLL_LINUX_TEST_DIR="+filepath.Join(fake, "out"))
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func dockerStandIn(t *testing.T) (fake, path string) {
	t.Helper()
	fake = t.TempDir()
	if err := os.WriteFile(filepath.Join(fake, "docker"), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	return fake, fake + string(os.PathListSeparator) + os.Getenv("PATH")
}

func TestTheLinuxSeriesPasses(t *testing.T) {
	fake, path := dockerStandIn(t)
	out, err := linuxTest(t, fake, path, "--ci", "2")
	if err != nil || !strings.Contains(out, "2 of 2 runs passed") {
		t.Fatalf("%v\n%s", err, out)
	}
	args, err := os.ReadFile(filepath.Join(fake, "args"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--cpuset-cpus=0,1", "--name rigroll-linux-test-ci", "RIGROLL_TEST_CAP=25", "linux-test ./..."} {
		if !strings.Contains(string(args), want) {
			t.Errorf("docker run has no %q", want)
		}
	}
}

func TestTheLinuxSeriesNamesWhatFailedAndHowOften(t *testing.T) {
	fake, path := dockerStandIn(t)
	flaky := "--- FAIL: TestFlaky (0.01s)\n    --- FAIL: TestFlaky/sub (0.00s)\nFAIL\nFAIL\trigroll/internal/a\t1.0s\n"
	// A test that passes may print another run's lines: they are not its package's failures.
	quoted := "--- FAIL: TestQuoted (0.00s)\nok  \trigroll/internal/q\t1.0s\n"
	os.WriteFile(filepath.Join(fake, "run-1"), []byte(quoted+flaky+"panic: test timed out\nFAIL\trigroll/internal/b\t2.0s\n"), 0o644)
	os.WriteFile(filepath.Join(fake, "run-3"), []byte("--- FAIL: TestFlaky (0.01s)\nFAIL\nFAIL\trigroll/internal/a\t1.0s\n"), 0o644)
	out, err := linuxTest(t, fake, path, "--ci", "3", "./internal/a")
	if err == nil {
		t.Fatalf("a series with failures passed:\n%s", out)
	}
	for _, want := range []string{
		"2 of 3 runs failed",
		"2 of 3  rigroll/internal/a TestFlaky\n",
		"1 of 3  rigroll/internal/a TestFlaky/sub\n",
		"1 of 3  rigroll/internal/b (no test named",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "TestQuoted") {
		t.Errorf("a passing package's output counted:\n%s", out)
	}
}

// A run that fails before any package's line (vet, Docker) still counts.
func TestTheLinuxSeriesCountsARunWithNoResult(t *testing.T) {
	fake, path := dockerStandIn(t)
	os.WriteFile(filepath.Join(fake, "run-1"), []byte("# rigroll\nvet: something\n"), 0o644)
	out, err := linuxTest(t, fake, path, "--ci", "1")
	if err == nil || !strings.Contains(out, "1 of 1  (no package failed") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestOnlyOneLinuxSeriesRunsAtATime(t *testing.T) {
	fake, path := dockerStandIn(t)
	lock := filepath.Join(fake, "out", "lock")
	os.MkdirAll(lock, 0o755)
	os.WriteFile(filepath.Join(lock, "pid"), []byte(strconv.Itoa(os.Getpid())), 0o644)
	out, err := linuxTest(t, fake, path, "--ci", "1")
	if err == nil || !strings.Contains(out, "another series is running") {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatal("the second start removed the first one's lock")
	}
}

func TestTheLinuxTestsSayThatDockerIsMissing(t *testing.T) {
	out, err := linuxTest(t, t.TempDir(), t.TempDir(), "--ci")
	if err == nil || !strings.Contains(out, "Docker is not installed") {
		t.Fatalf("%v\n%s", err, out)
	}
}
