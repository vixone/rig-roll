package hub

// Words between the Leads of two teams that share handed work (design 8.3,
// factory/teamwords.go). message_member with another team's name comes here.
// A message is saved on the sender's task before it goes, so one a restart
// cut goes on from there, and the other team takes each once.

import (
	"errors"
	"fmt"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/platform"
)

// TeamMessage sends a Lead's words to the Lead of a team it shares handed
// work with. ok is false when to names no other team, so it is a member's
// name, or none at all.
func (h *Hub) TeamMessage(f *factory.Factory, copyName, to, text, about string) (said string, ok bool, err error) {
	to, text = strings.TrimSpace(to), strings.TrimSpace(text)
	if to == "" || f.HasMember(to) {
		return "", false, nil // member names win
	}
	named := ""
	for _, e := range h.Entries() {
		if e.ID != f.ID && (e.ID == to || strings.EqualFold(e.Name, to)) {
			named = e.ID
		}
	}
	o, found, aboutErr := f.HandOverAbout(copyName, about)
	if found && (o.Team == to || strings.EqualFold(o.Name, to) || o.Team == named) {
		named = o.Team // also a team that was removed since
	} else {
		found = false
	}
	if named == "" {
		return "", false, nil
	}
	name := h.nameOf(named, to)
	if found {
		name = h.nameOf(named, o.Name)
	}
	switch {
	case f.RoleOf(copyName) != f.Lead():
		return "", true, errors.New("Only the Lead writes to another team. Give this to your Lead with message_member.")
	case text == "":
		return "", true, errors.New("The message is empty.")
	case aboutErr != nil:
		return "", true, aboutErr
	case !found:
		if ids := f.HandOvers(named); len(ids) > 0 {
			return "", true, fmt.Errorf("Say which handed work this is about, with about. With %s now: %s.", name, strings.Join(ids, ", "))
		}
		return "", true, fmt.Errorf("No work is handed between this team and %s, so there is nothing to write to it about.", name)
	}
	if err := f.MayWriteOut(); err != nil {
		return "", true, err
	}

	h.handMu.Lock()
	defer h.handMu.Unlock()
	h.deliverWords(f) // what waits goes first
	other, err := h.reach(f, o)
	if err != nil {
		return "", true, fmt.Errorf("Not sent. %w", err)
	}
	mine := h.nameOf(f.ID, f.Name)
	giver, giverTask, taker, takerTask := f, o.Task, other, o.Theirs
	if !o.Gave {
		giver, giverTask, taker, takerTask = other, o.Theirs, f, o.Task
	}
	if counted, first := giver.CountTeamWord(giverTask, o.Key); !counted {
		if first {
			note := fmt.Sprintf("The Leads of %s and %s have written %d messages about this task today, which is the limit. No more go until tomorrow.", mine, name, factory.TeamDayLimit)
			giver.NoteTask(giverTask, note)
			taker.NoteTask(takerTask, note)
		}
		return "", true, fmt.Errorf("Not sent: the limit of %d messages a day for each handed task, both ways together, is reached. It opens again tomorrow.", factory.TeamDayLimit)
	}
	key := platform.RandomHex(8)
	f.AddTeamWord(o.Task, text, factory.TeamWord{Key: key, Hand: o.Key, From: mine, To: name})
	h.deliverWords(f)
	for _, w := range f.TeamWordsWaiting() {
		if w.Word.Key == key {
			return fmt.Sprintf("Written. It reaches %s's Lead as soon as that team can take it.", name), true, nil
		}
	}
	return fmt.Sprintf("Sent to %s's Lead, about %s. It reaches them at once while they work, else as a new turn.", name, o.Task), true, nil
}

// reach is the other team of a hand-over, or why it cannot take a message.
func (h *Hub) reach(f *factory.Factory, o factory.HandOver) (*factory.Factory, error) {
	name := h.nameOf(o.Team, o.Name)
	h.mu.Lock()
	known := h.knownLocked(o.Team)
	h.mu.Unlock()
	if !known {
		return nil, fmt.Errorf("%s was removed.", name)
	}
	other, why := h.running(o.Team)
	missing := fmt.Errorf("%s", strings.TrimSpace(name+" is missing or could not start. "+why))
	// The hand-over is saved by the team that gave the work.
	giver, task, taker := f, o.Task, other
	if !o.Gave {
		if other == nil {
			return nil, missing
		}
		giver, task, taker = other, o.Theirs, f
	}
	a, ok := giver.AwayOf(task)
	ended := fmt.Errorf("The work is not handed between you and %s any more: it has ended.", name)
	switch {
	case !ok || a.Key != o.Key:
		return nil, ended
	case a.Status == factory.AwaySending || a.Status == factory.AwayAsking:
		return nil, fmt.Errorf("%s is not with %s yet.", task, a.Name)
	case a.Status != factory.AwayThere && a.Status != factory.AwayReturning:
		return nil, ended
	}
	if _, live := h.linkByID(a.Link); !live {
		return nil, fmt.Errorf("The link between you and %s was removed.", name)
	}
	switch {
	case other == nil:
		return nil, missing
	case other.Held():
		return nil, fmt.Errorf("%s is held. %s", name, factory.HeldSaid(o.Team))
	}
	if o.Gave {
		t, ok := taker.TheirTask(a.Task, a.Key)
		if !ok || t.At == factory.LaneDone || t.At == factory.LaneStopped {
			return nil, fmt.Errorf("The work has ended at %s: %s is closed or stopped there.", name, a.Task)
		}
	}
	return other, nil
}

// deliverWords gives the other teams what f's Lead wrote and they have not
// taken. Call with handMu held.
func (h *Hub) deliverWords(f *factory.Factory) {
	for _, w := range f.TeamWordsWaiting() {
		if h.ctx.Err() != nil {
			return // closing: a team that shuts is not one that is gone
		}
		o, ok := f.HandOverOf(w.Task)
		if !ok || o.Key != w.Word.Hand {
			f.TeamWordDone(w.Task, w.Word.Key, "The work was taken back or handed anew since.")
			continue
		}
		other, err := h.reach(f, o)
		if err == nil {
			theirs := o.Theirs
			err = other.TakeTeamWord(theirs, o.Task, w.Text, o.Gave, w.Word)
		}
		if errors.Is(err, factory.ErrStopping) {
			return // the next round tries again, in order
		}
		why := ""
		if err != nil {
			why = err.Error()
		}
		f.TeamWordDone(w.Task, w.Word.Key, why)
	}
}

// handLinked says whether work can be handed between a team and another.
func (h *Hub) handLinked(id string) bool {
	for _, l := range h.Links() {
		if l.When == "hand" && (l.From == id || l.To == id) {
			return true
		}
	}
	return false
}

// teamWords is the messages' part of a round of the hand loop.
func (h *Hub) teamWords(teams []*factory.Factory) {
	for _, f := range teams {
		if h.ctx.Err() != nil {
			return
		}
		f.SetLinked(h.handLinked(f.ID))
		if !f.Held() {
			h.handMu.Lock()
			h.deliverWords(f)
			h.handMu.Unlock()
			f.SteerTeamWords()
		}
	}
}
