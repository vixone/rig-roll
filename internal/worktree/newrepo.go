package worktree

import "os"

// NewRepo makes dir a git repository of its own with one empty commit, so
// that a task can branch from it at once. No hook of the owner's runs and
// nothing is signed.
func NewRepo(dir string) error {
	if err := Init(dir); err != nil {
		return err
	}
	args := append(identity(dir), "-c", "core.hooksPath="+os.DevNull, "-c", "commit.gpgSign=false",
		"commit", "--quiet", "--allow-empty", "--no-verify", "-m", "Start the project")
	_, err := git(dir, args...)
	return err
}
