package factory

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// Agentic access parity: whatever the owner can do to a team on the page,
// the Lead can do with a tool. The table of actions is in
// internal/web/actions.go; this file holds what the factory needs for it:
// the approve card for actions that need the owner's Yes, the Lead's
// answer on any card, and the Lead's versions of the owner's own changes,
// which say "the Lead" instead of "you" and give the Lead's reason.

// Action names the factory itself checks in Config.LeadFree. The web
// table uses the same names.
const (
	ActMoney = "settings.money" // the daily limit and the slow-down point; spend cards
	ActLinks = "hub.links"      // links to other teams; link cards
	ActMerge = "card.merge"     // Yes on a merge card
	ActSkill = "skill.propose"  // a skill from the internet; always asks, and the page offers to read it
)

// LeadMay says whether the owner lets the Lead do an action that needs
// approval without asking ("The Lead may do without asking").
func (f *Factory) LeadMay(action string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st.Config.LeadFree[action]
}

// LeadDid puts one line in the team's activity about something the Lead
// did, with its reason, for the owner to see.
func (f *Factory) LeadDid(text string) {
	f.emit(Event{Kind: "note", Member: f.def.Foreman, Text: text})
	f.changed()
}

// leadMayAnswer says whether the Lead may answer card d. Without any, only
// a member's question the Lead holds in auto mode (card_answer). With any
// (team_card), every card the owner could answer, except an approve card,
// which is the owner's own Yes on something the Lead asked, a proposal of
// the Lead's own retro, the branches that were never merged, and, unless the
// owner lets the Lead, cards about money or other teams and Yes on a merge.
// Call with f.mu held.
func (f *Factory) leadMayAnswer(d *Decision, answer string, any bool) error {
	switch {
	case d.Kind == "crew": // another team's card (parentcards.go)
		if d.Crew.Owner && yesIsOwners(d.Crew.Kind, answer) {
			return errOwnersYes
		}
		if !any && d.To != "lead" {
			return errors.New(f.named("This card is not waiting on the Lead. To answer it for the owner anyway, use team_card (action answer, with a reason)."))
		}
	case d.Kind == "plan":
		return errors.New("This card starts a goal's pieces and spends the owner's money, so you cannot answer it. Only the owner answers it, or the Lead of the team that gave the goal.")
	case d.Kind == "goal":
		return errors.New("This card says a goal's end still fails after your try. Only the owner answers it, in auto mode too.")
	case d.Kind == "cap":
		return errors.New("This card says a goal reached its spending cap. Only the owner answers it, in auto mode too.")
	case d.Kind == "pieces":
		return errors.New("This card says a goal's split may be bad. Only the owner answers it, in auto mode too.")
	case d.Kind == "approve":
		return errors.New("This card asks the owner to approve something you asked for. Only the owner answers it; you are told when they do.")
	case d.Kind == "link" && d.Handover != nil && d.Handover.Owner:
		return errors.New("This card takes work from a server into a team on this computer. Only the owner answers it, in auto mode too.")
	case d.Kind == "retro":
		return errors.New("This card is a proposal of your own retro. Only the owner answers it, in auto mode too.")
	case d.Kind == "branches":
		return errors.New("This card deletes work that was never merged. Only the owner answers it, in auto mode too.")
	case d.Kind == "refused":
		return errors.New("This card is about the git address refusing the merged work. Only the owner answers it, in auto mode too.")
	case d.Kind == "diverged" && answer != "yes":
		return errors.New("On this card you may only say Yes, which merges and sends. Turning sending off or naming another branch is the owner's: pass the card on.")
	case !any:
		if d.Kind != "ask" && !(d.Kind == "merge" && d.Failed) || d.To != "lead" {
			return errors.New(f.named("This card is not waiting on the Lead. To answer it for the owner anyway, use team_card (action answer, with a reason)."))
		}
	case d.Kind == "spend" && !f.st.Config.LeadFree[ActMoney]:
		return errors.New(f.named("This card is about the daily spend limit, which stays the owner's: only the owner answers it. The owner can let you with \"Change the daily limit and the slow-down point\" under \"The Lead may do without asking\" in Settings."))
	case d.Kind == "merge" && answer == "yes" && !d.Failed && !f.st.Config.LeadFree[ActMerge]:
		// Yes on a failed merge card only tries again a merge already
		// approved.
		return errors.New(f.named("Yes on a merge card changes the owner's checkout, so it stays the owner's; auto mode says Yes by itself when the check passed and the branch does not go into main. You may say No or Other. The owner can let you with \"Say Yes on merge cards\" under \"The Lead may do without asking\" in Settings."))
	case d.Kind == "link" && !f.st.Config.LeadFree[ActLinks]:
		return errors.New(f.named("This card passes work on to another team, which stays the owner's: only the owner answers it. The owner can let you with \"Links to other teams\" under \"The Lead may do without asking\" in Settings."))
	}
	return nil
}

// LeadAnswer is the Lead's answer on any open card, as the owner could give
// it on the page (team_card answer). confirm is the second Yes to a merge
// whose check failed.
func (f *Factory) LeadAnswer(card, answer, text string, confirm bool, plan ...PlanAnswer) (string, error) {
	card = strings.TrimSpace(card)
	answer = strings.ToLower(strings.TrimSpace(answer))
	if err := f.answerCard("lead", true, card, answer, text, confirm, plan...); err != nil {
		if errors.Is(err, ErrCheckFailed) {
			return "", errors.New("The check on this branch failed. Answer again with confirm true to merge it anyway.")
		}
		return "", err
	}
	return "Answered " + card + ".", nil
}

// LeadPass passes a card on to the owner (team_card pass): a card the Lead
// holds in auto mode goes to the owner with the Lead's reason; any other
// card waits on the owner already.
func (f *Factory) LeadPass(card, reason string) (string, error) {
	card = strings.TrimSpace(card)
	f.mu.Lock()
	_, d := f.findDecision(card)
	held := d != nil && d.Answer == "" && d.To == "lead"
	whom := "the owner"
	if d != nil {
		whom = whoAnswers(d)
	}
	f.mu.Unlock()
	if d == nil {
		return "", fmt.Errorf("There is no decision %s.", card)
	}
	if !held {
		if d.Answer != "" || d.Withdrawn {
			return "", errors.New("This card is not open any more.")
		}
		return card + " waits on " + whom + " already.", nil
	}
	if strings.TrimSpace(reason) == "" {
		return "", errors.New("Say why the owner must decide this: hand a card on only with a reason.")
	}
	return f.CardAnswer(f.def.Foreman, card, "owner", reason)
}

// AskApproval raises an approve card for an action the Lead asked for that
// needs the owner's Yes. The same action with the same args while its card
// is open gives back that card. On Yes rig-roll runs the action
// (Options.OnApprove) and tells the Lead what came of it; on No or Other it
// runs nothing and tells the Lead. Auto mode never answers these cards.
func (f *Factory) AskApproval(action, question, reason, args string, evidence []string) (string, error) {
	question, reason = strings.TrimSpace(question), strings.TrimSpace(reason)
	f.mu.Lock()
	for _, c := range f.openCards() {
		if c.d.Kind == "approve" && c.d.Action == action && sameCall(c.d.Args, args) {
			whom := whoAnswers(c.d)
			f.mu.Unlock()
			return fmt.Sprintf("This waits on %s already, on card %s (%s). Do not ask again; you are told when they answer.", whom, c.d.ID, c.item.ID), nil
		}
	}
	id := f.nextID("C")
	ask := f.named("The Lead asks: ") + strings.TrimRight(question, ".?") + "?"
	it := &Item{ID: id, Kind: "team", Member: f.def.Foreman, Title: ask, State: "open", Created: now()}
	ev := append([]string{f.named("The Lead's reason: ") + strings.TrimRight(reason, ".") + "."}, evidence...)
	ev = append(ev, f.named("Yes: rig-roll does it now and tells the Lead. No: nothing is done."))
	d := &Decision{Kind: "approve", Action: action, Args: args, Question: ask, Evidence: ev}
	f.items[id] = it
	it.Blocks = append(it.Blocks, Block{Who: f.def.Foreman, To: "you", Text: d.Question + " Reason: " + reason, At: now()})
	f.raiseCard(it, d)
	did, up := d.ID, ""
	if d.To == "parent" {
		up = leadOf(d.Up)
	}
	f.mu.Unlock()
	if up != "" {
		f.LeadDid(f.Named("The Lead asks ") + up + " to approve: " + question + " (" + did + "). Reason: " + reason)
		return fmt.Sprintf("This needs a Yes, so rig-roll put it to %s, who answers for the owner, on card %s (%s). Nothing is done until it is answered; you are told then. Do not ask again, and do not answer that card.", up, did, id), nil
	}
	f.LeadDid(f.Named("The Lead asks you to approve: ") + question + " (" + did + "). Reason: " + reason)
	return fmt.Sprintf("This needs the owner's Yes, so rig-roll put it to them on card %s (%s). Nothing is done until they answer; you are told then. Do not ask again, and do not answer that card.", did, id), nil
}

// sameCall says whether two calls ask for the same thing: the same
// arguments, whatever reason the Lead gave.
func sameCall(a, b string) bool {
	if a == b {
		return true
	}
	var x, y map[string]any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	delete(x, "reason")
	delete(y, "reason")
	return reflect.DeepEqual(x, y)
}

// approved is what an answer on an approve card does, outside the lock.
func (f *Factory) approved(item, card, action, args, question, answer, text, who string) func() {
	return func() {
		var line string
		switch answer {
		case "yes":
			var out string
			err := errors.New("rig-roll cannot run this action here.")
			if action == criteriaAction {
				out, err = f.approvedCriteria(args) // criteria.go
			} else if f.opt.OnApprove != nil {
				out, err = f.opt.OnApprove(f, action, args)
			}
			if err != nil {
				line = fmt.Sprintf("%s said Yes to %s (%s), but it did not work: %s", who, card, question, err.Error())
			} else {
				line = fmt.Sprintf("%s said Yes to %s (%s). Done: %s", who, card, question, out)
			}
		case "no":
			line = fmt.Sprintf("%s said No to %s (%s). Nothing was done.", who, card, question)
		default:
			line = fmt.Sprintf("%s answered %s (%s) with: %s. Nothing was done.", who, card, question, text)
		}
		f.mu.Lock()
		if it := f.items[item]; it != nil {
			for _, d := range it.Decisions {
				if d.ID == card {
					d.Result = line
				}
			}
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: line, At: now()})
			it.Summary = line
			f.saveItem(it)
		}
		f.mu.Unlock()
		f.TellLead("[" + item + "] " + line)
		f.changed()
	}
}

// WorkingOn says which copy of a role (or the copy named) is at work now
// and on what, for the guard that keeps a Lead from breaking a running
// stage without saying so. Empty when none is.
func (f *Factory) WorkingOn(name string) (copy, task string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ms []*Member
	if r := f.role(name); r != nil {
		ms = r.copies
	} else if m := f.copyNamed(name); m != nil {
		ms = []*Member{m}
	}
	for _, m := range ms {
		if f.copyBusy(m) {
			return m.displayName(), f.busy[m.Copy]
		}
	}
	return "", ""
}

// StageFor names the first stage of the blueprint the role works, or "".
func (f *Factory) StageFor(role string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stageFor(role)
}

func (f *Factory) stageFor(role string) string {
	if f.def.Blueprint == nil {
		return ""
	}
	for _, s := range f.def.Blueprint.Root.Stages {
		if s.Worker == role {
			return s.Name
		}
	}
	return ""
}

// StopBy ends the current turn of a member, as Stop does, with who in the
// note ("the Lead").
func (f *Factory) StopBy(name, who string) error {
	f.mu.Lock()
	var ms []*Member
	if r := f.role(name); r != nil {
		ms = append(ms, r.copies...)
	} else if m := f.copyNamed(name); m != nil {
		ms = append(ms, m)
	}
	f.mu.Unlock()
	if len(ms) == 0 {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	var first error
	for _, m := range ms {
		if !m.runsOrOpens() {
			continue
		}
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: Title(who) + " stopped this member."})
		if err := m.stop(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// FreshStartBy starts a fresh session for a member the Lead names, after
// the step under way if it works (asked.go). The handover note takes a turn
// of the member's own, so it runs on its own and the Lead is told if it
// fails.
func (f *Factory) FreshStartBy(name, why string) error {
	m := f.ChatMember(name)
	if m == nil {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	go func() {
		if err := m.request(Want{Kind: "fresh", Why: "the Lead asked for it: " + strings.TrimRight(why, "."), Lead: true}); err != nil {
			f.TellLead(m.displayName() + " could not start fresh: " + err.Error())
		}
	}()
	return nil
}

// CompactBy is Compact asked by the Lead, who is told if it fails later.
func (f *Factory) CompactBy(name, instructions string) error {
	m := f.ChatMember(name)
	if m == nil {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	return m.request(Want{Kind: "compact", Instructions: instructions, Lead: true})
}

// SetItemStateBy is SetItemState, with who ("you" or "the Lead") and the
// reason in the lines the owner reads.
func (f *Factory) SetItemStateBy(id, state, who, reason string) error {
	if who == "you" || who == "" {
		return f.SetItemState(id, state)
	}
	f.mu.Lock()
	it := f.items[id]
	if it == nil {
		err := f.noItem("item", id)
		f.mu.Unlock()
		return err
	}
	if err := retroCard(it); err != nil {
		f.mu.Unlock()
		return err
	}
	if state == "done" && it.Kind == "conversation" && it.State != "done" && !stoppable(it) && !f.isActive(id) {
		if err := f.ownersInBacklog(it); err != nil {
			f.mu.Unlock()
			return err
		}
		f.closeTask(it, who, reason)
		f.mu.Unlock()
		f.wakeEngine()
		f.changed()
		return nil
	}
	if state == "open" && it.Kind == "conversation" {
		defer f.mu.Unlock()
		if it.Lane == LaneDone {
			return errDone(id)
		}
		if inBacklog(it) {
			return errBacklog(id)
		}
		if it.State != "done" && !f.stuckOf(it) {
			return fmt.Errorf("%s is open already.", id)
		}
		how := "Reopened by " + who
		if r := strings.TrimRight(strings.TrimSpace(reason), "."); r != "" {
			how += ": " + r
		}
		if err := f.backInLine(it, how+"."); err != nil {
			return err
		}
		defer f.wakeEngine()
		return nil
	}
	f.mu.Unlock()
	if state == "done" && stoppable(it) {
		return f.stopTask(id, who, reason)
	}
	return f.SetItemState(id, state)
}

// SetBoundsBy is SetBounds with who in the Scaling note ("the Lead:
// reason").
func (f *Factory) SetBoundsBy(role string, lowest, highest int, who string) error {
	return f.setBounds(role, lowest, highest, who)
}

// MemberName is a role's or copy's name as the page shows it.
func (f *Factory) MemberName(name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.roleOf(name); r != "" && f.copyNamed(name) == nil {
		return f.memberName(r)
	}
	return f.memberName(name)
}
