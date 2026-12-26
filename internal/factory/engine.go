package factory

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/worktree"
)

// Run is where a conversation stands in the factory's blueprint. It is saved
// after every step, so a restarted server continues from the same point.
// Step and Stage are the engine's bookmark inside the task's lane; Paused is
// worked out from the lane for older readers. Only lanes.go sets the Step
// and Paused.
type Run struct {
	Step     string         `json:"step"` // start restart size work gates conflict route report merge done
	Stage    string         `json:"stage,omitempty"`
	Gate     int            `json:"gate,omitempty"`
	Request  string         `json:"request"`
	Images   []string       `json:"images,omitempty"` // saved paths of pictures the owner sent with the request
	Handover string         `json:"handover,omitempty"`
	Work     string         `json:"work,omitempty"` // the last hand-over that is not a verdict (phonetasks.go)
	From     string         `json:"from,omitempty"`
	Visits   map[string]int `json:"visits"`
	Paused   string         `json:"paused,omitempty"` // decision stopped declined closed blocked backlog
	WorkItem string         `json:"workItem,omitempty"`
	Notes    []string       `json:"notes,omitempty"` // what the owner said since, for the next prompt
	Answers  []string       `json:"answers,omitempty"`
	Base     string         `json:"base,omitempty"`
	Declined bool           `json:"declined,omitempty"`
	Fresh    bool           `json:"fresh,omitempty"` // the stage was sent and not yet answered
	// RefusedPages are the pages that refused a web reader (report.go).
	RefusedPages []string `json:"refusedPages,omitempty"`
	// ReviewCommit is the commit the review stage judges, whose check runs
	// beside it; BriefPending says its brief said that check was not done
	// (reviewcheck.go).
	ReviewCommit string `json:"reviewCommit,omitempty"`
	BriefPending bool   `json:"briefPending,omitempty"`
	// Unchecked: the run came on from a "ready" review whose check never
	// ran, so it runs before the merge.
	Unchecked bool `json:"unchecked,omitempty"`
	// Log is one line per stage worked, for Results; Route is the Lead's
	// size call (small or normal), empty when it was not asked.
	Log   []StageRun `json:"log,omitempty"`
	Route string     `json:"route,omitempty"`
	// Nothing is the Lead's reason why a linked task needed nothing (nothing.go).
	Nothing string `json:"nothing,omitempty"`
	// Asking: the stage's member ended its turn with a question open, so
	// the stage waits for the answer, which starts its next turn. Told are
	// the questions whose answers the turn in flight was given (asking.go).
	Asking bool `json:"asking,omitempty"`
	// CutOff: the account's limit cut the stage's turn off; its session has
	// what was sent, and the next turn carries on (goallimits.go).
	CutOff bool     `json:"cutOff,omitempty"`
	Told   []string `json:"told,omitempty"`
	// Brief is the brief of the stage in flight as it was sent, and BriefIn
	// the session that has it: an answer that goes to another session (a
	// fresh start came between) brings the brief along.
	Brief   string `json:"brief,omitempty"`
	BriefIn string `json:"briefIn,omitempty"`
	// Started is when the stage in flight was sent. Worked is how many
	// seconds its member's turns took so far, without the waits for an
	// answer between them; Waited how many it waited for a free copy.
	Started string  `json:"started,omitempty"`
	Worked  float64 `json:"worked,omitempty"`
	Waited  float64 `json:"waited,omitempty"`
	// MergeFrom is when the run reached its merge step; MergeWaited how
	// many seconds it then waited for its merge card (another task's merge
	// and rig-roll's check), for reviews of how the team scales.
	MergeFrom   string  `json:"mergeFrom,omitempty"`
	MergeWaited float64 `json:"mergeWaited,omitempty"`
	// BaseCommit is the commit the branch started from.
	BaseCommit string `json:"baseCommit,omitempty"`
	// ReadyAt is when the run last reached its merge step (clashhold.go).
	ReadyAt string `json:"readyAt,omitempty"`
	// ClashedAt is when the run first went back to its Builder for a
	// clash, or did so again after HoldOver: a review ended that clash's
	// hold. HeldAt is when the watchdog last saw it wait for another's
	// merge (clashhold.go), or when a pause ended (pause.go).
	ClashedAt string `json:"clashedAt,omitempty"`
	HoldOver  bool   `json:"holdOver,omitempty"`
	HeldAt    string `json:"heldAt,omitempty"`
	// Conflict is a merge conflict being fixed in the worktree; Fixes
	// counts how often a merge was sent back for one in this task.
	Conflict *ConflictFix `json:"conflict,omitempty"`
	Fixes    int          `json:"fixes,omitempty"`
	// PieceFails counts a piece's failed checks (goalbranch.go).
	PieceFails int `json:"pieceFails,omitempty"`
	// Ran and Spent are the seconds and dollars of work on a piece; TakeGoal
	// takes its goal's branch in before the next stage (trouble.go).
	Ran      float64 `json:"ran,omitempty"`
	Spent    float64 `json:"spent,omitempty"`
	TakeGoal bool    `json:"takeGoal,omitempty"`
	// GaveUp is the base's commit whose clash the Builder could not fix: no
	// stage start tries that one again (clash.go).
	GaveUp string `json:"gaveUp,omitempty"`
	// Members is the copy the task had for each role, by role (builder:
	// builder-2), so a later stage of the role goes back to it when it is
	// free.
	Members map[string]string `json:"members,omitempty"`
	// Criteria are the Lead's acceptance criteria, set when the task
	// starts (brief.go).
	Criteria []Criterion `json:"criteria,omitempty"`
	// Changes are the Lead's replacements of Criteria. BriefCriteria,
	// Reviewed and Judged say how many there were when the stage's brief was
	// made, the review was handed over and the marks were recorded
	// (criteria.go).
	Changes       []CriteriaChange `json:"changes,omitempty"`
	BriefCriteria int              `json:"briefCriteria,omitempty"`
	Reviewed      int              `json:"reviewed,omitempty"`
	Judged        int              `json:"judged,omitempty"`
	// SentBack counts how often the Lead sent the task back at its end;
	// Refused is the merge card's warning when it asked to and rig-roll did
	// not (accept.go).
	SentBack int    `json:"sentBack,omitempty"`
	Refused  string `json:"refused,omitempty"`
	// Skipped are the stages a move by hand to the merge skipped; the merge
	// card names them (lanes.go).
	Skipped []string `json:"skipped,omitempty"`
	// Checkout says what changed in the owner's checkout while stages ran
	// (checkout.go); the merge card warns of it.
	Checkout []string `json:"checkout,omitempty"`
	// ShotAsked is set when a build stage of a page change was sent back
	// once for a missing screenshot; ShotMissing when the last build
	// stage still handed over without one, for the merge card (shots.go).
	ShotAsked   bool `json:"shotAsked,omitempty"`
	ShotMissing bool `json:"shotMissing,omitempty"`
	// Together is the tasks whose branches are checked with this one's in
	// one shared check before their merge cards, in the order they merge;
	// Solo is the branch's commit for which the task is checked on its own
	// (its branch clashed in the candidate, or the shared check failed).
	// See together.go.
	Together []string `json:"together,omitempty"`
	Solo     string   `json:"solo,omitempty"`
	// Lacked is the base merged in at the merge step (merged.go).
	Lacked *Lacked `json:"lacked,omitempty"`
	// GoneTold is the stage the task has said is no longer in the team
	// (gone.go).
	GoneTold string `json:"goneTold,omitempty"`
}

// ConflictFix is a merge that was refused for a conflict and sent back to
// the Builder: rig-roll merged Target into the task's branch in the
// worktree, the Builder resolves it, the Reviewer looks at it, and a new
// merge card says what was resolved.
type ConflictFix struct {
	Target  string   `json:"target"` // the branch merged in: the one the task merges into
	Files   []string `json:"files"`
	Before  string   `json:"before"` // the branch's tip before the merge
	Phase   string   `json:"phase"`  // build or review
	Round   int      `json:"round,omitempty"`
	Account string   `json:"account,omitempty"`  // the Builder's hand-over
	Problem string   `json:"problem,omitempty"`  // why the last resolution was not accepted
	Verdict string   `json:"verdict,omitempty"`  // the Reviewer's verdict line
	Warning string   `json:"warning,omitempty"`  // put on the merge card
	Solved  bool     `json:"resolved,omitempty"` // the merge is committed and checked
	// When is set for a clash rig-roll found itself, before the owner's
	// merge Yes (clash.go): "review" before the review stage, "stage"
	// before any other, "card" before the merge card. Resume is the stage
	// that goes on after the clash; Handover and From are what a "stage"
	// was to start from.
	When     string `json:"when,omitempty"`
	Resume   string `json:"resume,omitempty"`
	Handover string `json:"handover,omitempty"`
	From     string `json:"from,omitempty"`
	// Notes are what the fix's briefs took of Run.Notes: the stage that was
	// due gets them back.
	Notes []string `json:"notes,omitempty"`
	// Head is the target's commit merged in, Earlier the files of the
	// clashes before a newer one, and Commits the merge commits that
	// resolved them (clashhold.go).
	Head    string   `json:"head,omitempty"`
	Earlier []string `json:"earlier,omitempty"`
	Commits []string `json:"commits,omitempty"`
}

// ConflictRounds is how often a conflict's resolution may go back to the
// Builder, and how many conflicts one task may send back, before the owner
// decides.
const ConflictRounds = 2

// StageRun is one stage worked in a conversation.
type StageRun struct {
	Stage   string  `json:"stage"`
	Member  string  `json:"member"`         // the role
	Copy    string  `json:"copy,omitempty"` // the copy of the role that worked it
	Model   string  `json:"model"`
	Seconds float64 `json:"seconds"`
	// Waited is how many seconds the stage waited for a free copy of its
	// role before it was sent.
	Waited float64 `json:"waited,omitempty"`
}

// VisitLimit is how often one stage may run in one conversation before the
// owner is asked.
const VisitLimit = 5

// waitingToStart tells a summary that only says a task waits in line.
// stageDoing is what a member does in a stage, in plain words: build is
// "building", review "reviewing"; a stage without a word of its own is
// "working on <stage>".
func stageDoing(stage string) string {
	switch strings.ToLower(stage) {
	case "build", "implement", "fix":
		return "building"
	case "review":
		return "reviewing"
	case "understand", "plan", "spec", "design":
		return "planning"
	case "test", "check":
		return "testing"
	}
	return "working on " + stage
}

// stageDone is a task's summary right after a stage's hand-over: the stage
// is over and no member of it has the task any more.
func stageDone(stage string) string {
	if stage == "" {
		return "The stage is done."
	}
	return capitalFirst(stage) + " is done."
}

func waitingToStart(s string) bool {
	return strings.HasPrefix(s, "Queued") || s == "Starting." || strings.HasPrefix(s, "Going back to the team")
}

func (f *Factory) wakeEngine() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// resumeRuns tells the tasks whose stage was sent and not answered when the
// server stopped: the stage is sent again. Their lanes put them back in line
// by themselves (line.go).
func (f *Factory) resumeRuns() {
	for _, it := range f.line() {
		if it.Run.Fresh && !it.Run.CutOff && !f.goneStage(it) {
			if !f.resumeAsking(it) {
				it.Run.Notes = append(it.Run.Notes, interrupted)
			}
			f.saveItem(it)
		}
	}
	f.wakeEngine()
}

func (f *Factory) loop() {
	defer f.engine.Done()
	for {
		select {
		case <-f.closed:
			return
		case <-f.wake:
		}
		for {
			select {
			case <-f.closed:
				return
			default:
			}
			id := f.nextRunnable()
			if id == "" {
				break
			}
			// Each task is driven on its own, side by side with the others.
			f.engine.Add(1)
			go func() {
				defer f.engine.Done()
				f.drive(id)
				f.wakeEngine() // a place is free
			}()
		}
		f.backlogAsk()
	}
}

// nextRunnable picks the next conversation to work on. A task that has
// started goes first, whatever its place: it needs no free place, so work
// begun is finished before more is begun. A task that has not started
// begins only while fewer tasks have not got past the limit seat than its
// highest, and no later seat has more than twice its highest waiting for
// it (newTaskHold, place.go: an idle Builder takes the next task, but
// begun work does not pile up in front of the Reviewer), in the order of
// the line. Neither starts while a
// rebuild drains the factory, or past today's spend limit.
func (f *Factory) nextRunnable() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noStarts() || f.sharedActive() {
		return ""
	}
	if f.overLimit() && (f.spendCardOpen() || f.st.Config.StoppedOn == today()) {
		// One card at the limit is enough; the rest wait for its answer.
		for _, it := range f.line() {
			if waitingToStart(it.Summary) {
				it.Summary = "Held: today's spend limit is reached. Raise it in Settings, Spend, or answer the card."
				f.saveItem(it)
			}
		}
		return ""
	}
	_, _, held := f.newTaskHold(0)
	room := !held
	if held && (f.st.Config.TasksAtOnce != nil || f.st.Config.NoScale) {
		f.freshenLine() // say the limit or Scaling off, and how many are ahead now
	}
	for _, begun := range []bool{true, false} {
		if !begun && !room {
			return ""
		}
		for _, it := range f.line() {
			if started(it) != begun || f.shared(it) && len(f.active) > 0 {
				continue
			}
			if f.goalHolds(it) {
				f.holdBack(it)
				continue
			}
			if ahead := f.mergeAhead(it); ahead != "" {
				f.holdBack(it)
				if s := f.mergeWaitWords(it, ahead); it.Summary != s {
					it.Summary = s
					f.saveItem(it)
				}
				continue
			}
			f.active = append(f.active, it.ID)
			f.saveState() // the page hears of the places that changed
			return it.ID
		}
	}
	return ""
}

// drive takes one conversation as far as it goes: to its end, to a card for
// the owner, or to a stop.
func (f *Factory) drive(id string) {
	defer func() {
		f.mu.Lock()
		f.dropActive(id)
		f.releaseTask(id)
		f.tidyTask(id) // stopped while it ran, or done: its folder and branch
		// The task's lane says whether it is still in line: one that waits
		// for a rebuild, or that the owner answered while its run was
		// stopping, is taken on again.
		// A conversation that ran to its end leaves a record for Results.
		var done *Done
		merged := false
		if it := f.items[id]; it != nil && it.State == "done" && it.Run != nil && it.Run.Step == "done" && it.Result == nil && f.goalOf(it) == nil {
			it.Result = f.resultOf(it)
			merged = it.Result.Merged
			// Finished work goes on along the factory's links, unless the
			// owner kept it out of their checkout.
			if f.opt.OnDone != nil && it.Summary != notMerged && it.Ended != EndHandedBack && !f.isClosed() {
				done = &Done{ID: it.ID, Title: it.Title, Report: f.reportOf(it, it.MergeCommit != ""), Branch: it.Branch, MergeCommit: it.MergeCommit}
				done.Nothing = it.Run.Nothing
				if it.Origin != nil {
					o := *it.Origin
					done.Origin, done.Chain = &o, append([]string(nil), o.Chain...)
				}
				f.passOut(it, done)
			}
			// After passOut: a task saved with its result has its work kept.
			f.saveItem(it)
		}
		for _, qi := range f.line() {
			// The task just driven keeps its own summary: the owner's
			// answer may have set it while the run was stopping.
			if qi.ID != id && waitingToStart(qi.Summary) && qi.Summary != "Starting." {
				qi.Summary = "Starting."
				f.saveItem(qi)
				break
			}
		}
		// A run that ended, paused or was closed leaves no turn of its own
		// waiting for the Lead.
		f.pruneLeadQueue()
		f.saveState()
		if merged {
			f.job(f.retroDue)
		}
		f.mu.Unlock()
		f.changed()
		if done != nil {
			go f.opt.OnDone(f, *done)
		}
	}()
	// The task's worktree may have been removed (a reopened task, or a
	// restart), and an older task's shared worktree may have been used by
	// another: make it ready on this task's branch first.
	f.mu.Lock()
	if it := f.items[id]; it != nil && it.Run != nil && it.Run.Step != "start" {
		var err error
		if f.git && it.Branch != "" && it.Work != "" && !worktree.BranchExists(f.Project, it.Branch) {
			// Made again from its base it would lose the work: the owner
			// decides (rule k).
			err = fmt.Errorf("its branch %s is gone", it.Branch)
		} else {
			err = f.prepareWork(it)
		}
		if err != nil {
			// The lane it was in cannot run: the owner decides (rule k).
			why := strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")
			f.toOwner(it, fmt.Sprintf("%s cannot go on at %s: its folder or branch cannot be made (%s). Start it again from today's base on a new branch?", id, where(it.Run), why),
				[]string{"Yes starts it again on a new branch from today's base; the old branch is kept.", "No leaves it stopped.", "Other: your words go with the run, which tries again where it was."}, "start",
				"Its folder or branch cannot be made: "+why+".")
			f.mu.Unlock()
			return
		}
	}
	f.mu.Unlock()
	for i := 0; i < 200; i++ {
		select {
		case <-f.closed:
			return
		default:
		}
		more, err := f.step(id)
		if err != nil && f.isClosed() {
			return
		}
		if err != nil {
			f.mu.Lock()
			if it := f.items[id]; it != nil && it.Run != nil && !stoppedByHand(it) {
				f.runStopped(it, err)
			}
			f.mu.Unlock()
			return
		}
		if !more {
			return
		}
	}
}

func (f *Factory) isClosed() bool {
	select {
	case <-f.closed:
		return true
	default:
		return false
	}
}

// retryWait is how long rig-roll waits before each new try of a stage whose
// try failed. A stage gets one try and one more for each wait.
var retryWait = []time.Duration{5 * time.Second, 15 * time.Second}

func stageTries() int { return 1 + len(retryWait) }

func times(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	case 3:
		return "three times"
	}
	return fmt.Sprintf("%d times", n)
}

// memberFor picks the copy that runs one try of a stage: the one
// takeMember reserved for the task in the stage's role (side.go), which
// stays the task's for every try. Giving a try to another copy of the role
// is a change here and in takeMember only. Call with f.mu held.
func (f *Factory) memberFor(it *Item, stage *ofs.Stage, try int) *Member {
	if it.Run != nil && stage.Worker != f.def.Foreman {
		if m := f.copyNamed(it.Run.Members[stage.Worker]); m != nil && m.Name == stage.Worker && f.busy[m.Copy] == it.ID {
			return m
		}
	}
	return f.member(stage.Worker)
}

// failedTry says in short why a try of a stage gave no hand-over, or ""
// when it did. A model or provider error, a Pi that ended or would not
// start, and an empty answer all count as failed.
func failedTry(reply string, err error) string {
	if err != nil {
		return ClipRunes(firstLine(strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")), 300)
	}
	if strings.TrimSpace(reply) == "" {
		return "the answer was empty"
	}
	return ""
}

// tryStage gives a stage's brief to a member and waits for the hand-over.
// A failed try is given out again, after a short wait, up to stageTries in
// all; a try the owner stopped is not. Call with f.mu held; it returns with
// f.mu held, except with errClosed. m is nil when the task was paused or
// closed between tries.
func (f *Factory) tryStage(it *Item, stage *ofs.Stage, wi *Item, prompt string) (m *Member, reply string, aborted bool, err error) {
	lead := f.def.Foreman
	tries := stageTries()
	run := it.Run
	for try := 1; ; try++ {
		m = f.memberFor(it, stage, try)
		work := ""
		if f.git {
			work = it.Work
		}
		// Who has the task now, in the owner's words: the copy and what it
		// does, never rig-roll's own work-item id (T-112).
		it.Summary = fmt.Sprintf("%s is %s.", f.workerLabel(m), stageDoing(stage.Name))
		f.saveItem(it)
		f.saveState()
		g := it.Gen
		if f.overLimits(it) {
			return nil, "", false, nil
		}
		if f.goalStop(f.limitGoal(it)) != "" {
			return nil, "", false, errHeld
		}
		if m.Name != lead {
			// The Lead's turn sets these when it runs (leadq.go).
			m.mu.Lock()
			m.activity = "Working on " + it.ID + " (" + stage.Name + ")"
			m.current = it.ID
			m.stageTask, m.stageGen = it.ID, g // stageMoved (earlystop.go)
			m.mu.Unlock()
		}
		f.mu.Unlock()
		if m.Name != lead {
			// Working members keep one session per conversation; only the
			// Lead keeps one long session.
			m.useSession(f.ConversationSession(m.Name, it.ID), work, fmt.Sprintf("Session for %s: it starts from %s prompt and the stage brief.", it.ID, f.Named("this member's")))
		}
		note := fmt.Sprintf("rig-roll sent the %s stage of %s (%s) to %s as %s.", stage.Name, it.ID, it.Title, f.Named("this member"), wi.ID)
		if try > 1 {
			note = fmt.Sprintf("rig-roll sent the %s stage of %s (%s) to %s again as %s (try %d of %d).", stage.Name, it.ID, it.Title, f.Named("this member"), wi.ID, try, tries)
		}
		f.emit(Event{Kind: "note", Member: m.Name, Text: note, About: wi.ID})
		seen := f.lookAtCheckout(it.ID)
		if m.Name == lead {
			// The Lead works the stage in its turn, in order with the
			// other tasks' turns.
			reply, aborted, err = f.leadTurn(it.ID, "stage", prompt, nil, false)
		} else {
			end, watched := f.stopOnFailedCheck(it.ID, m), f.watchPiece(it, m, g)
			reply, aborted, err = m.askWith(prompt, nil, it.ID)
			watched()
			end()
			m.mu.Lock()
			m.activity = ""
			m.mu.Unlock()
			if it.PartOf != "" || it.Goal != nil {
				m.refreshStats() // the cap counts it before the next turn
			}
		}
		f.sawCheckout(it.ID, stage.Name, seen)
		if err == errClosed || f.isClosed() {
			return m, "", false, errClosed
		}
		f.mu.Lock()
		if f.moved(it, g, "stage hand-over") {
			return nil, "", false, nil
		}
		if err != nil && m.Name != lead && f.restTurn(it.ID, m, err.Error()) {
			return m, "", false, errRest // no try counted (goallimits.go)
		}
		why := failedTry(reply, err)
		if err == nil && why != "" && len(newAsks(it)) > 0 {
			why = "" // it asked and ended its turn without a word: the stage waits
		}
		if aborted || why == "" || try >= tries || isSignIn(err) {
			return m, reply, aborted, err
		}
		name := f.memberName(m.Name)
		if errors.Is(err, ErrEnded) && m.Name != lead {
			// The copy's Pi ended mid-stage: the next try starts it again
			// in the same session.
			f.scaleNote(m.Name, fmt.Sprintf("Started %s again: %s ended unexpectedly.", m.copyLabel(), m.copyLabel()))
			f.saveState()
		}
		it.Summary = fmt.Sprintf("%s did not answer. Trying again (%d of %d).", name, try+1, tries)
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("%s did not answer (%s). Trying again (%d of %d).", name, why, try+1, tries), At: now()})
		f.saveItem(it)
		f.mu.Unlock()
		f.changed()
		select {
		case <-time.After(retryWait[try-1]):
		case <-f.closed:
			return m, "", false, errClosed
		}
		f.mu.Lock()
		if it.Run != run || run.Paused != "" || it.State == "done" || f.moved(it, g, "try of a stage") {
			return nil, "", false, nil
		}
	}
}

func (f *Factory) stageOf(name string) *ofs.Stage {
	for _, s := range f.def.Blueprint.Root.Stages {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// step does one step of a run and saves where it got to. It reports whether
// the engine should go on with the same conversation.
func (f *Factory) step(id string) (bool, error) {
	f.mu.Lock()
	it := f.items[id]
	if it == nil || it.Run == nil {
		f.mu.Unlock()
		return false, nil
	}
	r := it.Run
	if r.Paused != "" {
		f.mu.Unlock()
		return false, nil
	}
	if f.parkForDrain(it) {
		// A rebuild waits: the task parks at the front of the line and
		// goes on when the drain ends or after the restart.
		f.mu.Unlock()
		return false, nil
	}
	if f.staleWait(it) {
		f.goOnWords(it) // a wait that ended before this step (drain.go)
	}
	lead := f.def.Foreman
	// The daily spend limit: nothing new is sent to a member past it.
	if r.Step != "merge" && r.Step != "goal" && f.overLimit() {
		if f.spendCardOpen() {
			// Another task asked already: this one holds until the answer.
			it.Summary = "Held: today's spend limit is reached. Raise it in Settings, Spend, or answer the card."
			f.saveItem(it)
			f.mu.Unlock()
			return false, nil
		}
		f.raise(it, &Decision{Kind: "spend", Question: fmt.Sprintf("%s spent %s today, its limit. Raise the limit for today?", f.Name, usd(f.st.Spend[today()])),
			Evidence: []string{fmt.Sprintf("Yes lets it spend %s more today, and the run goes on.", usd(f.st.Config.spendLimit())), f.named("No leaves the factory stopped. Members finish the turn they are in; nothing new starts."), "The limit itself is in Settings, Spend."}})
		f.mu.Unlock()
		return false, nil
	}
	if why := f.heldStep(it); why != "" { // goallimits.go
		if it.pending() == nil && it.Summary != why {
			it.Summary = why
			f.saveItem(it)
		}
		f.mu.Unlock()
		return false, nil
	}
	if f.goneStage(it) {
		f.reseatGone(it)
		f.saveItem(it)
		f.mu.Unlock()
		return true, nil
	}
	switch r.Step {
	case "goal":
		f.goalStep(it)
		more := it.Run.Step == "done" || it.Run.Step == "goalsync"
		f.mu.Unlock()
		return more, nil

	case "goalsync":
		return f.goalSync(it)

	case "start", "restart":
		if r.Step == "start" && f.git && it.Branch == "" && f.st.Send != nil {
			g := it.Gen
			f.mu.Unlock()
			f.takeIn(id)
			f.mu.Lock()
			if it.Run != r || stoppedByHand(it) || f.isClosed() || f.moved(it, g, "start of the task") {
				f.mu.Unlock()
				return false, nil
			}
		}
		if f.isGoal(it) {
			f.startGoal(it)
			f.mu.Unlock()
			return true, nil
		}
		first := f.def.Blueprint.Root.Start
		r.ShotAsked, r.ShotMissing = false, false
		if r.Step == "start" && f.git {
			base, err := f.startBase(it)
			if err != nil {
				f.mu.Unlock()
				return false, err
			}
			r.Base = base
			r.BaseCommit, _ = worktree.Head(f.Project, base)
			if it.Branch == "" {
				it.Branch = f.newBranch(it)
			}
			it.Work = taskWork(it.ID)
		}
		if f.git {
			if err := f.prepareWork(it); err != nil {
				f.mu.Unlock()
				return false, err
			}
		}
		r.Visits = map[string]int{}
		r.Answers = nil
		r.Declined = false
		f.dropSplit(it) // parts.go
		if r.Step == "start" && !f.leadLike() {
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "This team has no Lead, so no criteria were set.", At: now()})
		}
		if r.Step == "start" && f.def.Report {
			f.setBrief(it, "") // the Lead's "- Always:" lines, no turn (report.go)
		}
		if (r.Step == "start" || f.goalOf(it) != nil) && it.PartOf != "" && f.startPiece(it) {
			f.mu.Unlock()
			return true, nil
		}
		if r.Step == "start" && it.SplitFrom != nil && it.SplitFrom.Plan != "" && f.startPart(it) {
			f.mu.Unlock()
			return true, nil
		}
		if r.Step == "start" && (f.sizeAsked() || f.briefAsked()) {
			f.advance(it, "size", r.Stage)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		if len(first) == 1 && first[0].When == "" {
			f.advance(it, "work", first[0].Stage)
			first := f.memberName(f.stageOf(r.Stage).Worker)
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("Started %s. %s goes first (%s).%s", it.ID, first, r.Stage, branchLine(it, f)), At: now()})
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		f.advance(it, "route", "")
		f.saveItem(it)
		f.mu.Unlock()
		return true, nil

	case "work":
		stage := f.stageOf(r.Stage)
		if stage == nil {
			f.mu.Unlock()
			return false, fmt.Errorf("the blueprint has no stage %q any more", r.Stage)
		}
		if d := lastKind(it, "limit"); d != nil && d.Answer != "" && !d.Used {
			d.Used = true
			if d.Answer == "no" {
				f.advance(it, "report", r.Stage)
				f.saveItem(it)
				f.mu.Unlock()
				return true, nil
			}
			r.Visits[stage.Name] = 0
			if d.Answer == "other" {
				r.Notes = append(r.Notes, "The owner said: "+d.Text)
			}
		}
		wm := f.member(stage.Worker)
		reviews := wm != nil && wm.Kind == "review"
		if !reviews {
			r.ReviewCommit, r.BriefPending = "", false
		}
		if wm != nil && wm.Kind == "implement" {
			r.Unchecked = false // the code changes, so its check is no longer owed to the merge
		}
		if r.TakeGoal {
			f.takeGoal(it) // a piece that starts again (trouble.go)
		}
		if !reviews && !r.Fresh && !r.Asking && f.syncBase(it, "stage") {
			// The branch was far behind and clashes with what was merged
			// meanwhile: the Builder fixes that first (clash.go).
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		if reviews && f.git && !r.Fresh && !r.Asking && !it.reviewVoid() {
			if f.syncBase(it, "review") {
				// Work merged meanwhile clashes with this task's: back to
				// the Builder before the review (clash.go).
				f.saveItem(it)
				f.mu.Unlock()
				return true, nil
			}
			// The reviewer judges the full diff, beside rig-roll's own check.
			g := it.Gen
			it.Summary = "rig-roll is checking the work before the review."
			f.saveItem(it)
			f.mu.Unlock()
			f.changed()
			head, _, _, err := f.readyBranch(id)
			f.mu.Lock()
			if stoppedByHand(it) || f.isClosed() || f.moved(it, g, "check before the review") {
				// Closed meanwhile (a restart): this step runs again after
				// the restart.
				f.mu.Unlock()
				return false, nil
			}
			if err != nil {
				f.mu.Unlock()
				return false, err
			}
			f.noteReview(it, head)
		}
		if reviews && f.git {
			f.reviewCheckOf(it) // runs on while the Reviewer works (reviewcheck.go)
		}
		asking := r.Asking
		if asking {
			// The stage is not over: it waits for the answer to its
			// member's question, which is its next turn (asking.go).
			goOn, err := f.waitForAnswers(it)
			if err != nil || !goOn {
				if stoppedByHand(it) && r.Conflict != nil && f.git {
					worktree.AbortMerge(f.workOf(it))
				}
				f.mu.Unlock()
				return false, err
			}
			if f.overLimit() {
				// Nothing new is sent past the limit: the next step asks.
				f.mu.Unlock()
				return true, nil
			}
		}
		if f.goneStage(it) {
			// It left the team during the check or the wait: the next step
			// takes the task on (gone.go).
			f.mu.Unlock()
			return true, nil
		}
		counted := !r.Fresh && !asking
		if counted {
			r.Visits[stage.Name]++
			if r.Visits[stage.Name] > VisitLimit {
				r.Visits[stage.Name] = VisitLimit
				f.raise(it, &Decision{Kind: "limit", Question: fmt.Sprintf("%s has run %d times in this task. Let it run again?", stage.Name, VisitLimit),
					Evidence: []string{"Yes runs the stage again and resets the count.", f.named("No ends the run and asks the Lead for a report.")}})
				f.mu.Unlock()
				return false, nil
			}
		}
		// A free member with the stage's role works it; while all are busy
		// the task waits in line for one.
		asked := time.Now()
		var held *Member
		var err error
		if asking {
			held = f.heldCopy(it, stage)
		}
		if held == nil {
			held, err = f.takeMember(it, stage)
		}
		waited := time.Since(asked).Round(time.Second).Seconds()
		if f.goneStage(it) {
			// It left the team during the wait for a copy.
			if counted {
				r.Visits[stage.Name]--
			}
			f.mu.Unlock()
			return true, nil
		}
		if err == errDrain {
			if counted {
				r.Visits[stage.Name]--
			}
			f.parkForDrain(it)
			f.mu.Unlock()
			return false, nil
		}
		if held == nil {
			f.mu.Unlock()
			return false, err
		}
		who, m := held.Name, held
		wi := f.items[r.WorkItem]
		if wi == nil {
			wid := f.nextID(prefix(who, m.Kind))
			wi = &Item{ID: wid, Kind: "work", Member: who, Title: workTitle(stage, it), State: "open", Parent: it.ID, Branch: it.Branch, Created: now(), Summary: "Working on it."}
			f.items[wid] = wi
			r.WorkItem = wid
			f.saveItem(wi)
		} else if wi.Member != who {
			wi.Member = who
			f.saveItem(wi)
		}
		answers := tellAnswers(it, f.named("The Lead"))
		if !r.Fresh {
			r.CutOff = false // the stage starts anew
		}
		var prompt string
		if r.CutOff {
			prompt = f.carryOnPrompt(it, append(r.Notes, answers...)) + sinceBrief(it, m)
		} else if asking && !it.reviewVoid() {
			prompt = f.answersPrompt(it, stage, wi, answers) + sinceBrief(it, m)
		} else {
			// Answers that came after the stage was cut go in its brief.
			r.Notes = append(r.Notes, answers...)
			r.BriefPending = reviews && f.unchecked(it)
			prompt = f.stagePrompt(it, stage, wi)
			r.Brief, r.BriefIn = prompt, ""
			r.BriefCriteria = len(r.Changes)
			if !asking {
				r.Started, r.Worked, r.Waited = now(), 0, 0
			}
		}
		r.Waited += waited
		r.keepNotes()
		notes := r.Notes
		r.Notes = nil
		fresh := r.Fresh
		r.Fresh = true
		began, pausedBefore := time.Now(), f.pausedAll()
		m, reply, aborted, err := f.tryStage(it, stage, wi, prompt)
		if err == errClosed {
			return false, errClosed
		}
		defer f.mu.Unlock()
		r.Worked += max(time.Since(began)-(f.pausedAll()-pausedBefore), 0).Seconds()
		if err == errRest {
			// The session has what was sent: the next turn carries on.
			toldAnswers(it)
			r.Asking, r.CutOff = false, true
			f.releaseMember(held.Copy, it.ID)
			f.saveItem(it)
			return false, nil
		}
		if err == errHeld {
			r.Notes, r.Fresh = append(notes, r.Notes...), fresh
			if counted {
				r.Visits[stage.Name]--
			}
			f.releaseMember(held.Copy, it.ID)
			f.saveItem(it)
			return false, nil
		}
		if m != nil {
			r.CutOff = false
		}
		void := it.reviewVoid() // its turn was cut, or need not count
		if asks := newAsks(it); m != nil && (!aborted || void) && len(asks) > 0 && (err == nil || failedTry(reply, err) == "") {
			// Its member asked and has not had the answer: these words are
			// no hand-over. The copy keeps the task (asking.go).
			toldAnswers(it)
			r.Fresh = false
			if strings.TrimSpace(reply) != "" {
				wi.Blocks = append(wi.Blocks, Block{Who: who, To: lead, Text: reply, At: now()})
			}
			if !stoppedByHand(it) {
				r.Asking = true
				if s, _ := askWait(it); s != "" {
					it.Summary = f.named(s)
					wi.Summary = it.Summary
				}
				f.saveItem(wi)
				f.saveItem(it)
				return true, nil
			}
			f.releaseMember(held.Copy, it.ID)
			if r.Conflict != nil && f.git {
				worktree.AbortMerge(f.workOf(it))
			}
			f.saveItem(wi)
			f.saveItem(it)
			return false, nil
		}
		f.releaseMember(held.Copy, it.ID)
		if m == nil {
			// Closed, paused or past a piece's limit, perhaps before the
			// prompt went: its notes stay for the next one.
			r.Notes = append(notes, r.Notes...)
			return false, nil
		}
		if stoppedByHand(it) && (aborted || failedTry(reply, err) != "") {
			// Stopped by the owner or the Lead: the stop has said so.
			r.Fresh = false
			r.noAsk()
			if r.Conflict != nil && f.git {
				// Do not leave the worktree half merged; the conflict
				// brief restarts the merge when the task goes on.
				worktree.AbortMerge(f.workOf(it))
			}
			return false, nil
		}
		if aborted && !void {
			r.Fresh = false
			r.noAsk()
			f.park(it, LaneStopped, "")
			it.Summary = fmt.Sprintf("Stopped at %s. Press Continue to go on.", stage.Name)
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("Stopped at %s. Press Continue to go on, or send a message about %s.", stage.Name, it.ID), At: now()})
			wi.Summary = "Stopped."
			f.saveItem(wi)
			f.saveItem(it)
			return false, nil
		}
		if why := failedTry(reply, err); why != "" && !void && !isSignIn(err) {
			r.Fresh = false
			r.noAsk()
			if f.pieceTrouble(it, fmt.Sprintf("its worker could not answer %s: %s", times(stageTries()), why)) {
				wi.Summary = "Stopped."
				f.saveItem(wi)
				return false, nil
			}
		}
		if why := failedTry(reply, err); why != "" && !void {
			// Every try failed: the stage did not happen. The task waits
			// for the owner; it does not move on and is not done.
			r.Fresh = false
			r.noAsk()
			f.park(it, LaneStopped, "")
			it.Failed = true
			name := f.memberName(m.Name)
			text := fmt.Sprintf("%s could not answer %s: %s. Fix the model in Settings, Members, then press Continue.", name, times(stageTries()), why)
			if err == nil {
				text = fmt.Sprintf("%s sent back an empty answer %s. Fix the model in Settings, Members, then press Continue.", name, times(stageTries()))
			}
			if isSignIn(err) {
				text = err.Error() + " Then press Continue."
			}
			it.Summary = text
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
			wi.Summary = "Stopped."
			f.saveItem(wi)
			f.saveItem(it)
			return false, nil
		}
		if r.BriefPending {
			// The verdict waits for the check of its commit (reviewcheck.go).
			if !f.holdVerdict(it, f.dropsOn(it, m.Kind, reply)) {
				return false, nil
			}
			if it.reviewVoid() {
				f.voidReview(it, stage, who, notes)
				return true, nil
			}
		}
		if m.Kind == "review" && r.Conflict == nil {
			if staleVerdict(r, reply) {
				f.voidStale(it, stage.Name, who, notes)
				return true, nil
			}
			r.Reviewed = len(r.Changes)
		}
		r.Fresh = false
		toldAnswers(it)
		r.noAsk()
		r.Skipped = dropName(r.Skipped, stage.Name)
		wrong, splits := splitWrong(reply)
		splits = splits && f.goalOf(it) != nil
		if m.Kind == "implement" && r.Conflict == nil && !splits && f.shotCheck(it) {
			// A page change with no screenshot taken in the stage: the
			// same stage goes back to the Builder once (shots.go).
			if counted || asking {
				r.Visits[stage.Name]--
			}
			r.Notes = []string{shotMissing + " Take one with the browser on your test hub, look at it, and list it in your hand-over."}
			r.WorkItem = ""
			wi.Summary = firstLine(reply)
			f.setState(wi, "done")
			wi.Blocks = append(wi.Blocks, Block{Who: who, To: lead, Text: reply, At: now()})
			it.Blocks = append(it.Blocks, Block{Who: who, To: lead, Text: reply, At: now()},
				Block{Who: "rig-roll", To: "you", Text: shotMissing + " " + stage.Name + " goes back to " + f.memberName(who) + " once.", At: now()})
			f.saveItem(wi)
			f.saveItem(it)
			return true, nil
		}
		r.Handover, r.From = reply, who
		if m.Kind == "review" && verdict(reply) == "changes needed" {
			f.releaseHold(it) // clashhold.go
		}
		if r.Conflict == nil {
			r.keepWork(m.Kind, reply)
			r.clearMarks()  // they judged the work before this hand-over
			f.dropSplit(it) // parts.go: made from the plan before this one
		}
		r.Log = append(r.Log, StageRun{Stage: stage.Name, Member: who, Copy: m.Copy, Model: m.modelName(), Seconds: math.Round(r.Worked), Waited: r.Waited})
		f.keepHandover(it, stage.Name, who, reply)
		if m.Kind == "implement" && f.git && r.Conflict == nil {
			f.clashWarning(it)
		}
		wi.Summary = firstLine(reply)
		f.setState(wi, "done")
		// The stage is over: its member no longer has the task. The next
		// step (gates, route, the next stage's wait) says who has it.
		it.Summary = stageDone(stage.Name)
		to := lead
		if who == lead {
			to = "" // the Lead worked this stage itself
		}
		wi.Blocks = append(wi.Blocks, Block{Who: who, To: to, Text: reply, At: now()})
		it.Blocks = append(it.Blocks, Block{Who: who, To: to, Text: reply, At: now()})
		if splits && f.pieceTrouble(it, "its worker says the split is wrong: "+wrong) {
			f.saveItem(wi)
			return false, nil
		}
		f.advance(it, "gates", r.Stage)
		f.saveItem(wi)
		f.saveItem(it)
		return true, nil

	case "gates":
		if r.Conflict != nil {
			// Fixing a merge conflict: no gates, rig-roll checks the work.
			f.advance(it, "conflict", r.Stage)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		if f.onGoalRoad(it) {
			// A piece goes on to its goal's branch, a goal to its report.
			next := "merge"
			if it.Goal != nil {
				next = "report"
			}
			f.advance(it, next, r.Stage)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		stage := f.stageOf(r.Stage)
		if parts, bad := f.partsDue(it, stage); parts != nil || bad != "" {
			return f.partsStep(it, parts, bad) // parts.go
		}
		if stage == nil || r.Gate >= len(stage.Gates) {
			if f.splitDue(it, stage) {
				if !f.splitSettled(it) {
					f.mu.Unlock()
					return false, nil
				}
				if !it.Split.One {
					f.fileParts(it)
				}
			}
			f.advance(it, "route", r.Stage)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		// A gate that was answered: act on the answer.
		if d := lastGate(it, stage.Gates[r.Gate].Name); d != nil && d.Answer != "" && !d.Used {
			switch d.Answer {
			case "yes":
				r.Answers = append(r.Answers, fmt.Sprintf("%s: the owner said yes", d.Gate))
				r.Gate++
			case "no":
				r.Answers = append(r.Answers, fmt.Sprintf("%s: the owner said no", d.Gate))
				r.Gate = len(stage.Gates)
				if !conditional(stage.To) {
					r.Declined = true
					f.advance(it, "report", r.Stage)
				}
			case "other":
				// The owner's own words are the gate's answer: a choice the
				// gate offered, or what to do instead. The run goes on with it.
				r.Answers = append(r.Answers, fmt.Sprintf("%s: the owner answered: %s", d.Gate, d.Text))
				r.Gate++
			}
			d.Used = true
			splitGated(it, d)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		g := stage.Gates[r.Gate]
		if f.st.Config.Auto {
			// Auto mode: no question is written; the Lead decides.
			r.Answers = append(r.Answers, fmt.Sprintf("%s: auto mode: %s decides this and states its assumption", g.Name, f.named("the Lead")))
			r.Gate++
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "Auto mode skipped the question at " + g.Name + f.named(". The Lead decides it and states its assumption."), At: now()})
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		f.seatCard(it) // auto mode may have been switched off meanwhile
		prompt := f.gatePrompt(it, stage, g)
		gen := it.Gen
		it.Summary = f.named("The Lead is looking at ") + g.Name + "."
		f.saveItem(it)
		f.mu.Unlock()
		f.changed()
		q, ev, ask, err := f.askLeadGate(it.ID, prompt, g)
		f.mu.Lock()
		defer f.mu.Unlock()
		if stoppedByHand(it) || f.moved(it, gen, "Lead answer (gate)") {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !ask {
			r.Answers = append(r.Answers, fmt.Sprintf("%s: did not apply here", g.Name))
			r.Gate++
			f.saveItem(it)
			return true, nil
		}
		f.raise(it, &Decision{Kind: "gate", Gate: g.Name, Question: q, Evidence: f.splitShown(it, ev)})
		return false, nil

	case "conflict":
		return f.conflictStep(it)

	case "size":
		if f.isGoal(it) {
			return f.splitStep(it)
		}
		brief := !f.sizeAsked() // no size turn: a brief turn of its own
		var prompt string
		if brief {
			prompt = f.briefPrompt(it)
		} else {
			prompt = f.sizePrompt(it)
		}
		gen := it.Gen
		f.mu.Unlock()
		var route, reply string
		var err error
		if brief {
			reply, err = f.askLeadBrief(it.ID, prompt, f.leadImages(r.Images))
		} else {
			route, reply, err = f.askLeadSize(it.ID, prompt, f.leadImages(r.Images))
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if stoppedByHand(it) || f.moved(it, gen, "Lead answer (size)") {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if why := parseNothing(reply); why != "" && nothingOffered(it) {
			f.endNothing(it, why)
			return false, nil
		}
		if !f.titleFromReply(it, reply) {
			return false, nil
		}
		f.setBrief(it, reply)
		st := f.implementStage()
		if st == nil {
			route = "normal" // it left the team during the Lead's turn
		}
		r.Route = route
		if route == "small" {
			f.advance(it, "work", st.Name)
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("Started %s. The Lead judged it small, so it goes straight to %s (%s), then rig-roll's check and the merge card.%s", it.ID, f.memberName(st.Worker), st.Name, branchLine(it, f)), At: now()})
		} else {
			f.advance(it, "restart", r.Stage) // the normal start, without asking again
			r.Visits = map[string]int{}
		}
		f.saveItem(it)
		return true, nil

	case "route":
		var edges []ofs.Edge
		from := "start"
		if r.Route == "small" && r.Stage != "" {
			// The small route ends after the implement stage.
			f.goTo(it, "end")
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		if r.Declined {
			f.advance(it, "report", r.Stage)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		if r.Stage == "" {
			edges = f.def.Blueprint.Root.Start
		} else {
			edges = f.stageOf(r.Stage).To
			from = r.Stage
		}
		// An answer to a "where next" card.
		if d := lastKind(it, "route"); d != nil && d.Answer != "" && !d.Used {
			next := strings.TrimSpace(d.Text)
			if d.Answer == "yes" && len(d.Choices) > 0 {
				next = d.Choices[0]
			}
			if d.Answer == "no" {
				next = "end"
			}
			d.Used = true
			if d.Answer != "no" && !validNext(edges, next) {
				f.raise(it, routeCard(from, edges, fmt.Sprintf("%q is not one of the choices.", next)))
				f.mu.Unlock()
				return false, nil
			}
			f.goTo(it, next)
			f.saveItem(it) // the move's reason is the card's answer (sentback.go)
			f.mu.Unlock()
			return true, nil
		}
		if len(edges) == 1 && edges[0].When == "" {
			f.goTo(it, edges[0].Stage)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		if next, said := f.verdictRoute(it, from, edges); next != "" {
			// Nothing to choose: the Reviewer's verdict names the one way.
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("Routed to %s: the Reviewer's verdict is %s.", next, said), At: now()})
			f.goTo(it, next)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		if !f.leadLike() {
			f.raise(it, routeCard(from, edges, "This team has no Lead to choose."))
			f.mu.Unlock()
			return false, nil
		}
		prompt := f.routePrompt(it, from, edges)
		gen := it.Gen
		if from != "start" {
			it.Summary = f.named("The Lead is choosing what comes after ") + from + "."
			f.saveItem(it)
		}
		f.mu.Unlock()
		f.changed()
		next, err := f.askLeadRoute(it.ID, prompt, edges, f.routeImages(r, from))
		f.mu.Lock()
		defer f.mu.Unlock()
		if stoppedByHand(it) || f.moved(it, gen, "Lead answer (route)") {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if next == "" {
			f.raise(it, routeCard(from, edges, f.named("The Lead did not name a next stage.")))
			return false, nil
		}
		if next != "end" && f.stageOf(next) == nil {
			return true, nil // it left the team during the Lead's turn: ask again
		}
		text := fmt.Sprintf("%s chose: next is %s.", f.named("The Lead"), next)
		if from == "start" && next != "end" {
			text = fmt.Sprintf("Started %s. %s chose to begin with %s (%s).%s", it.ID, f.named("The Lead"), next, f.memberName(f.stageOf(next).Worker), branchLine(it, f))
		}
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
		f.goTo(it, next)
		f.saveItem(it)
		return true, nil

	case "report":
		if f.goalOf(it) != nil {
			// No piece has a report: the owner said No at its run limit.
			f.park(it, LaneStopped, "")
			it.Summary = "Stopped before it was finished. Press Continue to go on."
			f.saveItem(it)
			f.mu.Unlock()
			return false, nil
		}
		if f.onGoalRoad(it) {
			return f.goalReport(it)
		}
		if f.def.Report {
			f.writeResult(it)
			f.advance(it, "merge", r.Stage)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		judge := f.judged(it)
		if judge && f.git {
			// The criteria are judged with rig-roll's check and the diff; a
			// check of the same commit is not run again.
			// Unless the check waits for the merge (T-376).
			g, later := it.Gen, r.Unchecked
			if !later {
				f.checkWords(it, "report")
			}
			f.mu.Unlock()
			var err error
			if later {
				_, _, _, err = f.readyBranch(id)
			} else {
				_, err = f.checkBranch(id, false)
			}
			f.mu.Lock()
			if stoppedByHand(it) || f.isClosed() || f.moved(it, g, "check before the report") {
				f.mu.Unlock()
				return false, nil
			}
			if err != nil {
				f.mu.Unlock()
				return false, err
			}
		}
		text, sum := f.ownReport(it)
		if judge && text != "" {
			if marks, all := f.reviewMet(it); all {
				r.Criteria, r.Judged = marks, len(r.Changes)
				text += fmt.Sprintf("\n\nCriteria met, by the Reviewer's judgement: %d of %d.", len(marks), len(marks))
			} else {
				text = "" // the Lead judges
			}
		}
		if text != "" {
			// Nothing to judge: rig-roll writes the report itself.
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: text, At: now()})
			it.Report, _, _ = strings.Cut(text, "\n\n") // the rest points to the page
			it.Summary = sum
			f.advance(it, "merge", r.Stage)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		prompt := f.reportPrompt(it)
		gen, changes := it.Gen, len(r.Changes)
		if judge {
			it.Summary = f.named("The Lead is checking the criteria.")
			f.saveItem(it)
		}
		f.mu.Unlock()
		reply, aborted, err := f.leadTurn(id, "report", prompt, nil, false)
		f.mu.Lock()
		defer f.mu.Unlock()
		if stoppedByHand(it) || f.moved(it, gen, "Lead answer (report)") {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if aborted {
			f.park(it, LaneStopped, "")
			it.Summary = f.named("Stopped while the Lead wrote the report. Press Continue to go on.")
			f.saveItem(it)
			return false, nil
		}
		if len(r.Changes) != changes {
			// It judged criteria that no longer count: the step runs again.
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: f.named("What counts as done changed while the Lead judged, so it judges again."), At: now()})
			f.saveItem(it)
			return true, nil
		}
		it.Blocks = append(it.Blocks, Block{Who: lead, To: "you", Text: reply, At: now()})
		it.Report, it.Summary = reply, firstLine(reply)
		if !judge || !f.accept(it, reply) {
			f.advance(it, "merge", r.Stage)
		}
		f.saveItem(it)
		return true, nil

	case "merge":
		if !f.git {
			f.finish(it, it.Ended)
			f.saveItem(it)
			f.mu.Unlock()
			return false, nil
		}
		if handedIn(it) {
			defer f.mu.Unlock()
			return false, f.endHanded(it)
		}
		if g := f.goalOf(it); g != nil {
			return f.mergePiece(it, g)
		}
		if f.judgeAgain(it) {
			f.advance(it, "report", r.Stage)
			f.saveItem(it)
			f.mu.Unlock()
			return true, nil
		}
		if r.MergeFrom == "" {
			r.MergeFrom = now()
		}
		// One merge at a time: a task that finished second waits for the
		// first one's card to be answered and its merge to end.
		if ahead := f.mergeAhead(it); ahead != "" {
			f.holdBack(it)
			it.Summary = f.mergeWaitWords(it, ahead)
			f.saveItem(it)
			f.mu.Unlock()
			return false, nil
		}
		if d := lastKind(it, "merge"); d != nil && d.Answer != "" && !d.Used {
			if f.mergeHeld(it, d) {
				f.mu.Unlock()
				return false, nil
			}
			d.Used = true
			switch d.Answer {
			case "yes":
				if why := f.sharedGone(it); why != "" {
					// The Yes was for a check that no longer holds: a new
					// card with this task's own check (together.go).
					it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: why, At: now()})
					f.goSolo(it)
					f.saveItem(it)
					f.mu.Unlock()
					return true, nil
				}
				if it.Goal != nil && !f.freshBase(it, d) {
					f.saveItem(it)
					f.mu.Unlock()
					return it.Run.Step == "goalsync", nil
				}
				f.setMerging(it, true) // no move while the merge runs (rule e)
				f.tellItem(it)
				f.mu.Unlock()
				into, err := f.mergeTask(it.ID, it.Branch)
				f.mu.Lock()
				f.setMerging(it, false)
				var ce *worktree.ConflictError
				if errors.As(err, &ce) && it.Goal != nil {
					f.advance(it, "goalsync", "") // their branch moved just now
					f.saveItem(it)
					f.mu.Unlock()
					return true, nil
				}
				if errors.As(err, &ce) && f.sendBack(it, ce) {
					f.saveItem(it)
					f.mu.Unlock()
					return true, nil
				}
				if err != nil {
					// Not a No and not a clash fixed by the team: the task
					// stays in Merging with a card (mergefail.go).
					f.mergeFailed(it, err)
					f.mu.Unlock()
					return false, nil
				}
				it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("Merged %s into %s in your checkout. %s", it.Branch, r.Base, f.sentWords(into)), At: now()})
				it.Summary = "Merged into " + r.Base + "."
				r.Skipped = nil
				it.MergeCommit, _ = worktree.Head(f.Project, r.Base)
				f.finish(it, EndMerged)
				f.dropWork(it)
				f.saveItem(it)
				f.kickSend()
				f.mu.Unlock()
				return false, nil
			case "no":
				it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "Not merged. The branch " + it.Branch + " is kept.", At: now()})
				it.Summary = notMerged
				f.finish(it, EndNotMerged)
				f.dropWork(it)
				f.saveItem(it)
				f.mu.Unlock()
				return false, nil
			default:
				who := "The owner"
				if d.By == "lead" {
					who = f.named("The Lead")
				}
				if it.Goal != nil {
					// One more piece, then the goal ends again (goalend.go).
					f.addFix(it, who+" did not merge and said instead:\n"+d.Text, nil, true)
					f.saveItem(it)
					f.mu.Unlock()
					return false, nil
				}
				if d.Failed && f.failedOther(it, d) {
					f.saveItem(it)
					f.mu.Unlock()
					return true, nil
				}
				r.Notes = append(r.Notes, who+" did not merge and said instead:\n"+d.Text)
				f.advance(it, "restart", "")
				f.saveItem(it)
				f.mu.Unlock()
				return true, nil
			}
		}
		// A task of a shared check that passed has its result already: its
		// branch was merged with the base in the candidate (together.go).
		shared := f.sharedResult(it)
		if shared == nil {
			if len(r.Together) > 0 {
				r.Together = nil
				if it.Check != nil && len(it.Check.Together) > 0 {
					it.Check = nil
				}
			}
			if f.syncBase(it, "card") {
				// Work merged meanwhile clashes with this task's: back to the
				// Builder before the owner sees a merge card (clash.go).
				f.saveItem(it)
				f.mu.Unlock()
				return true, nil
			}
			// Tasks waiting behind this one share one check (together.go).
			if ran, goOn := f.checkTogether(it); ran {
				if goOn {
					f.saveItem(it)
				}
				f.mu.Unlock()
				f.changed()
				return goOn, nil
			}
			// The check before the card runs on the newest base, whichever
			// files it changed (merged.go).
			if f.st.Config.Check != "" && f.syncBase(it, "merge") {
				f.saveItem(it)
				f.mu.Unlock()
				return true, nil
			}
		}
		branch, base, conv, baseCommit := it.Branch, r.Base, it.ID, r.BaseCommit
		var newest string // the base's commit the check is to hold
		var lacked *Lacked
		if shared == nil {
			if f.st.Config.Check != "" && !f.onGoalRoad(it) {
				newest, _ = worktree.Head(f.Project, base)
				if !r.Unchecked { // it goes back either way
					lacked = r.Lacked
				}
			}
			f.checkWords(it, "merge card")
		}
		gen := it.Gen
		f.mu.Unlock()
		rewritten := baseCommit != "" && !worktree.Contains(f.Project, branch, baseCommit)
		check := shared
		var lost error
		if check == nil {
			check, lost = f.checkBranch(conv, true)
		}
		withBaseOnly := f.failsWithBaseOnly(conv, lacked, check)
		n, files, err := worktree.Ahead(f.Project, branch, base)
		changes, _ := worktree.Numstat(f.Project, base, branch)
		f.mu.Lock()
		defer f.mu.Unlock()
		if stoppedByHand(it) || f.isClosed() || f.moved(it, gen, "check before the merge card") {
			// Closed meanwhile (a restart): no card without its check;
			// this step runs again after the restart.
			return false, nil
		}
		if lost != nil {
			return false, lost
		}
		if err != nil {
			return false, err
		}
		if f.judgeAgain(it) {
			return true, nil // changed during the check: no card on old marks
		}
		if n == 0 {
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: noCommits, At: now()})
			f.finish(it, EndNothingBuilt)
			f.dropWork(it)
			f.saveItem(it)
			return false, nil
		}
		if impl := f.implementStage(); withBaseOnly && impl != nil {
			f.backWithMerged(it, impl, check)
			f.saveItem(it)
			return true, nil
		}
		if impl := f.implementStage(); r.Unchecked && impl != nil && check != nil && !check.OK && checkRan(check) {
			f.backUnchecked(it, impl, check)
			f.saveItem(it)
			return true, nil
		}
		if check != nil {
			r.Unchecked = false
		}
		ev := []string{fmt.Sprintf("%d commit%s on %s", n, plural(n), branch)}
		shown := files
		if len(shown) > 8 {
			shown = shown[:8]
		}
		for _, file := range shown {
			ev = append(ev, "Changes "+file)
		}
		if len(files) > len(shown) {
			ev = append(ev, fmt.Sprintf("and %d more files", len(files)-len(shown)))
		}
		if rewritten {
			ev = append(ev, fmt.Sprintf("Warning: the branch no longer contains %s as it was when %s started (%s). %s the branch's history; read the diff before you merge.", base, conv, baseCommit[:min(10, len(baseCommit))], f.named("A member rewrote")))
		}
		ev = append(ev, checkoutEvidence(r)...)
		if newest != "" && !worktree.Contains(f.Project, branch, newest) {
			// Auto mode leaves a card with a warning to the owner.
			ev = append(ev, fmt.Sprintf("Warning: the check did not run with the newest %s in: rig-roll could not merge it into the task's branch. A Yes merges what was not checked.", base))
		}
		// The check's result is on the card itself (Decision.Check), where
		// "Run the check again" keeps it current.
		if check == nil && f.st.Config.Check == "" {
			ev = append(ev, "No check command is set for this factory, so nothing was run.")
		}
		if check != nil && len(check.Together) > 1 {
			ev = append(ev, fmt.Sprintf("%s rig-roll's check ran once on %s with %s merged in, in that order.", togetherWords(it), base, strings.Join(check.Together, ", ")))
		}
		if r.ShotMissing {
			ev = append(ev, shotMissing+" The Builder handed over a page change twice without one.")
		}
		ev = conflictEvidence(r.Conflict, ev)
		ev = append(f.skippedEvidence(it), ev...)
		ev = append(f.goalEvidence(it), ev...)
		ev = append(criteriaEvidence(r), ev...)
		r.Conflict, r.Lacked = nil, nil
		if r.MergeFrom != "" {
			r.MergeWaited += since(r.MergeFrom)
			r.MergeFrom = ""
		}
		f.raise(it, &Decision{Kind: "merge", Question: fmt.Sprintf("Merge %s into %s?", branch, base), Evidence: ev, Check: check, Files: changes, Criteria: r.Criteria})
		return false, nil
	}
	f.mu.Unlock()
	return false, nil
}

// notMerged is the summary of a task whose merge the owner said No to.
const notMerged = "Not merged; branch kept."

// noCommits is rig-roll's line on a task whose run made no commits.
const noCommits = "The run made no commits, so there is nothing to merge."

// How a task ended, in Item.Ended. A task that ends without git, where
// there is nothing to merge, has none.
const (
	EndMerged       = "merged"        // merged into the owner's checkout
	EndRefused      = "refused"       // older tasks only: a merge git refused now stays in Merging with a card (mergefail.go)
	EndNotMerged    = "not-merged"    // the owner said No to the merge
	EndNothingBuilt = "nothing-built" // the run made no commits
	EndStopped      = "stopped"       // stopped by the owner or the Lead
	EndClosed       = "closed"        // closed by the owner or the Lead
	EndHandedBack   = "handed-back"   // handed to this team: its branch went back (away.go)
)

// endedOf works out how an older task, saved before Item.Ended, ended. It
// is empty for a task that is not done.
func endedOf(it *Item) string {
	if it.Kind != "conversation" || it.State != "done" {
		return ""
	}
	switch {
	case strings.HasPrefix(it.Summary, "Merged into"):
		return EndMerged
	case strings.HasPrefix(it.Summary, "Merge refused"):
		return EndRefused
	case it.Summary == notMerged:
		return EndNotMerged
	case strings.HasPrefix(it.Summary, "Stopped"):
		return EndStopped
	case strings.HasPrefix(it.Summary, "Closed"):
		return EndClosed
	}
	if it.Run != nil {
		switch it.Run.Paused {
		case "stopped":
			return EndStopped
		case "closed":
			return EndClosed
		}
	}
	for i := len(it.Blocks) - 1; i >= 0; i-- {
		if b := it.Blocks[i]; b.Who == "rig-roll" {
			if b.Text == noCommits {
				return EndNothingBuilt
			}
			break
		}
	}
	return ""
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func branchLine(it *Item, f *Factory) string {
	if f.def.Report {
		return reportStarted
	}
	if !f.git {
		return " The team works in the project folder itself: it is not a git repository."
	}
	return " The work goes on the branch " + it.Branch + " in " + f.workOf(it) + "."
}

func stageTitle(s *ofs.Stage, it *Item) string {
	return fmt.Sprintf("%s for %s", Title(s.Name), it.Title)
}

func conditional(edges []ofs.Edge) bool {
	for _, e := range edges {
		if e.When != "" {
			return true
		}
	}
	return len(edges) > 1
}

func validNext(edges []ofs.Edge, next string) bool {
	for _, e := range edges {
		if e.Stage == next {
			return true
		}
	}
	return false
}

func routeCard(from string, edges []ofs.Edge, why string) *Decision {
	var choices, ev []string
	for _, e := range edges {
		choices = append(choices, e.Stage)
		line := e.Stage
		if e.When != "" {
			line += " when " + e.When
		}
		ev = append(ev, line)
	}
	ev = append(ev, why, "Yes takes "+choices[0]+"; No ends the run; Other names the stage.")
	return &Decision{Kind: "route", Question: fmt.Sprintf("Where should the run go after %s?", from), Evidence: ev, Choices: choices}
}

func (f *Factory) goTo(it *Item, next string) {
	if next == "end" {
		f.advance(it, "report", it.Run.Stage)
		return
	}
	f.advance(it, "work", next)
}

// raise puts a card in front of the owner and pauses the run. Call with f.mu held.
func (f *Factory) raise(it *Item, d *Decision) {
	d.ID = f.nextID("D")
	if d.Asked == "" {
		d.Asked = now()
	}
	it.Decisions = append(it.Decisions, d)
	if f.autoAnswer(it, d) {
		// The run is not paused; the engine goes on with it.
		f.seatCard(it)
		f.saveItem(it)
		f.saveState()
		return
	}
	it.Summary = d.Question
	f.holdForLead(it, d) // auto mode: the Lead settles it if it may
	f.routeUp(it, d)     // else the team that gave the work, if one did
	f.seatCard(it)
	f.saveItem(it)
	f.saveState()
}

// AutoLimit is how many "run again" or "keep talking" cards auto mode answers
// in one conversation before the owner is asked.
const AutoLimit = 2

// autoAnswers counts the cards of a kind that auto mode answered.
func autoAnswers(it *Item, kind string) int {
	n := 0
	for _, d := range it.Decisions {
		if d.Kind == kind && d.Auto {
			n++
		}
	}
	return n
}

// autoAnswer answers a card in place when auto mode is on and the card is
// one it may answer. Call with f.mu held, after d is on the item.
func (f *Factory) autoAnswer(it *Item, d *Decision) bool {
	if !f.st.Config.Auto {
		return false
	}
	switch d.Kind {
	case "limit", "talk":
		if autoAnswers(it, d.Kind) >= AutoLimit {
			return false
		}
	case "route":
	case "plan": // one another team gave is that team's to answer
		if handedIn(it) {
			return false
		}
	case "merge":
		if d.Failed || d.Check == nil || !d.Check.OK {
			return false // a merge git refused waits on the Lead or the owner
		}
		// Never merge into main without the owner, and never into a
		// branch the task did not start from: the merge goes into whatever
		// the owner's checkout is on now.
		cur, err := worktree.Current(f.Project)
		if err != nil || cur == "main" || cur == "master" || it.Run == nil || cur != it.Run.Base {
			return false
		}
		for _, e := range d.Evidence {
			if strings.HasPrefix(e, "Warning:") {
				return false
			}
		}
	default:
		return false // gate is skipped before it is asked; spend and ask are the owner's
	}
	d.Answer, d.AnsweredAt, d.Auto, d.By = "yes", now(), true, "auto"
	if d.Kind == "talk" {
		it.Talk = 0
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "Auto mode answered for you: " + d.Question + " → Yes", At: now()})
	f.derive(it)
	it.Summary = "Auto mode answered: " + d.Question
	return true
}

func lastGate(it *Item, gate string) *Decision {
	for i := len(it.Decisions) - 1; i >= 0; i-- {
		if d := it.Decisions[i]; d.Kind == "gate" && d.Gate == gate {
			return d
		}
	}
	return nil
}

func lastKind(it *Item, kind string) *Decision {
	for i := len(it.Decisions) - 1; i >= 0; i-- {
		if d := it.Decisions[i]; d.Kind == kind {
			return d
		}
	}
	return nil
}

var (
	nextRE = regexp.MustCompile(`(?im)^\W*NEXT:\s*([A-Za-z0-9_.-]+)`)
	askRE  = regexp.MustCompile(`(?im)^\W*ASK:\s*(yes|no)\b`)
	qRE    = regexp.MustCompile(`(?im)^\W*QUESTION:\s*(.+)$`)
)

func (f *Factory) askLeadGate(task, prompt string, g ofs.Gate) (string, []string, bool, error) {
	var reply string
	for try := 0; try < 2; try++ {
		text, _, err := f.leadTurn(task, "gate", prompt, nil, try > 0)
		if err != nil {
			return "", nil, false, err
		}
		reply = text
		if askRE.MatchString(text) {
			break
		}
		prompt = "Your reply did not end with the line ASK: yes or ASK: no. Write it again in exactly the form asked."
	}
	return parseGate(reply, g)
}

func parseGate(reply string, g ofs.Gate) (string, []string, bool, error) {
	ask := true
	if mm := askRE.FindAllStringSubmatch(reply, -1); len(mm) > 0 {
		ask = strings.EqualFold(mm[len(mm)-1][1], "yes")
	}
	q := strings.TrimSpace(g.Prompt)
	if mm := qRE.FindStringSubmatch(reply); mm != nil {
		q = strings.TrimSpace(mm[1])
	}
	var ev []string
	for _, line := range strings.Split(reply, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") {
			ev = append(ev, strings.TrimSpace(t[2:]))
		}
	}
	if len(ev) > 6 {
		ev = ev[:6]
	}
	if v := strings.TrimSpace(g.Outputs); v != "" {
		ev = append(ev, "The answer should be: "+v)
	}
	return q, ev, ask, nil
}

// routeImages are the owner's pictures for the Lead's first route ask only.
func (f *Factory) routeImages(r *Run, from string) []Image {
	if from != "start" {
		return nil
	}
	return f.leadImages(r.Images)
}

// leadImages reads the saved pictures for the Lead, when its model takes
// images. Pictures that cannot be read are left out: the Lead still has
// their paths in the request text.
func (f *Factory) leadImages(paths []string) []Image {
	if len(paths) == 0 {
		return nil
	}
	m := f.Member(f.Lead())
	if m == nil || m.ensure() != nil {
		return nil
	}
	m.mu.Lock()
	ok := m.images
	m.mu.Unlock()
	if !ok {
		return nil
	}
	var out []Image
	for _, p := range paths {
		abs, err := f.Inside(p)
		if err != nil {
			continue
		}
		mime := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}[strings.ToLower(filepath.Ext(abs))]
		if mime == "" {
			continue
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			continue
		}
		out = append(out, Image{Type: "image", Data: base64.StdEncoding.EncodeToString(data), MimeType: mime})
	}
	return out
}

func (f *Factory) askLeadRoute(task, prompt string, edges []ofs.Edge, images []Image) (string, error) {
	for try := 0; try < 2; try++ {
		text, _, err := f.leadTurn(task, "route", prompt, images, try > 0)
		images = nil
		if err != nil {
			return "", err
		}
		if next := parseNext(text); validNext(edges, next) {
			return next, nil
		}
		prompt = "That reply did not end with a usable line NEXT: <stage>. The choices are: " + choiceList(edges) + ". Answer again, ending with NEXT: and one of them."
	}
	return "", nil
}

func parseNext(text string) string {
	mm := nextRE.FindAllStringSubmatch(text, -1)
	if len(mm) == 0 {
		return ""
	}
	return strings.TrimRight(mm[len(mm)-1][1], ".")
}

func choiceList(edges []ofs.Edge) string {
	var c []string
	for _, e := range edges {
		c = append(c, e.Stage)
	}
	return strings.Join(c, ", ")
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(strings.TrimLeft(line, "#*- "))
		if t != "" {
			return ClipRunes(t, 140)
		}
	}
	return ""
}
