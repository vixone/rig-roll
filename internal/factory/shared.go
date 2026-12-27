package factory

import "slices"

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
