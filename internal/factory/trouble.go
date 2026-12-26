package factory

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"rigroll/internal/worktree"
)

// A piece of a goal in trouble goes to the Lead: every try failed, it ran or
// cost too much, its check failed twice, it keeps clashing, or its worker
// says the split is wrong. Only that piece stops; its branch is kept. The
// Lead settles it with one goal_change call in one turn. Too many pieces in
// trouble, or one the Lead's turns did not settle, pause the goal with a card
// only the owner answers.

// pieceLimits are the swarm's figures for a piece in trouble. They are
// proposals of the design that nobody has measured: change them here.
var pieceLimits = struct {
	ran   time.Duration // the work on a piece, over all its rounds
	cost  float64       // dollars
	share int           // the owner is asked when more than one in share of the pieces reached the Lead
	least int           // and never for fewer than this
	turns int           // or when a piece is in trouble after this many turns of the Lead about it
	tick  time.Duration // how often a turn under way is counted
}{ran: 90 * time.Minute, cost: 10, share: 4, least: 2, turns: 2, tick: 10 * time.Second}

// pieceAt is the goal's piece that is task, or nil.
func pieceAt(g *Goal, task string) *Piece {
	for i := range g.Pieces {
		if g.Pieces[i].Task == task && task != "" {
			return &g.Pieces[i]
		}
	}
	return nil
}

// pieceEnded says whether a piece's task is over: on the goal's branch, or
// closed. Call with f.mu held.
func (f *Factory) pieceEnded(p Piece) bool {
	if p.Task == "" {
		return false
	}
	x := f.find(p.Task)
	return x == nil || x.Lane == LaneDone
}

// stillNeed are the keys of the unfinished pieces that need key.
func (f *Factory) stillNeed(g *Goal, key string) []string {
	var out []string
	for _, p := range g.Pieces {
		if !p.Dropped && !f.pieceEnded(p) && slices.Contains(p.Needs, key) {
			out = append(out, p.Key)
		}
	}
	return out
}

// openTrouble says whether the Lead still has to settle a piece: it stands
// stopped by its trouble, or it is dropped and another piece waits for it.
// A stop or a move by hand ends it. Call with f.mu held.
func (f *Factory) openTrouble(g *Goal, p Piece) bool {
	if p.Dropped {
		return len(f.stillNeed(g, p.Key)) > 0
	}
	x := f.items[p.Task]
	return x != nil && p.Trouble != "" && x.Lane == LaneStopped && x.Ended == ""
}

// quietPiece says whether a task is a piece the Lead hears of through its
// goal's trouble, not through the line about a lost need. Call with f.mu held.
func (f *Factory) quietPiece(id string) bool {
	x := f.find(id)
	if x == nil {
		return false
	}
	goal := f.items[x.PartOf]
	if goal == nil || goal.Goal == nil {
		return false
	}
	p := pieceAt(goal.Goal, id)
	return p != nil && (p.Dropped || f.openTrouble(goal.Goal, *p))
}

// piecesPaused says whether a goal waits for the owner about its pieces.
func piecesPaused(goal *Item) bool {
	d := lastKind(goal, "pieces")
	return d != nil && d.Answer == "" && !d.Withdrawn
}

func pausedWait(g *Item) string {
	return fmt.Sprintf("Waits: %s is paused until its card is answered.", g.ID)
}

// cutTurn takes a task from the copy working on it, and drops its turns
// waiting for the Lead. It returns that copy, whose turn the caller ends.
// Call with f.mu held.
func (f *Factory) cutTurn(it *Item) *Member {
	id, r := it.ID, it.Run
	// The member working a stage for this task now ends its turn. The Lead
	// is shared by every task, so its turn is not cut: the run stops once
	// its answer is in.
	m := f.holder(id)
	if m != nil {
		// The copy no longer holds the task; it is not given out again
		// until its turn has ended.
		f.ending[m.Copy] = id
	}
	active := f.isActive(id)
	f.releaseTask(id)
	if active {
		if wi := f.items[r.WorkItem]; r.Step == "work" && wi != nil && wi.State != "done" {
			wi.Summary = "Stopped."
			f.saveItem(wi)
		}
	} else {
		// No one works there: the task's own folder goes, as on a close.
		// Uncommitted changes are saved on the branch, and the folder is
		// made again from it when the task goes on.
		f.dropWork(it)
	}
	// Its turns waiting for the Lead go; one the Lead is on now finishes.
	f.dropLeadTurns(id, false)
	// A task waiting in line for a member stops waiting.
	f.free.Broadcast()
	return m
}

// pieceTrouble stops a goal's piece and hands it to the Lead. It says false
// for any other task, which the caller then treats as before. Call with f.mu
// held.
func (f *Factory) pieceTrouble(it *Item, why string) bool {
	goal := f.goalOf(it)
	if goal == nil || !stoppable(it) || stoppedByHand(it) {
		return false
	}
	p := pieceAt(goal.Goal, it.ID)
	if p == nil {
		return false
	}
	p.Trouble, p.Reached = ClipRunes(why, 3000), true
	it.Run.noAsk()
	withdrawCards(it)
	m := f.cutTurn(it)
	f.park(it, LaneStopped, "")
	it.Summary = "Stopped: " + sentence(firstLine(why)) + f.named(" The Lead decides what to do.")
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", At: now(), Text: fmt.Sprintf("Stopped: %s\n\nIts work so far stays on the branch %s. %s decides what to do.", sentence(why), it.Branch, f.named("The Lead"))})
	f.saveItem(it)
	f.saveItem(goal)
	f.saveState()
	if m != nil {
		go m.stop()
	}
	f.tend(goal)
	return true
}

// withdrawCards takes back a piece's open cards: they ask about work that
// stops or starts anew.
func withdrawCards(it *Item) {
	for _, d := range it.Decisions {
		if d.Answer == "" && !d.Withdrawn {
			d.Withdrawn = true
		}
	}
}

// splitWrong reads a hand-over whose last line says the split is wrong.
func splitWrong(reply string) (string, bool) {
	lines := strings.Split(strings.TrimSpace(reply), "\n")
	last := strings.Trim(strings.TrimSpace(lines[len(lines)-1]), "*`_")
	why, ok := strings.CutPrefix(last, "SPLIT WRONG:")
	if why = strings.TrimSpace(why); why == "" {
		why = "no reason given"
	}
	return why, ok
}

// splitWrongLine is what a piece's brief says about a bad split.
func (f *Factory) splitWrongLine(it *Item) string {
	if f.goalOf(it) == nil {
		return ""
	}
	return "If this piece cannot be built as it was cut (it needs another piece's files, or work no piece has), do not work around it: end your hand-over with the line `SPLIT WRONG: why`, as its very last line. The Lead then changes the split.\n\n"
}

// overPiece says why a piece may not work on, or "".
func overPiece(r *Run) string {
	switch {
	case r.Ran >= pieceLimits.ran.Seconds():
		return fmt.Sprintf("it has run for %d minutes, the most a piece gets", int(pieceLimits.ran.Minutes()))
	case r.Spent >= pieceLimits.cost:
		return fmt.Sprintf("it has cost %s, and a piece gets %s", usd(r.Spent), dollars(pieceLimits.cost))
	}
	return ""
}

// overLimits hands a piece that is past a limit to the Lead before more is
// sent to it. Call with f.mu held.
func (f *Factory) overLimits(it *Item) bool {
	why := overPiece(it.Run)
	return why != "" && f.pieceTrouble(it, why)
}

// spentOn counts a session's new cost against the piece it works, read from
// the session's id. Call with f.mu held.
func (f *Factory) spentOn(sid string, d float64) {
	i := strings.LastIndex(sid, "-T-")
	if i < 0 {
		return
	}
	id, _, _ := strings.Cut(sid[i+1:], ".")
	if it := f.items[id]; it != nil && it.PartOf != "" && it.Run != nil {
		it.Run.Spent += d
		it.PieceSpent += d
		f.saveItem(it)
	}
}

// watchPiece counts a piece's work while m's turn runs and cuts the turn at a
// limit, or ends it again when the piece moved since count gen (a stop sent
// before the brief reaches Pi does nothing). It returns the end of the watch.
func (f *Factory) watchPiece(it *Item, m *Member, gen int) (end func()) {
	f.mu.Lock()
	piece := f.goalOf(it) != nil
	f.mu.Unlock()
	if !piece {
		return func() {}
	}
	done, gone := make(chan struct{}), make(chan struct{})
	tick := pieceLimits.tick
	go func() {
		defer close(gone)
		t := time.NewTicker(tick)
		defer t.Stop()
		last := time.Now()
		count := func() {
			if f.st.Pause == nil {
				it.Run.Ran += time.Since(last).Seconds()
			}
			last = time.Now()
		}
		for {
			select {
			case <-done:
			case <-f.closed:
			case <-t.C:
				m.refreshStats()
				f.mu.Lock()
				switch {
				case it.Gen != gen:
					f.mu.Unlock()
					m.stop()
					continue
				case !m.inTurn():
					// Between turns nothing is counted or cut.
					last = time.Now()
				default:
					count()
					if !f.overLimits(it) {
						f.saveItem(it)
					}
				}
				f.mu.Unlock()
				continue
			}
			f.mu.Lock()
			if it.Gen == gen {
				count()
				f.saveItem(it)
			}
			f.mu.Unlock()
			return
		}
	}()
	return func() {
		close(done)
		<-gone
	}
}

// inTurn says whether a prompt of the copy waits for its answer.
func (m *Member) inTurn() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.asking
}

// tend sees that no trouble of a goal stands still: the owner's card, or one
// turn of the Lead for each piece in trouble. Call with f.mu held.
func (f *Factory) tend(goal *Item) {
	if goal == nil || !released(goal) || goal.State == "done" || goal.Lane == LaneStopped || goal.Lane == LaneDone || f.shut || f.isClosed() || piecesPaused(goal) {
		return
	}
	g := goal.Goal
	var open []Piece
	reached, again := 0, ""
	for _, p := range g.Pieces {
		if p.Reached {
			reached++
		}
		if f.openTrouble(g, p) {
			open = append(open, p)
			if p.Turns >= pieceLimits.turns {
				again = p.Key
			}
		}
	}
	if len(open) == 0 {
		return
	}
	many := reached >= pieceLimits.least && reached*pieceLimits.share > len(g.Pieces) && reached > g.Asked
	if many || again != "" {
		f.raise(goal, f.piecesCard(goal, open, reached, again))
		return
	}
	for _, p := range open {
		if slices.ContainsFunc(f.st.LeadQueue, func(t *LeadTurn) bool {
			return t.Kind == "trouble" && t.Task == goal.ID && t.Piece == p.Task
		}) {
			continue
		}
		f.st.LeadQueue = append(f.st.LeadQueue, &LeadTurn{ID: f.nextID("L"), Task: goal.ID, Kind: "trouble", Piece: p.Task, ReplyTo: goal.ID, At: now()})
		f.saveState()
		f.leadChanged(goal.ID)
		f.kickLead()
	}
}

// piecesCard asks the owner whether a goal with much trouble goes on.
func (f *Factory) piecesCard(goal *Item, open []Piece, reached int, again string) *Decision {
	g := goal.Goal
	d := &Decision{Kind: "pieces", Question: fmt.Sprintf("%s is paused: %d of its %d pieces needed the Lead, so the split may be bad. Go on?", goal.ID, reached, len(g.Pieces))}
	if again != "" {
		d.Question = fmt.Sprintf("%s is paused: piece %s is still in trouble after %d turns of the Lead. Go on?", goal.ID, again, pieceLimits.turns)
	}
	for _, p := range open {
		d.Evidence = append(d.Evidence, fmt.Sprintf("%s · %s (%s): %s", p.Key, p.Title, p.Task, f.troubleWords(g, p)))
	}
	d.Evidence = append(d.Evidence, "Yes goes on, and the Lead settles the trouble. No stops the goal; all work is kept.", "Other: your words go to the Lead.")
	return d
}

// troubleWords says in one line what is wrong with a piece.
func (f *Factory) troubleWords(g *Goal, p Piece) string {
	if p.Dropped {
		return "it was dropped, and " + strings.Join(f.stillNeed(g, p.Key), ", ") + " still needs it."
	}
	return sentence(ClipRunes(firstLine(p.Trouble), 300))
}

// piecesAnswer carries out the owner's answer on a pieces card. Call with
// f.mu held; what it returns runs without it.
func (f *Factory) piecesAnswer(goal *Item, answer, text string) func() {
	g := goal.Goal
	if g == nil {
		return nil
	}
	g.Asked = 0
	for i := range g.Pieces {
		if g.Pieces[i].Reached {
			g.Asked++
		}
		g.Pieces[i].Turns = 0
	}
	f.free.Broadcast()
	id := goal.ID
	if answer == "no" {
		f.park(goal, LaneStopped, EndStopped)
		goal.Summary = "You said No, so the goal stopped. All work is kept. Press Continue to go on."
		goal.Blocks = append(goal.Blocks, Block{Who: "rig-roll", To: "you", Text: goal.Summary, At: now()})
		f.dropLeadTurns(id, false)
		return func() {
			f.stopPieces(id, "you")
			f.wakeEngine()
		}
	}
	if answer == "other" {
		g.Words = text
	}
	f.tend(goal)
	return f.wakeEngine
}

// troubleTake writes a trouble turn's prompt as the Lead takes it, and says
// false when there is nothing to settle now. Call with f.mu held.
func (f *Factory) troubleTake(t *LeadTurn) bool {
	goal := f.items[t.Task]
	if goal == nil || !released(goal) || goal.Lane == LaneStopped || goal.Lane == LaneDone || piecesPaused(goal) {
		return false
	}
	g := goal.Goal
	p := pieceAt(g, t.Piece)
	if p == nil || !f.openTrouble(g, *p) {
		return false
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s\n\nPiece %s (%s, %q) of this goal is in trouble: %s\n\n", goal.ID, goal.Title, p.Key, p.Task, p.Title, f.troubleWords(g, *p))
	if x := f.find(p.Task); x != nil && !p.Dropped {
		fmt.Fprintf(&b, "%s\n\nIts work so far is on the branch %s.\n\n", p.Trouble, x.Branch)
	}
	b.WriteString("The pieces of this goal:\n\n")
	for _, q := range g.Pieces {
		state := "at work or waiting"
		switch {
		case q.Task == "":
			continue
		case q.Dropped:
			state = "dropped"
		case f.pieceEnded(q):
			state = "finished"
		case f.openTrouble(g, q):
			state = "in trouble: " + f.troubleWords(g, q)
		}
		needs := ""
		if len(q.Needs) > 0 {
			needs = " Needs " + strings.Join(q.Needs, ", ") + "."
		}
		fmt.Fprintf(&b, "- %s · %s (%s): %s%s Owns %s. It is: %s Done when: %s\n", q.Key, q.Title, q.Task, sentence(state), needs, strings.Join(q.Files, ", "), sentence(q.What), sentence(q.Done))
	}
	if g.Words != "" {
		fmt.Fprintf(&b, "\nThe owner said about the pieces: %s\n", g.Words)
	}
	b.WriteString(`
Settle it in this turn with one goal_change call. It takes any of:
- retry: keys of pieces in trouble to try again as they are; their branch and work are kept.
- drop: keys of unfinished pieces to leave out. Pieces that need one wait until you replace it or take it out of their needs.
- change: unfinished pieces to change (key, and any of title, what, done, files, needs). A changed piece in trouble is tried again.
- add: new pieces (key, title, what, done, files, needs), to split a piece again; replaces names the piece one stands in for.
Finished pieces cannot change, needs must not go in a circle, and two unfinished pieces that could run together must not own the same file. Nothing changes when the call is refused. Then answer in a line or two.`)
	t.Prompt = b.String()
	return true
}

// troubleEnded counts the Lead's turn about a piece, failed or not, and looks
// again. Call with f.mu held, the turn out of the queue.
func (f *Factory) troubleEnded(t *LeadTurn) {
	goal := f.items[t.Task]
	if goal == nil || goal.Goal == nil {
		return
	}
	if p := pieceAt(goal.Goal, t.Piece); p != nil {
		p.Turns++
	}
	if w := goal.Goal.Words; w != "" && strings.Contains(t.Prompt, w) {
		goal.Goal.Words = ""
	}
	f.saveItem(goal)
	f.tend(goal)
}

// redo gives a piece a fresh build stage on its branch, with its counts anew
// and the goal's branch taken in when it starts. Call with f.mu held.
func (f *Factory) redo(x *Item, note string) {
	r := x.Run
	countAnew(x)
	// A clash with the goal's branch is met again by takeGoal; a fix piece's
	// clash with the owner's branch is its work and stays.
	if c := r.Conflict; c != nil && c.When != "goalfix" {
		worktree.AbortMerge(f.workOf(x))
		r.dropConflict()
	}
	r.noAsk()
	withdrawCards(x)
	st := f.implementStage()
	if st == nil {
		return
	}
	f.park(x, LaneStopped, "")
	f.advance(x, "work", st.Name)
	delete(r.Visits, st.Name)
	r.Fresh, r.TakeGoal = false, true
	r.Notes = append(r.Notes, note)
}

// countAnew gives a piece its limits and tries from the start.
func countAnew(x *Item) {
	r := x.Run
	r.Ran, r.Spent, r.PieceFails, r.Fixes, r.GaveUp, x.Failed = 0, 0, 0, 0, "", false
}

// troubled is the goal and the piece of a task with a trouble not yet over,
// or nils. Call with f.mu held.
func (f *Factory) troubled(it *Item) (*Item, *Piece) {
	goal := f.goalOf(it)
	if goal == nil {
		return nil, nil
	}
	p := pieceAt(goal.Goal, it.ID)
	if p == nil || p.Trouble == "" || p.Dropped {
		return nil, nil
	}
	return goal, p
}

// troubleOver is a Continue on a piece in trouble: the trouble is over and
// it starts anew. Call with f.mu held.
func (f *Factory) troubleOver(it *Item) {
	goal, p := f.troubled(it)
	if p == nil {
		return
	}
	f.redo(it, "This piece had stopped ("+firstLine(p.Trouble)+") and is now continued. What was done before is on the branch.")
	p.Trouble = ""
	f.saveItem(goal)
}

// troubleMoved is a move by hand of a piece in trouble, which says itself
// where the piece goes on: the trouble is over and its counts start anew. A
// stop by hand keeps them for Continue. Call with f.mu held.
func (f *Factory) troubleMoved(it *Item) {
	goal, p := f.troubled(it)
	if p == nil || it.Lane == LaneStopped {
		return
	}
	countAnew(it)
	p.Trouble = ""
	f.saveItem(it)
	f.saveItem(goal)
}

// takeGoal brings the goal's branch into a piece that starts again, so it has
// what its needs built. A clash is one to fix before the stage, as any: its
// worker resolves it and rig-roll looks for markers before it commits. Call
// with f.mu held.
func (f *Factory) takeGoal(it *Item) {
	r := it.Run
	goal := f.goalOf(it)
	r.TakeGoal = false
	if goal == nil || r.Conflict != nil || f.prepareWork(it) != nil {
		return
	}
	work := f.workOf(it)
	worktree.AbortMerge(work)
	_, err := worktree.CommitAll(work, fmt.Sprintf("%s: %s (changes the team left uncommitted)", it.ID, it.Title))
	var before, head string
	var files []string
	if err == nil {
		before, err = worktree.Head(work, "HEAD")
	}
	if err == nil {
		head, err = worktree.Head(f.Project, goal.Branch)
	}
	if err == nil {
		files, err = worktree.BeginMerge(work, goal.Branch)
	}
	switch {
	case err != nil:
		r.Notes = append(r.Notes, "Merge "+goal.Branch+" into this branch yourself; rig-roll could not: "+err.Error())
	case len(files) > 0:
		r.Conflict = &ConflictFix{Target: goal.Branch, Head: head, Files: files, Before: before, Phase: "build", When: "stage", Resume: r.Stage, Handover: r.Handover, From: r.From}
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", At: now(), Text: fmt.Sprintf("Merging %s, the goal's branch, into this piece's branch clashes in %s. Its worker resolves that first.", goal.Branch, fileList(files))})
	}
}

// droppedLine names the pieces a goal was built without, or "".
func droppedLine(goal *Item) string {
	if goal.Goal == nil {
		return ""
	}
	var names []string
	for _, p := range goal.Goal.Pieces {
		if p.Dropped {
			names = append(names, fmt.Sprintf("%s %q (%s)", p.Key, p.Title, p.Task))
		}
	}
	if names == nil {
		return ""
	}
	return "Dropped from this goal, so not built as planned: " + strings.Join(names, ", ") + "."
}

// GoalChange is what the Lead's goal_change asks for.
type GoalChange struct {
	Task   string        `json:"task,omitempty"`
	Retry  []string      `json:"retry,omitempty"`
	Drop   []string      `json:"drop,omitempty"`
	Change []PieceChange `json:"change,omitempty"`
	Add    []PieceAdd    `json:"add,omitempty"`
}

// PieceChange is a new form of a piece; what is empty stays. Needs is nil to
// keep them, and empty for none.
type PieceChange struct {
	Key   string    `json:"key"`
	Title string    `json:"title,omitempty"`
	What  string    `json:"what,omitempty"`
	Done  string    `json:"done,omitempty"`
	Files []string  `json:"files,omitempty"`
	Needs *[]string `json:"needs,omitempty"`
	// NoCheck is nil to keep the mark.
	NoCheck *bool `json:"noCheck,omitempty"`
}

// PieceAdd is a new piece, which may stand in for an old one.
type PieceAdd struct {
	Piece
	Replaces string `json:"replaces,omitempty"`
}

// GoalChange is the Lead's goal_change: it settles pieces in trouble, all of
// one call or nothing.
func (f *Factory) GoalChange(member string, c GoalChange) (string, error) {
	if member != f.def.Foreman {
		return "", errors.New("Only the Lead can change a goal's pieces.")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	task := taskID(c.Task)
	for _, t := range f.st.LeadQueue {
		if task == "" && t.Kind == "trouble" && t.Running {
			task = t.Task
		}
	}
	goal := f.items[task]
	switch {
	case task == "":
		return "", errors.New("Name the goal (task).")
	case goal == nil:
		return "", f.noItem("task", task)
	case !released(goal) || goal.Branch == "":
		return "", fmt.Errorf("%s has no pieces at work to change.", task)
	case goal.Lane == LaneStopped || goal.Lane == LaneDone:
		return "", fmt.Errorf("%s is stopped or done, so its pieces stay as they are.", task)
	case piecesPaused(goal):
		return "", fmt.Errorf("%s is paused and its card is with the owner: wait for their answer.", task)
	case !slices.ContainsFunc(goal.Goal.Pieces, func(p Piece) bool { return f.openTrouble(goal.Goal, p) }):
		return "", fmt.Errorf("No piece of %s is in trouble, so its pieces stay as they are.", task)
	}
	next, retry, err := f.changedPieces(goal.Goal, c)
	if err != nil {
		return "", err
	}
	f.applyPieces(goal, next, retry)
	said := "Done."
	for _, p := range goal.Goal.Pieces {
		if need := f.stillNeed(goal.Goal, p.Key); p.Dropped && len(need) > 0 {
			said += fmt.Sprintf(" %s is dropped and %s still needs it: add a piece that replaces it, or change those needs.", p.Key, strings.Join(need, ", "))
		}
	}
	return said, nil
}

// changedPieces checks a goal_change and returns the goal's pieces as they
// would be, and the keys to try again. It changes nothing. Call with f.mu
// held.
func (f *Factory) changedPieces(g *Goal, c GoalChange) ([]Piece, map[string]bool, error) {
	if len(c.Retry)+len(c.Drop)+len(c.Change)+len(c.Add) == 0 {
		return nil, nil, errors.New("Say what to do: retry, drop, change or add.")
	}
	next := slices.Clone(g.Pieces)
	find := func(key string) int {
		return slices.IndexFunc(next, func(p Piece) bool { return p.Key == key })
	}
	// open is a piece that may still change.
	open := func(key string) (int, error) {
		i := find(key)
		switch {
		case i < 0 || next[i].Task == "":
			return 0, fmt.Errorf("There is no piece %s.", key)
		case next[i].Dropped:
			return 0, fmt.Errorf("Piece %s is dropped. Add a new piece that replaces it.", key)
		case f.pieceEnded(next[i]):
			return 0, fmt.Errorf("Piece %s is finished, so it cannot change.", key)
		}
		return i, nil
	}
	retry := map[string]bool{}
	for _, key := range c.Retry {
		key = strings.TrimSpace(key)
		i, err := open(key)
		if err != nil {
			return nil, nil, err
		}
		if !f.openTrouble(g, next[i]) {
			return nil, nil, fmt.Errorf("Piece %s is not in trouble, so there is nothing to try again.", key)
		}
		retry[key] = true
	}
	changed := map[string]bool{}
	for _, ch := range c.Change {
		key := strings.TrimSpace(ch.Key)
		i, err := open(key)
		if err != nil {
			return nil, nil, err
		}
		changed[key] = true
		p := &next[i]
		for _, v := range []struct {
			to   *string
			from string
		}{{&p.Title, ch.Title}, {&p.What, ch.What}, {&p.Done, ch.Done}} {
			if from := strings.TrimSpace(v.from); from != "" {
				*v.to = from
			}
		}
		if len(ch.Files) > 0 {
			if p.Files, err = cleanFiles(key, ch.Files); err != nil {
				return nil, nil, err
			}
		}
		if ch.Needs != nil {
			p.Needs = slices.Clone(*ch.Needs)
		}
		if ch.NoCheck != nil {
			p.NoCheck = *ch.NoCheck
		}
	}
	for _, key := range c.Drop {
		key = strings.TrimSpace(key)
		if retry[key] || changed[key] {
			return nil, nil, fmt.Errorf("Piece %s cannot be dropped and tried again or changed at once.", key)
		}
		i, err := open(key)
		if err != nil {
			return nil, nil, err
		}
		next[i].Dropped = true
	}
	replaced := map[string][]string{}
	for _, a := range c.Add {
		key, old := strings.TrimSpace(a.Key), strings.TrimSpace(a.Replaces)
		if find(key) >= 0 {
			return nil, nil, fmt.Errorf("The key %s is taken. Give new pieces keys not used before.", key)
		}
		clean, err := checkPiece(len(next), a.Piece)
		if err != nil {
			return nil, nil, err
		}
		if old != "" {
			i := find(old)
			switch {
			case i < 0 || i >= len(g.Pieces):
				return nil, nil, fmt.Errorf("Piece %s replaces %s, which is not one of the pieces.", key, old)
			case !next[i].Dropped && f.pieceEnded(next[i]):
				return nil, nil, fmt.Errorf("Piece %s is finished, so it cannot be replaced.", old)
			case retry[old] || changed[old]:
				return nil, nil, fmt.Errorf("Piece %s cannot be replaced and tried again or changed at once.", old)
			case slices.Contains(clean.Needs, old):
				return nil, nil, fmt.Errorf("Piece %s needs %s, which it replaces.", key, old)
			}
			next[i].Dropped = true
			replaced[old] = append(replaced[old], key)
		}
		next = append(next, clean)
	}
	for i := range next {
		if next[i].Dropped || f.pieceEnded(next[i]) {
			continue
		}
		var needs []string
		for _, n := range next[i].Needs {
			if by := replaced[strings.TrimSpace(n)]; by != nil {
				needs = append(needs, by...)
			} else {
				needs = append(needs, n)
			}
		}
		next[i].Needs = needs
	}
	if !slices.ContainsFunc(next, func(p Piece) bool { return !p.Dropped }) {
		return nil, nil, errors.New("That would leave no piece of the goal. Stop the goal instead.")
	}
	err := checkNeeds(next, func(p Piece) bool { return !p.Dropped && !f.pieceEnded(p) })
	return next, retry, err
}

// applyPieces makes a checked goal_change so. Call with f.mu held.
func (f *Factory) applyPieces(goal *Item, next []Piece, retry map[string]bool) {
	g := goal.Goal
	old := g.Pieces
	var did []string
	troubled := map[string]bool{}
	for _, p := range old {
		troubled[p.Key] = !p.Dropped && f.openTrouble(g, p)
	}
	g.Pieces = next
	for i, p := range old {
		if !next[i].Dropped || p.Dropped {
			continue
		}
		did = append(did, "dropped "+p.Key)
		if x := f.items[p.Task]; x != nil {
			m := f.cutTurn(x)
			f.closeTask(x, "the Lead", "it was dropped from the goal")
			if m != nil {
				go m.stop()
			}
		}
	}
	if added := len(next) - len(old); added > 0 {
		for _, p := range next[len(old):] {
			did = append(did, "added "+p.Key)
		}
		f.release(goal)
	}
	ids := map[string]string{}
	for _, p := range g.Pieces {
		ids[p.Key] = p.Task
	}
	for i, was := range old {
		p := &g.Pieces[i]
		x := f.items[p.Task]
		if x == nil || p.Dropped || f.pieceEnded(*p) {
			continue
		}
		var needs []string
		for _, n := range p.Needs {
			needs = append(needs, ids[n])
		}
		text := was.Title != p.Title || was.What != p.What || was.Done != p.Done || !slices.Equal(was.Files, p.Files)
		moved := !slices.Equal(was.Needs, p.Needs)
		marked := was.NoCheck != p.NoCheck
		again := retry[p.Key] || troubled[p.Key] && (text || moved || marked)
		if marked && !text && !moved {
			did = append(did, "changed "+p.Key) // the mark alone rewrites and restarts nothing
		}
		if !text && !moved && !again {
			continue
		}
		if text || moved {
			did = append(did, "changed "+p.Key)
			x.Needs, x.NeedTold = needs, nil
			x.Title, x.Run.Request = p.Title, pieceText(goal, *p)
			if was.Done != p.Done {
				x.Run.Changes = nil // goal_change's words are newer than task_edit's
			}
			x.Blocks = append(x.Blocks, Block{Who: f.def.Foreman, To: "you", At: now(), Text: "The Lead changed this piece:\n\n" + x.Run.Request})
		} else if !marked {
			did = append(did, "tried "+p.Key+" again")
		}
		switch {
		case stoppedByHand(x):
			// The owner stopped it: it waits for them, with its new words.
			if started(x) {
				f.pieceBrief(x, *p)
			}
		case started(x):
			if text || moved {
				f.pieceBrief(x, *p)
			}
			m := f.cutTurn(x)
			note := "The Lead had this piece tried again. What was done before is on the branch; go on from it."
			if text || moved {
				note = "The Lead changed this piece while it was under way: read the request and the brief again. What was done before is on the branch."
			}
			f.redo(x, note)
			p.Trouble = ""
			if !f.needsMet(x) {
				f.park(x, LaneStopped, "")
				f.park(x, LaneBlocked, "")
				x.Summary = f.blockedText(x)
			} else {
				x.Summary = "Starting again."
			}
			if m != nil {
				go m.stop()
			}
		case x.Lane == LaneBlocked:
			x.Summary = f.blockedText(x)
			f.lookAtNeeds(x)
		case x.Lane == LaneWaiting && !f.needsMet(x):
			f.park(x, LaneBlocked, "")
			x.Summary = f.blockedText(x)
		}
		f.saveItem(x)
	}
	goal.Needs = nil
	for _, p := range g.Pieces {
		if !p.Dropped {
			goal.Needs = append(goal.Needs, p.Task)
		}
	}
	goal.Summary = fmt.Sprintf("Waits for its %s, at most %d at work at once.", pieceCount(len(goal.Needs)), g.Workers)
	goal.Blocks = append(goal.Blocks, Block{Who: "rig-roll", To: "you", At: now(), Text: "The Lead " + strings.Join(did, ", ") + "."})
	f.saveItem(goal)
	if f.needsMet(goal) {
		f.lookAtNeeds(goal)
	}
	f.saveState()
	f.free.Broadcast()
	f.wakeEngine()
	f.tend(goal)
}
