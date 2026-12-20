package main

import "testing"

// TestTemplatesLoad checks that every template built into the binary is a
// valid factory definition with a Lead and a blueprint.
func TestTemplatesLoad(t *testing.T) {
	t.Setenv("RIGROLL_HOME", t.TempDir())
	h, err := newHub("")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, tp := range h.Templates() {
		got[tp.ID] = len(tp.Roles)
		if tp.Roles[0] != "lead" || tp.Blurb == "" {
			t.Errorf("%s: roles %v, blurb %q", tp.ID, tp.Roles, tp.Blurb)
		}
	}
	if got["starter"] != 4 || got["debug"] != 3 || got["rig-roll"] != 4 {
		t.Fatalf("templates: %v", got)
	}
}
