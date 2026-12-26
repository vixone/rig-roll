package web

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// T-269: a recheck the Lead or the owner asks for sends a clash to the
// Builder, also when the task's tries to fix one are used up.
func TestAnAskedRecheckSendsAClashBackWithTheTriesUsedUp(t *testing.T) {
	count := filepath.ToSlash(filepath.Join(t.TempDir(), "count"))
	fix := pitest.NewGate(t)
	rules := append([]pitest.Rule{
		// Its brief holds the fix's words too, so it comes first.
		{Match: "Review the conflict resolution", Reply: "Fine.\nVERDICT: ready"},
		{Match: "rig-roll found that", Reply: "Resolved.", Until: fix.File, Write: &pitest.Write{Path: "parser.txt", Text: "resolved\n"}},
	}, toCard...)
	e := startSelf(t, &fakeUpdater{}, rules...)
	f := mergeCard(t, e, "echo run >> '"+count+"'; echo checked")
	ran := func() int {
		b, _ := os.ReadFile(count)
		return bytes.Count(b, []byte("\n"))
	}
	old := ""
	// The first two use up the tries (factory.ConflictRounds).
	for i, who := range []string{"lead", "owner", "lead", "owner"} {
		var card *factory.Decision
		wait(t, "a new merge card with its check", func() bool {
			it, _ := f.Item("T-1")
			card = nil
			for _, d := range it.Decisions {
				if d.Kind == "merge" && d.ID != old && !d.Withdrawn && d.Answer == "" && d.Check != nil {
					card = d
				}
			}
			return card != nil && !it.Checking
		})
		old = card.ID
		os.WriteFile(filepath.Join(f.Project, "parser.txt"), fmt.Appendf(nil, "base %d\n", i), 0o644)
		git(t, f.Project, "add", "parser.txt")
		git(t, f.Project, "commit", "-q", "-m", "merged meanwhile")
		before := ran()
		if who == "lead" {
			code, said := e.tool("other", "lead", "team_task", map[string]any{"action": "recheck", "id": "T-1", "reason": "newer work came in"})
			if code != 200 || !strings.Contains(said, "went back to its Builder") {
				t.Fatalf("%d, %s: %d %s", i, who, code, said)
			}
		} else if resp, b := e.do("POST", "/api/f/other/items/T-1/check", e.origin(), nil, nil); resp.StatusCode != 200 {
			t.Fatalf("%d, %s: %d %s", i, who, resp.StatusCode, b)
		}
		it, _ := f.Item("T-1")
		if it.Lane != "build" || it.Checking || ran() != before {
			t.Fatalf("%d, %s: lane %s, checking %v, checks %d (was %d)", i, who, it.Lane, it.Checking, ran(), before)
		}
		for _, d := range it.Decisions {
			if d.ID == old && (!d.Withdrawn || d.Answer != "") {
				t.Fatalf("%d, %s: old card %+v", i, who, d)
			}
		}
		clashes := 0
		for _, b := range it.Blocks {
			if strings.HasPrefix(b.Text, "Clash with work merged meanwhile") && strings.Contains(b.Text, "conflicts in parser.txt. Sending it back to") {
				clashes++
			}
		}
		if clashes != i+1 {
			t.Fatalf("%d, %s: %d clash lines", i, who, clashes)
		}
		fix.Next()
	}
}
