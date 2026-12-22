package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// shellTeam: a Lead that reads and asks for the extra shell; a builder
// limited to reading without it.
func shellTeam(t *testing.T) string {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "lead", "worker.md"),
		[]byte("---\nworkerRole: foreman\nx-rig-roll:\n  tools: [read, grep, find, ls]\n  extras: [git, shell]\n---\n## Role\n\nYou lead.\n"), 0o644)
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "builder", "worker.md"),
		[]byte("---\nworkerRole: implement\nx-rig-roll:\n  tools: [read, grep, find, ls]\n---\n## Role\n\nYou build.\n"), 0o644)
	return dir
}

// A worker whose spec asks for shell gets Pi's bash in its --tools and a
// scratch folder of its own; a worker without it gets neither. Each
// command the Lead runs shows in its chat as a tool call with the command.
func TestTheShellExtraGivesBash(t *testing.T) {
	dir := shellTeam(t)
	pitest.Use(t, pitest.Rule{Match: "clone it", Reply: "cloned", Tools: []map[string]any{{"name": "bash", "args": map[string]any{"command": "git clone https://example.com/x.git .rig-roll/lead-scratch/x"}}}})
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	f.Say("lead", "clone it", "")
	f.Say("builder", "hello", "")
	if a := piArgs(t, dir, "lead"); !strings.Contains(a, `,git_view,bash"`) {
		t.Fatalf("the Lead's --tools lack bash: %s", a)
	}
	if a := piArgs(t, dir, "builder"); strings.Contains(a, "bash") {
		t.Fatalf("the builder got bash: %s", a)
	}
	if fi, err := os.Stat(filepath.Join(dir, ".rig-roll", "lead-scratch")); err != nil || !fi.IsDir() {
		t.Fatalf("no scratch folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".rig-roll", "builder-scratch")); err == nil {
		t.Fatal("the builder got a scratch folder")
	}
	f.mu.Lock()
	env := strings.Join(f.memberEnv(f.member("lead")), " ")
	f.mu.Unlock()
	if !strings.Contains(env, "RIGROLL_EXTRAS=git,shell") {
		t.Fatalf("the Lead's env: %s", env)
	}
	waitFor(t, "the command in the Lead's chat", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, ".rig-roll", "logs", "agents", eventsName("lead", monthOf(""))))
		return strings.Contains(string(b), `"tool":"bash"`) && strings.Contains(string(b), "git clone https://example.com/x.git")
	})
}

// Each of the three Lead files asks for shell, so each Lead's prompt names
// the shell, its scratch folder and the one rule sentence (ShellRule), and
// keeps "another member of the team makes the changes". The Builder's
// prompt has none of it.
func TestEveryLeadIsToldWhatItsShellIsFor(t *testing.T) {
	for _, file := range []string{
		"../../factory/workers/lead/worker.md",
		"../../templates/starter/workers/lead/worker.md",
		"../../templates/debug/workers/lead/worker.md",
	} {
		t.Run(file, func(t *testing.T) {
			lead, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			dir := project(t, linear, "analyst:spec", "builder:implement")
			os.WriteFile(filepath.Join(DefDir(dir), "workers", "lead", "worker.md"), lead, 0o644)
			pitest.Use(t)
			f := openTeam(t, dir)
			t.Cleanup(f.Close)
			f.mu.Lock()
			pl, pb := f.composePrompt(f.member("lead"), f.work), f.composePrompt(f.member("builder"), f.work)
			f.mu.Unlock()
			scratch := filepath.Join(dir, ".rig-roll", "lead-scratch")
			rule := fmt.Sprintf(ShellRule, scratch)
			for _, w := range []string{rule, "bash", scratch, "another member of the team makes the changes", "you do not change the project's files"} {
				if !strings.Contains(pl, w) {
					t.Errorf("the Lead's prompt lacks %q:\n%s", w, pl)
				}
			}
			if strings.Contains(pl, "Your tools only read") {
				t.Errorf("a Lead with a shell is told its tools only read")
			}
			if strings.Contains(pb, "Your shell") || strings.Contains(pb, "lead-scratch") {
				t.Errorf("the builder is told about the shell:\n%s", pb)
			}
		})
	}
}

// The rule says what the shell is for, where to work, and that changes go
// through a task.
func TestTheShellRuleSaysWhatItIsFor(t *testing.T) {
	for _, w := range []string{"looking things up", "fetching what the repository does not hold", "running checks", "scratch folder %s", "never into a checkout or a worktree", "commits, merges and pushes go through a task", "another member of the team makes the changes"} {
		if !strings.Contains(ShellRule, w) {
			t.Errorf("ShellRule lacks %q", w)
		}
	}
	if strings.Count(ShellRule, "%") != 1 {
		t.Error("ShellRule takes exactly the scratch folder")
	}
}
