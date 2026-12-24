package worktree

import (
	"strings"
	"sync"
)

// What git says about two commits named by their ids holds for ever: a
// commit never changes. The engine asks the same thing about the same two
// commits many times while a task waits (how far is the branch ahead, is
// this commit in it), so the answer is kept and git is started once.

var held struct {
	sync.Mutex
	answers map[string]any
}

// heldMost is how many answers are kept. Past it all are dropped, which
// costs one start of git for each that is asked again.
const heldMost = 4096

// CommitOf reads the commit name stands for when that takes no git: a full
// commit id, or HEAD or a branch of a plain checkout. Otherwise ok is false,
// and Head asks git.
func CommitOf(repo, name string) (id string, ok bool) { return commitOf(repo, name) }

func commitOf(repo, name string) (string, bool) {
	if !quick {
		return "", false
	}
	if fullID.MatchString(name) {
		return name, true
	}
	if p, ok := placeOf(repo); ok {
		if full, id, found, ok := p.find(name); ok && found && (full == "HEAD" || strings.HasPrefix(full, headsPrefix)) {
			return id, true
		}
	}
	return "", false
}

// sameCommit says that a and b are one commit, by their ids. What is asked
// about a commit and itself needs no git.
func sameCommit(a, b string) bool { return a == b && fullID.MatchString(a) }

// ofCommits gives what ask says about a and b. When both can be read as
// commits without git, ask gets their ids in place of their names, so its
// answer is about those very commits, and the answer is kept under what.
// A failure is not kept.
func ofCommits[T any](what, repo, a, b string, ask func(a, b string) (T, error)) (T, error) {
	ida, ok1 := commitOf(repo, a)
	idb, ok2 := commitOf(repo, b)
	if !ok1 || !ok2 {
		return ask(a, b)
	}
	key := what + " " + ida + " " + idb
	held.Lock()
	v, ok := held.answers[key]
	held.Unlock()
	if ok {
		return v.(T), nil
	}
	got, err := ask(ida, idb)
	if err == nil {
		held.Lock()
		if held.answers == nil || len(held.answers) >= heldMost {
			held.answers = map[string]any{}
		}
		held.answers[key] = got
		held.Unlock()
	}
	return got, err
}
