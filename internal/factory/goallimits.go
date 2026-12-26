package factory

// A goal rests at its limits and goes on (T-257). No new turn of a goal
// starts at its spending cap, or while its account is at its usage limit;
// no new worker starts while free memory or the account's window is short.
// Turns under way finish, and all work is kept.

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/platform"
)

const (
	// workerMemory is the free memory each new worker of a goal needs.
	workerMemory = 512 << 20
	// usageHolds is the percent of the account's 5-hour or weekly window at
	// which a goal gets no new worker.
	usageHolds = 90
	// justStarted is how long a worker given a piece has not yet taken its
	// memory.
	justStarted = 30 * time.Second
)

// readMemory reads the computer's free memory; tests put their own here.
var readMemory = platform.FreeMemory

var (
	// errRest: the account's usage limit cut the turn off.
	errRest = errors.New("the account's usage limit cut the turn off")
	// errHeld: the goal reached a limit before the turn was sent.
	errHeld = errors.New("the goal is at a limit")
)

// goalLimits is what a Factory keeps of its goals' limits. None of it needs
// to outlive a restart. f.mu guards it.
type goalLimits struct {
	free    int64 // free memory in bytes, when known
	known   bool
	readAt  time.Time
	windows map[string]float64 // provider -> its fullest window, in percent
	labels  map[string]string  // provider -> that window in words
	grants  []time.Time        // workers given a goal's piece lately
	short   map[string]string  // piece -> why it got no worker
}

// limitGoal is the goal whose limits hold for a task: the goal itself, or
// the one the task is a piece of; nil for any other. Call with f.mu held.
func (f *Factory) limitGoal(it *Item) *Item {
	if it == nil {
		return nil
	}
	if it.PartOf != "" {
		if g := f.items[it.PartOf]; g != nil && g.Goal != nil {
			return g
		}
		return nil
	}
	if f.isGoal(it) {
		return it
	}
	return nil
}

// resting is when a goal's rest at the account's limit ends, while it lasts.
func resting(g *Item) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, g.RestUntil)
	return t, err == nil && limitClock().Before(t)
}

// overCap says whether a goal has spent its cap with more to do than the
// merge.
func overCap(g *Item) bool {
	if !released(g) || g.Run == nil || g.Goal.Cap <= 0 || g.GoalSpent < g.Goal.Cap || g.Lane == LaneDone || g.State == "done" {
		return false
	}
	switch g.Run.Step {
	case "merge", "conflict", "done":
		return false
	}
	return true
}

// goalStop says why no new turn of a goal starts now, or "". Call with
// f.mu held.
func (f *Factory) goalStop(g *Item) string {
	if g == nil {
		return ""
	}
	if t, ok := resting(g); ok {
		return fmt.Sprintf("Resting until %s: the account is at its usage limit. %s goes on by itself then.", f.restWords(t), g.ID)
	}
	if overCap(g) {
		return fmt.Sprintf("%s is held at its spending cap: it spent %s of %s. No new turn starts until you raise it.", g.ID, dollars(cents(g.GoalSpent)), dollars(g.Goal.Cap))
	}
	return ""
}

// restWords is a time on the owner's clock: 14:00 today, else with the day.
func (f *Factory) restWords(t time.Time) string {
	loc, err := time.LoadLocation(f.ownerZone())
	if err != nil {
		loc = time.Local
	}
	t, now := t.In(loc), limitClock().In(loc)
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("Jan 2 15:04")
}

func cents(v float64) float64 { return math.Round(v*100) / 100 }

// heldStep says why the run's own next turn may not be sent now, or "".
// Call with f.mu held.
func (f *Factory) heldStep(it *Item) string {
	if s := it.Run.Step; s != "work" && !(s == "report" && it.PartOf == "") {
		return ""
	}
	return f.goalStop(f.limitGoal(it))
}

// heldTurn says whether a turn of the Lead's queue waits for its goal's
// limit. The owner's words, members' messages and a linked team's never do,
// but one of a linked team that the account's limit cut off would only be cut
// again. While the team is paused every turn waits but the owner's own
// message. Call with f.mu held.
func (f *Factory) heldTurn(t *LeadTurn) bool {
	if f.st.Pause != nil && !(t.Owner && t.Kind == "owner") {
		return true
	}
	return !t.Owner && t.Kind != "member" && (t.Kind != "team" || t.Limited) && f.goalStop(f.limitGoal(f.items[t.Task])) != "" || f.stillHeld(t)
}

// billGoal counts new cost against its goal: a member's by the task of its
// session, the Lead's, who keeps one session, by the task of the turn it is
// on. Call with f.mu held.
func (f *Factory) billGoal(m *Member, sid string, d float64) {
	task := sessionTask(sid)
	if m.Name == f.def.Foreman {
		m.mu.Lock()
		task = m.turnTask
		m.mu.Unlock()
	}
	if g := f.limitGoal(f.items[task]); g != nil {
		g.GoalSpent += d
		f.saveItem(g)
	}
}

// tryAgain is how long Pi's words for ChatGPT's limit say to wait.
var tryAgain = regexp.MustCompile(`(?i)try again in ~?(\d+) min`)

// accountLimit says whether a failed model call of m was the account's
// usage limit, and when that resets. Anthropic's words are those of any
// rate limit, so for it a window must also be full. Call with f.mu held.
func (f *Factory) accountLimit(m *Member, msg string) (time.Time, bool) {
	provider := ""
	m.mu.Lock()
	if m.liveModel != nil {
		provider = m.liveModel.Provider
	}
	m.mu.Unlock()
	if on := f.seatModelLocked(m); provider == "" && on != nil {
		provider = on.Provider
	}
	now := limitClock()
	codex := strings.Contains(msg, "You have hit your ChatGPT usage limit") || strings.Contains(msg, "subscription_sharing_usage_limit_exceeded")
	switch {
	case codex:
		provider = "openai-codex"
	case !isLimitError(msg) || provider != "anthropic" && provider != "":
		return time.Time{}, false
	default:
		provider = "anthropic"
	}
	var reset time.Time
	full := false
	if f.opt.Plan != nil {
		for _, p := range f.opt.Plan.View().Providers {
			for _, l := range p.Limits {
				if p.ID == provider && accountWindow(l.Label) && l.Percent != nil && *l.Percent >= 100 {
					full = true
					if t, err := time.Parse(time.RFC3339, l.ResetAt); err == nil && t.After(reset) {
						reset = t
					}
				}
			}
		}
	}
	if !codex && !full {
		return time.Time{}, false
	}
	if n := tryAgain.FindStringSubmatch(msg); codex && n != nil {
		minutes, _ := strconv.Atoi(n[1])
		reset = now.Add(time.Duration(minutes) * time.Minute)
	}
	if !reset.After(now) {
		reset = now.Add(limitRetryWait)
	}
	return reset, true
}

// accountWindow says whether a limit is the account's own, not a model's.
func accountWindow(label string) bool { return label == "5-hour" || label == "Weekly" }

// cutByAccount says whether m's failed turn for task was cut off by the
// account's limit and the task is a goal's: it moves to no other model.
func (f *Factory) cutByAccount(m *Member, msg string) bool {
	m.mu.Lock()
	task := m.turnTask
	m.mu.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.limitGoal(f.items[task]) == nil {
		return false
	}
	_, ok := f.accountLimit(m, msg)
	return ok
}

// restTurn puts the goal of task to rest when m's failed turn hit the
// account's limit. Call with f.mu held.
func (f *Factory) restTurn(task string, m *Member, msg string) bool {
	g := f.limitGoal(f.items[task])
	if g == nil || m == nil {
		return false
	}
	until, ok := f.accountLimit(m, msg)
	if !ok {
		return false
	}
	was, on := resting(g)
	if on && !until.After(was) {
		return true
	}
	g.RestUntil = until.UTC().Format(time.RFC3339)
	g.Summary = f.goalStop(g)
	if !on {
		g.Blocks = append(g.Blocks, Block{Who: "rig-roll", To: "you", Text: g.Summary, At: now()})
	}
	g.LimitSaid = true
	f.saveItem(g)
	f.saveState()
	f.wakeScale()
	return true
}

// carryOnPrompt is what a stage's member is sent after the account's limit
// cut its turn off. Call with f.mu held.
func (f *Factory) carryOnPrompt(it *Item, notes []string) string {
	text := fmt.Sprintf("# %s: %s\n\nYour last turn was cut off by the account's usage limit, before you had finished. Carry on with the stage from where you stopped, and end with its hand-over.", it.ID, it.Title)
	if len(notes) > 0 {
		text += "\n\n" + strings.Join(notes, "\n")
	}
	return text
}

// cutLead says, on a Lead turn sent again, why it comes again.
const cutLead = "Your answer to this was cut off by the account's usage limit. Go on from where you stopped and answer it now.\n\n"

// keepCut keeps a Lead turn the account's limit cut off in the queue, to be
// sent again when the rest ends. Call with f.mu held.
func (f *Factory) keepCut(id string, lead *Member, err error) bool {
	if err == nil {
		return false
	}
	for _, t := range f.st.LeadQueue {
		if t.ID == id && !t.Owner && t.Kind != "member" && f.restTurn(t.Task, lead, err.Error()) {
			t.Running, t.Limited = false, true
			f.saveState()
			f.leadChanged(t.Task)
			return true
		}
	}
	return false
}

// lookRoom reads the free memory and the account's windows, outside f.mu.
func (f *Factory) lookRoom() {
	f.mu.Lock()
	due := f.def.Goals && time.Since(f.limits.readAt) >= time.Second
	if due {
		f.limits.readAt = time.Now()
	}
	plans := f.opt.Plan
	f.mu.Unlock()
	if !due {
		return
	}
	free, known := readMemory()
	windows, labels := map[string]float64{}, map[string]string{}
	if plans != nil {
		for _, p := range plans.View().Providers {
			for _, l := range p.Limits {
				if accountWindow(l.Label) && l.Percent != nil && *l.Percent >= windows[p.ID] {
					windows[p.ID] = *l.Percent
					labels[p.ID] = fmt.Sprintf("the %s account's %s window is at %.0f%%", p.Name, l.Label, *l.Percent)
				}
			}
		}
	}
	f.mu.Lock()
	f.limits.free, f.limits.known, f.limits.windows, f.limits.labels = free, known, windows, labels
	f.mu.Unlock()
}

// noRoom says why a goal's piece gets no new worker now, or "". Call with
// f.mu held.
func (f *Factory) noRoom(it *Item) string {
	l := &f.limits
	l.grants = slices.DeleteFunc(l.grants, func(t time.Time) bool { return time.Since(t) >= justStarted })
	if l.known && l.free/workerMemory-int64(len(l.grants)) < 1 {
		return fmt.Sprintf("the computer's free memory is below %.1f GB for each new worker", float64(workerMemory)/(1<<30))
	}
	if st := f.stageOf(it.Run.Stage); st != nil {
		if r := f.role(st.Worker); r != nil && len(r.copies) > 0 {
			if on := f.seatModelLocked(r.copies[0]); on != nil && l.windows[on.Provider] >= usageHolds {
				return l.labels[on.Provider]
			}
		}
	}
	return ""
}

// workerGiven notes a worker given to a goal's piece. Call with f.mu held.
func (f *Factory) workerGiven(it *Item) {
	if f.limitGoal(it) != nil {
		f.limits.grants = append(f.limits.grants, time.Now())
	}
}

// shortWords says why a goal has fewer workers than it may, or "". Call
// with f.mu held.
func (f *Factory) shortWords(g *Item) string {
	for _, id := range f.active {
		why := f.limits.short[id]
		if x := f.items[id]; why != "" && x != nil && x.PartOf == g.ID && !f.holdsWorker(id) {
			return fmt.Sprintf("%s starts no more workers for now: %s.", g.ID, why)
		}
	}
	return ""
}

// atLimit says whether a task waits for its goal's limit: its run is not
// lost. Call with f.mu held.
func (f *Factory) atLimit(it *Item) bool {
	return f.limits.short[it.ID] != "" || f.goalStop(f.limitGoal(it)) != ""
}

func (f *Factory) holdsWorker(id string) bool {
	for _, on := range f.busy {
		if on == id {
			return true
		}
	}
	return false
}

// limitWords is the sentence a goal's or a piece's page shows while the goal
// is at a limit, or "". Call with f.mu held.
func (f *Factory) limitWords(it *Item) string {
	g := f.limitGoal(it)
	if g == nil || it.State == "done" || g.State == "done" || it.Lane == LaneDone || g.Lane == LaneDone {
		return ""
	}
	if why := f.goalStop(g); why != "" {
		return why
	}
	return f.shortWords(g)
}

// limitLines adds each goal's limit to the top bar's line on held work.
// Call with f.mu held.
func (f *Factory) limitLines(parts []string, first string) ([]string, string) {
	for _, g := range f.openGoals() {
		if why := f.limitWords(g); why != "" {
			parts = append(parts, why)
			if first == "" {
				first = g.ID
			}
		}
	}
	return parts, first
}

// openGoals are the goals not yet ended, by number. Call with f.mu held.
func (f *Factory) openGoals() []*Item {
	var out []*Item
	for _, g := range f.items {
		if (g.Goal != nil || g.RestUntil != "") && g.State != "done" && g.Lane != LaneDone && g.Lane != LaneStopped {
			out = append(out, g)
		}
	}
	slices.SortFunc(out, func(a, b *Item) int { return idNum(a.ID) - idNum(b.ID) })
	return out
}

// lookAtLimits ends rests, asks about a reached cap and keeps each goal's
// line saying what holds it. The scaling loop runs it.
func (f *Factory) lookAtLimits() {
	f.lookRoom()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shut || f.isClosed() || f.scaleQuiet {
		return
	}
	woke, changed := false, false
	// Over all of them: a goal that ended takes its cap card with it.
	for _, g := range f.items {
		if f.dropCap(g) {
			woke = true
		}
	}
	for _, g := range f.openGoals() {
		if _, on := resting(g); g.RestUntil != "" && !on {
			g.RestUntil, woke = "", true
			f.saveItem(g)
		}
		if overCap(g) {
			f.askCap(g)
		}
		why := f.limitWords(g)
		switch {
		case g.pending() != nil: // its card's question stands there
		case why != "":
			if g.Summary != why || !g.LimitSaid {
				g.Summary, g.LimitSaid, changed = why, true, true
				f.saveItem(g)
			}
		case g.LimitSaid:
			g.LimitSaid = false
			g.Summary = "Going on."
			if g.Run != nil && g.Run.Step == "goal" {
				g.Summary = f.blockedText(g)
			}
			changed = true
			f.saveItem(g)
		}
	}
	if woke || len(f.limits.short) > 0 {
		f.free.Broadcast() // a stage waiting for a member looks again
	}
	if woke {
		f.wakeEngine()
		f.kickLead()
	}
	if changed || woke {
		f.saveState()
		f.job(f.changed)
	}
}

// capCard is the card of a goal at its spending cap.
func (f *Factory) capCard(g *Item) *Decision {
	spent := cents(g.GoalSpent)
	first := g.Goal.FirstCap
	if first <= 0 {
		first = g.Goal.Cap
	}
	next := g.Goal.Cap + first
	if next <= spent {
		next += first * math.Ceil((spent-next+0.01)/first)
	}
	var left []string
	for _, p := range g.Goal.Pieces {
		if x := f.find(p.Task); x != nil && !p.Dropped && x.Lane != LaneDone {
			left = append(left, fmt.Sprintf("%s · %s (%s)", p.Key, p.Title, p.Task))
		}
	}
	pieces := "No piece is left: what is left is the goal's last check and report."
	if len(left) > 0 {
		pieces = "Pieces left: " + strings.Join(left, ", ") + "."
	}
	return &Decision{Kind: "cap", Plan: &PlanNumbers{Workers: g.Goal.Workers, Cap: cents(next)},
		Question: fmt.Sprintf("%s has spent %s of its %s spending cap, so no new turn starts. Raise the cap to %s?", g.ID, dollars(spent), dollars(g.Goal.Cap), dollars(cents(next))),
		Evidence: []string{
			fmt.Sprintf("Spent on the goal: %s. Its cap: %s.", dollars(spent), dollars(g.Goal.Cap)),
			pieces,
			"Yes raises the cap to the number shown, which you can change on the page, and the goal goes on. No stops the goal; all work is kept.",
		}}
}

// askCap puts the cap card on a goal, or brings the open one up to what is
// spent now. A goal with another open card is asked after it. Call with
// f.mu held.
func (f *Factory) askCap(g *Item) {
	open := g.pending()
	if open != nil && open.Kind != "cap" {
		return
	}
	d := f.capCard(g)
	switch {
	case open == nil:
		f.raise(g, d)
	case open.Question != d.Question || !slices.Equal(open.Evidence, d.Evidence):
		open.Question, open.Evidence, open.Plan = d.Question, d.Evidence, d.Plan
		g.Summary = d.Question
		f.saveItem(g)
		f.job(f.changed)
	}
}

// dropCap takes back a goal's cap card once the cap holds nothing: only the
// merge is left, or the goal has ended. It is not a run's card, so nothing
// else closes it. Call with f.mu held.
func (f *Factory) dropCap(g *Item) bool {
	if g.Goal == nil || overCap(g) {
		return false
	}
	for _, d := range g.Decisions {
		if d.Kind != "cap" || d.Answer != "" || d.Withdrawn {
			continue
		}
		d.Withdrawn, d.By, d.Text = true, "rig-roll", "the cap holds nothing back any more"
		f.seatCard(g)
		if g.Summary == d.Question {
			g.Summary = "Going on."
			if p := g.pending(); p != nil {
				g.Summary = p.Question
			}
		}
		f.saveItem(g)
		return true
	}
	return false
}

// takeCap puts the cap of a Yes on the goal, or refuses it. Call with f.mu
// held.
func takeCap(it *Item, d *Decision, in []PlanAnswer) error {
	if it.Goal == nil || d.Plan == nil {
		return errors.New("This goal has no plan any more.")
	}
	n := *d.Plan
	for _, a := range in {
		if a.Cap != nil {
			n.Cap = *a.Cap
		}
	}
	if n.Cap != 0 && !(n.Cap > it.GoalSpent) || math.IsInf(n.Cap, 0) { // 0 lifts the cap
		return fmt.Errorf("The new cap must be more than the %s spent, or 0 for no limit.", dollars(cents(it.GoalSpent)))
	}
	it.Goal.Cap, d.Plan = n.Cap, &n
	d.Question = fmt.Sprintf("%s has spent %s. Raise its spending cap to %s?", it.ID, dollars(cents(it.GoalSpent)), dollars(n.Cap))
	if n.Cap == 0 {
		d.Question = fmt.Sprintf("%s has spent %s. Go on with no spending cap?", it.ID, dollars(cents(it.GoalSpent)))
	}
	return nil
}

// capAnswer carries out the owner's answer on a cap card. Call with f.mu
// held; what it returns runs without it.
func (f *Factory) capAnswer(g *Item, answer string) func() {
	if answer == "no" {
		return f.piecesAnswer(g, "no", "")
	}
	f.seatCard(g)
	g.Summary = "Going on."
	if g.Run != nil && g.Run.Step == "goal" {
		g.Summary = f.blockedText(g)
	}
	f.free.Broadcast()
	f.kickLead()
	return f.wakeEngine
}
