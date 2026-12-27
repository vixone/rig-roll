package factory

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// tell writes rig-roll's note to the owner on the task. Needs f.mu held.
func (it *Item) tell(text string) {
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
}

// open: the card still waits for its answer.
func (d *Decision) open() bool { return d.Answer == "" && !d.Withdrawn }

// openCard is an open card of one of these kinds, on any task, if there is
// one. Needs f.mu held.
func (f *Factory) openCard(kinds ...string) (*Item, *Decision) {
	for _, it := range f.items {
		for _, d := range it.Decisions {
			if d.open() && slices.Contains(kinds, d.Kind) {
				return it, d
			}
		}
	}
	return nil, nil
}

// daysWords is a limit of whole days as people read it: "30 days".
func daysWords(d time.Duration) string { return fmt.Sprintf("%d days", d/dayLong) }

// thousands is a limit as people read it: "4,000".
func thousands(n int) string {
	if n < 1000 {
		return strconv.Itoa(n)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}

// hasAll says whether text, in any case, holds every one of want (lower case).
func hasAll(text string, want []string) bool {
	text = strings.ToLower(text)
	return !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(text, w) })
}

// ended says whether the task is over: no criteria or edit reaches it now.
func (it *Item) ended() bool {
	return it.State == "done" || it.Run == nil || it.Run.Step == "done" || it.Run.Paused == "closed"
}

// stageWorkers are the members the blueprint's stages name. Needs f.mu held.
func (f *Factory) stageWorkers() map[string]bool {
	named := map[string]bool{}
	if f.def.Blueprint != nil {
		for _, s := range f.def.Blueprint.Root.Stages {
			named[s.Worker] = true
		}
	}
	return named
}
