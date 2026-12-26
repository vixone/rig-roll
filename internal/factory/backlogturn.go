package factory

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// An idle team takes from the Backlog (T-164; hub design §4.3). The Backlog
// holds only ideas nobody has decided on, so in auto mode, while nothing
// waits to start and a new task has room, the Lead gets one turn of kind
// backlog that lists every Backlog task it has not judged. It answers one
// line per task and rig-roll carries the lines out. A task it keeps has its
// reason (Item.Kept) and is listed again once its request changed; the weekly
// look (stale.go) asks about it after 30 days.
//
// The question (judgeAsk), its answer lines (parseJudgements) and what they
// do (judge) say nothing about why the Lead is asked, so another look at the
// Backlog can use them too.

// Kept is the Lead's word that a task stays in the Backlog, and why.
type Kept struct {
	At  string `json:"at"`
	Why string `json:"why"`
}

const keptPrefix = "Kept in the Backlog: "

// ListedTask is a task as the Lead was asked about it: one that moved, or
// that the owner edited, since then is not touched by the answer.
type ListedTask struct {
	ID    string `json:"id"`
	Gen   int    `json:"gen"`
	Edits int    `json:"edits"`
}

// backlogRetry is how long a turn that failed or was stopped waits before
// the Lead is asked again.
const backlogRetry = 15 * time.Minute

// backlogDue is the tasks the Lead is to judge now, or none. Call with f.mu
// held.
func (f *Factory) backlogDue() []*Item {
	if f.shut || f.isClosed() || f.noStarts() || !f.st.Config.Auto || f.overLimit() || f.sharedActive() || f.member(f.def.Foreman) == nil {
		return nil
	}
	for _, it := range f.items {
		if isTask(it) && it.Lane == LaneWaiting {
			return nil
		}
	}
	if _, _, held := f.newTaskHold(0); held {
		return nil
	}
	var out []*Item
	for _, it := range f.backlogTasks() {
		if it.Kept == nil {
			out = append(out, it)
		}
	}
	return out
}

// backlogAsk queues the Lead's turn when it is due. The engine calls it when
// it finds nothing more to start, which is also so when the team opens and
// when auto mode is switched on; the watchdog calls it for what wakes
// nobody, such as a new day's spend.
func (f *Factory) backlogAsk() {
	f.mu.Lock()
	pending := f.leadTurnOf("backlog") != nil
	if pending || time.Now().Before(f.backlogAgain) || len(f.backlogDue()) == 0 {
		f.mu.Unlock()
		return
	}
	f.st.LeadQueue = append(f.st.LeadQueue, &LeadTurn{ID: f.nextID("L"), Kind: "backlog", At: now()})
	f.saveState()
	f.mu.Unlock()
	f.changed()
	f.kickLead()
}

// leadTurnOf is the first turn of a kind in the Lead's queue, or nil. Call
// with f.mu held.
func (f *Factory) leadTurnOf(kind string) *LeadTurn {
	for _, t := range f.st.LeadQueue {
		if t.Kind == kind {
			return t
		}
	}
	return nil
}

// backlogTake writes the turn's prompt as the Lead takes it, from the
// Backlog as it is then, and says false when it is not due any more. Call
// with f.mu held.
func (f *Factory) backlogTake(t *LeadTurn) bool {
	due := f.backlogDue()
	if len(due) == 0 {
		return false
	}
	t.Prompt = "Auto mode is on, nothing waits to start, and the team has room for a new task. These tasks are in the Backlog and you have not judged them yet. Decide each one now. Work that is agreed, or that you can decide for the owner, starts; only an idea that still needs a decision stays. rig-roll carries your lines out, so do not move, stop or file tasks yourself in this turn.\n\n" + f.judgeAsk(due)
	t.Listed = nil
	for _, it := range due {
		t.Listed = append(t.Listed, ListedTask{ID: it.ID, Gen: it.Gen, Edits: len(it.Edits)})
	}
	return true
}

// backlogEnded carries out the Lead's answer and gives back what tells the
// owner. A turn that failed or was stopped judged nothing. Call with f.mu
// held, the turn out of the queue.
func (f *Factory) backlogEnded(t *LeadTurn, res leadResult) func() {
	kind, text := "note", ""
	why := noAnswer(res)
	switch {
	case why != "":
		f.backlogAgain = time.Now().Add(backlogRetry)
		kind, text = "error", f.named("The Lead did not get through the Backlog: ")+f.named(why)+". It is asked again in 15 minutes."
	case !f.st.Config.Auto:
		text = f.named("Auto mode was switched off while the Lead went through the Backlog, so nothing was moved.")
	default:
		did := f.judge(t.Listed, res.reply)
		if did == "" {
			return func() {}
		}
		text = f.named("The line was empty, so the Lead went through the Backlog. ") + did
	}
	lead := f.def.Foreman
	return func() {
		f.emit(Event{Kind: kind, Member: lead, Text: text})
		f.changed()
	}
}

// noAnswer says why a turn of the Lead's brought no answer, or "".
func noAnswer(res leadResult) string {
	switch {
	case res.err != nil:
		return strings.TrimRight(res.err.Error(), ".")
	case res.aborted:
		return "its turn was stopped"
	case strings.TrimSpace(res.reply) == "":
		return "the Lead gave no answer"
	}
	return ""
}

// --- the question and its answer lines ---

// filedBy is who put a task in the Backlog: "owner" or "lead". A task from
// before Item.Filed says it in its messages; one that does not is the
// owner's.
func (f *Factory) filedBy(it *Item) string {
	if it.Filed != "" {
		return it.Filed
	}
	for i := len(it.Blocks) - 1; i >= 0; i-- {
		b := it.Blocks[i]
		if b.Who == "rig-roll" && strings.HasPrefix(b.Text, "Moved by ") && strings.Contains(b.Text, " to "+LaneName(LaneBacklog)+".") {
			if strings.HasPrefix(b.Text, "Moved by the Lead ") {
				return "lead"
			}
			return "owner"
		}
	}
	if len(it.Blocks) > 0 && it.Blocks[0].Who == f.def.Foreman {
		return "lead"
	}
	return "owner"
}

// judgeAsk lists tasks of the Backlog and says how the Lead answers. Call
// with f.mu held.
func (f *Factory) judgeAsk(tasks []*Item) string {
	// A long Backlog gets less room for each task, so the turn stays short.
	room := min(4000, max(400, 60000/max(1, len(tasks))))
	var b strings.Builder
	b.WriteString("## The tasks, the longest in the Backlog first\n")
	for _, it := range tasks {
		who := "you"
		if f.filedBy(it) == "owner" {
			who = "the owner, so only the owner starts or closes it"
		}
		fmt.Fprintf(&b, "\n### %s: %s\n\nIn the Backlog for %s. Put there by %s.", it.ID, oneLine(it.Title), backlogAge(it), who)
		if it.Branch != "" {
			b.WriteString(" Parked with work on its branch " + it.Branch + ".")
		}
		if n := f.needsWords(it); n != "" {
			b.WriteString(" It " + n + ".")
		}
		text := strings.TrimSpace(it.Run.Request)
		if cut := clipRunes(text, room); cut != text {
			text = cut + "\n(Cut here; all of it is in " + f.itemPath(it.ID) + ".)"
		}
		b.WriteString("\n\n> " + strings.ReplaceAll(text, "\n", "\n> ") + "\n")
	}
	b.WriteString("\n## Your answer\n\nOne line for each task of the Backlog above, in exactly one of these forms, which rig-roll reads:\n\n" +
		"T-n: start\n" +
		"T-n: start after T-m, T-k\n" +
		"T-n: keep: the reason, in one short sentence\n" +
		"T-n: close: the reason, in one short sentence\n\n" +
		"start puts it in line. start after holds it in Blocked until those tasks are merged. keep leaves it in the Backlog; the owner reads your reason, and you are asked about it again when its request changes, or after 30 days. close ends it for good, for work nobody needs. A task with no such line stays and counts as kept. " +
		"rig-roll refuses start and close for a task the owner put in the Backlog: when you think it should start or close, put that to the owner with ask_owner (about T-n), and keep it with that as the reason. The answer comes to you as a message.")
	return b.String()
}

// judgement is the Lead's answer line for one task.
type judgement struct {
	Do    string   // start, keep or close; "" for no readable line
	After []string // start: the tasks it waits for
	Why   string
}

var (
	judgeRE   = regexp.MustCompile("(?im)^[ \t>*_`#-]*(?:\\d+[.)][ \t]*)?[*_`]*(T-\\d+)[*_`]*[ \t]*:[ \t*_`]*(start after|start|keep|close)\\b[ \t*_`]*(.*)$")
	afterRE   = regexp.MustCompile(`(?i)^T-\d+(?:(?:\s*,\s*(?:and\s+)?|\s+and\s+)T-\d+)*\W*$`)
	judgeIDRE = regexp.MustCompile(`(?i)\bT-\d+`)
)

// parseJudgements reads the answer lines of a reply, by task. The last
// readable line of a task counts. A start with other words behind it ("start
// when T-3 is merged") is not readable: the task then stays, which can be
// mended; a start cannot.
func parseJudgements(reply string) map[string]judgement {
	out := map[string]judgement{}
	for _, m := range judgeRE.FindAllStringSubmatch(reply, -1) {
		j := judgement{Do: strings.ToLower(m[2])}
		rest := strings.Trim(m[3], " \t\r*_`")
		reason, marked := rest, false
		for _, mark := range []string{":", "-", "–", "—"} {
			if s, ok := strings.CutPrefix(rest, mark); ok {
				reason, marked = strings.TrimSpace(s), true
				break
			}
		}
		bare := strings.Trim(rest, ".") == ""
		switch j.Do {
		case "start after":
			ids, _, _ := strings.Cut(rest, ":")
			if !afterRE.MatchString(ids) {
				continue
			}
			j.Do = "start"
			for _, id := range judgeIDRE.FindAllString(ids, -1) {
				j.After = append(j.After, taskID(id))
			}
		case "start":
			if !bare && !(marked && !judgeIDRE.MatchString(reason)) {
				continue
			}
		default:
			if !bare && !marked {
				continue
			}
			if !bare {
				j.Why = oneLine(reason)
			}
		}
		out[taskID(m[1])] = j
	}
	return out
}

// judge carries out the Lead's answer about the listed tasks and says in a
// few words what was started, what was closed and what stayed and why; ""
// when none of them was still as listed. Call with f.mu held; the caller
// saves the state.
func (f *Factory) judge(listed []ListedTask, reply string) string {
	answers := parseJudgements(reply)
	var started, closed, stayed, refused []string
	at := staleNow().UTC().Format(time.RFC3339) // one time, so they come back together
	for _, l := range listed {
		it := f.items[l.ID]
		if it == nil || !inBacklog(it) || it.Gen != l.Gen || ownerEdited(it, l.Edits) {
			continue // it is not the task the Lead judged any more
		}
		j := answers[it.ID]
		why := j.Why
		switch {
		case j.Do == "":
			why = f.named("the Lead gave no readable answer for it.")
		case j.Do == "keep" && why == "":
			why = f.named("the Lead gave no reason.")
		case j.Do == "keep":
		case f.filedBy(it) == "owner":
			why = f.named("the Lead would ") + j.Do + " it, but you put it here, so only you do that."
			if j.Why != "" {
				why += " Its reason: " + j.Why
			}
			refused = append(refused, fmt.Sprintf("%s was not %s: the owner put it in the Backlog, so only the owner decides that. Put it to them with ask_owner (about %s).", it.ID, pastOf(j.Do), it.ID))
		case j.Do == "close" && why == "":
			why = f.named("the Lead would close it, but gave no reason.")
			refused = append(refused, it.ID+" was not closed: you gave no reason.")
		case j.Do == "close":
			f.closeTask(it, f.named("the Lead"), why)
			closed = append(closed, it.ID+" ("+clipRunes(strings.TrimRight(why, "."), 160)+")")
			continue
		default:
			err := f.startKept(it, j.After)
			if err == nil {
				if it.Lane == LaneBlocked {
					started = append(started, it.ID+" (after "+strings.Join(it.Needs, ", ")+")")
				} else {
					started = append(started, it.ID)
				}
				continue
			}
			why = f.named("the Lead would start it, but that did not work: ") + err.Error()
			refused = append(refused, it.ID+" was not started: "+err.Error())
		}
		it.Kept = &Kept{At: at, Why: clipRunes(oneLine(why), 300)}
		it.Summary = keptPrefix + it.Kept.Why
		f.saveItem(it)
		stayed = append(stayed, it.ID+" ("+clipRunes(strings.TrimRight(it.Kept.Why, "."), 160)+")")
	}
	if len(refused) > 0 {
		// Told at the head of the Lead's next turn, never in one of its own.
		f.st.NotesTold = append(f.st.NotesTold, "From your answer about the Backlog: "+strings.Join(refused, " "))
	}
	var said []string
	for _, p := range []struct {
		word string
		ids  []string
	}{{"Started: ", started}, {"Closed: ", closed}, {"Stayed: ", stayed}} {
		if len(p.ids) > 0 {
			said = append(said, p.word+strings.Join(p.ids, ", ")+".")
		}
	}
	return strings.Join(said, " ")
}

func pastOf(do string) string {
	if do == "close" {
		return "closed"
	}
	return "started"
}

// startKept puts a Backlog task in line, or in Blocked while a task it
// needs, one of after among them, is not merged. Nothing changes when it
// fails. Call with f.mu held.
func (f *Factory) startKept(it *Item, after []string) error {
	was := it.Needs
	if len(after) > 0 {
		needs, err := f.checkNeeds(it.ID, append(append([]string(nil), was...), after...))
		if err != nil {
			return err
		}
		it.Needs = needs
	}
	if _, _, err := f.handMove("lead", it.ID, LaneWaiting, HandMove{Seen: LaneBacklog, quiet: true}); err != nil {
		it.Needs = was
		return err
	}
	return nil
}

// ownerEdited says whether the owner edited a task after its first n edits.
func ownerEdited(it *Item, n int) bool {
	for _, e := range it.Edits[min(n, len(it.Edits)):] {
		if e.By == "you" {
			return true
		}
	}
	return false
}

// ownersInBacklog refuses the Lead's own move or close of a task the owner
// put in the Backlog while the Lead goes through it: there only the answer
// lines count. In any other turn the owner may have asked for it. Call with
// f.mu held.
func (f *Factory) ownersInBacklog(it *Item) error {
	t := f.leadTurnOf("backlog")
	if t == nil || !t.Running {
		t = f.leadTurnOf("look")
	}
	if t == nil || !t.Running || !inBacklog(it) || f.filedBy(it) != "owner" {
		return nil
	}
	return fmt.Errorf("The owner put %s in the Backlog, so only the owner starts or closes it. Put it to them with ask_owner (about %s).", it.ID, it.ID)
}
