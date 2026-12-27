package factory

import "errors"

// SayOnly gives the owner's words about a task to the Lead and moves nothing:
// no restart, no carrying on and no reopening, also on a task that is done or
// stopped. The Board's panel sends so for a task nobody works on.
func (f *Factory) SayOnly(member, text, about string, files []string, marks []int) error {
	if about == "" || member != f.Lead() {
		return errors.New("Only words to the Lead about a task leave it where it is.")
	}
	_, err := f.sayIn(LaneWaiting, member, text, about, files, marks, false, true)
	return err
}

// ended says whether nothing more is done on the task unless it is moved.
func ended(it *Item) bool { return it.Lane == LaneDone || it.Lane == LaneStopped }

// lateAnswer marks what a member says on an ended task in answer to such
// words, so lastFrom does not take it for the report of the work. Call with
// f.mu held.
func lateAnswer(it *Item, b *Block) {
	if b.Who == "you" || b.Who == "rig-roll" || !ended(it) {
		return
	}
	for i := len(it.Blocks) - 1; i >= 0; i-- {
		if v := it.Blocks[i]; v.Who == "you" {
			b.AfterEnd = v.AfterEnd
			return
		}
	}
}
