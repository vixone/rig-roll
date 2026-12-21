package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
)

func TestReadOnlySeatsGetAnAllowlist(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "analyst", "worker.md"),
		[]byte("---\nworkerRole: spec\nx-rig-roll:\n  tools: [read, grep, find, ls]\n---\n## Role\n\nYou plan.\n"), 0o644)
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, Env: func(string) []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.Say("analyst", "hello", "")
	f.Say("builder", "hello", "")
	args := func(m string) string {
		var b []byte
		waitFor(t, m+" started", func() bool {
			b, err = os.ReadFile(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-"+m+".args.json"))
			return err == nil
		})
		return string(b)
	}
	if a := args("analyst"); !strings.Contains(a, `"--tools","read,grep,find,ls,message_member,ask_owner,note_add,note_list,note_remove,send_file,item_update,task_create,task_edit,task_move,task_list,card_answer,task_stop,scale_role,seat_remove"`) {
		t.Fatalf("analyst args: %s", a)
	}
	if a := args("builder"); strings.Contains(a, `"--tools"`) {
		t.Fatalf("the builder was limited: %s", a)
	}
	f.mu.Lock()
	task := filepath.Join(f.dir, "tasks", "T-1")
	pa, pb, pc := f.composePrompt(f.member("analyst"), task), f.composePrompt(f.member("builder"), task), f.composePrompt(f.member("lead"), f.work)
	f.mu.Unlock()
	if !strings.Contains(pa, "Your tools only read") || strings.Contains(pb, "Your tools only read") {
		t.Fatal("the read-only note is wrong")
	}
	if !strings.Contains(pa, "Work only in "+task) {
		t.Fatal("the worktree boundary is missing")
	}
	if !strings.Contains(pc, "Work only in the worktree the brief names, and outside a task in "+f.work) {
		t.Fatal("the shared worktree's boundary is missing")
	}
}

func TestTemplatesLetOnlyTheBuilderWrite(t *testing.T) {
	for _, tpl := range []string{"../../templates/starter", "../../templates/debug", "../../factory"} {
		f := loadDef(t, tpl)
		for name, w := range f.Workers {
			if got, want := writes(extOf(w).Tools), w.Role == "implement"; got != want {
				t.Errorf("%s: %s writes=%v", tpl, name, got)
			}
		}
	}
}

func loadDef(t *testing.T, dir string) *ofs.Factory {
	t.Helper()
	f, err := ofs.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
