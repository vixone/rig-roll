package factory

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Old tasks (task architecture design §5, rows S4, S5 and S7). A task that
// stood in its lane past the lane's limit shows its age in amber; those that
// wait on the owner are counted in the top bar, and the others are listed in
// the Lead's weekly look, once per stay. That look is one turn of kind look,
// asked at most once a week and only when it has something to list: those
// tasks, the Backlog's tasks older than 30 days, and the notes no turn took.
// A team with no Lead gets one card for the owner instead.
//
// It stays apart from the other regular turns: what backlogturn.go is about
// to ask (backlogDue) is left out of it, and a retro (retro.go) is about the
// team's figures and notes, never about a task that stands still.

const (
	dayLong    = 24 * time.Hour
	lookEvery  = 7 * dayLong  // from one weekly look to the next
	backlogOld = 30 * dayLong // in the Backlog, or since it was kept there
	ownerLimit = 7 * dayLong  // in a lane that waits on the owner
)

// staleNow is the clock of the rules about old tasks.
var staleNow = time.Now

// laneLimit is how long a task may stay in a lane before its age turns
// amber; 0 is no limit.
func laneLimit(l teamLane) time.Duration {
	switch l.ID {
	case LaneWaiting:
		return 3 * dayLong
	case LaneBlocked:
		return 14 * dayLong
	case LaneLead:
		return time.Hour
	case LaneOwner:
		return ownerLimit
	case LaneMerging:
		return mergeLimits.InLane
	case LaneStopped:
		return 30 * dayLong
	}
	if l.Kind == KindWork {
		return dayLong
	}
	return 0
}

// ageWords says how long something stood, in the largest unit that fits.
func ageWords(d time.Duration) string {
	for _, u := range []struct {
		one  string
		long time.Duration
	}{{"day", dayLong}, {"hour", time.Hour}} {
		if n := int(d / u.long); n > 1 || n == 1 && d%u.long == 0 {
			return fmt.Sprintf("%d %s", n, plural2(n, u.one, u.one+"s"))
		}
	}
	return minutes(d)
}

// lateOwner is how many tasks have waited on the owner past ownerLimit: in
// the lane of the owner, or in Merging with a card for the owner. Call with
// f.mu held.
func (f *Factory) lateOwner() int {
	n := 0
	for _, it := range f.items {
		if !isTask(it) {
			continue
		}
		since := ""
		switch d := it.ownerPending(); {
		case it.Lane == LaneOwner:
			since = it.LaneAt
		case it.Lane == LaneMerging && d != nil:
			if since = d.Asked; since == "" {
				since = it.LaneAt
			}
		}
		if stoodFor(since, staleNow()) > ownerLimit {
			n++
		}
	}
	return n
}

// lateLine is the top bar's count of them, or "". Call with f.mu held.
func (f *Factory) lateLine() string {
	n := f.lateOwner()
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d %s waited on you over %s", n, plural2(n, "task", "tasks"), ageWords(ownerLimit))
}

// stoodStill is the open tasks past their lane's limit the Lead was not told
// of in this stay, by number. The owner's are in the top bar, the Backlog
// has its own rule, and a stopped task's branch has a card (branches.go).
// Call with f.mu held.
func (f *Factory) stoodStill() []*Item {
	limits := map[string]time.Duration{}
	for _, l := range f.lanes() {
		if l.ID != LaneOwner && l.ID != LaneStopped {
			limits[l.ID] = laneLimit(l)
		}
	}
	var out []*Item
	for _, it := range f.items {
		limit := limits[it.Lane]
		if isTask(it) && limit > 0 && stoodFor(it.LaneAt, staleNow()) > limit && it.AgeTold != it.LaneAt && it.ownerPending() == nil {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return idNum(out[i].ID) < idNum(out[j].ID) })
	return out
}

// oldBacklog is the Backlog's tasks to look at again: more than backlogOld
// since they came in or were last kept, less those the Lead is asked about
// anyway. Call with f.mu held.
func (f *Factory) oldBacklog() []*Item {
	asked := map[string]bool{}
	for _, it := range f.backlogDue() {
		asked[it.ID] = true
	}
	var out []*Item
	for _, it := range f.backlogTasks() {
		since := it.LaneAt
		if it.Kept != nil {
			since = it.Kept.At
		}
		if !asked[it.ID] && stoodFor(since, staleNow()) > backlogOld {
			out = append(out, it)
		}
	}
	return out
}

// watchAges is the watchdog's pass over old tasks: the page is told when the
// top bar's count changes, and the weekly look is asked for when it is due.
func (f *Factory) watchAges() {
	f.mu.Lock()
	if f.shut || f.isClosed() {
		f.mu.Unlock()
		return
	}
	n := f.lateOwner()
	tell := n != f.lateSeen
	f.lateSeen = n
	// Notes no turn took get a week to ride on another turn.
	if len(f.st.NotesTold) > 0 && f.st.NotesSince == "" {
		f.st.NotesSince = staleNow().UTC().Format(time.RFC3339)
		f.saveState()
	}
	if f.lookDue() {
		tell = true
		if f.leadLike() {
			f.st.LeadQueue = append(f.st.LeadQueue, &LeadTurn{ID: f.nextID("L"), Kind: "look", At: now()})
			f.saveState()
			f.kickLead()
		} else {
			f.lookCard()
		}
	}
	f.mu.Unlock()
	if tell {
		f.changed()
	}
}

// lookDue says whether the weekly look is asked for now: a week after the
// last one, while the Lead has nothing else, and with something to list.
// Call with f.mu held.
func (f *Factory) lookDue() bool {
	if len(f.st.LeadQueue) > 0 || staleNow().Before(f.lookAgain) {
		return false
	}
	if at, ok := parseAt(f.st.LookAt); ok && staleNow().Sub(at) < lookEvery {
		return false
	}
	return f.mayLook() && f.hasOld()
}

// mayLook is false while nothing new is sent to a member. Call with f.mu
// held.
func (f *Factory) mayLook() bool { return !f.noStarts() && !f.overLimit() }

func (f *Factory) hasOld() bool {
	return len(f.stoodStill()) > 0 || len(f.oldBacklog()) > 0 || f.leadLike() && len(f.st.NotesTold) > 0 && stoodFor(f.st.NotesSince, staleNow()) > lookEvery
}

// lookTake writes the weekly look's prompt as the Lead takes it, and says
// false when there is nothing to list any more. The notes are at its head,
// as at every turn's. Call with f.mu held.
func (f *Factory) lookTake(t *LeadTurn) bool {
	if !f.mayLook() || !f.hasOld() {
		return false
	}
	still, old := f.stoodStill(), f.oldBacklog()
	var b strings.Builder
	b.WriteString("Once a week, when there is something to list, rig-roll shows you what is old. ")
	if len(still) == 0 && len(old) == 0 {
		b.WriteString("This week that is only the notes above, which no other turn took. Act on what still needs it, then say in a sentence or two what you did.")
		t.Prompt = b.String()
		return true
	}
	t.Ages, t.Listed = map[string]string{}, nil
	if len(still) > 0 {
		b.WriteString("Each task is listed once for each stay in a lane.\n\n## Tasks past their lane's limit\n\n")
		for _, it := range still {
			t.Ages[it.ID] = it.LaneAt
			b.WriteString("- " + f.stillLine(it) + "\n")
		}
		b.WriteString("\nDecide what each of these needs and do it with your tools, or leave it as it is. They need no answer line.\n")
	}
	if len(old) == 0 {
		b.WriteString("\nEnd with a sentence or two for the owner about what you did.")
		t.Prompt = b.String()
		return true
	}
	for _, it := range old {
		t.Listed = append(t.Listed, ListedTask{ID: it.ID, Gen: it.Gen, Edits: len(it.Edits)})
	}
	b.WriteString("\nThe tasks below have been in the Backlog for more than 30 days since they came in or since they were last kept there. Decide each one now: does it still fit the project as it is today? rig-roll carries your lines out, so do not move or stop these tasks yourself in this turn.\n\n")
	b.WriteString(f.judgeAsk(old))
	t.Prompt = b.String()
	return true
}

// stillLine names a task past its lane's limit, where it is and for how
// long. Call with f.mu held.
func (f *Factory) stillLine(it *Item) string {
	s := fmt.Sprintf("%s (%s): in %s for %s.", it.ID, oneLine(it.Title), f.laneName(it.Lane), ageWords(stoodFor(it.LaneAt, staleNow())))
	if it.LaneWhy != "" {
		s += " " + sentence(oneLine(it.LaneWhy))
	}
	return s
}

// lookEnded takes the Lead's answer to a weekly look and gives back what
// tells the owner. A turn that failed or was stopped counts as none. Call
// with f.mu held, the turn out of the queue.
func (f *Factory) lookEnded(t *LeadTurn, res leadResult) func() {
	kind, text := "note", ""
	if why := noAnswer(res); why != "" {
		f.lookAgain = staleNow().Add(backlogRetry)
		kind, text = "error", f.named("The Lead did not get through the weekly look at old tasks: ")+f.named(why)+"."
		if f.hasOld() { // a look at notes alone has taken them
			text += " It is asked again in 15 minutes."
		}
	} else {
		f.looked(t.Ages)
		if len(t.Listed) > 0 {
			text = f.judge(t.Listed, res.reply)
		}
		if text == "" {
			return func() {}
		}
		text = f.named("The Lead looked at the tasks that were in the Backlog for over 30 days. ") + text
	}
	lead := f.def.Foreman
	return func() {
		f.emit(Event{Kind: kind, Member: lead, Text: text})
		f.changed()
	}
}

// looked notes that a weekly look is done, and the stays it told of. Call
// with f.mu held; the caller saves the state.
func (f *Factory) looked(ages map[string]string) {
	f.st.LookAt = staleNow().UTC().Format(time.RFC3339)
	for id, at := range ages {
		if it := f.items[id]; it != nil && it.LaneAt == at {
			it.AgeTold = at
			f.saveItem(it)
		}
	}
}

// --- a team with no Lead ---

// lookCard raises the owner's card about old tasks, unless one is open.
// Call with f.mu held.
func (f *Factory) lookCard() {
	for _, it := range f.items {
		for _, d := range it.Decisions {
			if d.Kind == "look" && d.Answer == "" && !d.Withdrawn {
				return
			}
		}
	}
	still, old := f.stoodStill(), f.oldBacklog()
	d := &Decision{Kind: "look"}
	ages := map[string]string{}
	for _, it := range old {
		d.Listed = append(d.Listed, it.ID)
		d.Evidence = append(d.Evidence, fmt.Sprintf("%s (%s): in the Backlog for %s.", it.ID, oneLine(it.Title), backlogAge(it)))
	}
	if n := len(old); n > 0 {
		d.Question = fmt.Sprintf("Keep %d %s in the Backlog that %s there for over 30 days?", n, plural2(n, "task", "tasks"), plural2(n, "has been", "have been"))
		d.Evidence = append(d.Evidence,
			"Yes keeps "+plural2(n, "it", "them")+"; you are asked again in 30 days.",
			"No changes nothing now: start or close the ones you want on the board. You are asked again in a week about those still there.")
		if n := len(still); n > 0 {
			d.Evidence = append(d.Evidence, fmt.Sprintf("%s also stood still for long; Yes and No change nothing about %s:", plural2(n, "This task has", "These tasks have"), plural2(n, "it", "them")))
		}
	}
	for _, it := range still {
		ages[it.ID] = it.LaneAt
		d.Evidence = append(d.Evidence, f.stillLine(it))
	}
	if n := len(still); len(old) == 0 {
		d.Question = fmt.Sprintf("%d %s stood still for long. Close this card?", n, plural2(n, "task has", "tasks have"))
		d.Evidence = append(d.Evidence, "Any answer closes this card and changes no task. Move a task by hand on the board if it needs it.")
	}
	f.looked(ages)
	id := f.nextID("C")
	f.saveState() // so that a crash now does not give the id out twice
	it := &Item{ID: id, Kind: "team", Member: f.def.Foreman, Title: "Old tasks", State: "open", Created: now()}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: d.Question, At: now()})
	f.items[id] = it
	f.raiseCard(it, d)
}

// lookAnswered carries out the owner's answer on that card and says what
// came of it. Call with f.mu held.
func (f *Factory) lookAnswered(d *Decision, answer string) string {
	f.looked(nil) // a week from here, however long the card waited
	if answer != "yes" || len(d.Listed) == 0 {
		return "Nothing was changed."
	}
	var kept []string
	for _, id := range d.Listed {
		if it := f.items[id]; it != nil && inBacklog(it) {
			it.Kept = &Kept{At: staleNow().UTC().Format(time.RFC3339), Why: "you kept it on " + d.ID + "."}
			it.Summary = keptPrefix + it.Kept.Why
			f.saveItem(it)
			kept = append(kept, id)
		}
	}
	if len(kept) == 0 {
		return "None of these tasks is in the Backlog any more."
	}
	return "Kept in the Backlog: " + strings.Join(kept, ", ") + "."
}

// --- how old a request is ---

// writtenAt is when a task's request got the words it has now: its last edit
// that changed them, or when the task was made.
func writtenAt(it *Item) string {
	text := it.Run.Request
	for i := len(it.Edits) - 1; i >= 0; i-- {
		if e := it.Edits[i]; strings.TrimSpace(e.Text) != strings.TrimSpace(text) {
			return e.At
		}
	}
	return it.Created
}

// mergedSince is the tasks merged since a task's request was written, the
// oldest first, those in the archive too. Call with f.mu held.
func (f *Factory) mergedSince(it *Item) []*Item {
	if it.Run == nil {
		return nil
	}
	at, ok := parseAt(writtenAt(it))
	if !ok {
		return nil
	}
	return slices.DeleteFunc(f.mergedAfter(at), func(x *Item) bool { return x == it })
}

// mergedAfter is the tasks merged after at, the oldest first, those in the
// archive too. Call with f.mu held.
func (f *Factory) mergedAfter(at time.Time) []*Item {
	ended := func(x *Item) time.Time { t, _ := parseAt(x.Result.Ended); return t }
	var out []*Item
	add := func(x *Item) {
		if x != nil && x.Ended == EndMerged && x.Result != nil && ended(x).After(at) {
			out = append(out, x)
		}
	}
	for _, x := range f.items {
		add(x)
	}
	for _, id := range f.st.MergedOld {
		if f.items[id] == nil {
			add(f.find(id))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := ended(out[i]), ended(out[j])
		return a.Before(b) || a.Equal(b) && idNum(out[i].ID) < idNum(out[j].ID)
	})
	return out
}

// sinceWritten is the paragraph under a request that names the tasks merged
// since it was written, with a blank line before it; "" when there are none.
// It names the newest 20. Call with f.mu held.
func (f *Factory) sinceWritten(it *Item) string {
	const most = 20
	all := f.mergedSince(it)
	if len(all) == 0 {
		return ""
	}
	n, named := len(all), all[max(0, len(all)-most):]
	var names []string
	for _, x := range named {
		names = append(names, x.ID+" ("+oneLine(x.Title)+")")
	}
	list := strings.Join(names, ", ")
	if n > most {
		list = fmt.Sprintf("%d tasks were merged, the last of them %s", n, list)
	} else {
		list += plural2(n, " was", " were") + " merged"
	}
	return "\n\nSince this task was written, " + list + ". Check that the request still fits the project as it is now."
}

// sinceAsk is the same paragraph in the Lead's first turn on a task, whose
// request is locked by then: what no longer fits goes into the criteria.
func (f *Factory) sinceAsk(it *Item) string {
	s := f.sinceWritten(it)
	if s != "" {
		s += " Where it does not, set the criteria by what is true today and say what you changed."
	}
	return s
}
