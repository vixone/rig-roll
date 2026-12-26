package factory

import (
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
)

// Goals: in a team whose blueprint asks for them (x-rig-roll.goals), a task
// the owner sends is a goal. In place of the size turn the Lead splits it
// into pieces with one goal_split call. One plan card shows the pieces, the
// workers and the spending cap (goalnumbers.go), and no piece starts before
// its Yes: the owner's, the giving Lead's for a handed goal, or auto mode's
// own for any other goal. Then each piece is a task of its own that goes straight to the
// implement stage, never more of them at work than the card says, while the
// goal waits in Blocked until all are merged.

const (
	goalWorkers     = 6
	goalMostWorkers = 10
	goalCap         = 100.0 // dollars; only saved for now
)

// GoalToolNames are the Lead's tools of a team with goals.
var GoalToolNames = []string{"goal_split", "goal_change"}

// Goal is what a goal carries: the Lead's split and the owner's numbers.
type Goal struct {
	Pieces []Piece `json:"pieces"`
	PlanNumbers
	// Numbers are the card's lines on where the numbers come from.
	Numbers []string `json:"numbers,omitempty"`
	// Reason is why the Lead filed a split with a narrow place (narrow.go).
	Reason string `json:"reason,omitempty"`
	// FirstCap is the cap of the plan card; a cap card proposes it once more.
	FirstCap float64 `json:"firstCap,omitempty"`
	// The goal's end (goalend.go): fix pieces since its last passed check,
	// whether the Lead had its try, and the rounds of review findings.
	Tries     int  `json:"tries,omitempty"`
	LeadTried bool `json:"leadTried,omitempty"`
	Rounds    int  `json:"rounds,omitempty"`
	// Clashed are the files that clashed, when the end failed on that.
	Clashed []string `json:"clashed,omitempty"`
	// Asked is how many pieces had reached the Lead when the owner last
	// answered about them; Words what they said for the Lead (trouble.go).
	Asked int    `json:"asked,omitempty"`
	Words string `json:"words,omitempty"`
	// Still is the last standstill of a handed goal, and clock counts
	// towards the next (goalprogress.go).
	Still *Standstill `json:"still,omitempty"`
	clock stillClock
}

// Piece is one part of a goal. Task is its task, once the plan has its Yes.
type Piece struct {
	Key   string   `json:"key"`
	Title string   `json:"title"`
	What  string   `json:"what"`
	Done  string   `json:"done"`
	Files []string `json:"files"`
	Needs []string `json:"needs,omitempty"`
	Task  string   `json:"task,omitempty"`
	// NoCheck marks a piece that changes nothing the check could test
	// (nocheck.go).
	NoCheck bool `json:"noCheck,omitempty"`
	// Fix is a piece rig-roll filed to mend the goal's end; Clash one that
	// takes in the owner's branch (goalend.go).
	Fix   bool `json:"fix,omitempty"`
	Clash bool `json:"clash,omitempty"`
	// Said says What are words from a card, not a failed end.
	Said bool `json:"said,omitempty"`
	// Trouble is why the piece last went to the Lead, Reached that it ever
	// did, Turns the Lead's turns about it since the owner last answered,
	// and Dropped that the Lead left it out (trouble.go).
	Trouble string `json:"trouble,omitempty"`
	Reached bool   `json:"reached,omitempty"`
	Turns   int    `json:"turns,omitempty"`
	Dropped bool   `json:"dropped,omitempty"`
}

// PlanNumbers are the two numbers of a plan card: how many pieces are at
// work at once, and the spending cap in dollars.
type PlanNumbers struct {
	Workers int     `json:"workers"`
	Cap     float64 `json:"cap"`
}

// PlanAnswer are the numbers the owner gave with an answer; a nil one keeps
// what the card shows.
type PlanAnswer struct {
	Workers *int
	Cap     *float64
}

// goalEnv makes the extension register the Lead's goal tools.
func (f *Factory) goalEnv() []string {
	if !f.def.Goals {
		return nil
	}
	return []string{"RIGROLL_GOALS=1"}
}

// goalSection is what the Lead of a goals team is told.
func (f *Factory) goalSection() string {
	if !f.def.Goals {
		return ""
	}
	return "- goal_split: in this team every task is a goal, one handed over from another team too: that one goes back to them as its branch, with no merge card here. rig-roll asks you to split it: file all its pieces in one call (pieces, each with key, title, what, done, files and needs, and noCheck for one that changes nothing the check could test). It refuses two pieces that could run together and own the same file, and needs that go in a circle; correct the split and call it again. When the goal's words name a number of workers or a spending cap, give it as workers or cap with those words. rig-roll puts the plan on one card, which you cannot answer: in auto mode the pieces then start by themselves, unless another team gave the goal; else after a Yes. They go to free workers without a turn of yours. Stopping the goal stops its pieces. At a goal's end goal_split adds small pieces for what must still be fixed. When a piece is in trouble, rig-roll gives you a turn that says what happened: settle it in that turn with one goal_change call (retry, drop, change or add pieces).\n"
}

// goalMove is why a goal cannot be moved by hand to a lane, or "". Its
// pieces are built, never the goal itself.
func goalMove(it *Item, to string) string {
	switch {
	case workLane(to) || to == LaneMerging:
		return it.ID + " is a goal: its pieces are built, not the goal itself. Move a piece, or stop the goal."
	case released(it) && to != LaneStopped && to != LaneWaiting && to != LaneBlocked && to != LaneDone:
		return it.ID + " is a goal with its pieces under way. Stop it, or close it."
	}
	return ""
}

// isGoal says whether a task is a goal: its pieces are built, never the task
// itself, so it has no branch before its plan's Yes. Work handed to this team
// is one too: its goal branch is what goes back. The caller holds f.mu.
func (f *Factory) isGoal(it *Item) bool {
	if !isTask(it) || it.PartOf != "" {
		return false
	}
	return it.Goal != nil || it.Branch == "" && f.def.Goals && f.leadLike() && f.implementStage() != nil
}

// released says whether the plan has its Yes and the pieces are tasks.
func released(it *Item) bool {
	return it.Goal != nil && len(it.Goal.Pieces) > 0 && it.Goal.Pieces[0].Task != ""
}

// GoalSplit is the Lead's goal_split: it files all the pieces of a goal at
// once, in place of any filed before. task may be empty: the goal of the
// split turn the Lead is on. said are the numbers the goal's words name, and
// why a split with a narrow place is filed: a first one only with a reason.
func (f *Factory) GoalSplit(member, task string, pieces []Piece, said ...PlanSaid) (string, error) {
	if member != f.def.Foreman {
		return "", errors.New("Only the Lead can split a goal.")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.def.Goals {
		return "", errors.New("This team's blueprint does not ask for goals, so there is nothing to split.")
	}
	task = taskID(task)
	for _, t := range f.st.LeadQueue {
		if task == "" && (t.Kind == "split" || t.Kind == "report" && f.items[t.Task] != nil && f.items[t.Task].Goal != nil) && t.Running {
			task = t.Task
		}
	}
	it := f.items[task]
	switch {
	case task == "":
		return "", errors.New("Name the goal (task).")
	case it == nil:
		return "", f.noItem("task", task)
	case !f.isGoal(it):
		return "", fmt.Errorf("%s is not a goal.", task)
	case released(it) && !goalFilling(it):
		return "", fmt.Errorf("The pieces of %s are tasks already, so its split cannot change.", task)
	case runCard(it) != nil:
		return "", fmt.Errorf("The plan of %s is with the owner: wait for their answer.", task)
	case !released(it) && (it.Run.Step != "size" || it.Lane != LaneLead):
		return "", fmt.Errorf("%s is not waiting to be split.", task)
	}
	clean, err := checkSplit(pieces)
	if err != nil {
		return "", err
	}
	if released(it) {
		keys := pieceKeys(it.Goal)
		for _, p := range clean {
			if slices.Contains(keys, p.Key) {
				return "", fmt.Errorf("The key %s is taken. Give new pieces keys not used before.", p.Key)
			}
		}
		it.Goal.Pieces = append(slices.DeleteFunc(it.Goal.Pieces, func(p Piece) bool { return p.Task == "" }), clean...)
		f.saveItem(it)
		return fmt.Sprintf("Filed %d new pieces of %s. rig-roll starts them when you end your turn.", len(clean), task), nil
	}
	var from PlanSaid
	if len(said) > 0 {
		from = said[0]
	}
	n, lines, err := f.planNumbers(it, from)
	if err != nil {
		return "", err
	}
	why := ClipRunes(flatWords(from.Reason), 500)
	g := &Goal{Pieces: clean, PlanNumbers: n, Numbers: lines}
	line, narrow := spreadLine(clean, g.Workers, why)
	if narrow && why == "" {
		return "", fmt.Errorf("Nothing was filed: this split has a narrow place, so most workers would stand still. %s Split %s again so that less waits: %s. If one thing really has to come first, call goal_split with the same pieces and a reason.", line, task, wider)
	}
	if narrow {
		g.Reason = why
	}
	it.Goal = g
	// In the chat too: a plan can start without a card.
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: line, At: now()})
	f.saveItem(it)
	next := "rig-roll asks about the plan when you end your turn."
	if f.st.Config.Auto && !handedIn(it) {
		next = "Auto mode is on, so rig-roll starts them when you end your turn."
	}
	reply := append([]string{fmt.Sprintf("Filed %d pieces of %s. %s", len(clean), task, next)}, lines...)
	reply = append(reply, line)
	if words := f.unreadWords(task); len(words) > 0 {
		reply = append(reply, "The owner wrote while you split it. Unless your split takes this in already, call goal_split again before you end your turn:\n"+strings.Join(words, "\n"))
	}
	return strings.Join(reply, " "), nil
}

// checkSplit reads the Lead's pieces: each complete, the needs known and
// without a circle, and no two pieces that could run together owning the
// same file. The files come back written one way.
func checkSplit(in []Piece) ([]Piece, error) {
	if len(in) == 0 {
		return nil, errors.New("A split has at least one piece.")
	}
	out := make([]Piece, len(in))
	seen := map[string]bool{}
	for i, p := range in {
		clean, err := checkPiece(i, p)
		if err != nil {
			return nil, err
		}
		if seen[clean.Key] {
			return nil, fmt.Errorf("Two pieces have the key %s.", clean.Key)
		}
		seen[clean.Key] = true
		out[i] = clean
	}
	return out, checkNeeds(out, nil)
}

// checkPiece reads one new piece, the i-th of its call: only what the Lead
// files of it is kept.
func checkPiece(i int, p Piece) (Piece, error) {
	p = Piece{Key: strings.TrimSpace(p.Key), Title: strings.TrimSpace(p.Title), What: strings.TrimSpace(p.What), Done: strings.TrimSpace(p.Done), Files: p.Files, Needs: p.Needs, NoCheck: p.NoCheck}
	if p.Key == "" {
		return p, fmt.Errorf("Piece %d has no key. Give each a short one, such as p1.", i+1)
	}
	for _, v := range [][2]string{{"title", p.Title}, {"what it is (what)", p.What}, {"how to tell it is done (done)", p.Done}} {
		if v[1] == "" {
			return p, fmt.Errorf("Piece %s has no %s.", p.Key, v[0])
		}
	}
	var err error
	p.Files, err = cleanFiles(p.Key, p.Files)
	return p, err
}

// cleanFiles writes the files a piece owns one way, or refuses them.
func cleanFiles(key string, names []string) ([]string, error) {
	var files []string
	for _, name := range names {
		c := path.Clean(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
		switch {
		case strings.TrimSpace(name) == "":
			continue
		case strings.ContainsAny(c, "*?"):
			return nil, fmt.Errorf("Piece %s owns %s: name files or folders, not patterns.", key, name)
		case path.IsAbs(c) || c == ".." || strings.HasPrefix(c, "../") || len(c) > 1 && c[1] == ':':
			return nil, fmt.Errorf("Piece %s owns %s: name it from the project's root.", key, name)
		}
		files = append(files, c)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("Piece %s names no file it owns.", key)
	}
	return files, nil
}

// checkNeeds refuses needs that are unknown or go in a circle, and two
// pieces that could run together and own the same file. Only the pieces
// compare holds for are compared, all of them when it is nil.
func checkNeeds(out []Piece, compare func(Piece) bool) error {
	byKey := map[string]int{}
	for i, p := range out {
		byKey[p.Key] = i
	}
	for i := range out {
		var needs []string
		for _, n := range out[i].Needs {
			if n = strings.TrimSpace(n); n == "" || slices.Contains(needs, n) {
				continue
			}
			if _, ok := byKey[n]; !ok {
				return fmt.Errorf("Piece %s needs %s, which is not one of the pieces.", out[i].Key, n)
			}
			needs = append(needs, n)
		}
		out[i].Needs = needs
	}

	// before[i] holds every piece i waits for, directly or through others.
	before := make([]map[int]bool, len(out))
	var walk func(i int, trail []string) error
	walk = func(i int, trail []string) error {
		if at := slices.Index(trail, out[i].Key); at >= 0 {
			return fmt.Errorf("The needs go in a circle: %s. Each of these waits for the next, so none could start.", strings.Join(append(trail[at:], out[i].Key), " needs "))
		}
		if before[i] != nil {
			return nil
		}
		all := map[int]bool{}
		for _, n := range out[i].Needs {
			j := byKey[n]
			if err := walk(j, append(trail, out[i].Key)); err != nil {
				return err
			}
			all[j] = true
			for k := range before[j] {
				all[k] = true
			}
		}
		before[i] = all
		return nil
	}
	for i := range out {
		if err := walk(i, nil); err != nil {
			return err
		}
	}
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if before[i][j] || before[j][i] || compare != nil && !(compare(out[i]) && compare(out[j])) {
				continue
			}
			for _, a := range out[i].Files {
				for _, b := range out[j].Files {
					if within(a, b) || within(b, a) {
						return fmt.Errorf("Pieces %s and %s could run together, and %s owns %s while %s owns %s. Make one need the other, or give the file to one of them.", out[i].Key, out[j].Key, out[i].Key, a, out[j].Key, b)
					}
				}
			}
		}
	}
	return nil
}

// within says whether file b is a, or lies in the folder a. Case is not
// told apart: on some disks it is one file.
func within(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	return a == "." || a == b || strings.HasPrefix(b, a+"/")
}

func (f *Factory) splitPrompt(it *Item) string {
	notes := strings.Join(it.Run.Notes, "\n")
	if notes != "" {
		notes = "\n\n" + notes
	}
	return fmt.Sprintf(`# %s: %s

A new goal starts. The owner asked:

%s%s

Split it into pieces that many workers build side by side. Read what you need of the project first. Then call goal_split once, with every piece: a key (p1, p2 ...), a title, what it is (its builder sees this and the goal's words), how to tell it is done, the files or folders it owns (from the project's root) and the keys of the pieces it needs first. Set noCheck on a piece that changes nothing the check could test, such as notes, findings or a report: it goes onto the goal's branch without the check, so the pieces that need it start at once. Never set it on code, or on docs, prompts or templates that tests read. Two pieces that could run together (neither needs the other, also through others) must not own the same file, or a folder that holds it. Pieces that do not need each other finish soonest. A narrow place is a step in which fewer than half of the workers (%d, or the number the goal names) have a piece while as many pieces as workers, or more, wait behind it; one piece that gathers everything at the end is none. Keep clear of one: %s. goal_split files a split that has one only with a reason. Where the goal's words name a number of workers or a spending cap ("10 workers", "no cap"), give it as workers or cap: the number (0 for no cap) and the words copied exactly from the goal. rig-roll refuses words the goal does not have. Leave them out otherwise: the plan then proposes %d workers and %s. rig-roll puts the plan on a card: in auto mode the pieces start by themselves unless another team gave the goal, else no piece starts before a Yes. After the call, answer in a line or two.`,
		it.ID, it.Title, strings.TrimSpace(it.Run.Request)+f.sinceAsk(it), notes, goalWorkers, wider, goalWorkers, dollars(goalCap))
}

// startGoal begins a goal: no branch, straight to the split turn. Call with
// f.mu held.
func (f *Factory) startGoal(it *Item) {
	it.Run.Visits, it.Run.Answers, it.Run.Declined = map[string]int{}, nil, false
	f.advance(it, "size", "")
	f.saveItem(it)
}

// splitStep is the size step of a goal: the Lead splits it, the plan card is
// answered, and on Yes the pieces become tasks. Call with f.mu
// held; it lets go of it.
func (f *Factory) splitStep(it *Item) (bool, error) {
	r := it.Run
	if released(it) {
		f.awaitPieces(it)
		f.saveItem(it)
		f.mu.Unlock()
		return false, nil
	}
	if d := lastKind(it, "plan"); d != nil && !d.Used && !d.Withdrawn && d.Answer != "" {
		d.Used = true
		switch d.Answer {
		case "yes":
			if err := f.openGoalBranch(it); err != nil {
				d.Used = false
				f.mu.Unlock()
				return false, err
			}
			f.release(it)
			f.mu.Unlock()
			return false, nil
		case "no":
			it.Goal = nil
			f.park(it, LaneStopped, EndStopped)
			it.Summary = "You said No to the plan, so nothing was started. Press Reopen and the Lead plans again."
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: it.Summary, At: now()})
			f.saveItem(it)
			f.saveState()
			f.mu.Unlock()
			return false, nil
		}
		r.Notes = append(r.Notes, "The owner answered your last plan with: "+d.Text)
		it.Goal = nil
	}
	if it.Goal != nil {
		d := planCard(it)
		f.raise(it, d)
		answered := d.Answer != "" // by auto mode: go on with it at once
		f.mu.Unlock()
		return answered, nil
	}
	id, gen, images, prompt := it.ID, it.Gen, r.Images, f.splitPrompt(it)
	f.mu.Unlock()
	reply, _, err := f.leadTurn(id, "split", prompt, f.leadImages(images), false)
	f.mu.Lock()
	if err == nil && it.Goal == nil && !stoppedByHand(it) && it.Gen == gen {
		f.mu.Unlock()
		reply, _, err = f.leadTurn(id, "split", "You filed no pieces, so there is no plan to show the owner. Call goal_split now with every piece.", nil, true)
		f.mu.Lock()
	}
	defer f.mu.Unlock()
	if stoppedByHand(it) || f.moved(it, gen, "Lead answer (split)") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if it.Goal == nil {
		f.toOwner(it, fmt.Sprintf("The Lead filed no pieces for %s. Ask it again?", id),
			[]string{"The Lead said: " + ClipRunes(reply, 500), "Yes asks it again. No stops the goal.", "Other: your words go to the Lead with the goal."}, "", "The Lead filed no pieces.")
		return false, nil
	}
	return true, nil
}

// planCard is the card that shows the owner a split.
func planCard(it *Item) *Decision {
	g := it.Goal
	d := &Decision{Kind: "plan", Plan: &PlanNumbers{Workers: g.Workers, Cap: g.Cap}}
	d.Question = planQuestion(it)
	spread, _ := spreadLine(g.Pieces, g.Workers, g.Reason)
	d.Evidence = append([]string{spread}, g.Numbers...)
	for _, p := range g.Pieces {
		line := fmt.Sprintf("%s · %s. %s Done when: %s Owns: %s.", p.Key, p.Title, sentence(p.What), sentence(p.Done), strings.Join(p.Files, ", "))
		if len(p.Needs) > 0 {
			line += " Needs: " + strings.Join(p.Needs, ", ") + "."
		}
		if p.NoCheck {
			line += " Not checked by itself."
		}
		d.Evidence = append(d.Evidence, line)
	}
	d.Evidence = append(d.Evidence, "Yes starts them, never more at once than the number of workers. No starts nothing. Other: your words go to the Lead, who plans again.")
	return d
}

func planQuestion(it *Item) string {
	g := it.Goal
	cap := "a " + dollars(g.Cap) + " spending cap"
	if g.Cap == 0 {
		cap = "no spending cap"
	}
	return fmt.Sprintf("Start the %s of %s with up to %d worker%s and %s?", pieceCount(len(g.Pieces)), it.ID, g.Workers, plural(g.Workers), cap)
}

func pieceCount(n int) string { return fmt.Sprintf("%d piece%s", n, plural(n)) }

func dollars(v float64) string {
	if v == math.Trunc(v) {
		return fmt.Sprintf("$%.0f", v)
	}
	return fmt.Sprintf("$%.2f", v)
}

// takePlanNumbers puts the numbers given with a Yes on a plan card on the
// goal and the card, or refuses both. Call with f.mu held.
func takePlanNumbers(it *Item, d *Decision, in []PlanAnswer) error {
	if it.Goal == nil {
		return errors.New("This goal has no plan any more.")
	}
	n := it.Goal.PlanNumbers
	for _, a := range in {
		if a.Workers != nil {
			n.Workers = *a.Workers
		}
		if a.Cap != nil {
			n.Cap = *a.Cap
		}
	}
	if n.Workers < 1 || n.Workers > goalMostWorkers {
		return fmt.Errorf("The number of workers is from 1 to %d.", goalMostWorkers)
	}
	if !(n.Cap >= 0) || math.IsInf(n.Cap, 0) {
		return errors.New("The spending cap is a number of dollars, 0 or more; 0 means no limit.")
	}
	it.Goal.PlanNumbers, d.Plan = n, &n
	d.Question = planQuestion(it) // the answered card says what was chosen
	return nil
}

// release makes a task of every piece, the needed ones first, and sets the
// goal to wait for them. Call with f.mu held.
func (f *Factory) release(it *Item) {
	ids := map[string]string{}
	var all, fresh []string
	for _, p := range it.Goal.Pieces {
		if p.Task != "" {
			ids[p.Key] = p.Task
		}
	}
	for made := true; made; {
		made = false
		for i := range it.Goal.Pieces {
			p := &it.Goal.Pieces[i]
			var needs []string
			for _, n := range p.Needs {
				if ids[n] != "" {
					needs = append(needs, ids[n])
				}
			}
			if ids[p.Key] != "" || len(needs) != len(p.Needs) {
				continue
			}
			p.Task = f.openTask(LaneWaiting, pieceText(it, *p), p.Title, f.def.Foreman, nil, nil, func(x *Item) { x.PartOf = it.ID }, needs...)
			ids[p.Key], made = p.Task, true
			fresh = append(fresh, p.Task)
		}
	}
	for _, p := range it.Goal.Pieces {
		all = append(all, p.Task)
	}
	it.Needs = all
	if it.Goal.FirstCap == 0 {
		it.Goal.FirstCap = it.Goal.Cap
	}
	f.awaitPieces(it)
	it.Summary = fmt.Sprintf("Waits for its %s, at most %d at work at once.", pieceCount(len(all)), it.Goal.Workers)
	capped := "the spending cap saved on the goal is " + dollars(it.Goal.Cap)
	if it.Goal.Cap == 0 {
		capped = "it has no spending cap"
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", At: now(), Text: fmt.Sprintf("Started %s of %s: %s. Up to %d at work at once; %s.", pieceCount(len(fresh)), it.ID, strings.Join(fresh, ", "), it.Goal.Workers, capped)})
	f.saveItem(it)
	f.saveState()
	f.wakeEngine()
}

// pieceText is what a piece's task asks for.
func pieceText(goal *Item, p Piece) string {
	if p.Fix {
		return fmt.Sprintf("Fix piece of goal %s: %s\n\n%s\n\nDone when: %s\n\nThe goal it is part of:\n%s", goal.ID, p.Title, p.What, p.Done, strings.TrimSpace(goal.Run.Request))
	}
	return fmt.Sprintf("Piece %s of goal %s: %s\n\n%s\n\nDone when: %s\n\nFiles it owns: %s. Change no file that another piece owns.\n\nThe goal it is part of:\n%s",
		p.Key, goal.ID, p.Title, p.What, p.Done, strings.Join(p.Files, ", "), strings.TrimSpace(goal.Run.Request))
}

// startPiece sends a piece straight to the implement stage, with how to
// tell it is done as its criterion: no Lead turn. It says false when the
// team has no such stage. Call with f.mu held, once its branch is made.
func (f *Factory) startPiece(it *Item) bool {
	st := f.implementStage()
	goal := f.items[it.PartOf]
	if st == nil || goal == nil || goal.Goal == nil {
		return false
	}
	for _, p := range goal.Goal.Pieces {
		if p.Task == it.ID {
			f.pieceBrief(it, p)
			if p.Clash && goal.Branch != "" {
				if err := f.takeBase(it, goal); err != nil {
					it.Run.Notes = append(it.Run.Notes, "Merge "+goal.Run.Base+" into this branch yourself: "+err.Error())
				}
			}
		}
	}
	f.advance(it, "work", st.Name)
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", At: now(), Text: fmt.Sprintf("Started %s, a piece of %s. %s builds it (%s).%s", it.ID, goal.ID, f.memberName(st.Worker), st.Name, branchLine(it, f))})
	f.saveItem(it)
	return true
}

// pieceBrief writes a piece's criteria and brief. Call with f.mu held.
func (f *Factory) pieceBrief(it *Item, p Piece) {
	if len(it.Run.Changes) == 0 { // else the Lead's newer list stays (criteria.go)
		it.Run.Criteria = nil
		for _, text := range append(f.standingCriteria(), strings.Join(strings.Fields(p.Done), " ")) {
			it.Run.Criteria = append(it.Run.Criteria, Criterion{Text: text})
		}
	}
	f.writeBrief(it, "")
}

// goalHolds says whether a piece may not be driven now: its goal is
// stopped or at a limit (goallimits.go), or it needs a worker and the goal has as many pieces on the way
// to one as the owner allowed. One at its report or merge needs none. Call
// with f.mu held.
func (f *Factory) goalHolds(it *Item) bool {
	g := f.items[it.PartOf]
	if it.PartOf == "" || g == nil || g.Goal == nil {
		// The goal's own review and report wait at its limits too.
		why := ""
		if it.Run != nil && it.PartOf == "" {
			why = f.heldStep(it)
		}
		return why != "" && f.holdWords(it, why)
	}
	why := ""
	if g.Lane == LaneStopped {
		why = fmt.Sprintf("Held: its goal %s is stopped. Continue the goal to go on.", g.ID)
	} else if piecesPaused(g) {
		why = pausedWait(g)
	} else if stop := f.goalStop(g); stop != "" && !pastStages(it.Run.Step) {
		why = stop
	} else if !pastStages(it.Run.Step) {
		n := 0
		for _, id := range f.active {
			if x := f.items[id]; x != nil && x.PartOf == g.ID && !pastStages(x.Run.Step) {
				n++
			}
		}
		if n >= g.Goal.Workers {
			why = goalWait(g)
		}
	}
	return why != "" && f.holdWords(it, why)
}

// holdWords puts why a task is held on it, unless a card's question stands
// there. It returns true.
func (f *Factory) holdWords(it *Item, why string) bool {
	if it.pending() == nil && it.Summary != why {
		it.Summary = why
		f.saveItem(it)
	}
	return true
}

// goalFull says why a piece gets no member now: as many of its goal's
// pieces have one as the owner allowed. It is what holds the number also
// for a piece that is driven already, such as one sent back from its merge.
// Call with f.mu held.
func (f *Factory) goalFull(it *Item) string {
	g := f.items[it.PartOf]
	if it.PartOf == "" || g == nil || g.Goal == nil {
		return ""
	}
	if piecesPaused(g) {
		return pausedWait(g)
	}
	delete(f.limits.short, it.ID)
	if stop := f.goalStop(g); stop != "" {
		return stop
	}
	held := map[string]bool{}
	for _, id := range f.busy {
		if x := f.items[id]; id != it.ID && x != nil && x.PartOf == g.ID {
			held[id] = true
		}
	}
	if len(held) < g.Goal.Workers {
		why := f.noRoom(it) // goallimits.go
		if why == "" {
			return ""
		}
		f.limits.short[it.ID] = why
		return "Waits: " + why + "."
	}
	return goalWait(g)
}

func goalWait(g *Item) string {
	return fmt.Sprintf("Waits: %s has its %d worker%s at work.", g.ID, g.Goal.Workers, plural(g.Goal.Workers))
}

// goalStep waits for a goal's pieces. Then a goal with a branch goes to its
// end (goalend.go); one without (no git) ends with a report of rig-roll's own.
// Call with f.mu held.
func (f *Factory) goalStep(it *Item) {
	if !f.needsMet(it) {
		f.awaitPieces(it)
		it.Summary = f.blockedText(it)
		f.tellLost(it)
		f.saveItem(it)
		return
	}
	if f.git && it.Branch != "" {
		it.Summary = fmt.Sprintf("All %s are on %s.", pieceCount(len(it.Needs)), it.Branch)
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: it.Summary, At: now()})
		f.startGoalEnd(it)
		f.saveItem(it)
		f.saveState()
		return
	}
	var lines []string
	for _, id := range it.Needs {
		if x := f.find(id); x != nil {
			lines = append(lines, id+" "+x.Title)
		}
	}
	done := fmt.Sprintf("All %s of this goal are merged", pieceCount(len(it.Needs)))
	if !f.git {
		done = fmt.Sprintf("All %s of this goal are done", pieceCount(len(it.Needs)))
	}
	if d := droppedLine(it); d != "" {
		lines = append(lines, d)
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: done + ":\n" + strings.Join(lines, "\n"), At: now()})
	it.Summary = done + "."
	f.endGoal(it)
	f.saveItem(it)
	f.saveState()
}

// piecesWhere are the tasks of a released goal for which keep holds.
// Call with f.mu held.
func (f *Factory) piecesWhere(goal *Item, keep func(*Item) bool) []*Item {
	var out []*Item
	if goal.Goal == nil {
		return nil
	}
	for _, p := range goal.Goal.Pieces {
		if x := f.items[p.Task]; x != nil && keep(x) {
			out = append(out, x)
		}
	}
	return out
}

// stopPieces stops every piece of a stopped goal that is not finished; their
// turns end and their branches stay.
func (f *Factory) stopPieces(goal, who string) {
	f.mu.Lock()
	var ids []string
	if g := f.items[goal]; g != nil {
		for _, x := range f.piecesWhere(g, func(x *Item) bool { return stoppable(x) && x.Lane != LaneStopped && x.Lane != LaneDone }) {
			ids = append(ids, x.ID)
		}
	}
	f.mu.Unlock()
	for _, id := range ids {
		// A piece that finished meanwhile says so, which is fine.
		f.stopTask(id, who, goal+" was stopped")
	}
}

// resumePieces takes on every stopped piece of a goal that goes on again.
// One that was closed stays closed. Call with f.mu held.
func (f *Factory) resumePieces(goal *Item) {
	for _, x := range f.piecesWhere(goal, func(x *Item) bool { return x.Lane == LaneStopped && x.Ended == EndStopped }) {
		if started(x) {
			x.Run.Notes = append(x.Run.Notes, "This task was stopped earlier and has now been continued. Go on from where the work stopped; what was done before is on the branch.")
		}
		f.carryOn(x)
		f.saveItem(x)
	}
	f.tend(goal)
}
