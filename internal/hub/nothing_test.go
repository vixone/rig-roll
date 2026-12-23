package hub

import (
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A sends to B and B to C; B's Lead finds nothing to do.
func TestNothingToDoIsSaidInBothTasksAndGoesNoFurther(t *testing.T) {
	for name, withGit := range map[string]bool{"git": true, "no git": false} {
		t.Run(name, func(t *testing.T) {
			h, a, b := twoFactories(t, withGit,
				pitest.Rule{Match: "NOTHING TO DO: <reason>", Reply: "NOTHING TO DO: the parser is not ours."},
				pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
				pitest.Rule{Match: "Write a short report", Reply: "Report: the parser is done."},
			)
			if _, err := h.Create(CreateRequest{Name: "C", Project: defined(t, withGit)}); err != nil {
				t.Fatal(err)
			}
			c := h.Factory("c")
			link(t, h, "a", "b", false)
			link(t, h, "b", "c", false)
			a.Say("lead", "Build the parser", "")
			if withGit {
				var card string
				waitFor(t, "the merge card", func() bool {
					for _, d := range item(t, a, "T-1").Decisions {
						if d.Kind == "merge" {
							card = d.ID
						}
					}
					return card != ""
				})
				if err := a.Answer(card, "yes", ""); err != nil {
					t.Fatal(err)
				}
			}
			waitFor(t, "the sender's line", func() bool { return said(item(t, a, "T-1"), "B T-1 had nothing to do: the parser is not ours.") })
			got := item(t, b, "T-1")
			if got.State != "done" || got.Summary != "Nothing to do: the parser is not ours." || !said(got, got.Summary) {
				t.Fatalf("B's task = %s %q", got.State, got.Summary)
			}
			time.Sleep(150 * time.Millisecond)
			if _, ok := c.Item("T-1"); ok {
				t.Fatal("work ended as nothing to do was passed on")
			}
			if said(got, "Sent to C") {
				t.Fatal("B says it sent the work on")
			}
		})
	}
}
