package worktree

import (
	"regexp"
	"slices"
	"sync"
	"time"
)

// Git reads the records of a repository's worktrees (.git/worktrees) in many
// commands: worktree add, list and remove, branch -d, checkout, fetch. One
// that is being added has for a moment a commondir file with nothing in it,
// and a git that reads it then gives up. So rig-roll's own worktree commands
// take turns, one repository at a time, and a command that still meets such
// a record (a member added a worktree, or the command takes no turn) is run
// again.

var (
	// The path, not the words around it: git translates those.
	halfWritten = regexp.MustCompile(`worktrees/[^/\n]+/commondir`)
	// A record that is still broken after this long stays broken.
	patience = 2 * time.Second
	// repoLocks holds the lock of each repository, by its common git folder.
	repoLocks sync.Map
)

// again runs try until what it says went wrong is no longer a half-written
// record, for at most patience.
func again(try func() (said string)) {
	end := time.Now().Add(patience)
	for pause := 10 * time.Millisecond; halfWritten.MatchString(try()) && time.Now().Before(end); pause = min(2*pause, 200*time.Millisecond) {
		time.Sleep(pause)
	}
}

// gitRawEnv is gitRaw with more environment variables.
func gitRawEnv(dir string, env []string, args ...string) (stdout, stderr string, err error) {
	var turn *sync.Mutex
	if args[0] == "worktree" {
		key, _, _ := gitOnce(dir, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
		lock, _ := repoLocks.LoadOrStore(key, &sync.Mutex{})
		turn = lock.(*sync.Mutex)
	}
	try := func() string {
		if turn != nil {
			turn.Lock()
			defer turn.Unlock()
		}
		if stdout, stderr, err = gitOnce(dir, env, args...); err != nil {
			return stderr
		}
		return ""
	}
	// `add -b` can make the branch and then fail: AddTask decides again.
	if turn != nil && slices.Contains(args, "-b") {
		try()
	} else {
		again(try)
	}
	return stdout, stderr, err
}
