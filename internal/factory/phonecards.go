package factory

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Cards on the owner's phone (8.11): what the phone is sent for each card
// that waits on him, and what became of one it was sent.

// PhoneCard is an open card that waits on the owner.
type PhoneCard struct {
	ID, Item string // the card, and the item it is on
	Task     string // the task it is about, with its title; "" for none
	Kind     string // who asks, or what about
	Question string
	// Why, Yes and No are "" on a card raised before they were.
	Why, Yes, No string
	Facts        []string
	Words        bool // it takes the owner's own words, besides Yes and No
}

// PhoneCards are the cards that wait on the owner, oldest first: every open
// card, also a second one of a task, but none the Lead holds. A merge card
// waits until its running check has ended.
func (f *Factory) PhoneCards() []PhoneCard {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []PhoneCard
	for _, c := range f.openCards() {
		it, d := c.item, c.d
		if d.To != "" || d.Kind == "merge" && it.Checking {
			continue
		}
		kind := d.Kind
		if d.Crew != nil {
			kind = d.Crew.Kind
		}
		p := PhoneCard{ID: d.ID, Item: it.ID, Kind: f.cardKind(d), Question: d.Question, Why: d.Why, Yes: d.Yes, No: d.No, Facts: slices.Clone(d.Evidence), Words: kind != "retro" && kind != "look" && kind != "schedule" && kind != "cap"}
		if t := f.conversationOf(it.ID); t != nil {
			p.Task = strings.TrimSpace(t.ID + " " + t.Title)
		}
		if d.Kind == "merge" {
			p.Facts = append(p.Facts, mergeFacts(d)...)
		}
		out = append(out, p)
	}
	return out
}

// mergeFacts says how a merge card's check went and how its criteria stand.
func mergeFacts(d *Decision) []string {
	var out []string
	switch c := d.Check; {
	case c == nil: // the card's evidence says why nothing ran
	case c.Error != "":
		out = append(out, "The check could not be run: "+c.Error)
	case c.OK:
		out = append(out, "Check passed: "+c.Command)
	default:
		out = append(out, fmt.Sprintf("Check failed: %s (exit %d)", c.Command, c.Code))
	}
	for i, c := range d.Criteria {
		out = append(out, fmt.Sprintf("Criterion %d, %s: %s", i+1, cmp.Or(c.Mark, "not judged"), c.Text))
	}
	return out
}

// cardKind is the short name of a card. Call with f.mu held.
func (f *Factory) cardKind(d *Decision) string {
	switch d.Kind {
	case "crew":
		of := &Decision{Kind: d.Crew.Kind}
		if of.Kind == "ask" {
			return d.Crew.Name + " asks"
		}
		return d.Crew.Name + ": " + f.cardKind(of)
	case "merge":
		if d.Failed {
			return "Merge failed"
		}
		return "Merge"
	case "ask":
		return "Question from " + f.memberName(d.From)
	case "talk":
		return "Team talk paused"
	case "plan":
		return "Plan"
	case "goal":
		return "Goal's end"
	case "pieces":
		return "Goal paused"
	case "cap":
		return "Spending cap"
	case "spend":
		return "Spend limit"
	case "link":
		return "Pass work on"
	case "fold":
		return "Team change"
	case "damaged":
		return "Damaged files"
	case "branches":
		return "Unmerged branches"
	case "diverged", "refused":
		return "Not sent"
	case "look":
		return "Old tasks"
	case "approve":
		return f.named("The Lead asks")
	case "retro":
		return "Retro proposal"
	case "schedule":
		return "Schedule switched off"
	}
	return "Decision from " + title(f.def.Foreman)
}

// phoneCard is card id on an item, nil when it is not kept. A task that went
// to the archive is read from there. Call with f.mu held.
func (f *Factory) phoneCard(item, id string) *Decision {
	it := f.items[item]
	if it == nil {
		it = f.readArchived(item)
	}
	var d *Decision
	if it != nil {
		for _, x := range it.Decisions {
			if x.ID == id {
				d = x
			}
		}
	}
	return d
}

// PhoneCardQuestion is what card id on an item asks, "" when it is not kept.
func (f *Factory) PhoneCardQuestion(item, id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d := f.phoneCard(item, id); d != nil {
		return d.Question
	}
	return ""
}

// PhoneCardEnd says whether card id on an item is still open, and if not
// what became of it.
func (f *Factory) PhoneCardEnd(item, id string) (end string, open bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := f.phoneCard(item, id)
	switch {
	case d == nil:
		return "This card is closed.", false
	case d.Withdrawn:
		why := "the task was stopped"
		if d.Text == "Moved by hand" {
			why = "the task was moved by hand"
		} else if d.By == "rig-roll" && d.Text != "" {
			why = d.Text
		}
		return "Closed, not answered: " + why + ".", false
	case d.Answer == "":
		return "", true
	}
	who := "You answered: "
	switch {
	case d.ByName != "":
		who = d.ByName + " answered: "
	case d.By == "lead":
		who = f.named("The Lead answered: ")
	case d.By == "auto" || d.Auto:
		who = "Auto mode answered: "
	}
	said := answerWord(d.Answer, d.Text)
	if d.Kind == "retro" && d.Answer == "no" && d.Text != "" {
		said = "No. " + d.Text
	}
	return who + said, false
}
