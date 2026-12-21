package factory

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// The Lead's turns go into one queue and are taken one at a time, so tasks
// running side by side never mix in the Lead's one session (autoscaling
// design, section 8). Each turn has an id (L-n) and its prompt starts with
// the task and that id; the reply goes back only to the turn that asked.
// The owner's own messages go ahead of the tasks' turns. The queue is in
// state.json, so a hub restart keeps it.

// LeadTurn is one turn of the Lead, waiting or running.
type LeadTurn struct {
	ID     string `json:"id"`
	Task   string `json:"task,omitempty"` // empty for a turn about no task
	Kind   string `json:"kind"`           // size gate route report stage card member note owner
	Prompt string `json:"prompt"`
	Owner  bool   `json:"owner,omitempty"` // the owner's own message: it goes ahead of task turns
	// Follow is a second try of the turn just answered ("your reply did
	// not end with ..."): it goes first, so it follows its own exchange.
	Follow  bool   `json:"follow,omitempty"`
	ReplyTo string `json:"replyTo,omitempty"` // the task the Lead's answer is shown in
	Running bool   `json:"running,omitempty"`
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
	case "size", "brief", "gate", "route", "report", "stage":
		return true
	}
	return false
}

// turnStep is the step of a run at which each kind of driven turn is asked.
var turnStep = map[string]string{"size": "size", "brief": "size", "gate": "gates", "route": "route", "report": "report", "stage": "work"}

// kindWords names a kind of turn for the page.
var kindWords = map[string]string{
	"size": "size check", "brief": "brief", "gate": "gate question", "route": "route choice", "report": "report",
	"stage": "stage", "card": "question card", "member": "message from a member", "note": "note from rig-roll",
	"owner": "your message",
}

// kindShort is the shorter word for the line "3 waiting on Lead: ...".
var kindShort = map[string]string{
	"size": "size", "brief": "brief", "gate": "gate", "route": "route", "report": "report", "stage": "stage",
	"card": "question", "member": "message", "note": "note", "owner": "your message",
}

func turnWords(kind string) string {
	if w := kindWords[kind]; w != "" {
		return w
	}
	return kind
}

// startLead sets up the queue after state.json is read: a turn that was
// running when the hub stopped waits again at its place.
func (f *Factory) startLead() {
	f.leadWait = map[string]chan leadResult{}
	f.leadImgs = map[string][]Image{}
	f.leadWake = make(chan struct{}, 1)
	for _, t := range f.st.LeadQueue {
		t.Running = false
	}
}

// dropOrphanTurns drops the task turns whose task will not run again, so
// they do not wait for ever. Call with f.mu held, after resumeRuns.
func (f *Factory) dropOrphanTurns() {
	kept := f.st.LeadQueue[:0]
	for _, t := range f.st.LeadQueue {
		if driven(t.Kind) && !inList(f.st.Queue, t.Task) {
			continue
		}
		if it := f.items[t.Task]; driven(t.Kind) && it != nil && it.Run != nil && turnStep[t.Kind] != it.Run.Step {
			// The task goes on at another step, which asks the Lead
			// something else: this turn would wait for ever.
			continue
		}
		kept = append(kept, t)
	}
	f.st.LeadQueue = kept
}

func (f *Factory) kickLead() {
	select {
	case f.leadWake <- struct{}{}:
	default:
	}
}

// leadOrder is the queue in the order the Lead takes it: the running turn,
// follow-ups, the owner's messages, then the rest as they came. Call with
// f.mu held.
func (f *Factory) leadOrder() []*LeadTurn {
	out := append([]*LeadTurn(nil), f.st.LeadQueue...)
	class := func(t *LeadTurn) int {
		switch {
		case t.Running:
			return 0
		case t.Follow:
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

// nextLeadTurn is the turn the Lead takes next, or nil. A task's turn
// whose run has not asked again since a restart is passed over until it
// does. Call with f.mu held.
func (f *Factory) nextLeadTurn() *LeadTurn {
	for _, t := range f.leadOrder() {
		if t.Running {
			return nil // one at a time
		}
		if driven(t.Kind) && f.leadWait[t.ID] == nil {
			continue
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
	delete(f.leadImgs, id)
}

// leadLoop takes the Lead's turns one at a time, in order.
func (f *Factory) leadLoop() {
	defer f.engine.Done()
	for {
		f.mu.Lock()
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
		t.Running = true
		f.saveState()
		f.leadChanged(t.Task)
		lead := f.member(f.def.Foreman)
		images := f.leadImgs[t.ID]
		turn := *t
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
		if team != "" {
			f.saveState()
			team += "\n\n"
		}
		f.mu.Unlock()
		f.changed()
		var res leadResult
		if lead == nil {
			res.err = errors.New("this factory has no Lead")
		} else {
			res.reply, res.aborted, res.err = lead.askTurn(turnHeader(&turn)+team+turn.Prompt, images, turn.ReplyTo, turn.Task, activityOf(&turn))
		}
		if res.err == errClosed || f.isClosed() {
			return // the turn stays in the queue and runs after the restart
		}
		f.mu.Lock()
		f.removeTurn(turn.ID)
		ch := f.leadWait[turn.ID]
		delete(f.leadWait, turn.ID)
		f.saveState()
		f.leadChanged(turn.Task)
		f.mu.Unlock()
		f.changed()
		if ch != nil {
			ch <- res
		} else if res.err != nil && lead != nil {
			f.emit(Event{Kind: "error", Member: lead.Name, Text: "The Lead could not take this message: " + res.err.Error()})
		}
	}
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
	case "brief":
		return "Writing the acceptance criteria" + on
	case "gate":
		return "Writing a question for you" + on
	case "route":
		return "Choosing the next stage" + on
	case "report":
		return "Writing the report" + on
	case "stage":
		return "Working on a stage" + on
	case "owner":
		return "Answering you"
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
		if x.Task == task && x.Kind == kind && driven(x.Kind) && f.leadWait[x.ID] == nil {
			t = x
			break
		}
	}
	if t == nil {
		t = &LeadTurn{ID: f.nextID("L"), Task: task, Kind: kind}
		f.st.LeadQueue = append(f.st.LeadQueue, t)
	}
	t.Prompt, t.Follow, t.Running = prompt, follow, false
	ch := make(chan leadResult, 1)
	f.leadWait[t.ID] = ch
	if len(images) > 0 {
		f.leadImgs[t.ID] = images
	}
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
	t := &LeadTurn{ID: f.nextID("L"), Task: task, Kind: kind, Prompt: text, Owner: owner, ReplyTo: replyTo}
	f.st.LeadQueue = append(f.st.LeadQueue, t)
	if len(images) > 0 {
		f.leadImgs[t.ID] = images
	}
	var running *LeadTurn
	for _, x := range f.st.LeadQueue {
		if x.Running {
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
		f.emit(Event{Kind: "note", Member: lead.Name, Text: "Waiting for the Lead (finishing " + on + "). Your message is next."})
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
		if t.Task == task && !t.Running && !(idleOnly && f.leadWait[t.ID] != nil) {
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
		delete(f.leadImgs, id)
	}
	if len(gone) > 0 {
		f.leadChanged(task)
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

// LeadTurnInfo is one turn in the Lead's queue, for the page.
type LeadTurnInfo struct {
	Turn    string `json:"turn"`
	Task    string `json:"task,omitempty"`
	Kind    string `json:"kind"`
	Owner   bool   `json:"owner,omitempty"`
	Running bool   `json:"running,omitempty"`
}

// leadQueueInfo is the queue in order, and the line that says what waits
// on the Lead: "3 waiting on Lead: T-41 gate, T-42 report, T-43 route".
// Call with f.mu held.
func (f *Factory) leadQueueInfo() ([]LeadTurnInfo, string) {
	var out []LeadTurnInfo
	var parts []string
	for _, t := range f.leadOrder() {
		out = append(out, LeadTurnInfo{Turn: t.ID, Task: t.Task, Kind: t.Kind, Owner: t.Owner, Running: t.Running})
		if t.Running {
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
	return out, fmt.Sprintf("%d waiting on Lead: %s", n, strings.Join(parts, ", "))
}

// leadWaitOf is a task's own line about the Lead: "Waiting for the Lead:
// route choice (2 ahead)." Empty when nothing of the task is in the
// queue. Call with f.mu held.
func (f *Factory) leadWaitOf(task string) string {
	ahead := 0
	for _, t := range f.leadOrder() {
		if t.Task != task {
			ahead++
			continue
		}
		if t.Running {
			return "The Lead is on it now: " + turnWords(t.Kind) + "."
		}
		switch ahead {
		case 0:
			return "Waiting for the Lead: " + turnWords(t.Kind) + " (next)."
		default:
			return fmt.Sprintf("Waiting for the Lead: %s (%d ahead).", turnWords(t.Kind), ahead)
		}
	}
	return ""
}
