package factory

import (
	"fmt"
	"slices"
	"strings"

	"rigroll/internal/ofs"
)

// A stage waits for its question's answer (T-136). A member asks with
// ask_owner and ends its turn, as the tool tells it to. That turn's last
// words are no hand-over: the stage is not over. So the run keeps the stage
// (Run.Asking) and the copy, waits until none of the stage's questions is
// open, and gives the answers as the stage's next turn. Only a turn that
// leaves no question behind hands over. On Dec 22 a build's "Waiting for
// the Lead's answer on D-164" went to the review as its hand-over, with
// nothing built.
//
// A question belongs to a stage when the copy that works the stage asks it
// on the stage's task (Decision.Stage). Its answer is never steered into a
// running turn: what is said to a message there is only added behind the
// hand-over (member.go). An answer that comes while the asking turn still
// runs waits for its end.

// askStage is the stage a question from m on the task belongs to: the one m
// works for it now, or "". Call with f.mu held.
func (f *Factory) askStage(it *Item, m *Member) string {
	if it == nil || it.Kind != "conversation" || it.Run == nil || it.Run.Step != "work" {
		return ""
	}
	s := f.stageOf(it.Run.Stage)
	if s == nil || s.Worker != m.Name {
		return ""
	}
	if m.Name != f.def.Foreman {
		if f.busy[m.Copy] != it.ID {
			return ""
		}
		return s.Name
	}
	for _, t := range f.st.LeadQueue {
		if t.Running && t.Kind == "stage" && t.Task == it.ID {
			return s.Name
		}
	}
	return ""
}

// stageAsks are the questions of the task's stage whose answer the stage
// has not had yet: open, answered or withdrawn. Call with f.mu held.
func stageAsks(it *Item) []*Decision {
	var out []*Decision
	if it.Run == nil || it.Run.Step != "work" || it.Run.Stage == "" {
		return nil
	}
	for _, d := range it.Decisions {
		if d.Kind == "ask" && d.Stage == it.Run.Stage && !d.Used {
			out = append(out, d)
		}
	}
	return out
}

// newAsks are the stage's questions the turn in flight was not given an
// answer to: the ones the stage must wait for when that turn ends. Call
// with f.mu held.
func newAsks(it *Item) []*Decision {
	var out []*Decision
	for _, d := range stageAsks(it) {
		if !slices.Contains(it.Run.Told, d.ID) {
			out = append(out, d)
		}
	}
	return out
}

// stageTakes says whether a question's answer goes to the member with the
// stage's next turn (or its next brief, when the stage starts again), and
// not as a message. Call with f.mu held.
func stageTakes(it *Item, d *Decision) bool {
	r := it.Run
	return d.Stage != "" && r != nil && r.Step == "work" && r.Stage == d.Stage && it.State != "done" && r.Paused != "closed"
}

// noAsk ends a stage's wait: it was stopped, moved, handed over or starts
// again. The answers it has not had go into its next brief.
func (r *Run) noAsk() {
	r.Asking, r.Told, r.Brief, r.BriefIn, r.BriefPending = false, nil, "", "", false
}

// withBrief is a prompt for m as it is sent: the turn that brings a stage's
// answers also brings the stage's brief when m's session does not have it,
// since a fresh start keeps only a short handover note. Every other prompt
// stays as it is.
func (f *Factory) withBrief(m *Member, task, text string) string {
	if task == "" {
		return text
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[task]
	if it == nil || it.Run == nil || !it.Run.Asking && !it.Run.CutOff || it.Run.Brief == "" || it.Run.BriefIn == m.sess().ID {
		return text
	}
	from := "from what is in the folder"
	if m.sess().Handover != "" {
		from = "from your handover note and " + from
	}
	return text + "\n\nYou are in a fresh session that does not have the stage's brief, so here it is again as it was sent. Do not start over: go on " + from + ".\n\n" + it.Run.Brief
}

// briefGiven notes that m's session has the brief of the task's stage now:
// Pi took a prompt of the stage, which was the brief, brought it along or
// went to a session that has it.
func (f *Factory) briefGiven(m *Member, task string) {
	if task == "" {
		return
	}
	f.mailBriefed(m.Name, task)
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[task]
	if it == nil || it.Run == nil || !it.Run.Fresh || it.Run.BriefIn == m.sess().ID {
		return
	}
	it.Run.BriefIn = m.sess().ID
	f.saveItem(it)
}

// askWait says what a stage waits for between two turns, in the words of
// the task's line, and who must answer: "lead", or "you" when a question
// waits on the owner. Both are empty when it waits for no answer. Call with
// f.mu held.
func askWait(it *Item) (words, who string) {
	if it.Run == nil || !it.Run.Asking || it.Run.Fresh || it.Run.Paused != "" || it.State == "done" {
		return "", ""
	}
	var lead, you, up []string
	for _, d := range stageAsks(it) {
		switch {
		case !d.open():
		case d.To == "lead":
			lead = append(lead, d.ID)
		case d.To == "parent":
			up = append(up, leadOf(d.Up)+"'s answer on "+d.ID)
		default:
			you = append(you, d.ID)
		}
	}
	var parts []string
	if len(you) > 0 {
		who = "you"
		parts = append(parts, "your answer on "+joinAnd(you))
	}
	if len(lead) > 0 {
		if who == "" {
			who = "lead"
		}
		parts = append(parts, "the Lead's answer on "+joinAnd(lead))
	}
	if len(up) > 0 {
		if who == "" {
			who = "lead" // not the owner's
		}
		parts = append(parts, up...)
	}
	if len(parts) == 0 {
		return "", ""
	}
	return "Waiting for " + strings.Join(parts, ", and ") + ".", who
}

// waitForAnswers waits until none of the stage's questions is open. The
// copy stays with the task meanwhile. It reports false when the wait ended
// another way: the task was stopped, closed, paused or moved, or a rebuild
// drains the factory (the task then parks, still waiting, without its
// copy). Call with f.mu held; it is held again on return.
func (f *Factory) waitForAnswers(it *Item) (bool, error) {
	r, gen := it.Run, it.Gen
	for {
		if f.isClosed() {
			return false, errClosed
		}
		if it.State == "done" || it.Run != r || r.Paused != "" || it.Gen != gen || !r.Asking {
			return false, nil
		}
		s, _ := askWait(it)
		if s = f.named(s); s != "" && it.Summary != s {
			it.Summary = s
			f.saveItem(it)
		}
		if f.noStarts() {
			f.parkForDrain(it)
			return false, nil
		}
		if s == "" {
			f.derive(it) // its card may have been withdrawn
			return true, nil
		}
		f.free.Wait()
	}
}

// askAnswer is one question of a stage with its answer, for the member.
func askAnswer(d *Decision, lead string) string {
	if d.Answer == "" || d.Withdrawn {
		return fmt.Sprintf("Your question %s (%q) was closed without an answer. Decide it yourself and say your assumption in the hand-over.", d.ID, d.Question)
	}
	who := "The owner"
	if d.By == "lead" {
		who = lead
	}
	return fmt.Sprintf("%s answered your question %s (%q): %s", who, d.ID, d.Question, answerWord(d.Answer, d.Text))
}

// tellAnswers gives the closed questions of a stage to the turn about to
// start: it notes them on the run (Told) and returns their lines. They count
// as used once that turn has ended well, so a restart gives them again. Call
// with f.mu held.
func tellAnswers(it *Item, lead string) []string {
	it.Run.Told = nil
	var told, lines []string
	for _, d := range stageAsks(it) {
		if d.open() {
			continue // still open: the stage waits for it after this turn
		}
		told = append(told, d.ID)
		if d.Withdrawn && !it.Run.Asking {
			continue // the stage starts again: nothing to say about it
		}
		lines = append(lines, askAnswer(d, lead))
	}
	it.Run.Told = told
	return lines
}

// toldAnswers marks the questions the last turn was given as used. Call
// with f.mu held.
func toldAnswers(it *Item) {
	for _, d := range it.Decisions {
		if d.Kind == "ask" && slices.Contains(it.Run.Told, d.ID) {
			d.Used = true
		}
	}
	it.Run.Told = nil
}

// answersPrompt is the next turn of a stage that waited for its questions.
// withBrief adds the stage's brief when the member's session lacks it. Call
// with f.mu held.
func (f *Factory) answersPrompt(it *Item, s *ofs.Stage, wi *Item, answers []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s\n\nThe stage %q (%s) waited for your question and goes on now.\n\n", it.ID, it.Title, s.Name, wi.ID)
	for _, a := range answers {
		b.WriteString("- " + a + "\n")
	}
	if len(it.Run.Notes) > 0 {
		b.WriteString("\n## Since then\n\n")
		for _, n := range it.Run.Notes {
			b.WriteString(strings.TrimSpace(n) + "\n\n")
		}
	}
	b.WriteString("\nGo on with the stage from where you stopped; its brief still holds. When it is done and checked, end your turn: your last message is the hand-over, as the brief asks for it. If you must ask again, ask and end your turn; the stage waits for that answer too.")
	return b.String()
}

// resumeAsking puts a stage cut by a restart back to waiting for its
// questions, when it has any: it is not briefed a second time. It reports
// whether it did. Call with f.mu held.
func (f *Factory) resumeAsking(it *Item) bool {
	r := it.Run
	if r.Step != "work" || !r.Asking && len(newAsks(it)) == 0 {
		return false
	}
	r.Asking, r.Fresh, r.Told = true, false, nil
	r.Notes = append(r.Notes, "rig-roll restarted and cut your last turn in this stage.")
	// A turn of the Lead for this stage is asked again with the answers.
	f.dropDrivenTurns(it.ID)
	return true
}

// heldCopy is the copy of a stage's member that still has the task from its
// last turn, or nil. Call with f.mu held.
func (f *Factory) heldCopy(it *Item, stage *ofs.Stage) *Member {
	if m := f.copyNamed(it.Run.Members[stage.Worker]); m != nil && m.Name == stage.Worker && f.busy[m.Copy] == it.ID {
		return m
	}
	return nil
}

// answerWord is a card's answer as it reads: Yes, No, or the free text.
func answerWord(answer, text string) string {
	switch answer {
	case "yes":
		return "Yes"
	case "no":
		return "No"
	}
	return text
}
