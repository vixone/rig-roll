package factory

import (
	"slices"
	"strings"
)

// Lines for the Lead that ask nothing of it (token cost design, section 5).
// They start no turn: they wait in state.json (State.HeldNotes) and go in
// front of the Lead's next turn of any kind (leadLoop).

// HeldNote is one such line.
type HeldNote struct {
	Text string `json:"text"`
	// Tasks are the tasks the line names: it is dropped untold once every
	// one of them has ended.
	Tasks []string `json:"tasks"`
	At    string   `json:"at"`
}

// holdNote keeps a line for the Lead's next turn. Call with f.mu held; the
// caller saves the state.
func (f *Factory) holdNote(text string, tasks ...string) {
	if f.member(f.def.Foreman) == nil {
		return
	}
	f.st.HeldNotes = append(f.st.HeldNotes, HeldNote{Text: text, Tasks: tasks, At: now()})
}

// leadHeldNotes is the held lines under their one heading, or "". It empties
// the list. Call with f.mu held.
func (f *Factory) leadHeldNotes() string {
	open := func(id string) bool {
		it := f.find(id) // also when the task is archived
		return it != nil && it.State != "done" && !(it.Run != nil && it.Run.Step == "done") && !inBacklog(it)
	}
	var lines []string
	for _, n := range f.st.HeldNotes {
		if slices.ContainsFunc(n.Tasks, open) {
			lines = append(lines, "- "+n.Text)
		}
	}
	f.st.HeldNotes = nil
	if len(lines) == 0 {
		return ""
	}
	return "For your information, nothing here needs an answer or a tool call:\n" + strings.Join(lines, "\n")
}
