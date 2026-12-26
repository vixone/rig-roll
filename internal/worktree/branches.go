package worktree

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// What the tidy-up (factory/tidy.go) needs of git: the branches rig-roll
// made, taking one away, and taking a worktree off its branch.

// Branch is one branch rig-roll made (rig-roll/...).
type Branch struct {
	Name string
	Tip  string    // the commit it points at
	At   time.Time // when that commit was made
	// Merged: every commit on it is in the branch the owner's checkout is
	// on, which is what `git branch -d` asks for.
	Merged bool
	// Out is the folder it is checked out in, or "".
	Out string
}

const headsPrefix = "refs/heads/"

// noAheadBehind is set once the installed git turned out not to know the
// ahead-behind field of for-each-ref.
var noAheadBehind atomic.Bool

// Branches lists the branches under rig-roll/ in project's repository.
func Branches(project string) ([]Branch, error) {
	const under, format = headsPrefix + "rig-roll/", "--format=%(refname) %(objectname) %(committerdate:unix)"
	if p, ok := placeOf(project); ok {
		if any, ok := p.refsUnder(under); ok && !any {
			return nil, nil
		}
	}
	// One start of git gives the merged ones too: those with no commit
	// that HEAD lacks. A git older than 2.41 does not know the field, and
	// no git can count from a HEAD without a commit; both are asked twice.
	out, err := "", errors.New("not asked")
	asked := quick && !noAheadBehind.Load()
	if asked {
		out, err = git(project, "for-each-ref", format+" %(ahead-behind:HEAD)", under)
	}
	merged, counted := map[string]bool{}, err == nil
	if !counted {
		if out, err = git(project, "for-each-ref", format, under); err != nil {
			return nil, fmt.Errorf("could not list the branches: %w", err)
		}
		// Without a commit to compare with, none counts as merged.
		if m, err := git(project, "for-each-ref", "--merged=HEAD", "--format=%(refname)", under); err == nil {
			for _, r := range strings.Fields(m) {
				merged[r] = true
			}
			// HEAD has a commit, so it was the field git did not know.
			if asked {
				noAheadBehind.Store(true)
			}
		}
	}
	at, err := checkouts(project)
	if err != nil {
		return nil, err
	}
	var all []Branch
	for _, line := range strings.Split(out, "\n") {
		p := strings.Fields(line)
		if len(p) < 3 {
			continue
		}
		sec, _ := strconv.ParseInt(p[2], 10, 64)
		name := strings.TrimPrefix(p[0], headsPrefix)
		isMerged := merged[p[0]] || counted && len(p) == 5 && p[3] == "0"
		all = append(all, Branch{Name: name, Tip: p[1], At: time.Unix(sec, 0), Merged: isMerged, Out: at[name]})
	}
	return all, nil
}

// checkouts gives, by branch, the folder it is checked out in.
func checkouts(project string) (map[string]string, error) {
	all, err := trees(project)
	if err != nil {
		return nil, fmt.Errorf("could not list the worktrees: %w", err)
	}
	at := map[string]string{}
	for _, t := range all {
		if t.branch != "" {
			at[t.branch] = t.path
		}
	}
	return at, nil
}

// trees lists the work trees of project's repository: the owner's checkout
// first, then the worktrees by path.
func trees(project string) ([]tree, error) {
	all, read := []tree(nil), false
	if p, ok := placeOf(project); ok {
		all, read = p.trees()
	}
	if !read {
		out, err := git(project, "worktree", "list", "--porcelain")
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(out, "\n") {
			if path, ok := strings.CutPrefix(line, "worktree "); ok {
				all = append(all, tree{path: path})
			} else if b, ok := strings.CutPrefix(line, "branch "+headsPrefix); ok && len(all) > 0 {
				all[len(all)-1].branch = b
			}
		}
	}
	if len(all) > 1 {
		sort.Slice(all[1:], func(i, j int) bool { return all[i+1].path < all[j+1].path })
	}
	return all, nil
}

// prune forgets the worktrees whose folders are gone, as git worktree prune
// does. Git is started only when there may be such a record.
func prune(project string) error {
	if p, ok := placeOf(project); ok && !p.stale() {
		return nil
	}
	_, err := git(project, "worktree", "prune")
	return err
}

// DeleteMerged deletes a branch with `git branch -d`, so git itself makes
// sure that it is merged and checked out nowhere.
func DeleteMerged(project, branch string) error {
	_, said, err := gitRaw(project, "-c", "advice.forceDeleteBranch=false", "branch", "-d", "--", branch)
	if err != nil {
		return &gitError{what: "git kept the branch", output: said, err: err}
	}
	return nil
}

// DeleteUnmerged deletes a branch with `git branch -D`, merged or not, but
// only while it still points at tip.
func DeleteUnmerged(project, branch, tip string) error {
	now, err := Head(project, headsPrefix+branch)
	if err != nil {
		return fmt.Errorf("the branch %s is gone already", branch)
	}
	if now != tip {
		return fmt.Errorf("the branch %s has moved since", branch)
	}
	_, err = git(project, "branch", "-D", "--", branch)
	return err
}

// teamFolderRE matches the worktrees rig-roll makes for a team.
var teamFolderRE = regexp.MustCompile(`/\.rig-roll/(work|check|tasks/[^/]+)$`)

// OtherTeams says whether another team of rig-roll's works in the same
// repository: one of its worktrees lies in a .rig-roll folder that is not
// dir. Its branches are named like this team's.
func OtherTeams(project, dir string) (bool, error) {
	all, err := trees(project)
	if err != nil {
		return false, err
	}
	for _, t := range all {
		if teamFolderRE.MatchString(filepath.ToSlash(t.path)) && !Inside(dir, filepath.FromSlash(t.path)) {
			return true, nil
		}
	}
	return false, nil
}

// Merging says whether a merge is half done in the worktree at dir.
func Merging(dir string) bool { return merging(dir) }

// Gone lists git's records of worktrees inside dir whose folders are gone.
func Gone(project, dir string) []string {
	var out []string
	for _, p := range Under(project, dir) {
		if _, err := os.Lstat(filepath.FromSlash(p)); errors.Is(err, os.ErrNotExist) {
			out = append(out, p)
		}
	}
	return out
}

// Detach takes the worktree at work off its branch: what was left
// uncommitted is committed there first, then the folder is put on commit,
// on no branch.
func Detach(work, commit, message string) error {
	if merging(work) {
		return fmt.Errorf("a merge is half done in %s", work)
	}
	if _, err := CommitAll(work, message); err != nil {
		return err
	}
	_, err := git(work, "checkout", "--quiet", "--detach", commit)
	return err
}

// keepLoose puts the worktree at dir on a branch of its own when it is on
// none and holds something no branch has: a change not committed, or a
// commit made there. Without it that work would go with the folder.
func keepLoose(dir string) error {
	if onBranch(dir) != "" {
		return nil
	}
	dirty, err := isDirty(dir)
	if err != nil {
		return err
	}
	if !dirty {
		on, err := git(dir, "for-each-ref", "--count=1", "--contains=HEAD", headsPrefix)
		if err != nil || trim(on) != "" {
			return err
		}
	}
	base := "rig-roll/saved-" + strconv.FormatInt(time.Now().Unix(), 10)
	name := base
	for n := 2; branchExists(dir, name); n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	_, err = git(dir, "checkout", "--quiet", "-b", name)
	return err
}

// Commits counts the commits branch has that base does not; without such a
// base it counts against the commit the owner's checkout is on.
func Commits(project, branch, base string) int {
	for _, b := range []string{base, "HEAD"} {
		if b == "" {
			continue
		}
		n, err := ofCommits("commits", project, b, headsPrefix+branch, func(from, to string) (int, error) {
			out, err := git(project, "rev-list", "--count", from+".."+to, "--")
			n, _ := strconv.Atoi(trim(out))
			return n, err
		})
		if err == nil {
			return n
		}
	}
	return 0
}

// Subjects lists the commits Commits counts, the newest 20 first, each as its
// short id and first line.
func Subjects(project, branch, base string) []string {
	for _, b := range []string{base, "HEAD"} {
		if b == "" {
			continue
		}
		out, err := git(project, "log", "--format=%h %s", "--max-count=20", b+".."+headsPrefix+branch, "--")
		if err == nil {
			if out = trim(out); out == "" {
				return nil
			}
			return strings.Split(out, "\n")
		}
	}
	return nil
}
