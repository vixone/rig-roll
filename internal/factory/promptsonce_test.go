package factory

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// Every phrase aloneText replaces or looks for is still in the text rig-roll
// writes for a Lead with members: a phrase that went or changed would leave
// an agent alone with the words meant for a team.
func TestEveryPhraseATeamOfOneReplacesIsStillWritten(t *testing.T) {
	var all []string
	for _, front := range []string{
		// Only reads, with every extra and neither web search nor impeccable.
		"tools: [read, grep, find, ls]\n  extras: [git, design, web]",
		// The same with a shell, as the templates' Leads have it.
		"tools: [read, grep, find, ls]\n  extras: [shell, design]",
	} {
		fakeOwnerPi(t, false, false)
		dir := project(t, linear, "analyst:spec", "builder:implement")
		os.WriteFile(filepath.Join(DefDir(dir), "workers", "lead", "worker.md"),
			[]byte("---\nworkerRole: foreman\nx-rig-roll:\n  "+front+"\n---\n## Role\n\nYou lead.\n"), 0o644)
		pitest.Use(t)
		f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, Container: true, Env: func(string) []string { return nil }})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(f.Close)
		f.mu.Lock()
		for _, auto := range []bool{true, false} {
			f.st.Config.Auto = auto
			all = append(all, f.composePrompt(f.member("lead"), f.work))
		}
		f.mu.Unlock()
	}
	text := strings.Join(all, "\n\n")
	olds := []string{", " + strings.Join(WebToolNames, ", "), "\n## What you can do\n"}
	for i := 0; i < len(alonePairs); i += 2 {
		olds = append(olds, alonePairs[i])
	}
	for _, old := range olds {
		if !strings.Contains(text, old) {
			t.Errorf("no prompt says %q", old)
		}
	}
	src, err := os.ReadFile("alone.go")
	if err != nil {
		t.Fatal(err)
	}
	starts := regexp.MustCompile(`strings\.HasPrefix\(p, "([^"]*)"\)`).FindAllStringSubmatch(string(src), -1)
	if len(starts) < 5 {
		t.Fatalf("alone.go looks for %d paragraphs", len(starts))
	}
	for _, m := range starts {
		if !strings.Contains("\n\n"+text, "\n\n"+m[1]) {
			t.Errorf("no paragraph starts %q", m[1])
		}
	}
}
