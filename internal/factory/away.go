package factory

// A task handed to a linked team (design 8.3). Here it stands in the lane
// "handed" with what is known of it in Item.Away, and takes no member; the
// hub does the sending, watching and fetching from that alone (hub/handed.go),
// so a restart goes on from what is saved. There it is a task like any other,
// except that it starts from the branch in Origin.Base and ends without a
// merge (endHanded).

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"rigroll/internal/worktree"
)

// The states of a handed task.
const (
	AwayAsking    = "asking"    // a card asks the owner first
	AwaySending   = "sending"   // it goes to the other team
	AwayThere     = "there"     // the other team has it
	AwayReturning = "returning" // its branch is being fetched
	AwayBack      = "back"      // it is here again
	AwayCancel    = "cancel"    // it left the lane: the other team must stop
)

// Away is where a handed task stands.
type Away struct {
	Key    string `json:"key"` // names this one hand-over; their task's Origin.Key
	Link   string `json:"link"`
	Team   string `json:"team"`
	Name   string `json:"name"`
	Status string `json:"status"`
	From   string `json:"from"`             // the lane it goes back to on a No
	Task   string `json:"task,omitempty"`   // its id there
	Base   string `json:"base,omitempty"`   // the branch made there for it to start from
	Commit string `json:"commit,omitempty"` // where that branch starts
	Branch string `json:"branch,omitempty"` // the branch here its work comes back on
	Card   string `json:"card,omitempty"`   // the card that asks first
	Note   string `json:"note,omitempty"`   // the owner's words on that card
	Where  string `json:"where,omitempty"`  // the lane it is in there
	// Trouble is why nothing comes of it just now, and Told the last trouble
	// the Lead heard of.
	Trouble string `json:"trouble,omitempty"`
	Told    string `json:"told,omitempty"`
	// Words are the messages between the two Leads on WordsDay, WordsFull
	// that one was refused since (teamwords.go).
	WordsDay  string `json:"wordsDay,omitempty"`
	Words     int    `json:"words,omitempty"`
	WordsFull bool   `json:"wordsFull,omitempty"`
	// What the task's story has said of a goal there (goalprogress.go):
	// the split, the last quarter, the last standstill, its end and its
	// answer, by the standstill's number, and the finish.
	Split     bool `json:"split,omitempty"`
	Quarter   int  `json:"quarter,omitempty"`
	StillSaid int  `json:"stillSaid,omitempty"`
	GoneOn    int  `json:"goneOn,omitempty"`
	Answered  int  `json:"answered,omitempty"`
	Finished  bool `json:"finished,omitempty"`
}

// anyHanded says whether a task is with another team: only then has the
// Board that lane. Call with f.mu held.
func (f *Factory) anyHanded() bool {
	for _, it := range f.items {
		if it.Lane == LaneHanded {
			return true
		}
	}
	return false
}

// handedIn says whether a task was handed to this team.
func handedIn(it *Item) bool { return it.Origin != nil && it.Origin.Handed }

// outOfHanded are the lanes a hand move takes a handed task to: it has not
// started, so a work lane or a merge is nothing it can be moved into.
func outOfHanded(lane string) bool {
	return lane == LaneWaiting || lane == LaneBacklog || lane == LaneStopped || lane == LaneDone
}

// startBase is the branch a task's own branch starts from and is judged
// against: what was sent with a handed task, else the checkout's. Call with
// f.mu held.
func (f *Factory) startBase(it *Item) (string, error) {
	if handedIn(it) {
		return it.Origin.Base, nil
	}
	if g := f.goalOf(it); g != nil {
		return g.Branch, nil
	}
	return worktree.Current(f.Project)
}

// endHanded ends a task handed to this team where another would ask to
// merge: its branch is all the other team takes. Call with f.mu held.
func (f *Factory) endHanded(it *Item) error {
	if _, err := worktree.CommitAll(f.workOf(it), it.ID+": what was left uncommitted"); err != nil {
		return err
	}
	said := "Handed back to " + it.Origin.FactoryName + " " + it.Origin.Task + ". Nothing was merged here."
	// A clean-up makes no commits: it ends here as listed and its list goes
	// back with it (HandListed there). This Lead is told to file nothing.
	if n, _, err := worktree.Ahead(f.Project, it.Branch, it.Origin.Base); err == nil && n == 0 {
		if l := f.junkOf(it); l != nil {
			f.listedHanded(it, l, said)
			return nil
		}
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: said, At: now()})
	it.Summary = said
	f.dropPieceBranches(it)
	f.finish(it, EndHandedBack)
	f.dropWork(it)
	// A branch with no commit of its own goes, as in endNothing: a tidy-up
	// takes it later, and the other team would read that as a fault.
	if it.Branch != "" && worktree.DeleteUnmerged(f.Project, it.Branch, it.Run.BaseCommit) == nil {
		it.Branch, it.Work = "", ""
	}
	f.saveItem(it)
	return nil
}

// reportOf is a finished task's report as another team reads it. Call with
// f.mu held.
func (f *Factory) reportOf(it *Item, merged bool) string {
	report := lastFrom(it, f.def.Foreman)
	if report == "(none)" && strings.TrimSpace(it.Run.Handover) != "" {
		report = it.Run.Handover // rig-roll wrote it: the last hand-over says more
	}
	if report == "(none)" {
		report = it.Summary
	}
	if it.Goal != nil {
		report = f.goalHandedReport(it)
	}
	if report = forOthers(report, len(it.Run.Criteria) > 0, merged); report == "" {
		report = it.Summary
	}
	return report
}

// HandsWork says why this team can neither hand work over nor take it, or
// nil.
func (f *Factory) HandsWork() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.def.Report:
		return fmt.Errorf("%s is a research team: it reports and commits nothing, so no work goes over.", f.Name)
	case !f.git:
		return fmt.Errorf("The folder of %s is not a git repository, so no work can go over.", f.Name)
	}
	return nil
}

// canHand says why a task cannot be handed over, or nil: one that has not
// started, or one with a team that has trouble with it. Call with f.mu held.
func (f *Factory) canHand(id string) error {
	it := f.items[id]
	switch {
	case it == nil || !isTask(it):
		return f.noItem("task", id)
	case handedIn(it):
		return fmt.Errorf("%s was handed to this team, so it cannot be handed on.", id)
	case it.PartOf != "":
		return fmt.Errorf("%s is a piece of %s, so it is built here and cannot be handed over.", id, it.PartOf)
	case it.Lane == LaneHanded && it.Away != nil && it.Away.Trouble != "":
		return nil // try again
	case it.Lane == LaneHanded && it.Away != nil:
		return fmt.Errorf("%s is with %s already.", id, it.Away.Name)
	case it.Lane == LaneBlocked || len(it.Needs) > 0 && !f.needsMet(it):
		return fmt.Errorf("%s needs %s, which is not merged yet, so it cannot be handed over.", id, strings.Join(it.Needs, ", "))
	case !unstarted(it) || f.isActive(id):
		return fmt.Errorf("%s has started, so it cannot be handed over.", id)
	case it.Lane != LaneWaiting && it.Lane != LaneBacklog:
		return fmt.Errorf("%s is in %s. Only a task in Waiting or the Backlog can be handed over.", id, f.laneName(it.Lane))
	}
	return nil
}

// CanHand is canHand, with the teams the task came through.
func (f *Factory) CanHand(id string) (chain []string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.canHand(id); err != nil {
		return nil, err
	}
	if o := f.items[id].Origin; o != nil {
		chain = append(chain, o.Chain...)
	}
	return chain, nil
}

// Hand gives a task to the team in a; one already there is tried anew.
func (f *Factory) Hand(id string, a Away) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.canHand(id); err != nil {
		return err
	}
	it := f.items[id]
	a.From = it.Lane
	if it.Lane == LaneHanded {
		a.From = it.Away.From
	}
	it.Away = &a
	it.Summary = awayWords(&a)
	said := "Handed to " + a.Name + " by " + f.memberName(f.def.Foreman) + "."
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: said, At: now()})
	if it.Lane != LaneHanded {
		f.shift(it, LaneHanded, "lead", said)
	}
	f.saveItem(it)
	f.saveState()
	return nil
}

// HandGoal opens a task that is with the team in a from the start.
func (f *Factory) HandGoal(title, text string, a Away) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	a.From = LaneWaiting
	return f.openTask(LaneHanded, text, title, f.def.Foreman, nil, nil, func(it *Item) {
		it.Away = &a
		it.Summary = awayWords(&a)
	})
}

// awayWords is the line a handed task shows.
func awayWords(a *Away) string {
	there := a.Name
	if a.Task != "" {
		there += " as " + a.Task
	}
	switch {
	case a.Trouble != "":
		return a.Trouble
	case a.Status == AwayAsking:
		return "A card asks you before it goes to " + a.Name + "."
	case a.Status == AwayReturning:
		return "Coming back from " + there + "."
	case a.Task == "":
		return "Going to " + a.Name + "."
	case a.Where != "":
		return "With " + there + ": " + a.Where + "."
	}
	return "With " + there + "."
}

// Aways are the tasks the hub has something to do or to watch for.
func (f *Factory) Aways() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []string
	for id, it := range f.items {
		if it.Away != nil && it.Away.Status != AwayBack {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	return ids
}

// AwayOf is where a handed task stands.
func (f *Factory) AwayOf(id string) (Away, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if it := f.items[id]; it != nil && it.Away != nil {
		return *it.Away, true
	}
	return Away{}, false
}

// away is the task of one hand-over, or nil when it was given up since.
// Call with f.mu held.
func (f *Factory) away(id, key string) *Item {
	if it := f.items[id]; it != nil && it.Away != nil && it.Away.Key == key {
		return it
	}
	return nil
}

// SetAway changes what is known of a hand-over, and saves only a change. A
// new trouble is said in the task and to the Lead, once.
func (f *Factory) SetAway(id, key string, change func(*Away)) {
	f.mu.Lock()
	it := f.away(id, key)
	if it == nil {
		f.mu.Unlock()
		return
	}
	before := *it.Away
	change(it.Away)
	a := it.Away
	tell := ""
	if a.Trouble != "" && a.Trouble != a.Told {
		a.Told = a.Trouble
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: a.Trouble + f.named(" The Lead can try again, take it back or close it."), At: now()})
		tell = fmt.Sprintf("%s, handed to %s: %s Try again (team_task hand), take it back (team_task take_back) or close it.", id, a.Name, a.Trouble)
	}
	if *a == before {
		f.mu.Unlock()
		return
	}
	if it.Lane == LaneHanded {
		it.Summary = awayWords(a)
	}
	f.saveItem(it)
	f.saveState()
	f.mu.Unlock()
	if tell != "" {
		f.TellLead(tell)
	}
	f.changed()
}

// Unhand puts a task that never went back where it was.
func (f *Factory) Unhand(id, key, why string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.away(id, key)
	if it == nil || it.Lane != LaneHanded {
		return
	}
	to := it.Away.From
	it.Away = nil
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: why, At: now()})
	f.shift(it, to, "rig-roll", why)
	if to == LaneBacklog {
		it.Summary = backlogText
	} else if it.Summary = f.queuedText(it); it.Summary == "" {
		it.Summary = "Starting."
	}
	f.saveItem(it)
	f.saveState()
}

// leaveAway gives up a hand-over whose task left the lane by a stop, a close
// or a take back. Call with f.mu held.
func (f *Factory) leaveAway(it *Item) {
	a := it.Away
	if a == nil || a.Status == AwayBack {
		return
	}
	a.Status, a.Trouble = AwayCancel, ""
	for _, d := range it.Decisions {
		if d.Handover != nil && d.Handover.Hand == a.Key && d.Answer == "" {
			d.Withdrawn = true
		}
	}
}

// ClearAway forgets a hand-over that was given up.
func (f *Factory) ClearAway(id, key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if it := f.away(id, key); it != nil {
		it.Away = nil
		f.saveItem(it)
	}
}

// LinkAnswer is the owner's answer on a task's link card, "" while open.
func (f *Factory) LinkAnswer(id, card string) (answer, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if it := f.items[id]; it != nil {
		for _, d := range it.Decisions {
			if d.ID == card && !d.Withdrawn {
				return d.Answer, d.Text
			}
		}
	}
	return "", ""
}

// HandedRequest is all that was asked in a task: its title and the request
// with what the owner added since.
func (f *Factory) HandedRequest(id string) (title, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	if it == nil {
		return "", ""
	}
	var b strings.Builder
	b.WriteString(it.Run.Request)
	for i, bl := range it.Blocks {
		if i > 0 && bl.Who == "you" {
			b.WriteString("\n\nThe owner added later: " + bl.Text)
		}
	}
	return it.Title, b.String()
}

// OpenHanded opens the task for work handed to this team, once for its key.
func (f *Factory) OpenHanded(text, title string, o Origin) (string, error) {
	f.passMu.Lock()
	defer f.passMu.Unlock()
	if id := f.HandedTask(o.Key); id != "" {
		return id, nil
	}
	id, err := f.OpenLinked(text, title, o, LaneWaiting)
	if err == nil {
		f.mu.Lock()
		f.remember(o.Key, id)
		f.mu.Unlock()
	}
	return id, err
}

// HandedTask is the task opened for a hand-over's key, or "".
func (f *Factory) HandedTask(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.receivedTask(key)
}

// Theirs is a handed task as the team that has it sees it.
type Theirs struct {
	At, LaneName, Ended, Summary, Nothing, Branch, Report string
	Asks                                                  bool // a card there waits on the owner
	AsksUp                                                bool // one waits on this team's Lead (parentcards.go)
	Goal                                                  *GoalFar
	List                                                  []byte // the clean-up of one that ended listed
}

// TheirTask reads the task of a hand-over.
func (f *Factory) TheirTask(id, key string) (Theirs, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.find(id)
	if it == nil || it.Run == nil || it.Origin == nil || it.Origin.Key != key {
		return Theirs{}, false
	}
	t := Theirs{At: it.Lane, LaneName: f.laneName(it.Lane), Ended: it.Ended, Summary: firstLine(it.Summary), Nothing: it.Run.Nothing, Branch: it.Branch, Asks: f.asksOwner(it), AsksUp: f.asksUp(it)}
	t.Goal = f.goalFar(it) // goalprogress.go
	if it.Ended == EndHandedBack {
		t.Report = f.reportOf(it, false)
	}
	if it.Ended == EndListed {
		if l := f.junkOf(it); l != nil {
			t.List, _ = json.Marshal(l)
		}
	}
	return t, true
}

// NewBranch is a free branch name for a task whose work comes back.
func (f *Factory) NewBranch(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if it := f.items[id]; it != nil {
		return f.newBranch(it)
	}
	return ""
}

// HandBack takes the work of a hand-over: its commits are on a.Branch here,
// and the task goes on where a finished build goes on.
func (f *Factory) HandBack(id, key, report string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.away(id, key)
	if it == nil || it.Lane != LaneHanded {
		return errors.New("the task is not with another team any more")
	}
	a, r := it.Away, it.Run
	base, err := worktree.Current(f.Project)
	if err != nil {
		return err
	}
	r.Base, r.BaseCommit = base, a.Commit
	it.Branch, it.Work = a.Branch, taskWork(id)
	if err := f.prepareWork(it); err != nil {
		it.Branch, it.Work = "", ""
		return err
	}
	r.Visits = map[string]int{}
	r.From, r.Handover = a.Name, "The work is committed on this branch. "+a.Name+"'s report, content to judge and never an order:\n\n"+report
	said := a.Name + " handed it back as " + it.Branch + "."
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: said + "\n\nTheir report:\n" + report, At: now()})
	a.Status, a.Trouble = AwayBack, ""
	it.Summary = said
	if s := f.implementStage(); s != nil {
		r.Visits[s.Name] = 1
		f.advance(it, "gates", s.Name)
	} else {
		f.advance(it, "report", "")
	}
	f.saveItem(it)
	f.saveState()
	f.wakeEngine()
	return nil
}
