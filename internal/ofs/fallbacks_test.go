package ofs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// x-rig-roll.modelFallbacks is read; a rule for a model of another
// provider than Anthropic, or a bad percent, is a problem.
func TestModelFallbacksAreRead(t *testing.T) {
	load := func(add string) (*Factory, error) {
		root := tree(t, map[string]string{"builder": "workerRole: implement\n"})
		b, _ := os.ReadFile(filepath.Join(root, "factory.yaml"))
		os.WriteFile(filepath.Join(root, "factory.yaml"), append(b, add...), 0o644)
		return Load(root)
	}
	f, err := load("x-rig-roll:\n  modelFallbacks:\n    - model: anthropic/claude-fable-5-2\n      fallback: anthropic/claude-opus-5-5\n      percent: 95\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.ModelFallbacks) != 1 || f.ModelFallbacks[0] != (ModelFallback{"anthropic/claude-fable-5-2", "anthropic/claude-opus-5-5", 95}) {
		t.Fatalf("rules %+v", f.ModelFallbacks)
	}
	for add, want := range map[string]string{
		"x-rig-roll:\n  modelFallbacks:\n    - model: openai/gpt-5\n      fallback: anthropic/claude-opus-5-5\n":                                   "only for Anthropic",
		"x-rig-roll:\n  modelFallbacks:\n    - model: anthropic/claude-fable-5-2\n      fallback: anthropic/claude-opus-5-5\n      percent: 120\n": "from 1 to 100",
		"x-rig-roll:\n  modelFallbacks: fable\n": "a list of rules",
	} {
		if _, err := load(add); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", add, err)
		}
	}
}
