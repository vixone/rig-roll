package factory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"rigroll/internal/store"
)

// The Lead's mailbox. Everything meant for the Lead (a task's size, gate,
// route and report turns, members' question cards and messages, notes
// from rig-roll, the owner's own words) is one piece of mail in one queue,
// taken one piece per turn, so tasks running side by side never mix in the
// Lead's one session (autoscaling design, section 8); only size and brief
// turns may also go to a second session (aside.go). Each piece has an id
// (L-n) and its prompt starts with the task and that id; the reply goes
// back only to the piece that asked. The owner's own messages go ahead of
// the tasks' mail. The queue is in state.json and the pictures sent with a
// piece in lead-mail/, so a hub restart keeps both.
//
// A piece that was given to the Lead and not answered when the hub stopped
// is still in the Lead's session as a prompt with no answer. The next
// prompt says so (LeadCut), so the Lead never answers two pieces in one
// reply (T-70: on Dec 21 the T-62 report, L-80, was cut by a restart and
// the Lead answered it inside the T-63 size turn, L-81).

// LeadTurn is one turn of the Lead, waiting or running.
type LeadTurn struct {
	ID     string `json:"id"`
	Task   string `json:"task,omitempty"` // empty for a turn about no task
	Kind   string `json:"kind"`           // size gate route report stage card member note owner retro backlog look long
	Prompt string `json:"prompt"`
	Owner  bool   `json:"owner,omitempty"` // the owner's own message: it goes ahead of task turns
	// Follow is a second try of the turn just answered ("your reply did
	// not end with ..."): it goes first, so it follows its own exchange.
	Follow  bool   `json:"follow,omitempty"`
	ReplyTo string `json:"replyTo,omitempty"` // the task the Lead's answer is shown in
	Running bool   `json:"running,omitempty"`
	// At is when the piece came in.
	At string `json:"at,omitempty"`
	// Cut is a piece the Lead was given and had not answered when the hub
	// stopped: it comes again, first, saying so.
	Cut bool `json:"cut,omitempty"`
	// Limited is a turn the account's limit cut off: it goes again, first,
	// saying so (goallimits.go).
	Limited bool `json:"limited,omitempty"`
	// SetAside is a turn a pause put back for the owner's message: it goes
	// again after Resume, first, saying so (pause.go).
	SetAside bool `json:"setAside,omitempty"`
	// Images is set when pictures go with the piece (lead-mail/<id>.json).
	Images bool `json:"images,omitempty"`
	// Ref names a message from outside the page (outside.go).
	Ref string `json:"ref,omitempty"`
	// Began is when the Lead was given the turn.
	Began string `json:"began,omitempty"`
	// Aside is set while the second session is on the turn; Main once that
	// session failed it, so only the Lead's own takes it (aside.go).
	Aside bool `json:"aside,omitempty"`
	Main  bool `json:"main,omitempty"`
	// Card is the card a turn of kind card is about, when rig-roll holds
	// it for the Lead in auto mode (cardturn.go): the turn goes once the
	// card is answered or handed on.
	Card string `json:"card,omitempty"`
	// Piece is the task of the piece a turn of kind trouble is about
	// (trouble.go).
	Piece string `json:"piece,omitempty"`
	// TeamKey is the message a turn of kind team gives (teamwords.go), into
	// the running turn it was steered into.
	TeamKey string `json:"teamKey,omitempty"`
	into    string
	// Still numbers the standstill a turn of kind still is about
	// (goalprogress.go).
	Still int `json:"still,omitempty"`
	// Long is what a turn of kind long is about; its prompt is written as
	// the Lead takes it (longwatch.go).
	Long *LongLook `json:"long,omitempty"`
	// NotesListed are the notes a retro's turn lists, by member and id, with
	// each note's sum (cleanup.go).
	NotesListed map[string]map[string]string `json:"notesListed,omitempty"`
	// Listed are the Backlog's tasks a turn of kind backlog or look asks
	// about; Ages the other tasks a look names, with the LaneAt of the stay it
	// tells of (stale.go).
	Listed []ListedTask      `json:"listed,omitempty"`
	Ages   map[string]string `json:"ages,omitempty"`
}

// LeadCut is a piece the Lead had been given and not answered when the
// hub stopped.
type LeadCut struct {
	ID   string `json:"id"`
	Task string `json:"task,omitempty"`
	Kind string `json:"kind"`
}

type leadResult struct {
	reply   string
	aborted bool
	err     error
}

// errLeadDropped is what a task's turn gets when the task stopped while
// the turn waited.
var errLeadDropped = errors.New("the Lead's turn was dropped because the task stopped")

// driven says whether a kind of turn is asked by a task's run, which waits
// for its answer. After a restart such a turn waits until the run asks
// again and takes it over, keeping its id and its place.
func driven(kind string) bool {
	switch kind {
	case "size", "split", "brief", "gate", "parts", "route", "report", "stage":
		return true
	}
	return false
}

// turnStep is the step of a run at which each kind of driven turn is asked.
var turnStep = map[string]string{"size": "size", "split": "size", "brief": "size", "gate": "gates", "parts": "gates", "route": "route", "report": "report", "stage": "work"}

// kindWords names a kind of turn for the page.
var kindWords = map[string]string{
	"size": "size check", "split": "split of a goal", "brief": "brief", "gate": "gate question", "parts": "split of a plan", "route": "route choice", "report": "report",
	"stage": "stage", "card": "question card", "member": "message from a member", "note": "note from rig-roll",
	"owner": "your message", "stuck": "stuck task", "retro": "retro", "backlog": "look at the Backlog", "look": "weekly look at old tasks", "trouble": "a piece in trouble", "long": "look at a long task", "team": "message from a linked team", "still": "a goal that stands still",
}

// kindShort is the shorter word for the line "3 waiting on Lead: ...".
var kindShort = map[string]string{
	"size": "size", "split": "split", "brief": "brief", "gate": "gate", "parts": "plan split", "route": "route", "report": "report", "stage": "stage",
	"card": "question", "member": "message", "note": "note", "owner": "your message", "stuck": "stuck", "retro": "retro", "backlog": "Backlog", "look": "weekly look", "trouble": "trouble", "long": "long task", "team": "linked team", "still": "standstill",
}

func turnWords(kind string) string {
	if w := kindWords[kind]; w != "" {
		return w
	}
	return kind
}

// startLead sets up the queue after state.json is read: a turn that was
// running when the hub stopped waits again at its place, marked cut, and
// the pictures of the mail come back from lead-mail/.
func (f *Factory) startLead() {
	f.leadWait = map[string]chan leadResult{}
	f.leadImgs = map[string][]Image{}
	f.leadWake = make(chan struct{}, 1)
	for _, t := range f.st.LeadQueue {
		if t.Running && t.Aside {
			// Its prompt is in the second session, which starts empty now.
			t.Running, t.Aside = false, false
		} else if t.Running {
			t.Running, t.Cut = false, true
			f.st.LeadCut = append(f.st.LeadCut, LeadCut{ID: t.ID, Task: t.Task, Kind: t.Kind})
		}
		if t.Images {
			var imgs []Image
			if _, err := store.ReadJSON(f.mailFile(t.ID), &imgs); err == nil && len(imgs) > 0 {
				f.leadImgs[t.ID] = imgs
			}
		}
	}
}

// mailFile is where the pictures of a piece of the Lead's mail are kept.
func (f *Factory) mailFile(id string) string {
	return filepath.Join(f.dir, "lead-mail", id+".json")
}

// keepImages puts a piece's pictures in memory and on disk. Call with f.mu
// held.
func (f *Factory) keepImages(t *LeadTurn, images []Image) {
	if len(images) == 0 {
		return
	}
	f.leadImgs[t.ID] = images
	if f.dir == "" {
		return
	}
	os.MkdirAll(filepath.Dir(f.mailFile(t.ID)), 0o755)
	if err := store.WriteJSON(f.mailFile(t.ID), images); err == nil {
		t.Images = true
	}
}

// forgetImages drops a piece's pictures. Call with f.mu held.
func (f *Factory) forgetImages(id string) {
	delete(f.leadImgs, id)
	if f.dir != "" {
		os.Remove(f.mailFile(id))
	}
}

// dropOrphanTurns drops the turns nothing will ever answer, so they do not
// wait for ever. Call with f.mu held, after resumeRuns.
func (f *Factory) dropOrphanTurns() { f.pruneLeadQueue() }

// pruneLeadQueue drops the mail nothing will ever answer: a task's turn no
// run waits for, when its task is gone, done, closed, paused, out of line,
// or goes on at another step (which asks the Lead something else); and a
// member's card or message, or a note, about a closed task. A turn kept
// from before a restart, whose task is in line at that step, stays: its
// run takes it over when it asks again. The owner's own words always stay.
// Call with f.mu held.
func (f *Factory) pruneLeadQueue() {
	if f.isClosed() {
		return // the hub stops: what waits is kept for the restart
	}
	kept := f.st.LeadQueue[:0]
	var gone, tasks []string
	for _, t := range f.st.LeadQueue {
		if t.Running || t.Owner || f.leadWait[t.ID] != nil || !f.orphan(t) {
			kept = append(kept, t)
			continue
		}
		gone, tasks = append(gone, t.ID), append(tasks, t.Task)
	}
	f.st.LeadQueue = kept
	for _, id := range gone {
		f.forgetImages(id)
	}
	if len(gone) > 0 && f.dir != "" {
		f.saveState()
		f.leadChanged(tasks...)
		f.kickLead() // a retro may have waited for them
	}
}

// orphan says whether nothing will ever answer a waiting turn no run waits
// for. Call with f.mu held.
func (f *Factory) orphan(t *LeadTurn) bool {
	it := f.items[t.Task]
	if t.Kind == "team" {
		return false // it must arrive, also in a task closed since
	}
	if !driven(t.Kind) {
		if t.Card != "" && !f.cardHeld(t.Card) {
			return true
		}
		return t.Task != "" && it != nil && closed(it)
	}
	if it == nil || it.Run == nil || it.State == "done" || it.Run.Paused != "" {
		return true
	}
	// A run's turn is kept while its task sits in the lane the turn is
	// for, at that step; the watchdog sees that the run asks it (lanes).
	if t.Kind == "stage" {
		if !workLane(it.Lane) && it.Lane != LaneLead {
			return true
		}
	} else if it.Lane != LaneLead {
		return true
	}
	return turnStep[t.Kind] != it.Run.Step
}

// closed says whether a task was closed by the owner or the Lead.
func closed(it *Item) bool {
	return it.Ended == EndClosed || it.Run != nil && it.Run.Paused == "closed"
}

func (f *Factory) kickLead() {
	select {
	case f.leadWake <- struct{}{}:
	default:
	}
}

// leadOrder is the queue in the order the Lead takes it: the running turn,
// follow-ups, the owner's messages, then the rest as they came, and a retro
// (retro.go), a look at the Backlog (backlogturn.go) or the weekly look
// (stale.go) last of all. Call with f.mu held.
func (f *Factory) leadOrder() []*LeadTurn {
	out := append([]*LeadTurn(nil), f.st.LeadQueue...)
	class := func(t *LeadTurn) int {
		switch {
		case t.Running:
			return 0
		case lastOfAll(t.Kind):
			return 4 // also when a restart cut it
		case t.Follow, t.Cut, t.Limited, t.SetAside:
			return 1
		case t.Owner:
			return 2
		}
		return 3
	}
	sort.SliceStable(out, func(i, j int) bool {
		ci, cj := class(out[i]), class(out[j])
		if ci != cj {
			return ci < cj
		}
		return idNum(out[i].ID) < idNum(out[j].ID)
	})
	return out
}

// lastOfAll says whether a kind of turn goes behind everything else.
func lastOfAll(kind string) bool { return kind == "retro" || kind == "backlog" || kind == "look" }

// nextLeadTurn is the turn the Lead takes next, or nil. A task's turn
// whose run has not asked again since a restart is passed over until it
// does; a retro or a look at the Backlog waits for it too. Call with f.mu held.
func (f *Factory) nextLeadTurn() *LeadTurn {
	held := false
	for _, t := range f.leadOrder() {
		if t.Aside {
			continue // the second session is on it
		}
		if t.Running {
			return nil // one at a time
		}
		if f.heldTurn(t) {
			continue // its goal is at a limit (goallimits.go)
		}
		if t.Kind == "retro" && f.lookWaits() {
			continue // its look at junk code is not done (retrolook.go)
		}
		if driven(t.Kind) && f.leadWait[t.ID] == nil {
			held = true
			continue
		}
		if held && lastOfAll(t.Kind) {
			return nil
		}
		return t
	}
	return nil
}

func (f *Factory) removeTurn(id string) {
	kept := f.st.LeadQueue[:0]
	for _, t := range f.st.LeadQueue {
		if t.ID != id {
			kept = append(kept, t)
		}
	}
	f.st.LeadQueue = kept
	f.forgetImages(id)
}

// leadLoop takes the Lead's turns one at a time, in order.
func (f *Factory) leadLoop() {
	defer f.engine.Done()
	for {
		f.mu.Lock()
		f.pruneLeadQueue()
		t := f.nextLeadTurn()
		if t == nil {
			f.mu.Unlock()
			select {
			case <-f.closed:
				return
			case <-f.leadWake:
			}
			continue
		}
		if t.Kind == "backlog" && !f.backlogTake(t) || t.Kind == "look" && !f.lookTake(t) || t.Kind == "trouble" && !f.troubleTake(t) || t.Kind == "long" && !f.longTake(t) || t.Kind == "still" && !f.stillTake(t) {
			f.removeTurn(t.ID) // not due any more; it is asked again
			f.saveState()
			f.mu.Unlock()
			f.changed()
			continue
		}
		t.Running = true
		t.Began = time.Now().UTC().Format(time.RFC3339Nano)
		f.saveState()
		f.leadChanged(t.Task)
		lead := f.member(f.def.Foreman)
		images := f.leadImgs[t.ID]
		turn := *t
		again := ""
		if turn.Limited {
			again = cutLead
		}
		if turn.SetAside {
			again = pausedLead
			t.SetAside = false // until it is set aside once more
		}
		goals := f.limitGoal(f.items[turn.Task]) != nil
		// A change in the team's size since the Lead's last turn is told
		// at the start of this one, never in a turn of its own.
		team := f.leadTeamLine()
		if cards := f.leadCardsLine(); cards != "" {
			// A card on the owner is told once, in the next turn.
			if team != "" {
				team += "\n"
			}
			team += cards
		}
		if ended := f.leadNotesLine(); ended != "" {
			if team != "" {
				team += "\n"
			}
			team += ended
		}
		// Where the tasks stand goes after the turn's own words.
		line := f.leadLineNow(lead)
		if line != "" {
			line = "\n\n" + line
		}
		if cut := cutText(t, f.st.LeadCut); cut != "" {
			// Told once: the Lead's session has the cut prompt only once.
			if team != "" {
				team += "\n"
			}
			team += cut
			f.st.LeadCut = nil
		}
		// Last, so nothing else stands under its heading.
		if held := f.leadHeldNotes(); held != "" {
			if team != "" {
				team += "\n\n"
			}
			team += held
		}
		if team != "" {
			f.saveState()
			team += "\n\n"
		}
		f.mu.Unlock()
		f.changed()
		if turn.Kind == "long" {
			turn.Prompt = f.longText(turn.Task, turn.Long)
		}
		if turn.Kind == "retro" {
			turn.Prompt = f.withLook(turn.Prompt)
		}
		var res leadResult
		if lead == nil {
			res.err = errors.New("this factory has no Lead")
		} else {
			stage := ""
			if turn.Kind == "stage" {
				stage = turn.Task
			}
			res.reply, res.aborted, res.err = lead.askTurn(turnHeader(&turn)+again+team+turn.Prompt+line, images, turn.ReplyTo, turn.Task, stage, activityOf(&turn))
		}
		if goals && lead != nil {
			lead.refreshStats() // the cap counts it before the next turn
		}
		if res.err == errClosed || f.isClosed() {
			return // the turn stays in the queue and runs after the restart
		}
		if turn.Kind == "retro" {
			f.notesMu.Lock() // before f.mu; until its clean-up is through
		}
		f.mu.Lock()
		if f.keepPaused(turn.ID, res) || f.keepCut(turn.ID, lead, res.err) {
			f.mu.Unlock()
			if turn.Kind == "retro" {
				f.notesMu.Unlock()
			}
			f.changed()
			continue // sent again when the rest ends
		}
		f.removeTurn(turn.ID)
		f.keepOutside(&turn, res) // saved below, with the turn gone
		ch := f.leadWait[turn.ID]
		delete(f.leadWait, turn.ID)
		if ch == nil {
			f.lateAnswer(&turn)
		}
		var after func()
		if turn.Kind == "retro" {
			after = f.retroEnded(&turn, res)
		} else if turn.Kind == "backlog" {
			after = f.backlogEnded(&turn, res)
		} else if turn.Kind == "look" {
			after = f.lookEnded(&turn, res)
		} else if turn.Kind == "trouble" {
			f.troubleEnded(&turn)
		} else if turn.Kind == "still" {
			f.stillEnded(&turn, res)
		} else if turn.Kind == "long" {
			after = f.longEnded(&turn, res)
		} else if turn.Kind == "card" {
			f.crewTurnEnded(turn.Card) // parentcards.go
		}
		f.saveState()
		f.leadChanged(turn.Task)
		f.mu.Unlock()
		f.changed()
		if ch != nil {
			ch <- res
		} else if after != nil {
			after()
		} else if res.err != nil && lead != nil && !isSignIn(res.err) {
			f.emit(Event{Kind: "error", Member: lead.Name, Text: f.Named("The Lead could not take this message: ") + res.err.Error()})
		}
		if turn.Kind == "retro" {
			f.notesMu.Unlock()
		}
		if lead != nil && !f.isClosed() {
			// The answer is handed over; past the limit, the Lead starts
			// fresh now, in idle time, not when the next turn comes
			// (idle.go). A turn queued meanwhile waits for it.
			lead.idleFresh()
		}
	}
}

// cutText tells the Lead, at the start of a turn, about the pieces it was
// given and had not answered when the hub stopped: their prompts are still
// in its session with no answer, and it must not answer them here.
func cutText(t *LeadTurn, cut []LeadCut) string {
	var lines []string
	if t.Cut {
		lines = append(lines, fmt.Sprintf("The hub restarted while you were on %s, so it comes again here. Answer it once.", t.ID))
	}
	var others []string
	for _, c := range cut {
		if c.ID == t.ID {
			continue
		}
		on := c.Task
		if on == "" {
			on = "rig-roll"
		}
		others = append(others, fmt.Sprintf("%s (%s %s)", c.ID, on, kindShort[c.Kind]))
	}
	if len(others) > 0 {
		lines = append(lines, fmt.Sprintf("The hub restarted before you answered %s. Do not answer it here: if it is still needed, rig-roll gives it to you again as a turn of its own. Answer only this turn, %s.", strings.Join(others, ", "), t.ID))
	}
	return strings.Join(lines, "\n")
}

// turnHeader starts every Lead prompt: the task, the turn's id and kind.
func turnHeader(t *LeadTurn) string {
	task := t.Task
	if task == "" {
		task = "rig-roll"
	}
	return fmt.Sprintf("[%s · %s · %s]\n\n", task, t.ID, t.Kind)
}

func activityOf(t *LeadTurn) string {
	on := ""
	if t.Task != "" {
		on = " for " + t.Task
	}
	switch t.Kind {
	case "size":
		return "Judging the size of the work" + on
	case "split":
		return "Splitting the goal into pieces" + on
	case "brief":
		return "Writing the acceptance criteria" + on
	case "gate":
		return "Writing a question for you" + on
	case "parts":
		return "Deciding whether to split the plan" + on
	case "route":
		return "Choosing the next stage" + on
	case "report":
		return "Writing the report" + on
	case "stage":
		return "Working on a stage" + on
	case "owner":
		return "Answering you"
	case "retro":
		return "Holding a retro"
	case "backlog":
		return "Going through the Backlog"
	case "still":
		return "Looking at why the goal stands still" + on
	case "look":
		return "Taking the weekly look at old tasks"
	case "long":
		return "Looking at a long task" + on
	}
	return "Reading a " + turnWords(t.Kind) + on
}

// leadTurn puts one of a task's turns in the Lead's queue and waits for
// that turn's own answer. A turn of the same task and kind kept from
// before a restart is taken over: it keeps its id and its place.
func (f *Factory) leadTurn(task, kind, prompt string, images []Image, follow bool) (string, bool, error) {
	f.mu.Lock()
	var t *LeadTurn
	for _, x := range f.st.LeadQueue {
		if x.Task == task && x.Kind == kind && driven(x.Kind) && f.leadWait[x.ID] == nil && !x.Running {
			t = x
			break
		}
	}
	if t == nil {
		t = &LeadTurn{ID: f.nextID("L"), Task: task, Kind: kind, At: now()}
		f.st.LeadQueue = append(f.st.LeadQueue, t)
	}
	t.Prompt, t.Follow, t.Running = prompt, follow, false
	ch := make(chan leadResult, 1)
	f.leadWait[t.ID] = ch
	f.keepImages(t, images)
	f.saveState()
	f.leadChanged(task)
	f.mu.Unlock()
	f.changed()
	f.kickLead()
	select {
	case r := <-ch:
		return r.reply, r.aborted, r.err
	case <-f.closed:
		return "", false, errClosed
	}
}

// queueLeadNote puts a message for the Lead in its queue without waiting:
// a member's question card, a message from a member, a note from rig-roll,
// or the owner's own words (owner). replyTo is the task the Lead's answer
// is shown in.
func (f *Factory) queueLeadNote(task, kind, text, replyTo string, owner bool, images []Image) {
	f.mu.Lock()
	lead := f.member(f.def.Foreman)
	if lead == nil || f.shut {
		f.mu.Unlock()
		return
	}
	if it := f.items[task]; !owner && it != nil && closed(it) {
		// A closed task costs the Lead no turn.
		f.mu.Unlock()
		return
	}
	t := &LeadTurn{ID: f.nextID("L"), Task: task, Kind: kind, Prompt: text, Owner: owner, ReplyTo: replyTo, At: now()}
	f.st.LeadQueue = append(f.st.LeadQueue, t)
	f.keepImages(t, images)
	var running *LeadTurn
	for _, x := range f.st.LeadQueue {
		if x.Running && !x.Aside {
			running = x
		}
	}
	f.saveState()
	f.leadChanged(task)
	f.mu.Unlock()
	if owner && running != nil {
		on := running.Task
		if on == "" {
			on = "a " + turnWords(running.Kind)
		}
		f.emit(Event{Kind: "note", Member: lead.Name, Text: f.Named("Waiting for the Lead (finishing ") + on + "). Your message is next."})
	}
	f.changed()
	f.kickLead()
}

// dropLeadTurns takes a task's waiting turns out of the Lead's queue. A
// running turn is left to finish. With idleOnly, turns a run waits for
// stay. Call with f.mu held.
func (f *Factory) dropLeadTurns(task string, idleOnly bool) {
	kept := f.st.LeadQueue[:0]
	var gone []string
	for _, t := range f.st.LeadQueue {
		if t.Task == task && !t.Running && t.Kind != "team" && !(idleOnly && f.leadWait[t.ID] != nil) {
			gone = append(gone, t.ID)
			continue
		}
		kept = append(kept, t)
	}
	f.st.LeadQueue = kept
	for _, id := range gone {
		if ch := f.leadWait[id]; ch != nil {
			ch <- leadResult{err: errLeadDropped}
			delete(f.leadWait, id)
		}
		f.forgetImages(id)
	}
	if len(gone) > 0 {
		f.leadChanged(task)
		f.kickLead()
	}
}

// leadChanged tells the page about the lines of the tasks the queue
// touches. Call with f.mu held.
func (f *Factory) leadChanged(tasks ...string) {
	seen := map[string]bool{}
	for _, t := range append(tasks, f.leadTasks()...) {
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		if it := f.items[t]; it != nil {
			f.log.add(Event{Kind: "item", Item: f.summaryOf(it)})
		}
	}
}

func (f *Factory) leadTasks() []string {
	var out []string
	for _, t := range f.st.LeadQueue {
		out = append(out, t.Task)
	}
	return out
}

// LeadTurnInfo is one piece of the Lead's mail, for the page.
type LeadTurnInfo struct {
	Turn    string `json:"turn"`
	Task    string `json:"task,omitempty"`
	Kind    string `json:"kind"`
	Words   string `json:"words"` // the kind in words: "route choice"
	Owner   bool   `json:"owner,omitempty"`
	Running bool   `json:"running,omitempty"`
	At      string `json:"at,omitempty"` // when it came in
	// Held is a task's turn kept from before a restart: it waits for its
	// task to come back to that step, not for the Lead.
	Held   bool `json:"held,omitempty"`
	Cut    bool `json:"cut,omitempty"`
	Images bool `json:"images,omitempty"`
}

// leadQueueInfo is the mailbox in order, and the line that says what waits
// on the Lead: "3 waiting on Lead: T-41 gate, T-42 report, T-43 route". A
// turn that waits for its task, not for the Lead, is in the mailbox but
// not in the line. Call with f.mu held.
func (f *Factory) leadQueueInfo() ([]LeadTurnInfo, string) {
	var out []LeadTurnInfo
	var parts []string
	for _, t := range f.leadOrder() {
		held := !t.Running && (driven(t.Kind) && f.leadWait[t.ID] == nil || f.heldTurn(t))
		out = append(out, LeadTurnInfo{Turn: t.ID, Task: t.Task, Kind: t.Kind, Words: turnWords(t.Kind), Owner: t.Owner, Running: t.Running,
			At: t.At, Held: held, Cut: t.Cut, Images: t.Images || len(f.leadImgs[t.ID]) > 0})
		if t.Running || held {
			continue
		}
		p := kindShort[t.Kind]
		if p == "" {
			p = t.Kind
		}
		if t.Task != "" {
			p = t.Task + " " + p
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return out, ""
	}
	n := len(parts)
	if len(parts) > 4 {
		parts = append(parts[:4], "…")
	}
	return out, f.named(fmt.Sprintf("%d waiting on Lead: %s", n, strings.Join(parts, ", ")))
}

// leadWaitOf is a task's own line about the Lead: "Waiting for the Lead:
// route choice (2 ahead)." Empty when nothing of the task is in the
// queue. Call with f.mu held.
func (f *Factory) leadWaitOf(task string) string {
	ahead := 0
	for _, t := range f.leadOrder() {
		if !t.Running && (driven(t.Kind) && f.leadWait[t.ID] == nil || f.heldTurn(t)) {
			// Kept from before a restart, or held at a limit: it waits for
			// its task, which says so itself, not for the Lead.
			continue
		}
		if t.Task != task || t.Kind == "long" { // a look holds its task up for nothing
			if !t.Aside {
				ahead++
			}
			continue
		}
		if t.Running {
			return f.named("The Lead is on it now: ") + turnWords(t.Kind) + "."
		}
		switch ahead {
		case 0:
			return f.named("Waiting for the Lead: ") + turnWords(t.Kind) + " (next)."
		default:
			return fmt.Sprintf("Waiting for %s: %s (%d ahead).", f.named("the Lead"), turnWords(t.Kind), ahead)
		}
	}
	return ""
}
