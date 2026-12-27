package factory

import (
	"fmt"
	"strings"
)

// A merge git refuses (T-130). Only a No on the merge card ends a task
// unmerged, and a clash goes back to the Builder (conflict.go). Any other
// failure — a git error, a checkout that is not a working tree, a lock —
// leaves the task in Merging with its branch, and opens a merge card marked
// Failed with what git said: Yes tries the merge again, No ends the task
// unmerged, Other sends it back to the Builder with the words given. In
// auto mode the card is held for the Lead like T-124's cards (a card turn);
// auto mode never answers it by itself.

// failedCard is the card for a merge git refused. Call with f.mu held.
func (f *Factory) failedCard(it *Item, said string) *Decision {
	r := it.Run
	builder := "the Builder"
	if s := f.implementStage(); s != nil {
		builder = f.heldName(it, s)
	} else if f.alone() {
		builder = f.memberName(f.def.Foreman)
	}
	d := &Decision{
		Kind:     "merge",
		Failed:   true,
		Criteria: r.Criteria,
		Question: fmt.Sprintf("Git did not merge %s into %s. Try the merge again?", it.Branch, r.Base),
		Evidence: []string{
			said,
			"Nothing was merged and the branch " + it.Branch + " is kept.",
			"Yes tries the merge again (fix what git said first). No leaves it unmerged and ends the task. Other sends it back to " + builder + " with your words.",
		},
	}
	d.Evidence = append(d.Evidence, checkoutEvidence(r)...)
	return d
}

// mergeFailed keeps a task whose merge git refused in Merging, with a
// failed merge card. In auto mode raise holds the card for the Lead and
// queues its card turn (cardturn.go). Call with f.mu held.
func (f *Factory) mergeFailed(it *Item, err error) {
	said := strings.TrimSpace(err.Error())
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "The merge did not happen and nothing was changed. " + said, At: now()})
	f.raise(it, f.failedCard(it, said))
}

// failedOther sends a task back to the Builder after Other on a failed
// merge card. It reports false when there is no Builder's stage; the
// caller then restarts the run. Call with f.mu held.
func (f *Factory) failedOther(it *Item, d *Decision) bool {
	s := f.implementStage()
	if s == nil {
		return false
	}
	r := it.Run
	r.Notes = append(r.Notes, "Git refused to merge the branch ("+firstLine(d.Evidence[0])+"), and the answer on the merge card was:\n"+d.Text)
	f.advance(it, "work", s.Name)
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "Sent back to " + f.heldName(it, s) + " after the merge failed.", At: now()})
	return true
}
