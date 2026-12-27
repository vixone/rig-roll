package factory

import (
	"fmt"
	"slices"
	"sort"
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

// itemIDs are the ids of the items keep takes (nil takes all), in the order of
// their numbers. Needs f.mu held.
func (f *Factory) itemIDs(keep func(*Item) bool) []string {
	var ids []string
	for id, it := range f.items {
		if keep == nil || keep(it) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	return ids
}

// trimAndWake drops the oldest events once there are too many and tells every
// reader that there is something new. Needs l.mu held.
func (l *eventLog) trimAndWake() {
	if len(l.events) > keepEvents {
		l.events = append([]Event(nil), l.events[len(l.events)-keepEvents/2:]...)
	}
	for c := range l.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

// restartAll has every member start its Pi again when it is next idle and
// asked something. Needs f.mu held.
func (f *Factory) restartAll() {
	for _, o := range f.members {
		o.mu.Lock()
		o.needRestart = true
		o.mu.Unlock()
	}
}

// PictureTypes are the picture files a model is shown, by extension.
var PictureTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

// heldWord starts the line of a task that is held: the line is read by this
// word (place.go, side.go). heldSpend is that line at the daily spend limit.
const (
	heldWord  = "Held"
	heldSpend = heldWord + ": today's spend limit is reached. Raise it in Settings, Spend, or answer the card."
)
