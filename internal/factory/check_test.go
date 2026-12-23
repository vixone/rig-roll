package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

func checked(t *testing.T, command string) (*Factory, string) {
	t.Helper()
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\nline\n"}},
	)
	f := open(t, dir)
	if err := f.PatchConfig(ConfigPatch{Check: &command}); err != nil {
		t.Fatal(err)
	}
	f.Say("lead", "Add a file", "")
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	return f, dir
}

func TestMergeCardCarriesTheCheckAndTheDiff(t *testing.T) {
	f, dir := checked(t, "test -f new.txt && echo all good")
	d := pending(item(t, f, "T-1"))
	if d.Check == nil || !d.Check.OK || !strings.Contains(d.Check.Output, "all good") || d.Check.Commit == "" {
		t.Fatalf("check: %+v", d.Check)
	}
	if len(d.Files) != 1 || d.Files[0].Path != "new.txt" || d.Files[0].Added != 2 {
		t.Fatalf("files: %+v", d.Files)
	}
	// The check ran in rig-roll's own checkout, not the members' worktree.
	if _, err := os.Stat(filepath.Join(dir, ".rig-roll", "check", "new.txt")); err != nil {
		t.Fatal("the check did not run in .rig-roll/check")
	}
	files, err := f.ItemDiff("T-1")
	if err != nil || len(files) != 1 || !strings.Contains(files[0].Patch, "+line") {
		t.Fatalf("diff: %v %+v", err, files)
	}
	for _, name := range []string{"diff.patch", "check.txt"} {
		if _, err := os.Stat(filepath.Join(f.convDir("T-1"), name)); err != nil {
			t.Fatalf("%s not kept: %v", name, err)
		}
	}
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
}

func TestTheDiffIsWrittenAgainOnlyWhenABranchMoved(t *testing.T) {
	f, dir := checked(t, "true")
	it := item(t, f, "T-1")
	p := filepath.Join(f.convDir("T-1"), "diff.patch")
	write := func(what string) string {
		t.Helper()
		if got := f.writeDiff("T-1", it.Run.Base, it.Branch); got != p {
			t.Fatalf("%s: writeDiff gave %q, want %q", what, got, p)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if err := os.WriteFile(p, []byte("as it was"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := write("no branch moved"); got != "as it was" {
		t.Errorf("the diff was written again though no branch moved: %q", got)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if got := write("the file is gone"); !strings.Contains(got, "new.txt") {
		t.Errorf("the diff that was gone was not written again: %q", got)
	}
	work := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	if err := os.WriteFile(filepath.Join(work, "more.txt"), []byte("more\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if done, err := worktree.CommitAll(work, "more"); err != nil || !done {
		t.Fatal(done, err)
	}
	if got := write("the branch moved"); !strings.Contains(got, "more.txt") {
		t.Errorf("the diff does not show the branch's new commit: %q", got)
	}
}

func TestFailedCheckNeedsASecondYes(t *testing.T) {
	f, dir := checked(t, "echo broken >&2; exit 3")
	d := pending(item(t, f, "T-1"))
	if d.Check == nil || d.Check.OK || d.Check.Code != 3 || !strings.Contains(d.Check.Output, "broken") {
		t.Fatalf("check: %+v", d.Check)
	}
	if err := f.Answer(d.ID, "yes", ""); err != ErrCheckFailed {
		t.Fatalf("a plain yes to a failed check: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); err == nil {
		t.Fatal("merged without the second yes")
	}
	// Fix the check and run it again from the card.
	ok := "true"
	f.PatchConfig(ConfigPatch{Check: &ok})
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the new check", func() bool { d := pending(item(t, f, "T-1")); return d.Check != nil && d.Check.OK })
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
}

func TestConfirmedYesMergesDespiteAFailedCheck(t *testing.T) {
	f, dir := checked(t, "false")
	if err := f.AnswerWith(pending(item(t, f, "T-1")).ID, "yes", "", true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); err != nil {
		t.Fatal("not merged")
	}
}

func TestEndedConversationLeavesAResult(t *testing.T) {
	f, _ := checked(t, "true")
	if err := f.Answer(pending(item(t, f, "T-1")).ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the record", func() bool { return item(t, f, "T-1").Result != nil })
	r := item(t, f, "T-1").Result
	if !r.Merged || r.Check != "passed" || len(r.Stages) != 2 || r.Stages[0].Stage != "understand" || r.Stages[1].Member != "builder" || r.Visits["build"] != 1 {
		t.Fatalf("record: %+v", r)
	}
}

func TestSoloTemplateRuns(t *testing.T) {
	def := loadDef(t, "../../templates/solo")
	if err := CheckRunnable(def); err != nil {
		t.Fatal(err)
	}
	if len(def.Workers) != 1 || !writes(extOf(def.Workers["solo"]).Tools) {
		t.Fatalf("solo: %+v", def.Workers)
	}
}

func TestMergeCardWarnsWhenTheBranchWasRewritten(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "second")
	work := filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	waitFor(t, "the branch", func() bool { _, ok := f.Item("S-1"); return ok })
	waitFor(t, "merge card", func() bool { d := pending(item(t, f, "T-1")); return d != nil && d.Kind == "merge" })
	if strings.Contains(strings.Join(pending(item(t, f, "T-1")).Evidence, "\n"), "rewrote") {
		t.Fatal("a warning on a branch nobody rewrote")
	}
	// Rewrite the branch the way the builder did in a real run: back past main.
	c := item(t, f, "T-1")
	git(t, work, "reset", "-q", "--hard", "HEAD~2")
	os.WriteFile(filepath.Join(work, "new.txt"), []byte("again\n"), 0o644)
	git(t, work, "add", ".")
	git(t, work, "commit", "-q", "-m", "rewritten")
	f.Answer(pending(c).ID, "other", "Look again.")
	waitFor(t, "a new merge card", func() bool {
		d := pending(item(t, f, "T-1"))
		return d != nil && d.Kind == "merge" && strings.Contains(strings.Join(d.Evidence, "\n"), "rewrote the branch")
	})
}
