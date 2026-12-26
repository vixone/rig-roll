package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// researchRepo is a Research team's folder that is a git repository, as New
// factory makes a new one.
func researchRepo(t *testing.T) string {
	t.Helper()
	dir := researchProject(t)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	git(t, dir, "init", "-q")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "start")
	return dir
}

// noFalseGit fails on words that say the folder has no git.
func noFalseGit(t *testing.T, said ...string) {
	t.Helper()
	for _, s := range said {
		if strings.Contains(s, "not a git repository") || strings.Contains(s, "no git") {
			t.Errorf("a research team in a git folder was told: %q", s)
		}
	}
}

// A research team has no branch and no merge in a git folder too, and is not
// told that the folder has no git.
func TestAResearchTeamInAGitFolderIsNotToldItHasNoGit(t *testing.T) {
	pitest.Use(t, research(t)...)
	dir := researchRepo(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	if f.Git() || f.WorkDir() != dir {
		t.Fatalf("git %v, work %s", f.Git(), f.WorkDir())
	}
	f.Say("lead", "Find a vacuum cleaner", "")
	it := finished(t, f, "T-1")
	if it.Branch != "" || len(it.Decisions) != 0 {
		t.Fatalf("branch %q, cards %d", it.Branch, len(it.Decisions))
	}
	if got := git(t, dir, "status", "--porcelain"); strings.Contains(got, ".rig-roll") {
		t.Fatalf("the team's files show in git: %s", got)
	}
	said := []string{}
	for _, b := range it.Blocks {
		said = append(said, b.Text)
	}
	if all := strings.Join(said, "\n"); !strings.Contains(all, "The task ends in a result file in the team's folder, with no branch and no merge.") {
		t.Errorf("the start line:\n%s", all)
	}
	f.mu.Lock()
	said = append(said, f.noLane(LaneMerging))
	f.mu.Unlock()
	noFalseGit(t, append(said, f.Scale().Notes...)...)
	if !f.Summary().Report {
		t.Error("the page is not told this is a research team")
	}
}

// Its second task waits for the first, and the words say why.
func TestAResearchTeamsSecondTaskWaits(t *testing.T) {
	f := heldOpen(t, researchRepo(t))
	newTask(f, "Find alpha")
	f.nextRunnable()
	s := words(t, f, newTask(f, "Find beta"))
	noFalseGit(t, s)
	if s != "Queued: a research team runs one task at a time." {
		t.Fatalf("words %q", s)
	}
}
