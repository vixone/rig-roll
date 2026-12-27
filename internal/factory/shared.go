package factory

// tell writes rig-roll's note to the owner on the task. Needs f.mu held.
func (it *Item) tell(text string) {
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
}
