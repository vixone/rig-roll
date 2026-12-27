package hub

// Handing a task to a linked team (design 8.3). A link of the kind "hand"
// carries only what the Lead hands over. Where a handed task stands is saved
// with it (factory.Away); one loop acts on that alone, so a restart goes on
// from there and nothing is sent twice.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/platform"
	"rigroll/internal/worktree"
)

// handEvery is how often handed tasks are looked at when nothing changes.
const handEvery = 3 * time.Second

// canTake says why work cannot go from one team to the other, or nil.
func (h *Hub) canTake(from, to *factory.Factory) error {
	if err := from.HandsWork(); err != nil {
		return err
	}
	if err := to.HandsWork(); err != nil {
		return err
	}
	if !worktree.SameRepo(from.Project, to.Project) {
		return fmt.Errorf("The folder of %s is not a clone of %s's repository. Work can be handed only between clones of one repository.", h.nameOf(to.ID, to.Name), h.nameOf(from.ID, from.Name))
	}
	return nil
}

// handPair checks the two teams of a new link that hands work over.
func (h *Hub) handPair(fromID, toID string) error {
	pair := [2]*factory.Factory{}
	for i, id := range []string{fromID, toID} {
		f, why := h.running(id)
		if f == nil {
			return errors.New(strings.TrimSpace(h.nameOf(id, id) + " is missing or could not start. " + why))
		}
		pair[i] = f
	}
	return h.canTake(pair[0], pair[1])
}

// linkByID is a link as it is now.
func (h *Hub) linkByID(id string) (Link, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if i := h.linkIndexLocked(id); i >= 0 {
		return h.links[i], true
	}
	return Link{}, false
}

// Hand gives tasks of a team, or a new goal that first becomes a task there,
// to a team it has a "hand" link to, and says where each one is.
func (h *Hub) Hand(fromID, team string, ids []string, title, goal string, noMerge ...bool) (string, error) {
	h.handMu.Lock()
	defer h.handMu.Unlock()
	from, why := h.running(fromID)
	if from == nil {
		return "", errors.New(strings.TrimSpace("That team is missing or could not start. " + why))
	}
	team, goal = strings.TrimSpace(team), strings.TrimSpace(goal)
	var link Link
	var teams []string // the Lead learns their names from a refusal
	for _, l := range h.Links() {
		if l.From != fromID || l.When != "hand" {
			continue
		}
		teams = append(teams, h.nameOf(l.To, l.To))
		if l.To == team || strings.EqualFold(h.nameOf(l.To, l.To), team) {
			link = l
		}
	}
	name := h.nameOf(link.To, link.To)
	switch {
	case link.ID == "" && len(teams) == 0:
		return "", errors.New("This team has no link that hands work over. The owner makes one with team_links or on the Factories page.")
	case link.ID == "" && team == "":
		return "", fmt.Errorf("Say which team. This team can hand work to: %s.", strings.Join(teams, ", "))
	case link.ID == "":
		return "", fmt.Errorf("There is no link that hands work from this team to %q. It can hand work to: %s.", team, strings.Join(teams, ", "))
	case len(ids) == 0 && goal == "":
		return "", errors.New("Name the tasks to hand over, or give a goal.")
	case len(ids) > 0 && goal != "":
		return "", errors.New("Name the tasks to hand over or give a goal, not both.")
	}
	if to, _ := h.running(link.To); to != nil {
		if err := h.canTake(from, to); err != nil {
			return "", err
		}
	}
	var once []string // a task named twice goes once
	for _, id := range ids {
		if id = strings.TrimSpace(id); !slices.Contains(once, id) {
			once = append(once, id)
		}
	}
	ids = once
	// Every task is checked before the first one goes.
	for _, id := range ids {
		chain, err := from.CanHand(id)
		if err != nil {
			return "", err
		}
		if slices.Contains(chain, link.To) {
			return "", fmt.Errorf("%s came from %s, so it cannot go back there.", id, name)
		}
		if len(noMerge) > 0 {
			if err := from.CanMark(id, noMerge[0]); err != nil {
				return "", err
			}
		}
	}
	if len(noMerge) > 0 && goal != "" {
		if err := from.CanMark("", noMerge[0]); err != nil {
			return "", err
		}
	}
	newAway := func() factory.Away {
		a := factory.Away{Key: platform.RandomHex(8), Link: link.ID, Team: link.To, Name: name, Status: factory.AwaySending}
		if link.Ask {
			a.Status = factory.AwayAsking
		}
		return a
	}
	if goal != "" {
		if strings.TrimSpace(title) == "" {
			title = goal
		}
		ids = []string{from.HandGoal(title, goal, newAway())}
	} else {
		for _, id := range ids {
			// A task tried again: what the other team had of it stops first.
			if old, ok := from.AwayOf(id); ok && old.Status != factory.AwayBack && !h.stopTheirs(from, id, old) {
				return "", fmt.Errorf("%s could not be stopped at %s yet. Try again in a moment.", id, old.Name)
			}
			if err := from.Hand(id, newAway()); err != nil {
				return "", err
			}
		}
	}
	var said []string
	for _, id := range ids {
		if len(noMerge) > 0 { // it goes along (handSend) and holds here
			if _, err := from.Mark(from.Named("the Lead"), id, noMerge[0]); err != nil {
				return "", err
			}
		}
		h.handStep(from, id)
		a, ok := from.AwayOf(id)
		switch {
		case !ok:
			said = append(said, id+" was not handed over.")
		case a.Status == factory.AwayAsking:
			said = append(said, "A card asks the owner before "+id+" goes to "+name+".")
		case a.Trouble != "":
			said = append(said, id+" is not with "+name+" yet: "+a.Trouble)
		case a.Task != "":
			said = append(said, id+" is with "+name+" as "+a.Task+".")
		default:
			said = append(said, id+" is going to "+name+".")
		}
	}
	h.notify()
	return strings.Join(said, " "), nil
}

func (h *Hub) kickHanded() { poke(h.handKick) }

// loop runs round now, at each kick and every so often, until the hub closes.
func (h *Hub) loop(every time.Duration, kick <-chan struct{}, round func()) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		round()
		select {
		case <-kick:
		case <-t.C:
		case <-h.ctx.Done():
			return
		}
	}
}

// poke asks a loop for a round now, without waiting for it.
func poke(kick chan<- struct{}) {
	select {
	case kick <- struct{}{}:
	default:
	}
}

func (h *Hub) handRound() {
	teams := h.allFactories()
	defer h.teamWords(teams) // teamwords.go
	defer h.cardsUp(teams)   // cardsup.go
	for _, f := range teams {
		if f.Held() {
			continue // the old copy of a moved team
		}
		for _, id := range f.Aways() {
			if h.ctx.Err() != nil {
				return
			}
			h.handMu.Lock()
			h.handStep(f, id)
			h.handMu.Unlock()
		}
	}
}

// handStep does the next thing for one handed task. Call with handMu held.
func (h *Hub) handStep(from *factory.Factory, id string) {
	a, ok := from.AwayOf(id)
	if !ok {
		return
	}
	trouble := func(why string) {
		from.SetAway(id, a.Key, func(x *factory.Away) { x.Trouble = why })
	}
	switch a.Status {
	case factory.AwayAsking:
		h.handAsk(from, id, a, trouble)
	case factory.AwaySending:
		h.handSend(from, id, a, trouble)
	case factory.AwayThere:
		h.handWatch(from, id, a, trouble)
	case factory.AwayReturning:
		h.handReturn(from, id, a, trouble)
	case factory.AwayCancel:
		if h.stopTheirs(from, id, a) {
			from.ClearAway(id, a.Key)
		}
	}
}

// handAsk raises the card that asks first, or acts on its answer.
func (h *Hub) handAsk(from *factory.Factory, id string, a factory.Away, trouble func(string)) {
	l, live := h.linkByID(a.Link)
	if !live {
		from.Unhand(id, a.Key, "Not handed to "+a.Name+": the link was removed.")
		return
	}
	if a.Card == "" {
		title, _ := from.HandedRequest(id)
		q := fmt.Sprintf("Hand %s to %s's Lead? Your instruction: %s", id, a.Name, l.Prompt)
		ev := []string{id + ": " + title, "Its work comes back here for review, check and one merge card.", "Yes hands it over. No keeps it here. Your own words go along as a note."}
		card, err := from.RaiseLinkCard(id, q, ev, factory.Handover{Link: a.Link, To: a.Team, ToName: a.Name, Hand: a.Key})
		if err != nil {
			trouble("Could not ask whether to hand this to " + a.Name + ": " + err.Error())
			return
		}
		from.SetAway(id, a.Key, func(x *factory.Away) { x.Card = card })
		return
	}
	switch answer, text := from.LinkAnswer(id, a.Card); answer {
	case "":
	case "yes", "other":
		from.SetAway(id, a.Key, func(x *factory.Away) {
			x.Status = factory.AwaySending
			if answer == "other" {
				x.Note = text
			}
		})
	default:
		from.Unhand(id, a.Key, "Not handed to "+a.Name+".")
	}
}

// handedFrame is rig-roll's fixed words around a task handed over.
const handedFrame = `The team %s handed you its task %s. Do all that it asks.

The owner linked these two teams with this instruction:
%s

If %[1]s should know something, write to its Lead with message_member (to "%[1]s"); only a Lead can.

Your branch starts from their newest work. When you are done your branch goes back to them, and they review, check and merge it: nothing is merged here. If there is nothing to change, say why in your report.`

// handSend gives the other team the branch to start from and the task.
func (h *Hub) handSend(from *factory.Factory, id string, a factory.Away, trouble func(string)) {
	there := func(task string) {
		from.SetAway(id, a.Key, func(x *factory.Away) { x.Status, x.Task, x.Trouble, x.Told = factory.AwayThere, task, "", "" })
	}
	to, why := h.running(a.Team)
	if to != nil {
		if task := to.HandedTask(a.Key); task != "" { // sent before a restart
			there(task)
			return
		}
	}
	l, live := h.linkByID(a.Link)
	switch {
	case !live:
		if h.stopTheirs(from, id, a) {
			from.Unhand(id, a.Key, "Not handed to "+a.Name+": the link was removed.")
		}
		return
	case to == nil:
		trouble(strings.TrimSpace("Could not send this to " + a.Name + ": that team is missing or could not start. " + why))
		return
	case to.Held():
		trouble("Not sent to " + a.Name + ". " + factory.HeldSaid(a.Team))
		return
	}
	fail := func(err error) { trouble("Could not send this to " + a.Name + ": " + err.Error()) }
	if err := h.canTake(from, to); err != nil {
		fail(err)
		return
	}
	cur, err := worktree.Current(from.Project)
	if err != nil {
		fail(err)
		return
	}
	base := "rig-roll/handed/" + from.ID + "-" + id + "-" + a.Key
	from.SetAway(id, a.Key, func(x *factory.Away) { x.Base = base })
	if err := worktree.FetchFrom(to.Project, from.Project, cur, base); err != nil {
		fail(err)
		return
	}
	commit, err := worktree.Head(to.Project, "refs/heads/"+base)
	if err != nil {
		fail(err)
		return
	}
	from.SetAway(id, a.Key, func(x *factory.Away) { x.Commit = commit })

	it, ok := from.Item(id)
	if !ok {
		return
	}
	var chain []string
	if it.Origin != nil {
		chain = append(chain, it.Origin.Chain...)
	}
	fromName := h.nameOf(from.ID, from.Name)
	title, req := from.HandedRequest(id)
	text := fmt.Sprintf(handedFrame, fromName, id, l.Prompt)
	if a.Note != "" {
		text += "\n\nThe owner adds: " + a.Note
	}
	if it.NoMerge {
		text += "\n\nIt is not for merging: they keep it on its branch and never merge it."
	}
	text += "\n\nWhat was asked:\n" + req
	h.tellParents(to.ID) // its first card finds us
	task, err := to.OpenHanded(text, fmt.Sprintf("From %s %s: %s", fromName, id, title),
		factory.Origin{Factory: from.ID, FactoryName: fromName, Task: id, Chain: append(chain, from.ID), Project: from.Project, Key: a.Key, Handed: true, Base: base, NoMerge: it.NoMerge})
	if err != nil {
		fail(err)
		return
	}
	there(task)
}

// handWatch reads how far the other team is.
func (h *Hub) handWatch(from *factory.Factory, id string, a factory.Away, trouble func(string)) {
	to, why := h.running(a.Team)
	if to == nil {
		trouble(strings.TrimSpace(a.Name + " is missing or could not start. " + why))
		return
	}
	theirs := a.Name + " " + a.Task
	t, ok := to.TheirTask(a.Task, a.Key)
	comeBack := func() {
		from.GoalMoved(id, a.Key, t.Goal, true)
		from.SetAway(id, a.Key, func(x *factory.Away) { x.Status, x.Trouble, x.Told = factory.AwayReturning, "", "" })
	}
	switch {
	case !ok:
		trouble(theirs + " is not there any more.")
	case t.Ended == factory.EndHandedBack:
		n, _, err := worktree.Ahead(to.Project, t.Branch, a.Base)
		switch {
		case t.Branch == "" || err == nil && (n == 0 || t.Nothing != ""):
			why := t.Nothing
			if why == "" {
				why = firstLine(t.Report)
			}
			trouble(theirs + " had nothing to do: " + why)
		case err != nil:
			trouble("Could not read the work of " + theirs + ": " + err.Error())
		default:
			comeBack()
		}
	case t.Ended == factory.EndListed:
		comeBack() // a list and no branch
	case t.Ended == factory.EndNothingBuilt:
		trouble(theirs + " had nothing to do. " + t.Summary)
	case t.At == factory.LaneStopped:
		trouble(theirs + " was stopped. " + t.Summary)
	case t.At == factory.LaneDone:
		trouble(theirs + " was closed. " + t.Summary)
	case to.Held():
		trouble(theirs + " is held. " + factory.HeldSaid(a.Team))
	default:
		card := ""
		if t.Asks {
			card = "a card there waits for your answer"
		} else if t.AsksUp {
			card = "a card there waits on your Lead"
			if from.PassedOn(to.ID) {
				card = "a card there waits for your answer"
			}
		}
		where := goalWords(t, card)
		from.GoalMoved(id, a.Key, t.Goal, false)
		from.SetAway(id, a.Key, func(x *factory.Away) { x.Where, x.Trouble, x.Told = where, "", "" })
	}
}

// goalWords is where a task stands in the team that has it: its lane or the
// card that waits there, and for a goal how far it is.
func goalWords(t factory.Theirs, card string) string {
	g := t.Goal
	switch {
	case g == nil && card == "":
		return t.LaneName
	case g == nil:
		return card
	}
	words := g.Words
	if card == "" && g.Card {
		card = "a card there waits for an answer"
	}
	if card != "" {
		words += ", " + card
	}
	if g.Why != "" {
		words += ". " + strings.TrimSuffix(g.Why, ".")
	}
	return words
}

// handReturn fetches their branch and lets the task go on here, or takes the
// list of a clean-up.
func (h *Hub) handReturn(from *factory.Factory, id string, a factory.Away, trouble func(string)) {
	to, why := h.running(a.Team)
	if to == nil {
		trouble(strings.TrimSpace("Could not get the work back: " + a.Name + " is missing or could not start. " + why))
		return
	}
	fail := func(err error) { trouble("Could not get the work back from " + a.Name + ": " + err.Error()) }
	t, ok := to.TheirTask(a.Task, a.Key)
	if !ok {
		fail(errors.New(a.Task + " is not there any more."))
		return
	}
	if t.Ended == factory.EndListed {
		if err := from.HandListed(id, a.Key, t.List, t.Summary); err != nil {
			fail(err)
			return
		}
		worktree.DeleteUnmerged(to.Project, a.Base, a.Commit)
		h.notify()
		return
	}
	branch := a.Branch
	if branch == "" {
		branch = from.NewBranch(id)
		from.SetAway(id, a.Key, func(x *factory.Away) { x.Branch = branch })
	}
	tip, err := worktree.Head(to.Project, "refs/heads/"+t.Branch)
	if err != nil {
		fail(err)
		return
	}
	// git does not fetch into a branch that is checked out, which it is when
	// rig-roll stopped half way through taking it.
	if have, err := worktree.Head(from.Project, "refs/heads/"+branch); err != nil || have != tip {
		if err := worktree.FetchFrom(from.Project, to.Project, t.Branch, branch); err != nil {
			fail(err)
			return
		}
	}
	if err := from.HandBack(id, a.Key, t.Report); err != nil {
		fail(err)
		return
	}
	// Their branches have served: a failure leaves one behind, no more.
	worktree.DeleteUnmerged(to.Project, t.Branch, tip)
	worktree.DeleteUnmerged(to.Project, a.Base, a.Commit)
	h.notify()
}

// stopTheirs ends what the other team does for a hand-over that is given up.
// It says false while it could not.
func (h *Hub) stopTheirs(from *factory.Factory, id string, a factory.Away) bool {
	to, _ := h.running(a.Team)
	if to == nil {
		// A team that is gone does nothing; one that cannot open may yet.
		h.mu.Lock()
		defer h.mu.Unlock()
		return !h.knownLocked(a.Team)
	}
	task := a.Task
	if task == "" {
		task = to.HandedTask(a.Key)
	}
	keepBase := false
	if t, ok := to.TheirTask(task, a.Key); ok && t.At != factory.LaneDone {
		keepBase = true // their task still stands on it
		if t.At != factory.LaneStopped {
			name := h.nameOf(from.ID, from.Name)
			if err := to.SetItemStateBy(task, "done", name, "it took "+id+" back"); err != nil {
				return false
			}
			to.TellLead(name + " took back what it handed you as " + task + ". " + task + " is stopped: do nothing more on it.")
		}
	}
	if !keepBase && a.Base != "" && a.Commit != "" {
		worktree.DeleteUnmerged(to.Project, a.Base, a.Commit)
	}
	h.notify()
	return true
}
