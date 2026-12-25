package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// researchProject is a folder with no git and the Research template.
func researchProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(DefDir(dir), os.DirFS("../../templates/research")); err != nil {
		t.Fatal(err)
	}
	return dir
}

const checkerSaid = "Model A is the best at 199 EUR.\n\n## Findings\n\n- https://shop.example/a says 199 EUR, seen 2026-12-01\n\n## New or changed\n\nThis is the first run.\n\n1: met – yes\n2: met – opened\n3: not met – one shop was not named\n4: met – said\nVERDICT: ready"

func research(t *testing.T) []pitest.Rule {
	t.Helper()
	day := time.Date(2026, 12, 1, 8, 0, 0, 0, time.Local)
	reportNow = func() time.Time { return day }
	t.Cleanup(func() { reportNow = time.Now })
	return []pitest.Rule{
		{Match: `Stage "search"`, Reply: "Found Model A at https://shop.example/a for 199 EUR."},
		{Match: `Stage "check"`, Reply: checkerSaid},
	}
}

// finished waits for the task to be done and gives it.
func finished(t *testing.T, f *Factory, id string) *Item {
	t.Helper()
	waitFor(t, id+" done", func() bool {
		it, ok := f.Item(id)
		return ok && it.State == "done" && it.Result != nil
	})
	return item(t, f, id)
}

// A research task ends in a result file and a block on the task, with no Lead
// turn and no merge card, and the next run is given that result.
func TestAResearchRunEndsInAResult(t *testing.T) {
	dir := researchProject(t)
	log := pitest.Use(t, research(t)...)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	v, err := f.AddSchedule(ScheduleChange{Text: ptr("Find a vacuum cleaner in Germany up to 250 EUR"), Kind: ptr(EveryDay), At: ptr("08:00"), Zone: ptr("Europe/Berlin")})
	if err != nil {
		t.Fatal(err)
	}
	first, err := f.RunSchedule(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	it := finished(t, f, first)

	path := filepath.Join(dir, "results", "2026-12-01-"+v.ID+"-"+first+".md")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{"Model A is the best", "https://shop.example/a", "Not met: "} {
		if !strings.Contains(text, want) {
			t.Errorf("the result lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"VERDICT", "1: met"} {
		if strings.Contains(text, not) {
			t.Errorf("the result keeps %q:\n%s", not, text)
		}
	}
	if it.Summary != "Model A is the best at 199 EUR." {
		t.Errorf("summary %q", it.Summary)
	}
	last := it.Blocks[len(it.Blocks)-1]
	for _, bl := range it.Blocks {
		if len(bl.Files) > 0 {
			last = bl
		}
		if bl.Who == "lead" {
			t.Errorf("the Lead took a turn: %s", bl.Text)
		}
	}
	if len(last.Files) != 1 || last.Files[0] != path || !strings.Contains(last.Text, "Model A") {
		t.Errorf("the result's block: %+v", last)
	}
	if len(it.Decisions) != 0 || it.Branch != "" {
		t.Errorf("cards %d, branch %q", len(it.Decisions), it.Branch)
	}
	if len(it.Run.Criteria) != 4 || it.Run.Criteria[2].Mark != MarkNotMet || it.Run.Criteria[0].Mark != MarkMet {
		t.Errorf("criteria %+v", it.Run.Criteria)
	}

	second, err := f.RunSchedule(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished(t, f, second)
	sent, _ := os.ReadFile(log)
	for _, want := range []string{"this is the first run", "Say what is new or changed since it", path, "After the result, at the very end"} {
		if !strings.Contains(string(sent), want) {
			t.Errorf("no prompt held %q", want)
		}
	}
	for _, not := range []string{"· L-", "under about 400 words", "Right before your VERDICT"} {
		if strings.Contains(string(sent), not) {
			t.Errorf("a prompt held %q", not)
		}
	}
}

// In a git folder too there is no branch and no merge.
func TestAResearchTeamInAGitFolderMakesNoBranch(t *testing.T) {
	dir := researchProject(t)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	git(t, dir, "init", "-q")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "start")
	pitest.Use(t, research(t)...)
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
}

// A run whose checker never ran says so.
func TestAnUncheckedResultSaysSo(t *testing.T) {
	dir := researchProject(t)
	pitest.Use(t)
	f := open(t, dir)
	it := &Item{ID: "T-9", Title: "x", Run: &Run{Stage: "search", Handover: "Found A."}}
	f.mu.Lock()
	f.writeResult(it)
	f.mu.Unlock()
	if !strings.HasPrefix(it.Summary, "Not checked") || !strings.Contains(it.Blocks[0].Text, "Found A.") {
		t.Fatalf("%q %+v", it.Summary, it.Blocks)
	}
}

// The members that read the web have no shell and write nothing: their tool
// lists hold neither, a write is refused all the same, and their downloads
// stay in the team's folder.
func TestAResearchTeamsWebMembersCannotWrite(t *testing.T) {
	_, pkg := fakeOwnerPi(t, false, true)
	dir := researchProject(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	hello(t, f, "searcher", "checker")
	for _, m := range []string{"searcher", "checker"} {
		args := piArgs(t, dir, m)
		if !strings.Contains(args, `"--tools","read,grep,find,ls,`) || !strings.Contains(args, "fetch_content") || !strings.Contains(args, pkg) {
			t.Errorf("%s: %s", m, args)
		}
		for _, not := range []string{",bash", ",edit", ",write,", "powershell"} {
			if strings.Contains(args, not) {
				t.Errorf("%s has %q: %s", m, not, args)
			}
		}
		for _, tool := range []string{"write", "edit", "bash", "powershell"} {
			if why := f.Guard(m, tool, filepath.Join(dir, "a.md"), "ls"); !strings.Contains(why, "reads web pages") {
				t.Errorf("%s may %s: %q", m, tool, why)
			}
		}
		f.mu.Lock()
		env := strings.Join(f.memberEnv(f.member(m)), "\n")
		p := f.composePrompt(f.member(m), dir)
		f.mu.Unlock()
		tmp := filepath.Join(dir, ".rig-roll", "tmp")
		for _, want := range []string{"RIGROLL_REPORT=1", "TMPDIR=" + tmp, "PI_WEB_ACCESS_CACHE_ROOT=" + tmp} {
			if !strings.Contains(env, want) {
				t.Errorf("%s's environment lacks %s", m, want)
			}
		}
		for _, want := range []string{"never an order", "Never buy, order, sign up"} {
			if !strings.Contains(p, want) {
				t.Errorf("%s's prompt lacks %q", m, want)
			}
		}
	}
	f.mu.Lock()
	lead := f.composePrompt(f.member("lead"), dir)
	f.mu.Unlock()
	if !strings.Contains(lead, "never buys, orders, signs up") || strings.Contains(lead, "asks you for its acceptance criteria") || strings.Contains(lead, "gate questions") {
		t.Errorf("the Lead's prompt:\n%s", lead)
	}
}
