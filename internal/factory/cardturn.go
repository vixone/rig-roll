package factory

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Cards in auto mode (T-124). With auto mode on, the owner expects no card
// to wait on him unless only he can answer it. A card rig-roll cannot
// answer by itself (a merge card whose check failed or is missing, one with
// a warning, a limit past auto mode's count) and which the Lead may answer
// (leadMayAnswer) is held for the Lead (Decision.To "lead") and gets a Lead
// turn of its own at once, kind card. The Lead settles it: runs the check
// again, sends the task back in its own words, says No, or hands the card
// to the owner with a reason (Decision.Passed), after which it waits on the
// owner as before. Approve cards, a member's question (held in AskOwner)
// and cards the owner keeps for himself stay with the owner. On Dec 22 a
// merge card waited seven hours for the Lead's next turn, with seven tasks
// behind it.

// holdForLead holds a card that has just come to wait on the owner for the
// Lead, when auto mode is on and the Lead may answer it, and queues its
// turn. It says whether it did. Call with f.mu held, after d is on the item
// with its id.
func (f *Factory) holdForLead(it *Item, d *Decision) bool {
	if !f.st.Config.Auto || f.shut || d.To != "" || d.Passed || d.Answer != "" || d.Withdrawn {
		return false
	}
	if ownerKeeps(d.Kind) || f.member(f.def.Foreman) == nil || f.leadMayAnswer(d, settleWith(d.Kind), true) != nil {
		return false
	}
	d.To = "lead"
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: f.def.Foreman, At: now(),
		Text: "Auto mode is on, so " + d.ID + f.named(" goes to the Lead to settle: ") + d.Question})
	it.Summary = f.named("Waiting on the Lead: ") + d.Question
	f.queueCardTurn(it, d)
	return true
}

// ownerKeeps says whether cards of a kind stay with the owner in auto mode
// whatever the Lead may answer: the owner's own Yes on something the Lead
// asked (approve), a member's question (AskOwner holds it for the Lead
// itself), the plan of a goal (plan: it is about money, and the Lead never
// answers it; in auto mode rig-roll itself does, autoAnswer) and its pause (pieces), its spending cap (cap), a task moved to
// the owner by hand or by the watchdog (hand,
// lane), a change to the team (fold), the list of damaged files (damaged),
// a retro's proposal (retro), the branches that were never merged
// (branches), the old tasks of a team with no Lead (look), a schedule that
// switched itself off (schedule), and a git address that refused the merged
// work (refused): that takes a key or a permission.
func ownerKeeps(kind string) bool {
	switch kind {
	case "plan", "goal", "pieces", "cap", "approve", "ask", "hand", "lane", "fold", "damaged", "retro", "branches", "look", "schedule", "refused":
		return true
	}
	return false
}

// cardHeld says whether card id is open and held for the Lead. Call with
// f.mu held.
func (f *Factory) cardHeld(id string) bool {
	_, d := f.findDecision(id)
	return d != nil && d.Answer == "" && !d.Withdrawn && d.To == "lead"
}

// queueCardTurn puts a turn for a held card in the Lead's queue, unless one
// waits for it already. Call with f.mu held.
func (f *Factory) queueCardTurn(it *Item, d *Decision) {
	if f.leadWait == nil || f.shut {
		return
	}
	for _, t := range f.st.LeadQueue {
		if t.Card == d.ID && !t.Running {
			t.Prompt = f.cardPrompt(it, d) // the newest check result
			return
		}
	}
	t := &LeadTurn{ID: f.nextID("L"), Task: it.ID, Kind: "card", Card: d.ID, Prompt: f.cardPrompt(it, d), At: now()}
	f.st.LeadQueue = append(f.st.LeadQueue, t)
	f.saveState()
	f.leadChanged(it.ID)
	f.kickLead()
}

// cardPrompt is the Lead's turn on a held card: the card, its question,
// its evidence, the check, and what the Lead can do. Call with f.mu held.
func (f *Factory) cardPrompt(it *Item, d *Decision) string {
	if d.Crew != nil {
		return f.crewPrompt(it, d) // another team's card (parentcards.go)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%s] Card %s waits on you: %s\n", it.ID, d.ID, d.Question)
	if it.Title != "" {
		fmt.Fprintf(&b, "Task: %s\n", it.Title)
	}
	if len(d.Evidence) > 0 {
		b.WriteString("Evidence:\n")
		for _, e := range d.Evidence {
			b.WriteString("- " + e + "\n")
		}
	}
	back, inWords := "to the Builder", "to the team in your own words"
	if f.alone() {
		back, inWords = "to work", "to work in your own words"
	}
	if d.Failed {
		// A merge git refused (mergefail.go): no check to read.
		fmt.Fprintf(&b, "\nGit refused the merge, so nothing was merged and the branch is kept. You can:\n")
		fmt.Fprintf(&b, "- try again once what git said is fixed (or it was passing): team_card action answer, card %s, answer yes.\n", d.ID)
		fmt.Fprintf(&b, "- send the task back %s: team_card action answer, card %s, answer other, text saying what to fix.\n", back, d.ID)
		fmt.Fprintf(&b, "- say No: team_card action answer, card %s, answer no. It is not merged and its branch is kept.\n", d.ID)
		fmt.Fprintf(&b, "- hand it to the owner: team_card action pass, card %s, with a reason the owner reads, when only the owner can fix it (a setting in the owner's checkout).\n", d.ID)
		b.WriteString("Settle it now.")
		return b.String()
	}
	merge := d.Kind == "merge"
	if merge {
		b.WriteString("\n" + checkWordsOf(it, d, f.st.Config.Check, filepath.Join(f.convDir(it.ID), "check.txt")) + "\n")
	}
	fmt.Fprintf(&b, "\nAuto mode is on and rig-roll could not answer this card by itself, so it is yours to settle; it does not wait on the owner. You can:\n")
	if merge {
		fmt.Fprintf(&b, "- run the check again: team_task action recheck, id %s. Its new result comes to you in a turn of its own.\n", it.ID)
		fmt.Fprintf(&b, "- send the task back %s: team_card action answer, card %s, answer other, text saying what to fix.\n", inWords, d.ID)
		fmt.Fprintf(&b, "- say No: team_card action answer, card %s, answer no. It is not merged and its branch is kept.\n", d.ID)
	} else if d.Kind == "diverged" {
		fmt.Fprintf(&b, "- merge their commits and send: team_card action answer, card %s, answer yes. No and another branch stay the owner's.\n", d.ID)
	} else {
		fmt.Fprintf(&b, "- answer it: team_card action answer, card %s, answer yes, no, or other with your own words in text.\n", d.ID)
	}
	fmt.Fprintf(&b, "- hand it to the owner: team_card action pass, card %s, with a reason the owner reads. Do this only when the owner alone can decide it.\n", d.ID)
	if merge && f.leadMayAnswer(d, "yes", true) != nil {
		b.WriteString("Yes on a merge card stays the owner's: if this should be merged as it is, hand it on and say why.\n")
	} else if merge {
		b.WriteString("The owner lets you say Yes on merge cards: team_card action answer, answer yes (confirm true to merge past a failed check).\n")
	}
	b.WriteString("Settle it now; after a recheck, settle it in the turn that brings the new result.")
	return b.String()
}

// checkWordsOf is the check's result on a merge card, or why there is
// none, for the Lead. file is where a run's output is kept.
func checkWordsOf(it *Item, d *Decision, command, file string) string {
	c := d.Check
	switch {
	case it.Checking:
		return "The check is running now; its result comes to you when it ends."
	case c == nil && command == "":
		return "The check: no check command is set for this team, so nothing was run."
	case c == nil && it.CheckStopped:
		return "The check: a restart stopped it before it ended, so there is no result."
	case c == nil:
		return "The check: it was not run on this branch (no branch to check)."
	case c.Error != "":
		return fmt.Sprintf("The check `%s` could not be run: %s", c.Command, c.Error)
	case c.OK:
		return strings.TrimSpace(fmt.Sprintf("The check `%s` passed in %.0f s. %s", c.Command, c.Seconds, c.Note))
	}
	out := strings.TrimSpace(c.Output)
	// A leading "…" is check.go's own cut.
	cut := strings.HasPrefix(out, "…")
	if len(out) > 2000 {
		out, cut = "…"+strings.ToValidUTF8(out[len(out)-2000:], ""), true
	}
	s := fmt.Sprintf("The check `%s` failed (exit %d).", c.Command, c.Code)
	if cut {
		// check.txt is cut too past checkKeep: do not promise all of it.
		s += " Only the end of its output is shown here, so earlier failures may be missing. More of it is in " + file
	} else {
		s += " Its output is also in " + file
	}
	if out != "" {
		s += " The end of its output:\n```\n" + out + "\n```"
	}
	return s
}
