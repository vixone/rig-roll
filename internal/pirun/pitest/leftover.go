package pitest

import (
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A test run leaves nothing behind, however it ends, also killed in the
// middle. The run holds a file open, its mark, and every process it starts
// inherits it, in whatever group. A second copy of the test program, the
// watcher, waits for the run to end, kills whatever still holds the mark
// and removes the run's folder. The mark is also locked for as long as
// anything holds it, so the next run knows which folders nothing uses.

// watchArg, first on a test program's command line, makes it the watcher of
// the run whose folder is the second.
const watchArg = "-rigroll-watch"

const (
	runPrefix = "rigroll-test-"
	markName  = "alive"
	markFd    = 200 // above what a shell or a program takes for itself
)

// startRun makes the run's folder, with its mark and its watcher. end ends
// what the run started and removes the folder.
func startRun(exe string) (dir string, end func(), err error) {
	sweep(os.TempDir())
	if dir, err = os.MkdirTemp("", runPrefix); err != nil {
		return "", nil, err
	}
	// Started before the mark is opened, so that it holds none of it. Its
	// stdin ends when the run does; in a group of its own it outlives a
	// kill of the run's group.
	watcher := exec.Command(exe, watchArg, dir)
	watcher.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	running, err := watcher.StdinPipe()
	if err != nil {
		return "", nil, err
	}
	if err := watcher.Start(); err != nil {
		return "", nil, err
	}
	mark, err := openMark(dir)
	if err != nil {
		return "", nil, err
	}
	// go test killed alone leaves the test program running on: the run is
	// over then too. A program run by hand may lose its parent and go on.
	if f := flag.Lookup("test.paniconexit0"); f != nil && f.Value.String() == "true" {
		go func(parent int) {
			for os.Getppid() == parent {
				time.Sleep(time.Second)
			}
			os.Exit(1)
		}(os.Getppid())
	}
	return dir, func() {
		syscall.Close(mark)
		running.Close()
		watcher.Wait()
		os.RemoveAll(dir)
	}, nil
}

// openMark opens and locks the run's mark, and returns a descriptor of it
// that the programs the run starts inherit.
func openMark(dir string) (int, error) {
	// Locked before it takes its name, so no sweep finds it free.
	path := filepath.Join(dir, markName)
	f, err := os.OpenFile(path+".new", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return 0, err
	}
	if err := os.Rename(path+".new", path); err != nil {
		return 0, err
	}
	// F_DUPFD, unlike os.Open, leaves close-on-exec off.
	fd, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_DUPFD, markFd)
	if errno != 0 {
		return 0, errno
	}
	return int(fd), nil
}

// watch is the watcher's whole work.
func watch(dir string) {
	io.Copy(io.Discard, os.Stdin)
	path, _ := filepath.EvalSymlinks(filepath.Join(dir, markName))
	if mark, err := os.Open(path); err == nil {
		// The look for holders takes a while, so it is made only when
		// something is left, and again for what started meanwhile.
		for end := time.Now().Add(30 * time.Second); !free(mark) && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			for _, pid := range holders(path) {
				syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	}
	os.RemoveAll(dir)
}

// free reports whether nothing holds the mark that the file is open on, and
// takes its lock if so.
func free(mark *os.File) bool {
	return syscall.Flock(int(mark.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
}

// holders are the processes that inherited the file: they have it open on
// markFd or higher (a run inside a run gets the next one up). One that only
// opened it, as another run's sweep does, has a low descriptor and is not
// listed: the watcher must never kill it.
func holders(path string) (pids []int) {
	var found []string
	if runtime.GOOS == "linux" {
		links, _ := filepath.Glob("/proc/[0-9]*/fd/*")
		for _, l := range links {
			if fd, _ := strconv.Atoi(filepath.Base(l)); fd < markFd {
				continue
			}
			if to, _ := os.Readlink(l); to == path {
				found = append(found, strings.Split(l, "/")[2])
			}
		}
	} else {
		// -a: both, this file and one of these descriptors.
		out, _ := exec.Command("/usr/sbin/lsof", "-a", "-d", strconv.Itoa(markFd)+"-1000000", "-t", path).Output()
		found = strings.Fields(string(out))
	}
	for _, s := range found {
		if pid, err := strconv.Atoi(s); err == nil && pid != os.Getpid() {
			pids = append(pids, pid)
		}
	}
	return pids
}

// sweep removes the folders in tmp of runs that are gone.
func sweep(tmp string) {
	dirs, _ := filepath.Glob(filepath.Join(tmp, runPrefix+"*"))
	for _, dir := range dirs {
		if _, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(dir), runPrefix)); err != nil {
			continue // the test places (slots.go)
		}
		mark, err := os.Open(filepath.Join(dir, markName))
		if err != nil {
			// From before runs had a mark, or one that is just starting:
			// only an empty folder, and only an old one.
			if st, err := os.Stat(dir); err == nil && time.Since(st.ModTime()) > time.Hour {
				os.Remove(dir)
			}
			continue
		}
		if free(mark) {
			os.RemoveAll(dir)
		}
		mark.Close()
	}
}
