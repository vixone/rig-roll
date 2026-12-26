package factory

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/worktree"
)

// The Lead's look at a task that takes long (T-299). On the watchdog's
// 30-second pass, the work time of each task whose member works it now is
// added up. At a sign (longLimits, lanes.go) the Lead gets one turn of kind
// long, and answers go on, steer or stop. The look itself does not reach the
// member; only a steer does.

// LongWatch is what a task's looks go by, kept in state.json.
type LongWatch struct {
	// Stage and Visit (the stages worked before it) name the stretch Worked
	// counts; Worked and Next are seconds of work.
	Stage  string  `json:"stage"`
	Visit  int     `json:"visit"`
	Worked float64 `json:"worked"`
	Next   float64 `json:"next"`
	// Returned says the Lead has looked at the task for its returns.
	Returned bool `json:"returned,omitempty"`
	// Looks are the last looks, a line each.
	Looks []string `json:"looks,omitempty"`
}

// LongLook is what a turn of kind long was asked about.
type LongLook struct {
	Why     string `json:"why"`
	Stage   string `json:"stage"`
	Visit   int    `json:"visit"`
	Minutes int    `json:"minutes,omitempty"` // of work, when the Lead was asked
}

// memberStep is one thing a member did, for the Lead's look.
// shortcut: kept in memory, so a restart loses the steps before it.
type memberStep struct {
	task, id, words string
	at              time.Time
	took            time.Duration
	open            bool
}

const (
	stepsKept  = 30
	stepsShown = 15
	looksKept  = 5
	// lookSteerMark begins the words a steer gives the member.
	lookSteerMark = "rig-roll: a word from the Lead, which looked at how long this stage takes."
)

// isLookSteer says whether a message the model was given is that steer: it
// is no side message, so what the member says after it is its hand-over.
func isLookSteer(content []byte) bool { return bytes.Contains(content, []byte(lookSteerMark)) }

// noteStep keeps one step of the member. Call with m.mu held.
func (m *Member) noteStep(s memberStep) {
	s.task, s.at = m.current, longNow()
	m.steps = append(m.steps, s)
	if n := len(m.steps) - stepsKept; n > 0 {
		m.steps = slices.Delete(m.steps, 0, n)
	}
}

// endStep closes the step of a tool call. Call with m.mu held.
func (m *Member) endStep(id string) {
	for i := range m.steps {
		if s := &m.steps[i]; s.open && s.id == id {
			s.open, s.took = false, longNow().Sub(s.at)
		}
	}
}

// longWorker is the copy whose work on a task counts now, or nil: a held
// team, a limit and a wait for an answer are not work. The Lead's own stage
// has no copy, so it gets no look. Call with f.mu held.
func (f *Factory) longWorker(it *Item) *Member {
	r := it.Run
	if it.Kind != "conversation" || r == nil || r.Step != "work" || r.Paused != "" || it.State == "done" || f.atLimit(it) {
		return nil
	}
	if w, _ := askWait(it); w != "" {
		return nil
	}
	m := f.holder(it.ID)
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.busy || m.held {
		return nil
	}
	return m
}

// longOf is a task's watch, its time new for a new stretch of work. Call
// with f.mu held.
func (f *Factory) longOf(it *Item) *LongWatch {
	w := f.st.Long[it.ID]
	if w == nil {
		w = &LongWatch{}
		if f.st.Long == nil {
			f.st.Long = map[string]*LongWatch{}
		}
		f.st.Long[it.ID] = w
	}
	if r := it.Run; w.Stage != r.Stage || w.Visit != len(r.Log) {
		w.Stage, w.Visit, w.Worked, w.Next = r.Stage, len(r.Log), 0, longLimits.Stage.Seconds()
	}
	return w
}

// returns counts how often a task was sent back, the stage it is at
// included. Call with f.mu held.
func (f *Factory) returns(it *Item) int {
	return f.sentBack(append(slices.Clone(it.Run.Log), StageRun{Stage: it.Run.Stage}))
}

// watchLong is the pass that finds the tasks that take long.
func (f *Factory) watchLong() {
	at := longNow()
	f.mu.Lock()
	// The first pass after a start adds nothing.
	var dt time.Duration
	if !f.longAt.IsZero() {
		dt = min(max(at.Sub(f.longAt), 0), time.Minute)
	}
	f.longAt = at
	if f.shut || f.isClosed() || f.st.Held || f.hold != nil || f.overLimit() || f.member(f.def.Foreman) == nil {
		f.mu.Unlock()
		return
	}
	save, asked := false, []string{}
	for id := range f.st.Long {
		if it := f.items[id]; it == nil || it.State == "done" {
			delete(f.st.Long, id)
			save = true
		}
	}
	var ids []string
	for id := range f.items {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return idNum(ids[i]) < idNum(ids[j]) })
	for _, id := range ids {
		it := f.items[id]
		m := f.longWorker(it)
		if m == nil {
			continue
		}
		w := f.longOf(it)
		w.Worked += dt.Seconds()
		save = save || dt > 0
		open := slices.ContainsFunc(f.st.LeadQueue, func(t *LeadTurn) bool { return t.Kind == "long" && t.Task == id })
		var why []string
		m.mu.Lock()
		for i := range m.calls {
			c := &m.calls[i]
			c.counted += dt
			if c.counted < longLimits.Command || c.told {
				continue
			}
			if open {
				c.told = true // the open look shows it
				continue
			}
			why = append(why, fmt.Sprintf("one command has run for %s: %s", minutes(c.counted), c.words))
		}
		m.mu.Unlock()
		if open {
			continue
		}
		if w.Worked >= w.Next {
			why = append(why, fmt.Sprintf("the %s stage has been worked on for %s", w.Stage, minutes(seconds(w.Worked))))
		}
		if n := f.returns(it); !w.Returned && n >= longLimits.Returns {
			why = append(why, fmt.Sprintf("it has been sent back %d times", n))
		}
		if len(why) == 0 {
			continue
		}
		f.st.LeadQueue = append(f.st.LeadQueue, &LeadTurn{ID: f.nextID("L"), Task: id, Kind: "long", At: now(),
			Long: &LongLook{Why: strings.Join(why, "; "), Stage: w.Stage, Visit: w.Visit}})
		save, asked = true, append(asked, id)
	}
	if save {
		f.saveState()
	}
	if len(asked) > 0 {
		f.leadChanged(asked...)
	}
	f.mu.Unlock()
	if len(asked) > 0 {
		f.changed()
		f.kickLead()
	}
}

func seconds(n float64) time.Duration { return time.Duration(n * float64(time.Second)) }

// longStill says whether a task is still in the stretch a look is about.
// Call with f.mu held.
func longStill(it *Item, l *LongLook) bool {
	if it == nil || it.Run == nil || l == nil {
		return false
	}
	r := it.Run
	return it.State != "done" && r.Paused == "" && r.Step == "work" && r.Stage == l.Stage && len(r.Log) == l.Visit
}

// longTake says whether a look is still due as the Lead takes it, and counts
// what it shows as looked at. Call with f.mu held.
func (f *Factory) longTake(t *LeadTurn) bool {
	it := f.items[t.Task]
	if !longStill(it, t.Long) {
		return false
	}
	w := f.longOf(it)
	t.Long.Minutes = int(seconds(w.Worked) / time.Minute)
	w.Next = w.Worked + longLimits.Again.Seconds()
	w.Returned = w.Returned || f.returns(it) >= longLimits.Returns
	if m := f.holder(it.ID); m != nil {
		m.mu.Lock()
		for i := range m.calls {
			c := &m.calls[i]
			c.told = c.told || c.counted >= longLimits.Command
		}
		m.mu.Unlock()
	}
	return true
}

// longText is the Lead's turn: what it needs to judge without reading
// session files. It takes f.mu itself, and runs git without it.
func (f *Factory) longText(id string, l *LongLook) string {
	f.loadArchive() // for the usual time
	f.mu.Lock()
	it := f.items[id]
	if it == nil || it.Run == nil {
		f.mu.Unlock()
		return id + " is gone."
	}
	r, w := it.Run, f.longOf(it)
	zone := f.ownerLoc()
	clock := func(t time.Time) string { return t.In(zone).Format("15:04") }
	who := "the member"
	var steps, running []string
	if m := f.holder(id); m != nil {
		who = f.workerLabel(m)
		m.mu.Lock()
		for _, s := range m.steps {
			if s.task != id {
				continue
			}
			line := clock(s.at) + " " + s.words
			switch {
			case s.open:
				line += " (running)"
			case s.id != "":
				line += " (" + took(s.took) + ")"
			}
			steps = append(steps, line)
		}
		for _, c := range m.calls {
			running = append(running, fmt.Sprintf("%s, since %s (%s of work time)", c.words, clock(c.at), took(c.counted)))
		}
		m.mu.Unlock()
	}
	steps = steps[max(0, len(steps)-stepsShown):]

	var b strings.Builder
	fmt.Fprintf(&b, "%s takes long. Why this look: %s.\nIs the work still worth its time?\n\n## The request\n", id, l.Why)
	b.WriteString("> " + strings.ReplaceAll(ClipRunes(strings.TrimSpace(r.Request), 2000), "\n", "\n> ") + "\n")
	fmt.Fprintf(&b, "\n## What counts as done (%s)\n", f.briefPath(id))
	for i, c := range r.Criteria {
		fmt.Fprintf(&b, "%d. %s\n", i+1, c.Text)
	}
	if len(r.Criteria) == 0 {
		b.WriteString("No criteria.\n")
	}
	fmt.Fprintf(&b, "\n## Time and cost\nStage %s, worked by %s: %s of work so far (waits for an answer, limits and restarts left out).\n", w.Stage, who, took(seconds(w.Worked)))
	b.WriteString(f.usualTime(w.Stage) + "\n")
	var earlier []string
	for _, s := range r.Log {
		earlier = append(earlier, s.Stage+" "+took(seconds(s.Seconds)))
	}
	if len(earlier) > 0 {
		fmt.Fprintf(&b, "Stages of this task before it: %s.\n", strings.Join(earlier, ", "))
	}
	if n := f.returns(it); n > 0 {
		fmt.Fprintf(&b, "Sent back %d %s.\n", n, plural2(n, "time", "times"))
	}
	fmt.Fprintf(&b, "Cost of the task so far: %s.\n", usd(it.Cost))
	list := func(title, none string, lines []string) {
		b.WriteString("\n## " + title + "\n")
		if len(lines) == 0 {
			b.WriteString(none + "\n")
		}
		for _, s := range lines {
			b.WriteString("- " + s + "\n")
		}
	}
	list("What "+who+" did last, oldest first", "Nothing seen since rig-roll started.", steps)
	list("Running now", "No command.", running)
	git, project, branch, base := f.git, f.Project, it.Branch, r.Base
	looks := slices.Clone(w.Looks)
	f.mu.Unlock()

	var commits []string
	if git && branch != "" {
		commits = worktree.Subjects(project, branch, base)
	}
	list("Commits on the branch, newest first", "None yet.", commits)
	list("Earlier looks at this task", "None.", looks)
	fmt.Fprintf(&b, "\n## Your part\nJudge whether the time still to come is worth what it brings to the owner, and whether your own criteria are what makes it long. You may also split work off or ask the owner (ask_owner). This look did not interrupt %s; only a steer reaches it.\n\nEnd your reply with exactly one of these, which rig-roll reads:\n\n"+
		"LOOK: go on 45\n  (look again after that many more minutes of work, %d to %d; without a number, %d)\n"+
		"LOOK: steer: <words for %s; everything from here to the end of your reply is given to it>\n"+
		"LOOK: stop: <why, in words the owner reads>\n",
		who, int(longLimits.Least/time.Minute), int(longLimits.Most/time.Minute), int(longLimits.Again/time.Minute), who)
	return b.String()
}

// took is a length of time in the words of a look.
func took(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d/time.Second))
	}
	return minutes(d)
}

// usualTime says how long a stage usually takes in this team, over all
// tasks. Call with f.mu held.
func (f *Factory) usualTime(stage string) string {
	var secs []float64
	for _, it := range f.withArchived() {
		if it.Run == nil {
			continue
		}
		for _, s := range it.Run.Log {
			if s.Stage == stage && s.Seconds > 0 {
				secs = append(secs, s.Seconds)
			}
		}
	}
	if len(secs) == 0 {
		return "No earlier run of this stage to compare with."
	}
	sort.Float64s(secs)
	return fmt.Sprintf("Usual for %s in this team: half take up to %s, nine in ten up to %s (%d runs).",
		stage, took(seconds(quantile(secs, .5))), took(seconds(quantile(secs, .9))), len(secs))
}

var (
	lookRE = regexp.MustCompile("(?im)^[ \t>*_`#-]*LOOK[*_`]*[ \t]*:[ \t*_`]*(go on|steer|stop)\\b[*_`]*")
	goOnRE = regexp.MustCompile(`(?i)^(?::|,)?\s*(?:(?:in |for )?(\d+)(?: ?min(?:ute)?s?)?)?\.?$`)
)

// parseLook reads the Lead's answer: the last LOOK: line counts. do is "go
// on", "steer" or "stop", or "" for an answer in no such form. words are
// what follows a steer or a stop, to the reply's end.
func parseLook(reply string) (do string, after time.Duration, words string) {
	all := lookRE.FindAllStringSubmatchIndex(reply, -1)
	if all == nil {
		return "", 0, ""
	}
	at := all[len(all)-1]
	do, rest := strings.ToLower(reply[at[2]:at[3]]), reply[at[1]:]
	if do == "go on" {
		line, _, _ := strings.Cut(rest, "\n")
		m := goOnRE.FindStringSubmatch(strings.Trim(line, " \t\r*_`"))
		if m == nil {
			return "", 0, ""
		}
		if n, err := strconv.Atoi(m[1]); err == nil {
			after = min(max(time.Duration(min(n, 10000))*time.Minute, longLimits.Least), longLimits.Most)
		}
		return do, after, ""
	}
	words = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), ":"))
	if words == "" {
		return "", 0, ""
	}
	return do, 0, words
}

// noteLook leaves a look's one line in the task's chat, and keeps it for the
// next look. Call with f.mu held.
func (f *Factory) noteLook(it *Item, line string) {
	f.keepLook(it, line)
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: line, At: now()})
	f.saveItem(it)
	f.saveState()
}

// keepLook keeps a look's line for the next look. Call with f.mu held.
func (f *Factory) keepLook(it *Item, line string) {
	w := f.st.Long[it.ID]
	if w == nil {
		return
	}
	w.Looks = append(w.Looks, longNow().In(f.ownerLoc()).Format("Jan 2 15:04")+": "+line)
	w.Looks = w.Looks[max(0, len(w.Looks)-looksKept):]
}

func (f *Factory) ownerLoc() *time.Location {
	if loc, err := time.LoadLocation(f.ownerZone()); err == nil {
		return loc
	}
	return time.Local
}

// longEnded carries out the Lead's answer. No answer, or one in no readable
// form, counts as go on. Call with f.mu held, the turn out of the queue; what
// it gives back runs without it.
func (f *Factory) longEnded(t *LeadTurn, res leadResult) func() {
	it, l := f.items[t.Task], t.Long
	if it == nil || it.Run == nil || l == nil {
		return func() {}
	}
	do, after, words := parseLook(res.reply)
	if noAnswer(res) != "" {
		do, after, words = "", 0, ""
	}
	start := fmt.Sprintf("The Lead looked at this after %s in %s", minutes(time.Duration(l.Minutes)*time.Minute), l.Stage)
	said := do
	if said == "" {
		said = "go on"
	}
	switch {
	case !longStill(it, l):
		f.noteLook(it, start+" and said "+said+", but it had moved on by then, so nothing was done.")
	case do == "stop":
		id, why := it.ID, fmt.Sprintf("after a look at %s in %s: %s", minutes(time.Duration(l.Minutes)*time.Minute), l.Stage, oneLine(words))
		return func() {
			err := f.stopTask(id, f.named("the Lead"), why)
			f.mu.Lock()
			defer f.mu.Unlock()
			if it := f.items[id]; it != nil {
				if err != nil {
					f.noteLook(it, start+": stop, but it could not be stopped: "+err.Error())
					return
				}
				f.keepLook(it, start+": stop: "+oneLine(words)) // the stop's own block is the line
				f.saveState()
			}
		}
	case do == "steer":
		id := it.ID
		return func() { f.steerLook(id, l, start, words) }
	default:
		if after == 0 {
			after = longLimits.Again
		}
		w := f.longOf(it)
		w.Next = w.Worked + after.Seconds()
		how := ": go on."
		if do == "" {
			how = ": no readable answer, so it goes on."
		}
		f.noteLook(it, start+how+" Next look after "+minutes(after)+" more of work.")
	}
	return func() {}
}

// steerLook gives the Lead's words to the member at work, or keeps them for
// its next brief when no turn takes them.
func (f *Factory) steerLook(id string, l *LongLook, start, words string) {
	f.mu.Lock()
	var m *Member
	if it := f.items[id]; longStill(it, l) {
		m = f.holder(id)
	}
	f.mu.Unlock()
	told := ""
	if m != nil {
		m.mu.Lock()
		p, stops := m.proc, m.stops
		ready := p != nil && m.busy && m.current == id && m.midAsked == "" && !m.noting && !m.aside
		m.mu.Unlock()
		if ready {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			// A refusal means the turn ended first.
			_, err := m.send(ctx, p, map[string]any{"type": "steer", "message": lookSteerMark + "\n\n" + words +
				"\n\nGo on with your stage with this in mind. Your last message is still the stage's hand-over, so write all of it there."}, stops)
			if err == nil {
				told = f.workerLabel(m)
			}
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	if it == nil || it.Run == nil {
		return
	}
	line := start + ": steer. "
	switch {
	case told != "":
		line += told + " was told: "
	case longStill(it, l):
		it.Run.Notes = append(it.Run.Notes, f.named(fmt.Sprintf("The Lead looked at how long the %s stage took and said:\n", l.Stage))+words)
		line += "No turn could take it now, so it goes with the next brief: "
	default:
		line = start + " and said steer, but it had moved on by then, so nothing was done: "
	}
	f.noteLook(it, line+ClipRunes(oneLine(words), 500))
}
