package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestOnlyInDockerEveryPromptSaysWhereTheMemberRuns(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t)
	f := open(t, dir)
	for _, container := range []bool{false, true} {
		for _, m := range []string{"lead", "builder", "reviewer"} {
			f.mu.Lock()
			f.opt.Container = container
			p := f.composePrompt(f.member(m), f.work)
			f.mu.Unlock()
			for _, want := range []string{"Docker container", "no sudo", "rustup", "npm install -g", "pip install", "go install", "Your project's folder and /projects are kept", "ask the owner", "RIGROLL_PACKAGES", "RIGROLL_SETUP", "docker compose up --build -d"} {
				if strings.Contains(p, want) != container {
					t.Errorf("container %v, %s: %q in the prompt: %v", container, m, want, !container)
				}
			}
		}
	}
}
