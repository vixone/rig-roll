package worktree

// What a team's save carries of git, and how a restore puts it back: the
// refs, one pack of their objects, and each worktree's branch, index and
// files, committed or not. Nothing here writes a ref while saving.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Snap is one worktree as it stands.
type Snap struct {
	Head   string `json:"head"`
	Branch string `json:"branch,omitempty"` // "" when the HEAD is detached
	// Tree holds the files as they are, committed or not; ignored files are
	// left out. Index is `git ls-files -s -z`: what is staged, conflicts too.
	Tree      string `json:"tree"`
	Index     []byte `json:"index"`
	MergeHead string `json:"mergeHead,omitempty"`
	MergeMsg  string `json:"mergeMsg,omitempty"`
	// Skipped are the folders left out of Tree: git repositories of their own.
	Skipped []string `json:"-"`
}

// Objects are the ids a pack must hold for the snapshot.
func (s Snap) Objects() []string {
	ids := []string{s.Head, s.Tree}
	ids = append(ids, strings.Fields(s.MergeHead)...)
	for _, e := range strings.Split(string(s.Index), "\x00") {
		// "<mode> <id> <stage>\t<path>"; a submodule's commit is not ours.
		if f := strings.Fields(e); len(f) > 2 && f[0] != "160000" {
			ids = append(ids, f[1])
		}
	}
	return ids
}

// gitIn runs git in dir with more environment and an input.
func gitIn(dir string, env []string, stdin io.Reader, stdout io.Writer, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(gitEnv(), env...)
	var said bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, &said
	if err := cmd.Run(); err != nil {
		return &gitError{what: "git " + args[0] + " failed", output: said.String(), err: err}
	}
	return nil
}

// Top reports whether dir is the top folder of a work tree.
func Top(dir string) bool {
	out, err := git(dir, "rev-parse", "--show-toplevel")
	return err == nil && samePath(trim(out), dir)
}

// gitPath is a file of dir's own git folder.
func gitPath(dir, name string) (string, error) {
	out, err := git(dir, "rev-parse", "--git-path", name)
	if err != nil {
		return "", err
	}
	p := filepath.FromSlash(trim(out))
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return p, nil
}

func readGit(dir, name string) string {
	p, err := gitPath(dir, name)
	if err != nil {
		return ""
	}
	b, _ := os.ReadFile(p)
	return string(b)
}

// Refs are the branches, tags and remote branches of a repository, by full
// name.
func Refs(project string) (map[string]string, error) {
	out, err := git(project, "for-each-ref", "--format=%(objectname) %(refname) %(symref)", "refs/heads", "refs/tags", "refs/remotes")
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) == 2 { // 3: a symbolic ref, as origin/HEAD
			refs[f[1]] = f[0]
		}
	}
	return refs, nil
}

// HeadOf is the branch ("" when detached) and commit a worktree is on.
func HeadOf(dir string) (branch, head string, err error) {
	if head, err = Head(dir, "HEAD"); err != nil {
		return "", "", err
	}
	return onBranch(dir), head, nil
}

// Snapshot reads the worktree at dir without writing its index or a ref. A
// commit or a merge made while it reads has it read again.
func Snapshot(dir string) (s Snap, err error) {
	for try := 0; try < 3; try++ {
		if s, err = snapshot(dir); err != nil {
			continue
		}
		if _, head, herr := HeadOf(dir); herr == nil && head == s.Head && readGit(dir, "MERGE_HEAD") == s.MergeHead {
			break
		}
	}
	return s, err
}

func snapshot(dir string) (s Snap, err error) {
	// The HEAD first: a commit made after it shows as staged work, never as
	// work taken back.
	if s.Branch, s.Head, err = HeadOf(dir); err != nil {
		return s, err
	}
	s.MergeHead, s.MergeMsg = readGit(dir, "MERGE_HEAD"), readGit(dir, "MERGE_MSG")
	index, err := gitPath(dir, "index")
	if err != nil {
		return s, err
	}
	// A copy of the index keeps git's memory of unchanged files, so only
	// changed ones are read. It keeps the time too: git compares with it.
	info, err := os.Stat(index)
	if err != nil {
		return s, err
	}
	b, err := os.ReadFile(index)
	if err != nil {
		return s, err
	}
	tmp, err := os.MkdirTemp("", "rigroll-index-")
	if err != nil {
		return s, err
	}
	defer os.RemoveAll(tmp)
	copied := filepath.Join(tmp, "index")
	if err := os.WriteFile(copied, b, 0o600); err != nil {
		return s, err
	}
	if err := os.Chtimes(copied, info.ModTime(), info.ModTime()); err != nil {
		return s, err
	}
	env := []string{"GIT_INDEX_FILE=" + copied}
	var staged, tree bytes.Buffer
	if err := gitIn(dir, env, nil, &staged, "ls-files", "-s", "-z"); err != nil {
		return s, err
	}
	// A git repository inside is not part of this one, and git adds nothing
	// at all when one has no commit yet. Git lists such a folder with a "/".
	var others bytes.Buffer
	if err := gitIn(dir, env, nil, &others, "ls-files", "-o", "-z", "--exclude-standard"); err != nil {
		return s, err
	}
	add := []string{"add", "-A", "--", "."}
	for _, p := range strings.Split(others.String(), "\x00") {
		if folder, ok := strings.CutSuffix(p, "/"); ok {
			s.Skipped = append(s.Skipped, folder)
			add = append(add, ":(exclude,literal)"+folder)
		}
	}
	if err := gitIn(dir, env, nil, io.Discard, add...); err != nil {
		return s, err
	}
	if err := gitIn(dir, env, nil, &tree, "write-tree"); err != nil {
		return s, err
	}
	s.Index, s.Tree = staged.Bytes(), trim(tree.String())
	return s, nil
}

// Pack writes one pack of everything the ids reach.
func Pack(project string, ids []string, w io.Writer) error {
	return gitIn(project, nil, strings.NewReader(strings.Join(ids, "\n")+"\n"), w, "pack-objects", "-q", "--revs", "--stdout")
}

// Unpack puts a pack's objects into the repository.
func Unpack(project string, r io.Reader) error {
	return gitIn(project, nil, r, io.Discard, "index-pack", "--stdin")
}

// SetRef makes a new ref. It fails when the ref is there already.
func SetRef(project, name, id string) error {
	_, err := git(project, "update-ref", "--", name, id, "")
	return err
}

// DropRef takes away a ref made by SetRef, while it still points at id.
func DropRef(project, name, id string) error {
	_, err := git(project, "update-ref", "-d", name, id)
	return err
}

// ShallowFile is where git keeps the commits a shallow clone ends at.
func ShallowFile(project string) (string, error) { return gitPath(project, "shallow") }

// CheckOutFresh points the HEAD of a repository with no files at branch, or
// at head when detached, and writes the files.
func CheckOutFresh(project, branch, head string) error {
	var err error
	if branch != "" {
		if err = checkBranch(project, branch); err == nil {
			_, err = git(project, "symbolic-ref", "HEAD", headsPrefix+branch)
		}
	} else {
		_, err = git(project, "update-ref", "--no-deref", "HEAD", head)
	}
	if err != nil {
		return err
	}
	_, err = git(project, "reset", "--hard", "-q")
	return err
}

// AddSnap makes the worktree s was read from, at dir.
func AddSnap(project, dir string, s Snap) error {
	if err := prune(project); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	args := []string{"worktree", "add", "--detach", dir, s.Head}
	if s.Branch != "" {
		if err := checkBranch(project, s.Branch); err != nil {
			return err
		}
		args = []string{"worktree", "add", dir, s.Branch}
	}
	if _, err := git(project, args...); err != nil {
		return fmt.Errorf("could not make the worktree at %s: %w", dir, err)
	}
	if strings.HasPrefix(s.Tree, "-") {
		return errors.New("the saved files' tree is not an id")
	}
	if _, err := git(dir, "read-tree", "--reset", "-u", s.Tree); err != nil {
		return err
	}
	if _, err := git(dir, "read-tree", "--empty"); err != nil {
		return err
	}
	if err := gitIn(dir, nil, bytes.NewReader(s.Index), io.Discard, "update-index", "-z", "--index-info"); err != nil {
		return err
	}
	for name, text := range map[string]string{"MERGE_HEAD": s.MergeHead, "MERGE_MSG": s.MergeMsg} {
		if s.MergeHead == "" || text == "" {
			continue
		}
		p, err := gitPath(dir, name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// RemoveSnap takes away a worktree a restore made.
func RemoveSnap(project, dir string) {
	git(project, "worktree", "remove", "--force", "--force", dir)
}
