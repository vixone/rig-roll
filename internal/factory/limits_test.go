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
	if a := args("analyst"); !strings.Contains(a, `"--tools","read,grep,find,ls,message_member,ask_owner,note_add,note_list,note_search,note_remove,send_file,item_update,task_create,task_edit,task_move,task_list,card_answer,task_stop,scale_role,seat_remove,log_search"`) {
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

// A role whose spec asks for extras gets their tools in its Pi arguments
// and RIGROLL_EXTRAS; a role that does not ask gets neither.
func TestExtraToolsGoOnlyToTheRolesThatAskForThem(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement", "reviewer:review")
	w := func(name, front string) {
		os.WriteFile(filepath.Join(DefDir(dir), "workers", name, "worker.md"), []byte("---\n"+front+"---\n## Role\n\nYou work.\n"), 0o644)
	}
	w("analyst", "workerRole: spec\nx-rig-roll:\n  tools: [read, grep, find, ls]\n")
	w("reviewer", "workerRole: review\nx-rig-roll:\n  tools: [read, grep, find, ls]\n  extras: [git, browser, nonsense, checks]\n")
	w("builder", "workerRole: implement\nx-rig-roll:\n  extras: [browser]\n")
	pitest.Use(t)
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, Env: func(string) []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	for _, m := range []string{"analyst", "builder", "reviewer"} {
		f.Say(m, "hello", "")
	}
	args := func(m string) string {
		var b []byte
		waitFor(t, m+" started", func() bool {
			b, err = os.ReadFile(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-"+m+".args.json"))
			return err == nil
		})
		return string(b)
	}
	if a := args("reviewer"); !strings.Contains(a, "seat_remove,log_search,testhub,browser,run_checks,git_view\"") {
		t.Fatalf("reviewer args: %s", a)
	}
	if a := args("analyst"); strings.Contains(a, "testhub") || strings.Contains(a, "git_view") {
		t.Fatalf("the analyst got extras: %s", a)
	}
	if a := args("builder"); strings.Contains(a, `"--tools"`) {
		t.Fatalf("the builder was limited: %s", a)
	}
	env := func(m string) string {
		f.mu.Lock()
		defer f.mu.Unlock()
		return strings.Join(f.memberEnv(f.member(m)), " ")
	}
	if e := env("reviewer"); !strings.Contains(e, "RIGROLL_EXTRAS=browser,checks,git") {
		t.Fatalf("reviewer env: %s", e)
	}
	if e := env("builder"); !strings.Contains(e, "RIGROLL_EXTRAS=browser ") && !strings.HasSuffix(e, "RIGROLL_EXTRAS=browser") {
		t.Fatalf("builder env: %s", e)
	}
	if e := env("analyst"); strings.Contains(e, "RIGROLL_EXTRAS") {
		t.Fatalf("analyst env: %s", e)
	}
	f.mu.Lock()
	pr, pa := f.composePrompt(f.member("reviewer"), f.work), f.composePrompt(f.member("analyst"), f.work)
	f.mu.Unlock()
	if !strings.Contains(pr, "Seeing a page change") || !strings.Contains(pr, "git_view shows") || !strings.Contains(pr, "you run only what those tools run") {
		t.Fatalf("the reviewer's prompt does not explain its tools:\n%s", pr)
	}
	if strings.Contains(pa, "Seeing a page change") || !strings.Contains(pa, "you cannot change files or run commands") {
		t.Fatal("the analyst's prompt changed")
	}
}

// A tool switched off on the Tools page stays off after a restart, extras
// included.
func TestASwitchedOffExtraStaysOffAfterARestart(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement", "reviewer:review")
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "reviewer", "worker.md"),
		[]byte("---\nworkerRole: review\nx-rig-roll:\n  tools: [read]\n  extras: [browser]\n---\n## Role\n\nYou review.\n"), 0o644)
	pitest.Use(t)
	open := func() *Factory {
		f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, Env: func(string) []string { return nil }})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := open()
	off := []string{"browser"}
	if err := f.PatchMember("reviewer", MemberPatch{ToolsOff: &off}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	g := open()
	t.Cleanup(g.Close)
	g.Say("reviewer", "hello", "")
	var b []byte
	waitFor(t, "reviewer started", func() bool {
		var err error
		b, err = os.ReadFile(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-reviewer.args.json"))
		return err == nil
	})
	if a := string(b); !strings.Contains(a, `"--exclude-tools","browser"`) || !strings.Contains(a, "testhub,browser") {
		t.Fatalf("after a restart: %s", a)
	}
}

// The browser extra says how to take and look at pictures, in under 15
// lines; the role files say when a picture is needed and what a fault is.
func TestThePictureRulesLiveInOnePlaceEach(t *testing.T) {
	how := extrasText([]string{"browser"}, "")
	if n := strings.Count(strings.TrimSpace(how), "\n") + 1; n >= 15 {
		t.Fatalf("the browser text has %d lines", n)
	}
	for _, w := range []string{"Seeing a page change", "1440", "narrowest width", "open with read", "Look at each picture", "\"no fault\"", "list every screenshot"} {
		if !strings.Contains(how, w) {
			t.Errorf("the browser text lacks %q:\n%s", w, how)
		}
	}
	faults := []string{"cut off or covered", "text running out of its box", "uneven spacing or alignment", "a sideways scrollbar", "a sign or button the task removed still showing"}
	for _, w := range faults {
		if strings.Contains(how, w) {
			t.Errorf("the fault %q belongs in the role files, not the browser text", w)
		}
	}
	for _, file := range []string{
		"../../factory/workers/builder/worker.md", "../../factory/workers/reviewer/worker.md",
		"../../templates/starter/workers/builder/worker.md", "../../templates/starter/workers/reviewer/worker.md",
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		want := append([]string{"with read"}, faults...)
		if strings.HasPrefix(file, "../../factory") {
			want = append(want, "1440 pixels", "narrowest width")
		}
		for _, w := range want {
			if !strings.Contains(s, w) {
				t.Errorf("%s lacks %q", file, w)
			}
		}
	}
}
