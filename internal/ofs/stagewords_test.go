package ofs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A stage's displayName, description, inputs and outputs are read, for the
// stage brief (T-121).
func TestAStagesOwnWordsAreRead(t *testing.T) {
	root := tree(t, map[string]string{"builder": "workerRole: implement\n"})
	p := filepath.Join(root, "factory.yaml")
	b, _ := os.ReadFile(p)
	s := strings.Replace(string(b), "      prompt: Build it.\n", "      displayName: Build the change\n      description: Writes the code.\n      inputs: The plan.\n      outputs: The commits made.\n      prompt: Build it.\n", 1)
	os.WriteFile(p, []byte(s), 0o644)
	f, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	st := f.Blueprint.Root.Stages[0]
	if st.DisplayName != "Build the change" || st.Description != "Writes the code." || st.Inputs != "The plan." || st.Outputs != "The commits made." {
		t.Fatalf("stage %+v", st)
	}
}
