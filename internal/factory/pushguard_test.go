package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAMembersGitPushIsRefused(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f, wt := fenced(t, dir)
	scratch := filepath.Join(dir, ".rig-roll", "builder-scratch")
	own := filepath.Join(scratch, "own")
	os.MkdirAll(own, 0o755)
	git(t, own, "init", "-q")
	outside := t.TempDir()
	git(t, outside, "init", "-q")
	with := strings.NewReplacer("$P", dir, "$W", wt, "$S", scratch, "$O", outside)
	guard := func(command string) string {
		return f.Guard("builder-1", "bash", "", with.Replace(command))
	}
	for _, c := range []string{
		`git push`,
		`git push -u origin HEAD:main`,
		`git -C $P push --force`,
		`cd $P && git push origin main`,
		`cd $S && git push`,
		`git --git-dir=$P/.git push`,
		`echo ok; sh -c 'git push'`,
	} {
		if got := guard(c); !strings.Contains(got, "Members do not push") {
			t.Errorf("%s: %q", c, got)
		}
	}
	for _, c := range []string{
		`git -C $S/own push /tmp/x.git main`,
		`cd $O && git push`,
		`git init -q /tmp/x-new && cd /tmp/x-new && git push`,
		`git stash list`,
		`grep -rn "git push" .`,
	} {
		if got := guard(c); got != "" {
			t.Errorf("%s was refused: %s", c, got)
		}
	}
}
