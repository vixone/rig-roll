package ofs

import (
	"strings"
	"testing"
)

// x-rig-roll.leadRoutes in factory.yaml: ask has the Lead route and report
// every task; rig-roll (or nothing) lets rig-roll take a clear verdict.
func TestLeadRoutesIsRead(t *testing.T) {
	for add, want := range map[string]bool{"": false, "x-rig-roll:\n  leadRoutes: ask\n": true, "x-rig-roll:\n  leadRoutes: rig-roll\n": false} {
		root, _ := withOwn(t, add)
		f, err := Load(root)
		if err != nil {
			t.Fatalf("%q: %v", add, err)
		}
		if f.AskLead != want {
			t.Errorf("%q: AskLead %v", add, f.AskLead)
		}
	}
	root, _ := withOwn(t, "x-rig-roll:\n  leadRoutes: sometimes\n")
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "Set x-rig-roll.leadRoutes to ask") {
		t.Fatalf("a bad value: %v", err)
	}
}
