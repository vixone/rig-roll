package main

import (
	"os"
	"slices"
	"testing"
)

// The tests make factories in temporary folders, which a rig-roll in Docker
// refuses: a team working on rig-roll in Docker runs them natively all the
// same.
func init() {
	os.Unsetenv("RIGROLL_DOCKER")
	os.Unsetenv("RIGROLL_SOURCE")
}

func TestKeptFolders(t *testing.T) {
	for _, c := range []struct {
		docker, source string
		want           []string
	}{
		{"", "", nil},
		{"", "/rig-roll", nil},
		{"1", "", []string{"/projects"}},
		{"1", "/rig-roll", []string{"/projects", "/rig-roll"}},
	} {
		t.Setenv("RIGROLL_DOCKER", c.docker)
		t.Setenv("RIGROLL_SOURCE", c.source)
		if got := keptFolders(); !slices.Equal(got, c.want) {
			t.Errorf("RIGROLL_DOCKER=%q RIGROLL_SOURCE=%q: %v, want %v", c.docker, c.source, got, c.want)
		}
	}
}
