package hub

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// tree is every path under dir with what it holds, to show nothing changed.
func tree(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		b.WriteString(p)
		if d.Type().IsRegular() {
			x, _ := os.ReadFile(p)
			b.WriteString(" " + string(x))
		}
		b.WriteString("\n")
		return nil
	})
	return b.String()
}

// entries are the names in a save file.
func entries(t *testing.T, file string) []string {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tr := tar.NewReader(zr); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
	}
}

// kept is the part of state.json a restore must not change.
func kept(t *testing.T, project string) string {
	t.Helper()
	var st map[string]json.RawMessage
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(factory.StateDir(project), "state.json"))), &st); err != nil {
		t.Fatal(err)
	}
	return string(st["members"]) + string(st["config"])
}

// work is a task's folder as git sees it.
func work(t *testing.T, project string) string {
	t.Helper()
	dir := filepath.Join(factory.StateDir(project), "tasks", "T-1")
	return gitOut(t, dir, "status", "--porcelain", "--branch") + gitOut(t, dir, "diff") + gitOut(t, dir, "diff", "--cached")
}

const building = `Stage "build"`

// savedTeam makes a team at work on T-1, with work in its folder that is not
// committed, and saves it. It returns the hub, the project and the file.
func savedTeam(t *testing.T) (h *Hub, project, file string) {
	t.Helper()
	pitest.Use(t, pitest.Rule{Match: building, Reply: "Built it.", DelayMs: 60000, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	project = defined(t, true)
	if real, err := filepath.EvalSymlinks(project); err == nil {
		project = real
	}
	put(t, filepath.Join(project, "base.txt"), "one\ntwo\n")
	gitOut(t, project, "add", "base.txt")
	gitOut(t, project, "commit", "-q", "-m", "base")
	gitOut(t, project, "checkout", "-q", "-b", "mine")
	put(t, filepath.Join(project, "mine.txt"), "mine\n")
	gitOut(t, project, "add", "mine.txt")
	gitOut(t, project, "commit", "-q", "-m", "mine")
	gitOut(t, project, "checkout", "-q", "main")

	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	h.Start()
	if _, err := h.Create(CreateRequest{Name: "A", Project: project}); err != nil {
		t.Fatal(err)
	}
	f := h.Factory("a")
	f.Say("lead", "Build the parser", "")
	task := filepath.Join(f.Dir(), "tasks", "T-1")
	waitFor(t, "the stage", func() bool { return len(f.RunningTasks()) == 1 && there(filepath.Join(task, "new.txt")) })
	put(t, filepath.Join(task, "staged.txt"), "staged\n")
	gitOut(t, task, "add", "staged.txt")
	put(t, filepath.Join(task, "base.txt"), "one\nthree\n")

	dir := f.Dir()
	put(t, filepath.Join(dir, "notes", "builder.json"), `[{"id":"N-1","text":"remember this"}]`)
	put(t, filepath.Join(dir, "decisions.jsonl"), `{"id":"E-1","title":"Use a parser"}`+"\n")
	put(t, filepath.Join(dir, "auth.json"), "secret-key")
	put(t, filepath.Join(dir, "work-scratch", "big"), "scratch")
	put(t, filepath.Join(dir, "logs", "agents", "builder.jsonl"), "raw\n")
	put(t, filepath.Join(dir, "sessions", "s.jsonl"), `{"type":"session","version":3,"id":"x","cwd":"`+task+`"}`+"\n"+`{"type":"message","text":"earlier"}`+"\n")

	file = filepath.Join(t.TempDir(), "team.rigroll")
	out, err := h.SaveTeam("a", file, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Bytes == 0 || out.Held || len(f.RunningTasks()) != 1 || f.Held() {
		t.Fatalf("the save stopped the team, or said %+v", out)
	}
	return h, project, file
}

// otherHub is rig-roll on another computer: its own home.
func otherHub(t *testing.T) *Hub {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

func TestASavedTeamIsRestoredInAnotherFolderAndGoesOn(t *testing.T) {
	h, old, file := savedTeam(t)
	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("the saved file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("the file's mode: %v", info.Mode())
	}
	for _, name := range entries(t, file) {
		if strings.Contains(name, "auth.json") || strings.Contains(name, "scratch") || strings.Contains(name, "agents/builder.jsonl") || strings.Contains(name, "hub.lock") {
			t.Errorf("%s is in the file", name)
		}
	}
	h.Close()
	refs := gitOut(t, old, "for-each-ref", "--format=%(refname) %(objectname)")
	before, state := work(t, old), kept(t, old)
	item1 := readFile(t, filepath.Join(factory.StateDir(old), "items", "T-1.json"))
	if err := os.Rename(old, old+".gone"); err != nil {
		t.Fatal(err)
	}

	project := filepath.Join(realDir(t), "new", "place")
	h2 := otherHub(t)
	out, err := h2.RestoreTeam(file, project, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.ID != "a" || out.Name != "A" || !out.Held {
		t.Errorf("restored %+v", out)
	}
	dir := factory.StateDir(project)
	if got := gitOut(t, project, "for-each-ref", "--format=%(refname) %(objectname)"); got != refs {
		t.Errorf("refs were\n%snow\n%s", refs, got)
	}
	if got := work(t, project); got != before {
		t.Errorf("the task's folder was\n%snow\n%s", before, got)
	}
	if got := kept(t, project); got != state {
		t.Errorf("members and settings were\n%snow\n%s", state, got)
	}
	var was, now factory.Item
	json.Unmarshal([]byte(item1), &was)
	json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "items", "T-1.json"))), &now)
	if now.Lane != was.Lane || now.Title != was.Title || now.Run == nil {
		t.Errorf("the task was in %q, now %q", was.Lane, now.Lane)
	}
	for path, want := range map[string]string{
		filepath.Join(project, "base.txt"):            "one\ntwo\n",
		filepath.Join(dir, "tasks", "T-1", "new.txt"): "new\n",
		filepath.Join(dir, "notes", "builder.json"):   `[{"id":"N-1","text":"remember this"}]`,
		filepath.Join(dir, "decisions.jsonl"):         `{"id":"E-1","title":"Use a parser"}` + "\n",
		filepath.Join(dir, "sessions", "s.jsonl"):     `{"type":"session","version":3,"id":"x","cwd":"` + filepath.Join(dir, "tasks", "T-1") + `"}` + "\n" + `{"type":"message","text":"earlier"}` + "\n",
	} {
		if got := readFile(t, path); got != want {
			t.Errorf("%s holds %q", path, got)
		}
	}
	if there(filepath.Join(dir, "auth.json")) || there(filepath.Join(dir, "restoring")) {
		t.Error("a file that stays out, or the restore's mark, is there")
	}
	chat := false
	filepath.WalkDir(filepath.Join(dir, "logs"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			chat = chat || strings.Contains(string(b), "Build the parser")
		}
		return nil
	})
	if !chat {
		t.Error("the chat with the Lead is not there")
	}

	// Held: it opens and does nothing.
	pitest.Use(t, pitest.Rule{Match: building, Reply: "Built it."})
	h2.Start()
	f := h2.Factory("a")
	if f == nil || !f.Held() {
		t.Fatal("the restored team is not held")
	}
	time.Sleep(500 * time.Millisecond)
	if n := piProcs(t, f.Dir()); n != 0 || len(f.RunningTasks()) != 0 || item(t, f, "T-1").Lane != was.Lane {
		t.Fatalf("a held team works: %d Pi, lane %q", n, item(t, f, "T-1").Lane)
	}
	if line := f.Summary(); !strings.Contains(jsonOf(line), "rig-roll release a") {
		t.Errorf("the team does not say it is held: %s", jsonOf(line))
	}
	if err := h2.Release("a"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the task to go on", func() bool { return item(t, f, "T-1").Lane != was.Lane })
	if err := h2.Release("a"); err == nil {
		t.Error("a team that is not held was released")
	}
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestMovingATeamHoldsItHereAndGoLetsTheRestoredOneWork(t *testing.T) {
	h, _, _ := savedTeam(t)
	file := filepath.Join(t.TempDir(), "moved")
	out, err := h.SaveTeam("a", file, true)
	if err != nil || !out.Held {
		t.Fatalf("%+v %v", out, err)
	}
	f := h.Factory("a")
	if f == nil || !f.Held() || piProcs(t, f.Dir()) != 0 {
		t.Fatal("the moved team still works here")
	}
	pitest.Use(t, pitest.Rule{Match: building, Reply: "Built it."})
	h2 := otherHub(t)
	h2.Start()
	project := filepath.Join(realDir(t), "p")
	if _, err := h2.RestoreTeam(file, project, true); err != nil {
		t.Fatal(err)
	}
	g := h2.Factory("a")
	if g == nil || g.Held() {
		t.Fatal("with go the team is not at work")
	}
	waitFor(t, "the task to go on", func() bool { return len(item(t, g, "T-1").Decisions) == 1 })
}

// unpacked is what a gzip file holds, nil when it cannot be unpacked.
func unpacked(file []byte) []byte {
	zr, err := gzip.NewReader(bytes.NewReader(file))
	if err != nil {
		return nil
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		return nil
	}
	return b
}

// flipped is a copy of a gzip file with one bit changed, in the byte at i or
// in the first after it where that changes what is unpacked: some bits, such
// as those of unused header fields, change nothing there.
func flipped(whole []byte, i int) []byte {
	content := unpacked(whole)
	for ; ; i++ {
		b := slices.Clone(whole)
		b[i] ^= 0x10
		if !bytes.Equal(unpacked(b), content) {
			return b
		}
	}
}

func TestADamagedFileAndAFolderWithATeamAreRefused(t *testing.T) {
	h, old, file := savedTeam(t)
	h.Close()
	whole := []byte(readFile(t, file))
	at := t.TempDir()
	h2 := otherHub(t)
	refused := func(what, file, project, want string) {
		t.Helper()
		before := tree(t, at) + tree(t, old)
		_, err := h2.RestoreTeam(file, project, false)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", what, err)
		}
		if tree(t, at)+tree(t, old) != before || len(h2.Entries()) != 0 {
			t.Errorf("%s: something was changed", what)
		}
	}
	bad := filepath.Join(t.TempDir(), "bad")
	for _, cut := range []int{0, 3, len(whole) / 2, len(whole) - 1} {
		os.WriteFile(bad, whole[:cut], 0o600)
		refused("cut short", bad, filepath.Join(at, "p"), "damaged")
	}
	for _, i := range []int{len(whole) / 3, len(whole) / 2, len(whole) - 6} {
		os.WriteFile(bad, flipped(whole, i), 0o600)
		refused("a byte changed", bad, filepath.Join(at, "p"), "damaged")
	}
	refused("a folder with a team", file, old, "already has a team")
	put(t, filepath.Join(at, "full", "x.txt"), "x")
	refused("a folder with other files", file, filepath.Join(at, "full"), "not the top folder of a git repository")
}

func TestARestoreIntoACloneOverwritesNoBranch(t *testing.T) {
	h, old, file := savedTeam(t)
	h.Close()
	clone := filepath.Join(realDir(t), "clone")
	gitOut(t, realDir(t), "clone", "-q", old, clone)
	gitOut(t, clone, "checkout", "-q", "-b", "mine", "origin/mine")
	put(t, filepath.Join(clone, "other.txt"), "other\n")
	gitOut(t, clone, "add", "other.txt")
	gitOut(t, clone, "commit", "-q", "-m", "other")
	gitOut(t, clone, "checkout", "-q", "main")
	put(t, filepath.Join(clone, "untracked.txt"), "keep")
	mine := gitOut(t, clone, "rev-parse", "mine")

	h2 := otherHub(t)
	out, err := h2.RestoreTeam(file, clone, false)
	if err != nil {
		t.Fatal(err)
	}
	if gitOut(t, clone, "rev-parse", "mine") != mine || gitOut(t, clone, "rev-parse", "rig-roll/restored/mine") != gitOut(t, old, "rev-parse", "mine") {
		t.Error("the clone's branch changed, or the saved one is not beside it")
	}
	if !strings.Contains(strings.Join(out.Notes, " "), "rig-roll/restored/mine") {
		t.Errorf("notes %q", out.Notes)
	}
	if readFile(t, filepath.Join(clone, "untracked.txt")) != "keep" || work(t, clone) != work(t, old) {
		t.Error("the clone's files or the task's folder are not right")
	}

	// The team id is taken now.
	if _, err := h2.RestoreTeam(file, filepath.Join(t.TempDir(), "again"), false); err == nil || !strings.Contains(err.Error(), "already") && !strings.Contains(err.Error(), "here already") {
		t.Errorf("a second restore: %v", err)
	}
}

// A linked team cannot file work into a team that is held: it would stay in
// the old copy of a moved team.
func TestAHeldTeamTakesNoWorkFromALink(t *testing.T) {
	h, _, _ := savedTeam(t)
	if _, err := h.SaveTeam("a", filepath.Join(t.TempDir(), "moved"), true); err != nil {
		t.Fatal(err)
	}
	f := h.Factory("a")
	h.deliver(f, "T-1", factory.Handover{To: "a", ToName: "A", Title: "More", Text: "Do more."}, "")
	if _, ok := f.Item("T-2"); ok {
		t.Error("the held team took the work")
	}
	if got := jsonOf(item(t, f, "T-1")); !strings.Contains(got, "Not sent to A") || !strings.Contains(got, "rig-roll release a") {
		t.Errorf("the task says %s", got)
	}
}

// A clone that fails takes its folder away, so nothing is restored into it.
func TestARestoreIntoAFolderBeingClonedIsRefused(t *testing.T) {
	_, _, file := savedTeam(t)
	other := otherHub(t)
	dir := filepath.Join(realDir(t), "cloned")
	done, err := other.reserve(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer done(false)
	for _, into := range []string{dir, filepath.Join(dir, "sub")} {
		if _, err := other.RestoreTeam(file, into, false); err == nil || !strings.Contains(err.Error(), "cloning into") {
			t.Fatalf("restore into %s: %v", into, err)
		}
	}
	if got := tree(t, dir); got != dir+"\n" || len(other.reg) != 0 {
		t.Fatalf("changed: %q, %d teams", got, len(other.reg))
	}
}
