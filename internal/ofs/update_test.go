package ofs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// twoDefs makes a source folder (a copy of the repository's factory/) and a
// live one like the owner's: no extras, the owner's own bounds and prompt.
func twoDefs(t *testing.T) (src, live, backups string) {
	t.Helper()
	dir := t.TempDir()
	src = filepath.Join(dir, "src")
	live = filepath.Join(dir, "live")
	backups = filepath.Join(dir, "backups")
	for _, d := range []string{src, live} {
		if err := os.CopyFS(d, os.DirFS("../../factory")); err != nil {
			t.Fatal(err)
		}
	}
	write(t, live, "workers/builder/worker.md", "---\nworkerRole: implement\nx-rig-roll:\n  scale:\n    lowest: 2\n    highest: 4\n---\n## Role\n\nMy own builder words.\n")
	write(t, live, "workers/analyst/worker.md", "---\nworkerRole: spec\nx-rig-roll:\n  tools: [read, grep, find, ls, write, edit]\n---\n## Role\n\nThe analyst.\n")
	return
}

func write(t *testing.T, root, rel, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, rel), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAnUpdateAddsTheExtrasAndKeepsTheOwnersChanges(t *testing.T) {
	src, live, backups := twoDefs(t)
	before := read(t, live, "workers/builder/worker.md")
	p, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	text := p.Text()
	for _, want := range []string{"+   extras: [browser, checks, git, web]", "Builder (workers/builder/worker.md)", "yours is kept"} {
		if !strings.Contains(text, want) {
			t.Errorf("preview lacks %q:\n%s", want, text)
		}
	}
	if _, b, _ := strings.Cut(text, "Builder ("); strings.Contains(b, "lowest") || strings.Contains(b, "highest") {
		t.Errorf("preview changes the owner's bounds:\n%s", text)
	}
	if read(t, live, "workers/builder/worker.md") != before {
		t.Fatal("the preview wrote")
	}
	if _, err := TryUpdate(p); err != nil {
		t.Fatal(err)
	}
	dir, err := WriteUpdate(p, backups)
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, live, "workers/builder/worker.md")
	for _, want := range []string{"extras: [browser, checks, git, web]", "lowest: 2", "highest: 4", "My own builder words."} {
		if !strings.Contains(got, want) {
			t.Errorf("builder lacks %q:\n%s", want, got)
		}
	}
	if !strings.Contains(read(t, live, "workers/analyst/worker.md"), "extras: [git, web]") {
		t.Error("analyst did not get git and web")
	}
	def, err := Load(live)
	if err != nil {
		t.Fatal(err)
	}
	if w := def.Workers["builder"]; w.Lowest != 2 || w.Highest != 4 {
		t.Errorf("bounds %d..%d, want 2..4", w.Lowest, w.Highest)
	}
	if read(t, dir, "workers/builder/worker.md") != before {
		t.Error("the backup does not hold the old file")
	}
	again, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Files) != 0 || !strings.HasPrefix(again.Text(), "Already up to date") {
		t.Errorf("second run:\n%s", again.Text())
	}
}

func TestAnUpdateCanTakeThePromptsToo(t *testing.T) {
	src, live, _ := twoDefs(t)
	p, err := PlanUpdate(src, live, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Text(), "- My own builder words.") || strings.Contains(p.Text(), "yours is kept") {
		t.Errorf("preview:\n%s", p.Text())
	}
}

// The Rules are the owner's: they stay when the prompts are taken from the
// source, and alone they do not make a prompt the owner's own.
func TestAnUpdateKeepsTheOwnersRules(t *testing.T) {
	const front, rules = "---\nworkerRole: implement\n---\n", "## Rules\n\n- Never push.\n"
	merge := func(src, live string, prompts bool) *FileUpdate {
		t.Helper()
		fu, err := mergeWorker("builder", "workers/builder/worker.md", []byte(front+src), []byte(front+live), prompts)
		if err != nil {
			t.Fatal(err)
		}
		return fu
	}
	fu := merge("## Role\n\nNew.\n\n## Rules\n\n- The template's.\n", "## Role\n\nOld.\n\n"+rules, true)
	if want := front + "## Role\n\nNew.\n\n" + rules; fu == nil || string(fu.New) != want {
		t.Fatalf("got %+v, want\n%s", fu, want)
	}
	if fu := merge("## Role\n\nSame.\n", "## Role\n\nSame.\n\n"+rules, false); fu != nil && fu.PromptKept {
		t.Error("a prompt that differs by its rules alone is named as the owner's own")
	}
}

func TestABrokenSourceChangesNothing(t *testing.T) {
	src, live, backups := twoDefs(t)
	write(t, src, "workers/builder/worker.md", "---\nworkerRole: implement\nx-rig-roll:\n  scale:\n    lowest: 3\n    highest: 1\n---\nx\n")
	before := read(t, live, "workers/builder/worker.md")
	_, err := PlanUpdate(src, live, false)
	if err == nil || !strings.Contains(err.Error(), "highest must be at least lowest") || !strings.Contains(err.Error(), NothingChanged) {
		t.Fatalf("err = %v", err)
	}
	if read(t, live, "workers/builder/worker.md") != before {
		t.Error("the live file changed")
	}
	if _, err := os.Stat(backups); !os.IsNotExist(err) {
		t.Error("a backup was made")
	}
}

func TestAMergeThatWouldNotLoadChangesNothing(t *testing.T) {
	src, live, _ := twoDefs(t)
	// The source is fine, but the live bounds put into the source's front
	// matter make a worker the loader refuses.
	write(t, live, "workers/reviewer/worker.md", "---\nworkerRole: review\nx-rig-roll:\n  scale: 7\n---\nr\n")
	if _, err := Load(live); err == nil {
		t.Skip("the loader accepts scale: 7")
	}
	_, err := PlanUpdate(src, live, false)
	if err == nil || !strings.Contains(err.Error(), NothingChanged) {
		t.Fatalf("err = %v", err)
	}
}

func TestTryUpdateRefusesADefinitionThatWouldNotLoad(t *testing.T) {
	src, live, backups := twoDefs(t)
	p, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	p.Files[0].New = []byte("---\nworkerRole: nonsense-role\n---\n")
	before := read(t, live, p.Files[0].Path)
	if _, err := TryUpdate(p); err == nil || !strings.Contains(err.Error(), NothingChanged) {
		t.Fatalf("err = %v", err)
	}
	if read(t, live, p.Files[0].Path) != before {
		t.Error("the live file changed")
	}
	if _, err := os.Stat(backups); !os.IsNotExist(err) {
		t.Error("a backup was made")
	}
}

func TestUndoPutsTheOldFilesBack(t *testing.T) {
	src, live, backups := twoDefs(t)
	if _, _, err := UndoUpdate(live, backups); err == nil || !strings.Contains(err.Error(), "There is no update to undo") {
		t.Fatalf("undo with no backup: %v", err)
	}
	before := map[string]string{}
	for _, w := range []string{"builder", "analyst", "reviewer", "lead"} {
		before[w] = read(t, live, "workers/"+w+"/worker.md")
	}
	p, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteUpdate(p, backups); err != nil {
		t.Fatal(err)
	}
	if _, m, err := UndoUpdate(live, backups); err != nil || len(m.Files) == 0 {
		t.Fatalf("undo: %v %v", m, err)
	}
	for w, b := range before {
		if got := read(t, live, "workers/"+w+"/worker.md"); got != b {
			t.Errorf("%s not restored:\n%s", w, got)
		}
	}
	if _, _, err := UndoUpdate(live, backups); err == nil {
		t.Error("the same update was undone twice")
	}
}

func TestAWriteRefusesAFileChangedSinceThePlan(t *testing.T) {
	src, live, backups := twoDefs(t)
	p, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	write(t, live, "workers/builder/worker.md", "---\nworkerRole: implement\n---\nchanged meanwhile\n")
	if _, err := WriteUpdate(p, backups); err == nil || !strings.Contains(err.Error(), "changed since") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(read(t, live, "workers/builder/worker.md"), "changed meanwhile") {
		t.Error("the file was overwritten")
	}
}

func TestTheDefinitionItselfIsNotASource(t *testing.T) {
	_, live, _ := twoDefs(t)
	if _, err := PlanUpdate(live, live, false); err == nil || !strings.Contains(err.Error(), "own definition") {
		t.Fatalf("err = %v", err)
	}
}

func TestDiffLines(t *testing.T) {
	got := strings.Join(diffLines("a\nb\nc\n", "a\nx\nc\nd\n"), "|")
	if got != "- b|+ x|+ d" {
		t.Errorf("diff = %q", got)
	}
}

// oldLive is a live team written in "0.1", with the owner's own prompts and
// bounds, comments, a stage added on the page and rig-roll's own settings.
func oldLive(t *testing.T, live string) string {
	t.Helper()
	old := strings.Replace(read(t, live, "factory.yaml"), "schemaVersion: \"0.2.0\"", "# the owner's note\nschemaVersion: \"0.1\" # old", 1)
	old = strings.Replace(old, "repositories: []\nworkerDefaults: {}\n",
		"repositories:\n  - owner: any\n    name: rig-roll\nworkerDefaults:\n  model: included\n\n# the order of work\n", 1)
	old = strings.Replace(old, "  stages:\n", "  stages:\n    # added on the page\n    extra:\n        worker: builder\n        prompt: Do more.\n        to: end\n", 1)
	old = strings.Replace(old, "percent: 95", "percent: 80", 1)
	for _, want := range []string{`"0.1"`, "model: included", "extra:", "percent: 80"} {
		if !strings.Contains(old, want) {
			t.Fatalf("the old factory.yaml lacks %q:\n%s", want, old)
		}
	}
	write(t, live, "factory.yaml", old)
	return old
}

func TestAnUpdateMovesAnOldTeamToTheNewSpecVersion(t *testing.T) {
	src, live, backups := twoDefs(t)
	old := oldLive(t, live)
	before, err := Load(live)
	if err != nil {
		t.Fatalf("the old team does not open: %v", err)
	}
	if before.SchemaVersion != "0.1" || read(t, live, "factory.yaml") != old {
		t.Fatal("opening the old team changed it")
	}
	oldBuilder := read(t, live, "workers/builder/worker.md")

	p, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	text := p.Text()
	for _, want := range []string{"\nfactory.yaml:\n", `- schemaVersion: "0.1" # old`, `+ schemaVersion: "0.2.0" # old`, "+ repositories: []", "+ workerDefaults: {}", "The rest of factory.yaml"} {
		if !strings.Contains(text, want) {
			t.Errorf("preview lacks %q:\n%s", want, text)
		}
	}
	if n := len(p.Files[0].Lines); n != 9 {
		t.Errorf("factory.yaml changes %d lines:\n%s", n, strings.Join(p.Files[0].Lines, "\n"))
	}
	if _, err := TryUpdate(p); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteUpdate(p, backups); err != nil {
		t.Fatal(err)
	}

	// Only the version and the two placeholders changed.
	want := strings.Replace(old, `"0.1"`, `"0.2.0"`, 1)
	want = strings.Replace(want, "repositories:\n  - owner: any\n    name: rig-roll\nworkerDefaults:\n  model: included\n", "repositories: []\nworkerDefaults: {}\n", 1)
	if got := read(t, live, "factory.yaml"); got != want {
		t.Errorf("factory.yaml:\n%s\nwant:\n%s", got, want)
	}
	f, err := Load(live)
	if err != nil {
		t.Fatal(err)
	}
	b := f.Workers["builder"]
	if f.SchemaVersion != "0.2.0" || b.Lowest != 2 || b.Highest != 4 || !strings.Contains(b.Prompt, "My own builder words.") {
		t.Errorf("version %q, builder %d..%d, prompt %q", f.SchemaVersion, b.Lowest, b.Highest, b.Prompt)
	}
	if len(f.ModelFallbacks) != 1 || f.ModelFallbacks[0].Percent != 80 || f.Blueprint.Root.Stages[0].Name != "extra" {
		t.Errorf("fallbacks %+v, first stage %q", f.ModelFallbacks, f.Blueprint.Root.Stages[0].Name)
	}
	if again, err := PlanUpdate(src, live, false); err != nil || len(again.Files) != 0 {
		t.Errorf("a second update: %v %+v", err, again)
	}

	if _, _, err := UndoUpdate(live, backups); err != nil {
		t.Fatal(err)
	}
	if read(t, live, "factory.yaml") != old || read(t, live, "workers/builder/worker.md") != oldBuilder {
		t.Error("undo did not bring the old folder back")
	}
}

func TestAnOldSourceLeavesTheSpecVersionAlone(t *testing.T) {
	src, live, _ := twoDefs(t)
	oldLive(t, src)
	oldLive(t, live)
	p, err := PlanUpdate(src, live, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range p.Files {
		if f.Path == "factory.yaml" {
			t.Errorf("factory.yaml changes: %v", f.Lines)
		}
	}
}

func TestToSpec020(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"real values stay", "schemaVersion: '0.1'\nrepositories:\n  - owner: acme\n    name: x\nworkerDefaults:\n  model: m\n",
			"schemaVersion: \"0.2.0\"\nrepositories:\n  - owner: acme\n    name: x\nworkerDefaults:\n  model: m\n"},
		{"no line end, windows lines", "workerDefaults: {model: included}\r\nrepositories:\r\n- {owner: any, name: any}\r\nname: x\r\nschemaVersion: \"0.1\"",
			"workerDefaults: {}\r\nrepositories: []\r\nname: x\r\nschemaVersion: \"0.2.0\""},
	} {
		got, err := toSpec020([]byte(c.in))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	if _, err := toSpec020([]byte("{schemaVersion: \"0.1\", name: x}")); err == nil {
		t.Error("a file in braces was changed")
	}
}
