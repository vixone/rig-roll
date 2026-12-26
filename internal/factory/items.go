package factory

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"rigroll/internal/store"
	"rigroll/internal/worktree"
)

// Item is one conversation (on the Lead's list) or one piece of work (on
// another member's list).
type Item struct {
	// Away says the task is handed to a linked team (away.go).
	Away *Away `json:"away,omitempty"`
	// Format is the number of the saved files' format (format.go).
	Format  int    `json:"format,omitempty"`
	ID      string `json:"id"`
	Kind    string `json:"kind"` // conversation | work
	Member  string `json:"member"`
	Title   string `json:"title"`
	State   string `json:"state"` // open | waiting | done
	Summary string `json:"summary"`
	Parent  string `json:"parent"`
	Branch  string `json:"branch,omitempty"`
	// Work is the task's own worktree, relative to .rig-roll (tasks/<id>).
	// Tasks from before it have none and use the shared worktree.
	Work      string      `json:"work,omitempty"`
	Created   string      `json:"created"`
	Updated   string      `json:"updated"`
	Blocks    []Block     `json:"blocks"`
	Decisions []*Decision `json:"decisions,omitempty"`
	Run       *Run        `json:"run,omitempty"`
	Talk      int         `json:"talk,omitempty"` // member messages since the owner last wrote here
	// Check is the last run of the factory's check on this branch;
	// Checking is set while one runs.
	Check    *CheckResult `json:"check,omitempty"`
	Checking bool         `json:"checking,omitempty"`
	// CheckStopped is set when a restart cut the last recheck short: the
	// merge card has no result until the owner runs the check again.
	CheckStopped bool `json:"checkStopped,omitempty"`
	// Cost is the spend reported while this was the running conversation;
	// Result is its record once it ended.
	Cost   float64 `json:"cost,omitempty"`
	Result *Result `json:"result,omitempty"`
	// Active is set only on the copy Item returns: "running" or "queued".
	Active string `json:"active,omitempty"`
	// Origin is set on a task that came in from another factory's link.
	Origin *Origin `json:"origin,omitempty"`
	// Schedule is the schedule that opened the task, Due the clock's time
	// it was opened for (schedules.go). Failed says its run stopped on an
	// error, until it goes on.
	Schedule string `json:"schedule,omitempty"`
	Due      string `json:"due,omitempty"`
	Failed   bool   `json:"failed,omitempty"`
	// The phone (phonetasks.go): PhoneRef names the message that made the
	// task, News says its end has not been told, NewsCard is the card it was
	// last told to wait on. Report is the short report of its end.
	PhoneRef string `json:"phoneRef,omitempty"`
	News     bool   `json:"news,omitempty"`
	NewsCard string `json:"newsCard,omitempty"`
	Report   string `json:"report,omitempty"`
	// MergeCommit is the owner's branch head right after rig-roll merged.
	MergeCommit string `json:"mergeCommit,omitempty"`
	// Ended is how a finished task ended (EndMerged, EndRefused, ...), so
	// the page tells a merged task from one that ended with nothing merged.
	Ended string `json:"ended,omitempty"`
	// Stuck is set only on the copy Item returns: the task is open, yet
	// neither running, in line, stopped nor waiting on a card (stuck.go).
	Stuck bool `json:"stuck,omitempty"`
	// Edits are the earlier titles and requests of a task edited before
	// it started, oldest first.
	Edits []Edit `json:"edits,omitempty"`
	// Lane is where the task sits on the board, one lane at a time; only
	// lanes.go sets it.
	// LaneWhy says why in plain words, LaneOwner who acts next (a copy, a
	// role, the Lead, you or rig-roll), LaneAt since when. LanePrev is the
	// lane it was stopped in, for Continue. Gen counts the moves: an answer
	// from before the last move is dropped. Repairs counts the watchdog's
	// repairs since the last move. Needs are the tasks it waits for.
	Lane      string `json:"lane,omitempty"`
	LaneWhy   string `json:"laneWhy,omitempty"`
	LaneOwner string `json:"laneOwner,omitempty"`
	LaneAt    string `json:"laneAt,omitempty"`
	LanePrev  string `json:"lanePrev,omitempty"`
	// Rank is the task's place in line, the lowest first; 0 is none
	// (line.go).
	Rank    float64  `json:"rank,omitempty"`
	Gen     int      `json:"gen,omitempty"`
	Repairs int      `json:"repairs,omitempty"`
	Needs   []string `json:"needs,omitempty"`
	// Goal is what a goal carries, and PartOf the goal a piece belongs to
	// (goal.go).
	Goal   *Goal  `json:"goal,omitempty"`
	PartOf string `json:"partOf,omitempty"`
	// Split is what a task keeps of the split of its plan, SplitFrom what
	// the task of another part was filed with (parts.go).
	Split     *Split     `json:"split,omitempty"`
	SplitFrom *SplitFrom `json:"splitFrom,omitempty"`
	// Of a piece: all that was spent on it, over every try. View is a goal
	// view on a copy of an archived goal, never saved (goalview.go).
	PieceSpent float64   `json:"pieceSpent,omitempty"`
	View       *GoalView `json:"view,omitempty"`
	// Of a goal: all that was spent on it, and until when it rests at the
	// account's limit (goallimits.go).
	GoalSpent float64 `json:"goalSpent,omitempty"`
	RestUntil string  `json:"restUntil,omitempty"`
	LimitSaid bool    `json:"limitSaid,omitempty"` // its line says a limit
	// NeedTold are the needs that were lost and the Lead was told of
	// (needs.go), so it hears of each once.
	NeedTold []string `json:"needTold,omitempty"`
	// Parked is how many seconds it was in the Backlog, over its past stays.
	Parked float64 `json:"parked,omitempty"`
	// Filed is who put it in the Backlog, "owner" or "lead"; Kept is set
	// while the Lead has said that it stays there (backlogturn.go).
	Filed string `json:"filed,omitempty"`
	Kept  *Kept  `json:"kept,omitempty"`
	// The Merging lane's watchdog (mergewatch.go), all cleared on every
	// move: AgeTold is the LaneAt the Lead was told for (once per stay, in any
	// lane: stale.go), MergeIdle when the task was first seen not moving, MergeRepaired when
	// rig-roll ran its check again, MergeTried what came of that.
	AgeTold       string `json:"ageTold,omitempty"`
	MergeIdle     string `json:"mergeIdle,omitempty"`
	MergeRepaired string `json:"mergeRepaired,omitempty"`
	MergeTried    string `json:"mergeTried,omitempty"`
	// Merging is set, never saved, while rig-roll merges the branch into
	// the owner's checkout: no move is made meanwhile.
	Merging      bool   `json:"-"`
	MergingSince string `json:"-"`
	// Archived is set, never saved, on an item read from items/archive/:
	// it is done for good and its file is not written again (archive.go).
	Archived bool `json:"archived,omitempty"`
	// missed is on how many watchdog passes in a row a driven task had no
	// proof (watch.go).
	missed int
	// moves are the lines of the moves log since the task was last saved.
	moves []MoveLine
}

// Block is one message in an item's read view.
type Block struct {
	Who   string   `json:"who"` // "you", "rig-roll" or a member name
	To    string   `json:"to"`  // "you", a member name, or ""
	Text  string   `json:"text"`
	Files []string `json:"files,omitempty"` // files shown with the block
	At    string   `json:"at"`
	// Result marks a research team's result (report.go): the page shows it
	// as text of its own, not as a note of rig-roll's.
	Result bool `json:"result,omitempty"`
}

// Decision is a card waiting for the owner's Yes, No or Other.
type Decision struct {
	ID     string   `json:"id"`
	Kind   string   `json:"kind"`             // gate | merge | limit | route | ask | talk | spend | link | fold | approve | damaged | retro | branches | look | schedule | crew
	From   string   `json:"from,omitempty"`   // ask: the role whose copy asked; fold: the near-copy
	Into   string   `json:"into,omitempty"`   // fold: the role it would become a copy of
	Listed []string `json:"listed,omitempty"` // damaged: the files in items/damaged/ it is about; look: the Backlog's tasks
	// Branches are the branches a card of kind branches asks about (branches.go).
	Branches   []CardBranch `json:"branches,omitempty"`
	Gate       string       `json:"gate,omitempty"`
	Question   string       `json:"question"`
	Evidence   []string     `json:"evidence"`
	Choices    []string     `json:"choices,omitempty"`
	Answer     string       `json:"answer"` // yes | no | other
	Text       string       `json:"text,omitempty"`
	AnsweredAt string       `json:"answeredAt"`
	Used       bool         `json:"used,omitempty"` // the run has acted on the answer
	// Stage is the stage a member asked a question in; that stage waits
	// for the answer (asking.go). Empty for a question outside a stage.
	Stage string `json:"stage,omitempty"`
	Auto  bool   `json:"auto,omitempty"` // auto mode answered it
	// Withdrawn: the task was stopped and the card closed, not answered.
	Withdrawn bool `json:"withdrawn,omitempty"`
	// Failed marks a merge card opened because git refused the merge
	// (mergefail.go): Yes tries again, Other sends it back to the Builder.
	Failed bool `json:"failed,omitempty"`
	// To is "parent" while the Lead of the team that gave the work has it,
	// and "lead" while the Lead holds a card in auto mode: a member's
	// question, or a card rig-roll could not answer by itself that the Lead
	// may (cardturn.go); empty when the card waits on the owner.
	To string `json:"to,omitempty"`
	// Passed: the Lead handed the card on to the owner, with Reason. It is
	// never held for the Lead again.
	Passed bool   `json:"passed,omitempty"`
	Reason string `json:"reason,omitempty"`
	// By is who answered: "you" (the owner), "lead" or "auto".
	By string `json:"by,omitempty"`
	// Check is rig-roll's own check of the branch, on a merge card.
	Check *CheckResult `json:"check,omitempty"`
	// Criteria are the task's criteria with their marks, as they stood when
	// the merge card was raised.
	Criteria []Criterion `json:"criteria,omitempty"`
	// Files are the files the branch changed, on a merge card.
	Files []worktree.FileChange `json:"files,omitempty"`
	// Handover is what a link card sends on Yes.
	Handover *Handover `json:"handover,omitempty"`
	// Action and Args are what an approve card runs on the owner's Yes:
	// an action the Lead asked for that needs the owner's approval
	// (leadacts.go). Args is the Lead's call as JSON.
	Action string `json:"action,omitempty"`
	Args   string `json:"args,omitempty"`
	// Result is what came of an approve card's Yes.
	Result string `json:"result,omitempty"`
	// doing is set while the owner's answer to a retro proposal is being
	// carried out, so a second answer does not do it twice.
	doing bool
	// Gen is the task's move count the card was raised at (lanes.go): an
	// answer after a later move is dropped. Resume "start" makes Yes on a
	// card of kind lane start the task again on a new branch.
	Gen    int    `json:"gen,omitempty"`
	Resume string `json:"resume,omitempty"`
	// Asked is when the card was raised (RFC 3339); older cards have none.
	Asked string `json:"asked,omitempty"`
	// Plan are the numbers a plan card shows (goal.go).
	Plan *PlanNumbers `json:"plan,omitempty"`
	// Routed: the card went to a parent once; Up names that team while To
	// is "parent"; ByName is another team's Lead that answered; Crew the
	// card a card of kind crew stands for (parentcards.go).
	Routed bool   `json:"routed,omitempty"`
	Up     string `json:"up,omitempty"`
	ByName string `json:"byName,omitempty"`
	// Relayed: that Lead passed the card on, so the owner answers its copy.
	Relayed bool      `json:"relayed,omitempty"`
	Crew    *CrewCard `json:"crew,omitempty"`
}

// ItemSummary is an item as its list shows it.
type ItemSummary struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Member  string `json:"member"`
	Title   string `json:"title"`
	State   string `json:"state"`
	Summary string `json:"summary"`
	Parent  string `json:"parent"`
	Updated string `json:"updated"`
	// Wait is "lead" when the item's open card waits on the Lead, "parent"
	// when on another team's.
	Wait string `json:"wait,omitempty"`
	Up   string `json:"up,omitempty"` // that team's name
	// Queue is the task's place in line, from 1; 0 when it is not waiting.
	Queue int `json:"queue,omitempty"`
	// Phase, Place and PlaceText say where an open task stands, in the
	// same words as task_list and Scaling: Phase is one of the Phase*
	// names, Place a few words for a tag, PlaceText the full line.
	Phase     string `json:"phase,omitempty"`
	Place     string `json:"place,omitempty"`
	PlaceText string `json:"placeText,omitempty"`
	// LeadWait says the task waits for a turn of the Lead, in plain words:
	// "Waiting for the Lead: route choice (2 ahead)."
	LeadWait string `json:"leadWait,omitempty"`
	// Limit says why a goal, or a piece of it, waits at a limit
	// (goallimits.go).
	Limit string `json:"limit,omitempty"`
	// Ended is how a finished task ended; Stuck that an open task is not in
	// line and nothing will run it.
	Ended string `json:"ended,omitempty"`
	Stuck bool   `json:"stuck,omitempty"`
	// AtWork is who works on the task now (atwork.go).
	AtWork *AtWork `json:"atWork,omitempty"`
	// Needs are the tasks it needs, each with where it is; Held the task
	// whose merge goes before this one's (needs.go).
	Needs []Need `json:"needs,omitempty"`
	Held  *Held  `json:"held,omitempty"`
	// Archived says it is in items/archive/ and can only be read.
	Archived bool `json:"archived,omitempty"`
	// Schedule is the schedule that opened the task.
	Schedule string `json:"schedule,omitempty"`
	// PartOf is the goal a piece stands inside; Goal what a goal shows of
	// its pieces (goalview.go).
	PartOf string    `json:"partOf,omitempty"`
	Goal   *GoalView `json:"goal,omitempty"`
}

func (it *Item) summary() *ItemSummary {
	s := &ItemSummary{ID: it.ID, Kind: it.Kind, Member: it.Member, Title: it.Title, State: it.State, Summary: it.Summary, Parent: it.Parent, Updated: it.Updated, Ended: it.Ended, Schedule: it.Schedule}
	if d := it.pending(); d != nil && d.To != "" && !d.Relayed && it.ownerPending() == nil {
		// Only when no card waits on the owner: "Waiting on you" wins.
		s.Wait, s.Up = d.To, d.Up
	}
	return s
}

func (it *Item) pending() *Decision {
	for _, d := range it.Decisions {
		if d.Answer == "" && !d.Withdrawn {
			return d
		}
	}
	return nil
}

// ownerPending is the first open card that waits on the owner.
func (it *Item) ownerPending() *Decision {
	for _, d := range it.Decisions {
		if d.Answer == "" && !d.Withdrawn && d.To == "" {
			return d
		}
	}
	return nil
}

func (f *Factory) itemPath(id string) string { return filepath.Join(f.dir, "items", id+".json") }

func (f *Factory) loadItems() error {
	names, err := itemFiles(f.dir)
	if err != nil {
		return err
	}
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(f.dir, "items", name))
		if err != nil {
			return err // it may be whole: the team does not open without it
		}
		it, err := parseItem(b)
		if err != nil {
			if err := f.setDamagedAside(name); err != nil {
				return fmt.Errorf("The damaged file items/%s could not be moved to items/damaged/: %w", name, err)
			}
			continue // the owner gets a card (offerDamaged)
		}
		if it.Ended == "" {
			it.Ended = endedOf(it)
		}
		if it.Checking {
			// Nothing runs while the team opens: the hub stopped before the
			// recheck could clear its flag. Mark the card and save it, so a
			// second restart does not bring the flag back.
			it.Checking, it.CheckStopped = false, true
			it.Format = FileFormat
			if err := store.WriteJSON(filepath.Join(f.dir, "items", name), it); err != nil {
				f.log.add(Event{Kind: "error", Text: "Item " + it.ID + " could not be saved: " + err.Error()})
			}
		}
		f.items[it.ID] = it
	}
	return nil
}

// saveItem writes one item and tells the page. Call with f.mu held.
func (f *Factory) saveItem(it *Item) {
	if it.Archived {
		return // done for good, and its file is in the archive
	}
	it.Updated = now()
	it.Format = FileFormat
	for _, d := range it.Decisions {
		if f.routeUp(it, d) && runKinds[d.Kind] { // parentcards.go
			f.seatCard(it)
		}
	}
	f.refresh(it)
	if f.shut {
		return // closed: the factory's files are no longer written
	}
	if err := store.WriteJSON(f.itemPath(it.ID), it); err != nil {
		f.log.add(Event{Kind: "error", Text: "Item " + it.ID + " could not be saved: " + err.Error()})
	}
	f.writeMoves(it)
	f.log.add(Event{Kind: "item", Item: f.summaryOf(it)})
	f.tellGoal(it)
	f.changed()
}

// Item returns a copy of one item.
func (f *Factory) Item(id string) (*Item, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	if it == nil {
		it = f.readArchived(id)
	}
	if it == nil {
		return nil, false
	}
	c := *it
	c.moves = nil
	c.Active = f.activeOf(it)
	c.Stuck = f.stuckOf(it)
	if it.Archived {
		c.View = f.goalView(it) // it has no line in the list that holds it
	}
	c.Blocks = append([]Block(nil), it.Blocks...)
	c.Edits = append([]Edit(nil), it.Edits...)
	c.Needs = append([]string(nil), it.Needs...)
	if it.Goal != nil {
		g := *it.Goal
		g.Pieces = append([]Piece(nil), g.Pieces...)
		c.Goal = &g
	}
	c.NeedTold = append([]string(nil), it.NeedTold...)
	c.Split = it.Split.clone()
	c.Decisions = nil
	for _, d := range it.Decisions {
		dc := *d
		if d.Handover != nil {
			h := *d.Handover
			h.Chain = append([]string(nil), d.Handover.Chain...)
			dc.Handover = &h
		}
		c.Decisions = append(c.Decisions, &dc)
	}
	if it.Origin != nil {
		o := *it.Origin
		o.Chain = append([]string(nil), it.Origin.Chain...)
		c.Origin = &o
	}
	if it.Away != nil {
		a := *it.Away
		c.Away = &a
	}
	// The engine keeps writing to the run (its visits map above all) while
	// the page turns this copy into JSON, so the copy gets its own.
	if it.Run != nil {
		r := *it.Run
		r.Visits = make(map[string]int, len(it.Run.Visits))
		for k, v := range it.Run.Visits {
			r.Visits[k] = v
		}
		r.Notes = append([]string(nil), it.Run.Notes...)
		r.Answers = append([]string(nil), it.Run.Answers...)
		r.Told = append([]string(nil), it.Run.Told...)
		r.RefusedPages = append([]string(nil), it.Run.RefusedPages...)
		r.Log = append([]StageRun(nil), it.Run.Log...)
		c.Run = &r
	}
	return &c, true
}

// Items lists every item, newest first.
func (f *Factory) Items() []*ItemSummary {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*ItemSummary
	for _, it := range f.items {
		out = append(out, f.summaryOf(it))
	}
	// Newest first: lists are per member, and ids count up within a prefix.
	// The Lead's list holds two prefixes (T-3, and C-3 for a team card), so
	// the same number is settled by the newest Created.
	sort.Slice(out, func(i, j int) bool {
		a, b := f.items[out[i].ID], f.items[out[j].ID]
		if x, y := idNum(a.ID), idNum(b.ID); x != y {
			return x > y
		}
		if a.Created != b.Created {
			return a.Created > b.Created
		}
		return a.ID > b.ID
	})
	return out
}

// changedAfter says whether a comes before b as the task changed last: the
// newest Updated, then newerItem's order.
func changedAfter(a, b *Item) bool {
	if a.Updated != b.Updated {
		return a.Updated > b.Updated
	}
	return newerItem(a, b)
}

// newerItem is the order for two items with the same time: the newest
// Created, then the highest number, then the id. Times are whole seconds,
// so ties are common, and a pick or sort from the items map without this
// order differs from call to call.
func newerItem(a, b *Item) bool {
	if a.Created != b.Created {
		return a.Created > b.Created
	}
	if x, y := idNum(a.ID), idNum(b.ID); x != y {
		return x > y
	}
	return a.ID > b.ID
}

func idNum(id string) int {
	_, n, _ := strings.Cut(id, "-")
	v, _ := strconv.Atoi(n)
	return v
}

func (f *Factory) addBlock(id string, b Block) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if it := f.items[id]; it != nil {
		if b.At == "" {
			b.At = now()
		}
		it.Blocks = append(it.Blocks, b)
		f.saveItem(it)
	}
}

// prefix is the letter of the ids of a worker's items.
func prefix(worker, role string) string {
	switch worker {
	case "analyst", "investigator", "researcher":
		return "F"
	case "builder", "fixer":
		return "S"
	case "reviewer":
		return "R"
	}
	switch role {
	case "spec", "triage":
		return "F"
	case "implement":
		return "S"
	case "review", "verify":
		return "R"
	}
	return "W"
}

// Say handles a message to a member. about names the item it is a reply to.
// With no about, a message to the Lead starts a conversation.
func (f *Factory) Say(member, text, about string) (string, error) {
	return f.SayWith(member, text, about, nil, about == "" && member == f.Lead())
}

// SayWith is Say with files the owner attached (uploads in the factory's
// folder). Each file is named in the message by its path; pictures also go
// to the member as images when its model takes them. With no about, newConv
// asks the Lead to open a new conversation; without it the message goes
// straight to the member and makes no item.
func (f *Factory) SayWith(member, text, about string, files []string, newConv bool) (string, error) {
	return f.SayWithMarks(member, text, about, files, nil, newConv)
}

// SayWithMarks is SayWith with the [image-N] markers of the files: one
// number per file, 0 for a file the text does not mark (see attach).
func (f *Factory) SayWithMarks(member, text, about string, files []string, marks []int, newConv bool) (string, error) {
	return f.sayIn(LaneWaiting, member, text, about, files, marks, newConv)
}

// SayForLater opens a new task in the Backlog from the owner's words, as
// the new-task box does with "Later (Backlog)" ticked. No one gets it yet.
func (f *Factory) SayForLater(text string, files []string, marks []int) (string, error) {
	return f.sayIn(LaneBacklog, f.Lead(), text, "", files, marks, true)
}

// sayIn is SayWithMarks; a new task it opens goes to lane.
func (f *Factory) sayIn(lane, member, text, about string, files []string, marks []int, newConv bool) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" && len(files) == 0 {
		return "", errors.New("There is nothing to send.")
	}
	f.mu.Lock()
	m := f.member(member)
	if m != nil && m.aside {
		m, member = f.member(m.Name), m.Name // the owner writes to the Lead
	}
	var direct *Member // the owner wrote to one copy by its name
	if m != nil && f.role(member) == nil {
		direct = m
	}
	stopped := f.stoppedCopy(member)
	f.mu.Unlock()
	if stopped != nil {
		return "", stopped
	}
	if m == nil {
		return "", fmt.Errorf("This factory has no member called %q.", member)
	}
	member = m.Name
	to := member
	if direct != nil {
		f.mu.Lock()
		to = f.workerLabel(direct) // "You to Builder-2"
		f.mu.Unlock()
	}
	var images []Image
	ownText := text
	if len(files) > 0 {
		var err error
		if text, images, err = f.attach(m, text, files, marks); err != nil {
			return "", err
		}
	}
	lead := f.Lead()
	if about == "" && newConv && member == lead {
		title := ownText
		if title == "" {
			title = "Pictures from you"
		}
		id := f.newConversationIn(lane, text, title, "you", files, nil)
		if lane != LaneBacklog { // the Lead is not told of work kept for later
			f.emit(Event{Kind: "you", Member: member, Text: text, About: id})
		}
		return id, nil
	}
	if about == "" {
		f.emit(Event{Kind: "you", Member: member, Text: text})
		if member == lead {
			// The owner's words wait for the Lead's running turn to end,
			// then go ahead of the tasks' turns.
			f.queueLeadNote("", "owner", text, "", true, images)
			return "", nil
		}
		if direct != nil {
			return "", direct.sayWith(text, "", images)
		}
		// The role's own chat, on a free copy.
		return "", f.ownerDeliver(member, "", text, "", images)
	}
	f.mu.Lock()
	it := f.items[about]
	if it == nil {
		err := f.noItem("item", about)
		f.mu.Unlock()
		return "", err
	}
	title, isConv := it.Title, it.Kind == "conversation"
	replyTo := ""
	if c := f.conversationOf(it.ID); c != nil && c.Talk > 0 {
		c.Talk = 0 // the owner has written in this conversation
		f.saveItem(c)
	}
	if isConv && it.Lane == LaneDone {
		// Done is final: the words would start it again.
		f.mu.Unlock()
		return "", errDone(it.ID)
	}
	if isConv {
		it.Blocks = append(it.Blocks, Block{Who: "you", To: to, Text: text, At: now()})
		replyTo = it.ID
		if r := it.Run; r != nil {
			switch {
			case it.Lane == LaneStopped:
				// It goes on from where it stopped, or was closed.
				if r.Step == "done" {
					f.restartRun(it, "The owner now says:\n"+text)
					it.Summary = "Reopened by you."
					break
				}
				r.Notes = append(r.Notes, "The owner says:\n"+text)
				f.carryOn(it)
			case f.stuckOf(it):
				// Nothing was asked of the owner: the words do for an answer.
				f.reopen(it, "The owner says:\n"+text)
				it.Summary = "Back in the queue."
			}
		}
		f.saveItem(it)
	}
	conv := it.ID
	if it.Parent != "" {
		conv = it.Parent
	}
	convWork := ""
	if c := f.items[conv]; c != nil && f.git {
		convWork = c.Work
	}
	f.mu.Unlock()
	f.wakeEngine()
	f.emit(Event{Kind: "you", Member: member, Text: text, About: about})
	if member == lead {
		f.queueLeadNote(conv, "owner", "["+about+" "+title+"] "+text, replyTo, true, images)
		return "", nil
	}
	msg := "[" + about + " " + title + "] " + text
	if direct != nil {
		if !direct.Busy() {
			// A message about a conversation's work goes to that
			// conversation's session, in that conversation's worktree.
			direct.useSession(f.ConversationSession(member, conv), convWork, fmt.Sprintf("Back in the session for %s.", conv))
		}
		direct.mu.Lock()
		direct.current = conv
		direct.mu.Unlock()
		return "", direct.sayWith(msg, replyTo, images)
	}
	// The task's session of the role, on the copy on it or a free one.
	return "", f.ownerDeliver(member, conv, msg, replyTo, images)
}

// ownerDeliver gives the owner's words to a role, about a task or in its
// own chat. While every copy is busy the words wait for the first free one,
// and the chat says so.
func (f *Factory) ownerDeliver(role, task, text, replyTo string, images []Image) error {
	wait, err := f.deliver(role, task, text, replyTo, images)
	if err != nil || wait == "" {
		return err
	}
	f.mu.Lock()
	line := "Waiting for a free " + f.memberName(role) + "."
	var copies []string
	if r := f.role(role); r != nil {
		line = "Waiting for a free " + f.busyLine(r) + ". Your message goes to the first copy that is free."
		for _, m := range r.copies {
			copies = append(copies, m.Copy)
		}
	}
	f.mu.Unlock()
	// The note names the message (ID) and the copies it can be sent to now
	// (Raw), for the page's "Send to Builder-1 now".
	f.emit(Event{Kind: "note", Member: role, Text: line, ID: wait, Raw: strings.Join(copies, ",")})
	f.changed()
	return nil
}

// carryOn takes a stopped task on, at the step it stopped on. Call with
// f.mu held; the caller saves.
func (f *Factory) carryOn(it *Item) {
	r := it.Run
	switch {
	case !f.resume(it):
		it.Summary = f.blockedText(it)
	case r.Stage != "" && !f.goneStage(it):
		it.Summary = "Continuing at " + r.Stage + "."
	default:
		it.Summary = "Continuing."
	}
}

// Continue is the owner's Continue on a task that stands still: a stopped
// one, whatever stopped it, goes on where it stopped, and a stage that
// failed gets its tries again. On a task that waits on a card of a move it
// answers Yes.
func (f *Factory) Continue(id string) error { return f.ContinueBy("you", id) }

// ContinueBy is Continue by "you" or "lead".
func (f *Factory) ContinueBy(by, id string) error {
	f.mu.Lock()
	it := f.items[id]
	if it == nil {
		err := f.noItem("item", id)
		f.mu.Unlock()
		return err
	}
	if it.Kind == "conversation" && it.Lane == LaneDone {
		f.mu.Unlock()
		return errDone(id)
	}
	if inBacklog(it) {
		f.mu.Unlock()
		return errBacklog(id)
	}
	if f.stuckOf(it) || it.Lane == LaneStopped && it.Run.Step == "done" {
		// Run it, on a task that nothing would run.
		who := "you"
		if by == "lead" {
			who = f.named("the Lead")
		}
		err := f.backInLine(it, "Put back in line by "+who+".")
		f.mu.Unlock()
		if err == nil {
			f.wakeEngine()
			f.changed()
		}
		return err
	}
	if c := runCard(it); it.Lane == LaneOwner && c != nil && (c.Kind == "hand" || c.Kind == "lane") {
		card := c.ID
		f.mu.Unlock()
		return f.answerCard(by, by == "lead", card, "yes", "", false)
	}
	if it.Run == nil || it.Lane != LaneStopped {
		f.mu.Unlock()
		return errNothingToRun(id)
	}
	if it.Ended != "" {
		it.Run.Notes = append(it.Run.Notes, "This task was stopped earlier and has now been continued. Go on from where the work stopped; what was done before is on the branch.")
	}
	f.carryOn(it)
	f.saveItem(it)
	f.saveState()
	f.mu.Unlock()
	f.wakeEngine()
	f.changed()
	return nil
}

func lastFrom(it *Item, who string) string {
	for i := len(it.Blocks) - 1; i >= 0; i-- {
		if it.Blocks[i].Who == who {
			return it.Blocks[i].Text
		}
	}
	return "(none)"
}

func (f *Factory) newConversation(text, titleText, who string, pictures []string) string {
	return f.newConversationFrom(text, titleText, who, pictures, nil)
}

// OpenLinked opens a task for the Lead with work another factory passed on,
// in lane: waiting (or "") or backlog.
func (f *Factory) OpenLinked(text, title string, o Origin, lane string) (string, error) {
	lane, err := newTaskLane(lane)
	if err != nil {
		return "", err
	}
	select {
	case <-f.closed:
		return "", errors.New("the factory is stopping")
	default:
	}
	o.Chain = append([]string(nil), o.Chain...)
	f.keepLinked(o.Project)
	return f.newConversationIn(lane, text, title, "rig-roll", nil, &o), nil
}

// Note adds a line from rig-roll to an item, for the owner.
func (f *Factory) Note(id, text string) {
	f.addBlock(id, Block{Who: "rig-roll", To: "you", Text: text})
}

// RaiseLinkCard asks the owner whether to pass a task's result on. The task
// keeps its state; the card waits even on a task that is done.
func (f *Factory) RaiseLinkCard(id, question string, evidence []string, h Handover) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	if it == nil {
		return "", f.noItem("item", id)
	}
	for _, d := range it.Decisions {
		if d.Handover != nil && (h.Key != "" && d.Handover.Key == h.Key || h.Hand != "" && d.Handover.Hand == h.Hand) {
			return d.ID, nil // passed work is asked about once
		}
	}
	h.Chain = append([]string(nil), h.Chain...)
	d := &Decision{ID: f.nextID("D"), Kind: "link", Question: question, Evidence: evidence, Handover: &h}
	it.Decisions = append(it.Decisions, d)
	f.saveItem(it)
	f.saveState()
	return d.ID, nil
}

func (f *Factory) newConversationFrom(text, titleText, who string, pictures []string, origin *Origin) string {
	return f.newConversationIn(LaneWaiting, text, titleText, who, pictures, origin)
}

// newConversationIn opens a task in line, or in the Backlog, where nothing
// starts it, or in Blocked while a task it needs is not merged. The caller
// has checked the needs.
func (f *Factory) newConversationIn(lane, text, titleText, who string, pictures []string, origin *Origin, needs ...string) string {
	f.mu.Lock()
	id := f.openTask(lane, text, titleText, who, pictures, origin, nil, needs...)
	f.mu.Unlock()
	f.wakeEngine()
	return id
}

// openTask is newConversationIn with f.mu held; mark, if given, sets what
// else the new task carries before it is saved.
func (f *Factory) openTask(lane, text, titleText, who string, pictures []string, origin *Origin, mark func(*Item), needs ...string) string {
	title := titleOf(titleText)
	id := f.nextID("T")
	f.nextIDSaved() // a restart before the next save must not give it out twice
	it := &Item{ID: id, Kind: "conversation", Member: f.def.Foreman, Title: title, Created: now(),
		Blocks: []Block{{Who: who, To: f.def.Foreman, Text: text, At: now()}},
		Run:    &Run{Step: "start", Request: text, Images: pictures, Visits: map[string]int{}}, Origin: origin, Needs: needs}
	if lane == LaneWaiting && !f.needsMet(it) {
		lane = LaneBlocked
	}
	if lane == LaneBacklog {
		it.Summary, it.Filed = backlogText, "owner"
		if who == f.def.Foreman {
			it.Filed = "lead"
		}
	} else if lane == LaneBlocked {
		it.Summary = f.blockedText(it)
		f.tellLost(it)
	} else if it.Summary = f.queuedText(it); it.Summary == "" {
		it.Summary = "Starting."
	}
	if mark != nil {
		mark(it)
	}
	f.items[id] = it
	f.goLane(it, lane)
	f.saveItem(it)
	f.saveState()
	return id
}

// SetItemState closes or reopens an item by hand.
func (f *Factory) SetItemState(id, state string) error {
	if state != "done" && state != "open" {
		return errors.New("An item can be set to done or open.")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	if it == nil {
		return f.noItem("item", id)
	}
	if state == "done" && stoppable(it) {
		f.mu.Unlock()
		err := f.stopTask(id, "you", "")
		f.mu.Lock()
		return err
	}
	if state == "open" && it.Kind == "conversation" && it.Lane == LaneDone {
		return errDone(id)
	}
	if state == "open" && it.Kind == "conversation" {
		if inBacklog(it) {
			return errBacklog(id)
		}
		// Reopen always puts the task back in line: a task set open with
		// nothing to run it would be stuck (stuck.go).
		if it.State != "done" && !f.stuckOf(it) {
			return fmt.Errorf("%s is open already.", id)
		}
		if err := f.backInLine(it, "Reopened by you."); err != nil {
			return err
		}
		defer f.wakeEngine()
		return nil
	}
	if state == "done" {
		it.Summary = "Closed by you."
		switch {
		case it.Lane == LaneDone || f.isActive(id):
		case it.Lane == LaneStopped: // it stays there, closed
			f.park(it, LaneStopped, EndClosed)
			f.dropWork(it)
		case isTask(it):
			f.park(it, LaneDone, EndClosed)
			f.dropWork(it)
		case it.Kind == "conversation" && it.Ended == "":
			it.Ended = EndClosed
		}
		f.setState(it, "done")
		f.dropLeadTurns(id, true)
		// A task waiting for a member or a merge stops waiting.
		f.free.Broadcast()
		defer f.wakeEngine()
	} else {
		it.Summary = "Reopened by you."
		f.setState(it, "open")
	}
	f.saveItem(it)
	f.saveState()
	return nil
}

// Answer records the owner's answer on a decision card and lets the run go on.
func (f *Factory) Answer(decision, answer, text string) error {
	return f.AnswerWith(decision, answer, text, false)
}

// AnswerWith answers a decision; confirm is the owner's second Yes to a
// merge whose check failed.
func (f *Factory) AnswerWith(decision, answer, text string, confirm bool, plan ...PlanAnswer) error {
	return f.answerCard("you", false, decision, answer, text, confirm, plan...)
}

// findDecision finds a card by its id. Call with f.mu held.
func (f *Factory) findDecision(id string) (*Item, *Decision) {
	for _, x := range f.items {
		for _, y := range x.Decisions {
			if y.ID == id {
				return x, y
			}
		}
	}
	return nil, nil
}

// answeredBy is the refusal for a card that already has its answer, in the
// words of who reads it: by is who tries to answer now.
func (f *Factory) answeredBy(d *Decision, by string) error {
	who := "you"
	switch d.By {
	case "lead":
		who = f.Named("the Lead")
	case "auto":
		who = "auto mode"
	default:
		if d.Auto {
			who = "auto mode"
		} else if by == "lead" || strings.HasPrefix(by, "up:") {
			who = "the owner"
		}
	}
	if d.ByName != "" {
		who = d.ByName
	}
	return errors.New("This was already answered by " + who + ".")
}

// CardAnswer is the Lead's answer to a member's question that waits on it in
// auto mode. answer "owner" passes the question on to the owner instead.
func (f *Factory) CardAnswer(member, card, answer, text string) (string, error) {
	if member != f.def.Foreman {
		return "", errors.New("Only the Lead can answer cards.")
	}
	card = strings.TrimSpace(card)
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer != "owner" {
		if answer != "yes" && answer != "no" && answer != "other" {
			return "", errors.New("The answer is yes, no, other (with your own words in text), or owner to pass the question on to the owner.")
		}
		f.mu.Lock()
		it, d := f.findDecision(card)
		inStage := d != nil && stageTakes(it, d)
		f.mu.Unlock()
		if err := f.answer("lead", card, answer, text, false); err != nil {
			return "", err
		}
		if inStage {
			return "Answered " + card + ". Your answer starts the next turn of the stage it was asked in.", nil
		}
		return "Answered " + card + f.Named(". The member who asked gets your answer as a message."), nil
	}
	f.mu.Lock()
	it, d := f.findDecision(card)
	if d == nil {
		f.mu.Unlock()
		return "", fmt.Errorf("There is no decision %s.", card)
	}
	if d.Answer != "" {
		f.mu.Unlock()
		return "", f.answeredBy(d, "lead")
	}
	if d.To != "lead" {
		f.mu.Unlock()
		return "", errors.New("This card is not waiting on the Lead. To answer or pass it on for the owner anyway, use team_card (action answer or pass, with a reason).")
	}
	reason := strings.TrimRight(strings.TrimSpace(text), ".")
	if d.Kind != "ask" && reason == "" {
		f.mu.Unlock()
		return "", errors.New("Say why the owner must decide this: hand a card on only with a reason.")
	}
	d.To, d.Passed, d.Reason = "", true, reason
	// Work another team gave goes to its Lead first (parentcards.go).
	up := f.upFor(it, d)
	whom, handed := "you", f.named("The Lead handed this to you: ")
	if up.ID != "" {
		whom, handed = leadOf(up.Name), "The Lead of "+f.Name+" handed this on: "
	}
	said := f.named("The Lead passed this question on to ") + whom + " (" + d.ID + "): " + d.Question
	if reason != "" {
		d.Evidence = append([]string{handed + reason + "."}, d.Evidence...)
		said = f.named("The Lead handed ") + d.ID + " to " + whom + ": " + reason + "."
	}
	it.Blocks = append(it.Blocks, Block{Who: f.def.Foreman, To: "you", Text: said, At: now()})
	it.Summary = d.Question
	if up.ID != "" {
		f.sendUp(it, d, up)
	}
	if runKinds[d.Kind] {
		d.Gen = 0 // the hand-on is the card's own move
		f.seatCard(it)
	}
	f.saveItem(it)
	f.pruneLeadQueue()
	f.saveState()
	if d.Kind != "ask" {
		about, id := it.ID, d.ID
		f.mu.Unlock()
		f.emit(Event{Kind: "note", Member: f.def.Foreman, Text: f.Named("The Lead handed ") + id + " on " + about + " to " + whom + ": " + reason + "."})
		f.changed()
		if up.ID != "" {
			return "Handed " + id + " on with your reason to " + whom + ", who answers it for the owner. It waits on them now.", nil
		}
		return "Handed " + id + " to the owner with your reason. It waits on them now.", nil
	}
	asker := f.roleOf(d.From)
	about, id := it.ID, d.ID
	task := ""
	if c := f.conversationOf(it.ID); c != nil {
		task = c.ID
	}
	if stageTakes(it, d) {
		asker = "" // its stage waits and brings the answer (asking.go)
	}
	f.free.Broadcast() // the waiting stage says who must answer now
	f.mu.Unlock()
	to := "the owner"
	if up.ID != "" {
		to = whom
	}
	if asker != "" {
		go f.deliver(asker, task, "["+about+"] "+f.Named("The Lead passed your question ")+id+" on to "+to+". Their answer comes to you as a message.", "", nil)
	}
	f.emit(Event{Kind: "note", Member: f.def.Foreman, Text: f.Named("The Lead passed ") + id + " on " + about + " to " + whom + "."})
	f.changed()
	return "Passed " + id + " on to " + to + ".", nil
}

// answer records an answer on a card: by is "you" for the owner, "lead" for
// the Lead answering a member's question in auto mode. The first answer wins.
func (f *Factory) answer(by, decision, answer, text string, confirm bool) error {
	return f.answerCard(by, false, decision, answer, text, confirm)
}

// answerCard is answer; any lets the Lead answer a card that waits on the
// owner, as the owner could (team_card), within leadMayAnswer's rules.
func (f *Factory) answerCard(by string, any bool, decision, answer, text string, confirm bool, plan ...PlanAnswer) error {
	if answer != "yes" && answer != "no" && answer != "other" {
		return errors.New("The answer is yes, no or other.")
	}
	text = strings.TrimSpace(text)
	if answer == "other" && text == "" {
		return errors.New("Say what you want instead.")
	}
	f.mu.Lock()
	it, d := f.findDecision(decision)
	if d == nil {
		f.mu.Unlock()
		return fmt.Errorf("There is no decision %s.", decision)
	}
	if d.Answer != "" {
		f.mu.Unlock()
		return f.answeredBy(d, by)
	}
	if d.Withdrawn {
		f.mu.Unlock()
		if d.By == "rig-roll" && d.Text != "" {
			return errors.New("This card was closed: " + d.Text + ".")
		}
		return errors.New("This card was closed when its task was stopped.")
	}
	if runKinds[d.Kind] && d.Gen != 0 && it.Kind == "conversation" && d.Gen != it.Gen {
		// The task moved since the card was asked (rule b).
		f.logMove(MoveLine{Task: it.ID, From: it.Lane, To: it.Lane, Who: "rig-roll", Gen: it.Gen,
			Why: fmt.Sprintf("Dropped a late answer to %s: it belongs to count %d, and %s has moved since (now %d).", d.ID, d.Gen, it.ID, it.Gen)})
		f.mu.Unlock()
		return fmt.Errorf("%s moved since %s was asked, so the answer was dropped. It is in %s now.", it.ID, d.ID, f.laneName(it.Lane))
	}
	if by == "lead" {
		if err := f.leadMayAnswer(d, answer, any); err != nil {
			f.mu.Unlock()
			return err
		}
	}
	heldByLead := d.To == "lead"
	if d.Kind == "crew" {
		// The other team takes the answer first, then it is recorded here
		// (parentcards.go).
		if d.doing || f.opt.OnCrewAnswer == nil {
			f.mu.Unlock()
			return errors.New("The answer to this card is being carried out now.")
		}
		d.doing = true
		c, lead := *d.Crew, ""
		if by == "lead" {
			lead = leadOf(f.Name)
		}
		f.mu.Unlock()
		err := f.opt.OnCrewAnswer(c, answer, text, confirm, lead, plan...)
		f.mu.Lock()
		d.doing = false
		if err != nil {
			f.mu.Unlock()
			return err
		}
	}
	if d.Kind == "cap" {
		var err error
		if answer == "other" {
			err = errors.New("Answer the spending cap with Yes or No.")
		} else if answer == "yes" {
			err = takeCap(it, d, plan) // goallimits.go
		}
		if err != nil {
			f.mu.Unlock()
			return err
		}
	}
	if d.Kind == "plan" && answer == "yes" {
		if err := takePlanNumbers(it, d, plan); err != nil {
			f.mu.Unlock()
			return err
		}
	}
	if d.Kind == "merge" && answer == "yes" {
		// Also a second Yes: it was asked about a result a recheck dropped.
		if it.Checking {
			f.mu.Unlock()
			return errors.New("The check is still running. Wait for its result, then answer.")
		}
		if !confirm && d.Check != nil && !d.Check.OK {
			f.mu.Unlock()
			return ErrCheckFailed
		}
	}
	var foldDo func()
	if d.Kind == "fold" {
		var err error
		if foldDo, err = f.foldAnswer(it, d, answer); err != nil {
			f.mu.Unlock()
			return err
		}
		if answer == "yes" {
			// The change is made first; Yes is recorded only once it
			// worked, so a change that failed is offered again.
			f.mu.Unlock()
			err := f.fold(d.From, d.Into)
			f.mu.Lock()
			if err = f.foldDone(it, d, err); err != nil {
				f.mu.Unlock()
				f.changed()
				return err
			}
		}
	}
	if d.Kind == "retro" {
		// As for a fold: the change first, then the answer (retro.go).
		if answer == "other" {
			f.mu.Unlock()
			return errors.New("Answer a retro proposal with Yes or No. A reason for No is given on the page.")
		}
		if d.doing {
			f.mu.Unlock()
			return errors.New("Your answer to this card is being carried out now.")
		}
		d.doing = true
		f.mu.Unlock()
		out, err := f.retroDo(d.ID, d.Args, answer, text)
		f.mu.Lock()
		d.doing = false
		if err != nil {
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "This did not work: " + sentence(err.Error()) + " The card stays open.", At: now()})
			f.saveItem(it)
			f.mu.Unlock()
			return errors.New(sentence(err.Error()) + " The card stays open.")
		}
		d.Result = out
	}
	if d.Kind == "branches" {
		// As for a retro: the branches first, then the answer (branches.go).
		if d.doing {
			f.mu.Unlock()
			return errors.New("Your answer to this card is being carried out now.")
		}
		d.doing = true
		on := append([]CardBranch(nil), d.Branches...)
		f.mu.Unlock()
		out, err := f.branchesDo(d.ID, answer, text, on)
		f.mu.Lock()
		d.doing = false
		if err != nil {
			f.mu.Unlock()
			return errors.New(sentence(err.Error()))
		}
		d.Result = out
	}
	if d.Kind == "diverged" || d.Kind == "refused" {
		// As for a retro: the sending first, then the answer (send.go).
		if d.doing {
			f.mu.Unlock()
			return errors.New("Your answer to this card is being carried out now.")
		}
		d.doing = true
		kind := d.Kind
		f.mu.Unlock()
		out, err := f.sendAnswer(kind, answer, text)
		f.mu.Lock()
		d.doing = false
		if err != nil {
			why := sentence(err.Error()) + " The card stays open."
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "This did not work: " + why, At: now()})
			f.saveItem(it)
			f.mu.Unlock()
			return errors.New(why)
		}
		d.Result = out
	}
	if d.Kind == "look" {
		if answer == "other" {
			f.mu.Unlock()
			return errors.New("Answer this card with Yes or No. To start or close one of the tasks, move it on the board.")
		}
		d.Result = f.lookAnswered(d, answer)
	}
	if d.Kind == "schedule" {
		if err := f.scheduleAnswer(d.Args, answer); err != nil {
			f.mu.Unlock()
			return err
		}
	}
	d.Answer, d.Text, d.AnsweredAt, d.By, d.To = answer, text, now(), by, ""
	// A parent's Lead answers as the owner would; only the words differ.
	upName, up := strings.CutPrefix(by, "up:")
	if up {
		d.By, d.ByName = "you", upName
	}
	said := map[string]string{"yes": "Yes", "no": "No", "other": text}[answer]
	if d.Kind == "retro" && answer == "no" && text != "" {
		said = "No. " + text
	}
	to := f.def.Foreman
	if d.Kind == "ask" && d.From != "" {
		to = d.From
	}
	who, whoName, summary, line := "you", "The owner", "You answered: ", "Decision: "
	if by == "lead" {
		who, whoName, summary = f.def.Foreman, f.named("The Lead"), f.named("The Lead answered: ")
	}
	if up {
		who, whoName, summary, line = "rig-roll", upName, upName+" answered: ", upName+" answered: "
	}
	if d.Kind == "link" {
		to = "you"
	}
	it.Blocks = append(it.Blocks, Block{Who: who, To: to, Text: line + said, At: now()})
	if d.Kind != "link" {
		// A link card waits on a task that may be done: it keeps its state.
		f.setState(it, "open")
		it.Summary = summary + said
		if it.Kept != nil {
			it.Summary = keptPrefix + it.Kept.Why // it stays there, answered or not
		}
	}
	var deliver func()
	switch d.Kind {
	case "approve":
		f.setState(it, "done")
		d.Used = true
		deliver = f.approved(it.ID, d.ID, d.Action, d.Args, d.Question, answer, text, whoName)
	case "fold":
		f.setState(it, "done")
		deliver = foldDo
	case "retro", "branches", "look", "diverged", "refused":
		f.setState(it, "done")
		d.Used = true
		it.Summary = d.Result
		it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: d.Result, At: now()})
	case "damaged", "schedule", "crew":
		f.setState(it, "done") // any answer closes it (damaged.go)
		d.Used = true
	case "link":
		d.Used = true
		if it.Kind == "team" { // a card of its own, for work from a server
			f.setState(it, "done")
			it.Summary = "You answered: " + said
		}
		if cb := f.opt.OnLinkAnswer; cb != nil {
			copyD := *d
			about := it.ID
			deliver = func() { cb(f, about, copyD) }
		}
	case "ask":
		// A member asked; the answer goes back to its role's session for
		// the task, whichever copy is on it now, and the run is not touched.
		asker := f.roleOf(d.From)
		msg := fmt.Sprintf("%s answered your question %s (%q): %s", whoName, d.ID, d.Question, said)
		about, id := it.ID, d.ID
		task := ""
		if c := f.conversationOf(it.ID); c != nil {
			task = c.ID
		}
		if stageTakes(it, d) {
			// The stage it was asked in gives the answer as its next turn
			// (asking.go).
			asker = ""
			f.free.Broadcast()
		} else {
			d.Used = true
		}
		deliver = func() {
			if asker != "" && asker == f.def.Foreman {
				f.queueLeadNote(about, "note", "["+about+"] "+msg, "", true, nil)
			} else if asker != "" {
				f.deliver(asker, task, "["+about+"] "+msg, "", nil)
			}
		}
		if heldByLead && by != "lead" {
			// The Lead was asked too: its next turn says the owner took
			// the card.
			f.holdNote("["+about+"] The owner answered "+id+" themselves: "+said+". You do not need to answer it.", cmp.Or(task, about))
		}
	case "talk":
		if answer != "no" {
			it.Talk = 0
		}
		if answer == "other" {
			if lead := f.member(f.def.Foreman); lead != nil {
				about, msg := it.ID, text
				deliver = func() { f.queueLeadNote(about, "owner", "["+about+"] "+whoName+" says: "+msg, about, true, nil) }
			}
		}
	case "pieces":
		d.Used = true
		deliver = f.piecesAnswer(it, answer, text)
	case "cap":
		d.Used = true
		deliver = f.capAnswer(it, answer)
	default:
		if (d.Kind == "hand" || d.Kind == "lane") && it.Run != nil {
			// A card of a move: Yes goes on (or starts again), No stops.
			d.Used = true
			switch {
			case answer == "no":
				f.park(it, LaneStopped, "")
				it.Summary = "Stopped: " + whoName + " said No on " + d.ID + ". Press Continue to go on."
				it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: it.Summary, At: now()})
			case answer == "yes" && d.Resume == "start":
				f.freshStart(it, "The owner started this task again after its folder or branch was lost.")
			case answer == "other":
				it.Run.Notes = append(it.Run.Notes, whoName+" said: "+text)
			}
			if answer == "no" {
				break
			}
		}
		if d.Kind == "spend" && answer != "yes" && it.Run != nil {
			f.st.Config.StoppedOn = today()
			d.Used = true
			f.park(it, LaneStopped, "")
			it.Summary = "Stopped at today's spend limit. Press Continue to be asked again."
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "Stopped at today's spend limit. Raise the limit in Settings, Spend, or press Continue to be asked again.", At: now()})
			break
		}
		if d.Kind == "spend" && answer == "yes" {
			f.st.Config.StoppedOn = ""
			if f.st.Config.Raised == nil {
				f.st.Config.Raised = map[string]float64{}
			}
			// One more limit's worth from what was spent so far today.
			f.st.Config.Raised[today()] = f.st.Spend[today()]
		}
		f.seatCard(it) // back to its step's lane, where the run goes on
		if answer == "other" && it.Run != nil && it.Run.Paused == "" {
			// The owner's own words send the task back to the team: say so,
			// and say what it waits for.
			next := "Going back to the team now."
			if ahead := f.aheadOf(it.ID); ahead != "" {
				next = "Queued behind " + ahead + ". Going back to the team with your answer."
			}
			it.Summary = next
			it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: next, At: now()})
		}
	}
	f.saveItem(it)
	if heldByLead {
		f.pruneLeadQueue() // its card turn, if it has not run yet
	}
	f.saveState()
	f.mu.Unlock()
	if deliver != nil {
		go deliver()
	}
	note := "You answered "
	if by == "lead" {
		note = f.Named("The Lead answered ")
	}
	if up {
		note = upName + " answered "
	}
	f.emit(Event{Kind: "note", Member: f.def.Foreman, Text: note + d.ID + " on " + it.ID + ": " + said})
	f.wakeEngine()
	return nil
}

// aheadOf names what an answered task waits for before it goes on, or ""
// when it goes on at once. A task that has started goes before every task
// that has not (nextRunnable), so only a task in the shared worktree, or
// a drain for a rebuild, holds it back.
func (f *Factory) aheadOf(id string) string {
	if f.isActive(id) {
		// Still winding down; it goes on at once.
		return ""
	}
	if f.st.Pause != nil {
		return "the pause"
	}
	if f.drain {
		return "the rebuild"
	}
	if f.sharedActive() {
		for _, a := range f.active {
			if a != id {
				return a
			}
		}
	}
	return ""
}

// Waiting lists the decisions that wait for the owner. A member's question
// the Lead holds in auto mode is not among them.
type Waiting struct {
	Item     string `json:"item"`
	Decision string `json:"decision"`
	Kind     string `json:"kind"`
	Question string `json:"question"`
}

func (f *Factory) waiting() []Waiting {
	var out []Waiting
	for _, it := range f.items {
		// A task that is done can still have a card: a link, or a member's
		// question about it.
		if d := it.ownerPending(); d != nil {
			out = append(out, Waiting{it.ID, d.ID, f.cardKind(d), d.Question})
		}
	}
	sort.Slice(out, func(i, j int) bool { return idNum(out[i].Decision) < idNum(out[j].Decision) })
	return out
}

// MemberInfo is a role as the page shows it, with its copies.
type MemberInfo struct {
	Name        string `json:"name"`
	Role        string `json:"role"`
	DisplayName string `json:"displayName"`
	Key         int    `json:"key"`
	Status      string `json:"status"`
	StatusText  string `json:"statusText"`
	Model       string `json:"model"`
	// Line is the line of models the seat follows, and Latest that choice
	// in words (latest.go).
	Line     string `json:"line,omitempty"`
	Latest   string `json:"latest,omitempty"`
	Thinking string `json:"thinking"`
	// HandoverAt is the context size in tokens at which the member starts
	// fresh; 0 is never.
	HandoverAt int `json:"handoverTokens"`
	// ThinkingLevels are the levels the member's model offers, as its Pi
	// reported them; empty until the Pi has started.
	ThinkingLevels []string     `json:"thinkingLevels"`
	Context        ContextUsage `json:"context"`
	Cost           float64      `json:"cost"`
	ToolsOff       []string     `json:"toolsOff"`
	Skills         []string     `json:"skills"`
	AddedSkills    []SkillRow   `json:"addedSkills"` // added from the internet (skills.go)
	Tools          []ToolInfo   `json:"tools"`       // as the member's Pi reported them; empty until it has started
	Running        bool         `json:"running"`
	Lead           bool         `json:"lead"`
	Session        string       `json:"session"`
	Asked          string       `json:"asked,omitempty"` // of the role's chat copy (asked.go)
	// Lowest and Highest are the role's bounds; Copies its copies now.
	Lowest  int        `json:"lowest"`
	Highest int        `json:"highest"`
	Copies  []CopyInfo `json:"copies"`
	// Working is how many copies are at work.
	Working int `json:"working"`
	// Pin is the count set by hand, if any; Hold why no more copies start
	// now; ScaleWhy the last change of the role's size, in plain words;
	// Waits the owner's messages waiting for a free copy (W-n).
	Pin      *Pin       `json:"pin,omitempty"`
	Hold     *ScaleHold `json:"hold,omitempty"`
	ScaleWhy string     `json:"scaleWhy,omitempty"`
	Waits    []string   `json:"waits"`
	// Removable says the seat may be removed (Remove this seat): it is not
	// the Lead and no stage names it. NearOf is the seat it is a near-copy
	// of, whose notes its own would join, or "".
	Removable bool   `json:"removable"`
	NearOf    string `json:"nearOf,omitempty"`
	// Missing are plain lines, one per extra of the role's spec that needs
	// a package not installed (impeccable, pi-web-access), with how to
	// install it; Offered the rows of those packages (offered.go).
	Missing []string     `json:"missing,omitempty"`
	Offered []OfferedRow `json:"offered,omitempty"`
	// RunsOn is the line on the tab while a copy runs on a fallback model
	// because its own is near its usage limit (fallback.go).
	RunsOn string `json:"runsOn,omitempty"`
	// Own are the rows of the owner's own Pi extensions (ownext.go).
	Own []OwnRow `json:"own,omitempty"`
	// Also is what the Lead's second session is on (aside.go).
	Also string `json:"also,omitempty"`
	// Held names the copies that wait for rig-roll's restart or for Resume.
	Held []string `json:"held,omitempty"`
	// BuiltinSkills are those of Skills that rig-roll carries, by name, each
	// with its description.
	BuiltinSkills map[string]string `json:"builtinSkills,omitempty"`
}

// copyInfo describes one copy. Call with f.mu held.
func (f *Factory) copyInfo(m *Member) CopyInfo {
	m.mu.Lock()
	c := CopyInfo{Name: m.Copy, Status: m.status, Running: m.proc != nil, Task: f.busy[m.Copy], Context: m.ctx}
	asks := ""
	if it := f.items[c.Task]; it != nil && it.Run != nil {
		c.Stage = it.Run.Stage
		asks, _ = askWait(it)
	}
	activity, held := m.activity, m.held
	m.mu.Unlock()
	asks = f.named(asks) // after m.mu: the name takes it
	c.DisplayName = m.copyLabel()
	c.Session = m.sess().ID
	if w := m.sess().Want; w != nil {
		c.Asked = w.Kind
	}
	switch {
	case c.Status == "ended":
		c.StatusText = "Ended"
	case c.Status == "working" && held:
		c.StatusText = f.heldWords()
	case c.Status == "working" && activity != "":
		c.StatusText = activity
	case c.Status == "working":
		c.StatusText = "Working"
	case asks != "":
		c.StatusText = c.Task + ": " + asks
	case c.Task != "":
		c.StatusText = "Waiting to work on " + c.Task
	case !c.Running:
		c.StatusText = "Not started"
	default:
		c.StatusText = "Idle"
	}
	return c
}

// memberInfo describes a role and its copies. Call with f.mu held.
func (f *Factory) memberInfo(r *Role) MemberInfo {
	ms := f.st.Members[r.Name]
	if ms == nil {
		ms = &MemberState{}
	}
	info := MemberInfo{Name: r.Name, Role: r.Kind, Key: r.Index + 1, Status: "idle", Cost: ms.Cost,
		ToolsOff: f.toolsOff(r.Name), Skills: []string{}, AddedSkills: []SkillRow{}, Thinking: ms.Thinking, HandoverAt: ms.handoverAt(), Lead: r.Name == f.def.Foreman,
		Session: f.chatSession(r.Name), Tools: ms.Tools, Lowest: r.Lowest, Highest: r.Highest, Copies: []CopyInfo{},
		Waits: f.waitsFor(r.Name)}
	if f.alone() {
		info.Tools = slices.DeleteFunc(slices.Clone(info.Tools), func(t ToolInfo) bool { return slices.Contains(aloneDrops, t.Name) })
	}
	if f.opt.TeamTools {
		extras := extOf(f.def.Workers[r.Name]).Extras
		info.Missing, info.Offered = f.extraMissing(extras), f.offeredRows(extras)
		info.Own = f.ownRows(r.Name)
	}
	if m := f.chatMember(r.Name); m != nil && m.sess().Want != nil {
		info.Asked = m.sess().Want.Kind
	}
	if !info.Lead {
		info.Removable = f.stageNaming(r.Name) == ""
		if n := f.nearCopies()[r.Name]; n != "" {
			info.NearOf = f.memberName(n)
		}
		if p := f.st.Pins[r.Name]; p != nil {
			cp := *p
			info.Pin = &cp
		}
		if h, ok := f.holds[r.Name]; ok {
			info.Hold = &h
		}
		for i := len(f.st.ScaleLog) - 1; i >= 0; i-- {
			if f.st.ScaleLog[i].Role == r.Name {
				info.ScaleWhy = f.st.ScaleLog[i].Text
				break
			}
		}
	}
	if len(r.copies) > 0 {
		info.RunsOn = f.runsOnLocked(r.copies[0])
	}
	info.DisplayName = Title(r.Name)
	if ms.DisplayName != "" {
		info.DisplayName = ms.DisplayName
	}
	if s := f.st.Sessions[info.Session]; s != nil {
		info.Session = s.ID
	}
	activity, ended := "", false
	holder := f.chatMember(r.Name)
	for _, m := range r.copies {
		c := f.copyInfo(m)
		info.Copies = append(info.Copies, c)
		m.mu.Lock()
		if info.Status != "working" && (m == holder || c.Status == "working") {
			// The page's context meter and thinking levels: the copy on the
			// member's chat (else the first), or the one at work.
			info.Context = m.ctx
			info.ThinkingLevels = append([]string{}, m.levels...)
		}
		if c.Status == "working" {
			info.Working++
			info.Status = "working"
			if activity == "" {
				activity = m.activity
			}
		}
		m.mu.Unlock()
		info.Running = info.Running || c.Running
		ended = ended || c.Status == "ended"
	}
	if ended && info.Status != "working" {
		info.Status = "ended"
	}
	if info.ThinkingLevels == nil {
		info.ThinkingLevels = []string{}
	}
	if ms.Model != nil {
		info.Model = ms.Model.String()
		info.Line, info.Latest = ms.Line, latestLabel(ms.Line, *ms.Model)
	}
	for _, s := range f.skillsOf(r.Name, f.work) {
		if s.added == nil {
			info.addSkill(s)
			continue
		}
		row := s.added.SkillRow
		// shortcut: the files are hashed on every look (at most 2 MB a skill); keep the answer for a moment if a page gets slow.
		row.Fault = f.skillFault(s)
		info.AddedSkills = append(info.AddedSkills, row)
	}
	switch {
	case info.Status == "ended":
		info.StatusText = "Ended"
	case info.Lead && len(f.waiting()) > 0 && info.Status != "working":
		info.StatusText = "Waiting on you"
	case info.Working > 1:
		info.StatusText = fmt.Sprintf("%d working", info.Working)
	case info.Status == "working" && activity != "":
		info.StatusText = activity
	case info.Status == "working":
		info.StatusText = "Working"
	default:
		info.StatusText = "Idle"
	}
	f.asideInfo(&info)
	f.heldInfo(&info, r)
	return info
}

func (f *Factory) emitMember(m *Member) {
	f.mu.Lock()
	if m.role == nil {
		f.mu.Unlock()
		return
	}
	info := f.memberInfo(m.role)
	f.mu.Unlock()
	f.emit(Event{Kind: "member", Member: m.Name, Copy: m.Copy, Text: info.StatusText, Raw: info.Status})
}

// Members describes every role and its copies.
func (f *Factory) Members() []MemberInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []MemberInfo
	for _, r := range f.roles {
		out = append(out, f.memberInfo(r))
	}
	return out
}

// Summary is the factory as the hub shows it.
type Summary struct {
	// Pause is set while the team is paused (pause.go).
	Pause    *Pause `json:"pause,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Project  string `json:"project"`
	Status   string `json:"status"` // waiting | working | idle
	Activity string `json:"activity"`
	Pill     string `json:"pill"`
	// PillMember and PillItem are what the pill is about: a click opens them.
	PillMember string       `json:"pillMember,omitempty"`
	PillItem   string       `json:"pillItem,omitempty"`
	Busy       *Busy        `json:"busy,omitempty"` // checknow.go
	Members    []MemberInfo `json:"members"`
	Open       int          `json:"open"`
	Done       int          `json:"done"`
	Older      int          `json:"older,omitempty"` // of the done ones, those in the archive
	Waiting    []Waiting    `json:"waiting"`
	Spend      float64      `json:"spend"`
	Git        bool         `json:"git"`
	Report     bool         `json:"report,omitempty"` // a research team (report.go)
	Work       string       `json:"work"`
	Template   string       `json:"template"`
	Error      string       `json:"error,omitempty"`
	Check      string       `json:"check"`
	SpendLimit float64      `json:"spendLimit"` // today's, with what the owner raised
	BaseLimit  float64      `json:"baseLimit"`  // as set in Settings, Spend
	Route      bool         `json:"route"`
	Auto       bool         `json:"auto"`
	// LeadQueue is the Lead's turns in the order it takes them; LeadLine
	// says what waits on it: "3 waiting on Lead: T-41 gate, T-42 report, …".
	LeadQueue []LeadTurnInfo `json:"leadQueue"`
	LeadLine  string         `json:"leadLine,omitempty"`
	// LateLine counts the tasks that waited long on the owner: "3 tasks
	// waited on you over 7 days" (stale.go).
	LateLine string `json:"lateLine,omitempty"`
	// Warnings are settings in the team's spec file that were ignored,
	// such as a scale written on the Lead.
	Warnings []string `json:"warnings,omitempty"`
	// Ignored are the parts of the team's folder rig-roll does not use, one
	// plain sentence per kind; ImportLeftOut is what the import left out.
	Ignored       []string `json:"ignored,omitempty"`
	ImportLeftOut []string `json:"importLeftOut,omitempty"`
	// HeldLine is the top bar's note when the scaling loop holds work back,
	// in the same words as the held task's line; HeldItem the first held
	// task, which the note opens.
	HeldLine string `json:"heldLine,omitempty"`
	HeldItem string `json:"heldItem,omitempty"`
	// TeamHeld: the whole team is held, and HeldLine says how to release it.
	TeamHeld bool `json:"teamHeld,omitempty"`
	// The three scaling fields: two in Settings, Scaling and one in Settings, Spend.
	TeamCap       int     `json:"teamCap"`
	IdleMinutes   float64 `json:"idleMinutes"`
	SlowAtPercent int     `json:"slowAtPercent"`
	// Scaling is the top bar's sign of whether scaling is on.
	Scaling ScalingSign `json:"scaling"`
	// Fallbacks are the model fallback rules, for Settings > Members.
	Fallbacks []FallbackInfo `json:"fallbacks"`
	// RetroEvery is how many merged tasks a retro comes after; 0 is off.
	RetroEvery int `json:"retroEvery"`
	// TasksAtOnce is the owner's limit on tasks started at once; 0 means
	// it is empty and rig-roll decides.
	TasksAtOnce int `json:"tasksAtOnce"`
	// Removed are the seats taken out of the team that can be put back
	// (putback.go), for Settings > Members.
	Removed []RemovedSeat `json:"removed,omitempty"`
	// MockRelay says this rig-roll passes mocks on to a laptop, and Mock is
	// the one shown now (mockrelay.go).
	MockRelay bool      `json:"mockRelay"`
	Mock      *MockInfo `json:"mock,omitempty"`
}

// runWord says where a running task is: its stage, or a plain word for the
// steps between stages. Call with f.mu held.
func runWord(r *Run) string {
	if r.Stage != "" && (r.Step == "work" || r.Step == "gates") {
		return r.Stage
	}
	switch r.Step {
	case "conflict":
		return "merge conflict"
	case "merge":
		return "merge"
	case "report", "done":
		return "report"
	case "goal":
		return "pieces"
	case "goalsync":
		return "last check"
	case "work", "gates":
		return "work"
	}
	return "with the Lead"
}

// heldLine is the top bar's note on held work: per held role, how many
// tasks wait and the same words their task line says. Call with f.mu held.
func (f *Factory) heldLine() (line, first string) {
	if f.st.Held {
		return HeldSaid(f.ID), ""
	}
	var parts []string
	for _, r := range f.roles {
		h, ok := f.holds[r.Name]
		if !ok || h.Kind == "highest" {
			continue // at its highest is said in Scaling, not the top bar
		}
		waits := f.roleLine(r.Name)
		n := len(waits)
		if n == 0 {
			parts = append(parts, h.Wait)
			continue
		}
		if first == "" {
			first = waits[0]
		}
		parts = append(parts, fmt.Sprintf("%d %s held. %s", n, plural2(n, "task", "tasks"), h.Wait))
	}
	parts, first = f.limitLines(parts, first) // goallimits.go
	return strings.Join(parts, " "), first
}

// Summary describes the factory for the hub and the factory page's top bar.
func (f *Factory) Summary() Summary {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := Summary{Pause: f.pauseShown(), ID: f.ID, Name: f.Name, Project: f.Project, Waiting: f.waiting(), Spend: f.st.Spend[today()],
		Git: f.git, Report: f.def.Report, Work: f.workRoot(), Template: f.def.Name,
		Check: f.st.Config.Check, SpendLimit: f.limitToday(), BaseLimit: f.st.Config.spendLimit(), Route: !f.st.Config.NoRoute, Auto: f.st.Config.Auto}
	if s.Waiting == nil {
		s.Waiting = []Waiting{}
	}
	s.LeadQueue, s.LeadLine = f.leadQueueInfo()
	s.LateLine = f.lateLine()
	s.Warnings = append([]string(nil), f.def.Warnings...)
	s.Ignored, s.ImportLeftOut = f.def.Ignored, f.leftOut // never changed in place
	c := f.st.Config
	s.TeamCap, s.IdleMinutes, s.SlowAtPercent = c.teamCap(), c.idleWait().Minutes(), c.slowAt()
	s.RetroEvery = c.retroEvery()
	if c.TasksAtOnce != nil {
		s.TasksAtOnce = *c.TasksAtOnce
	}
	s.HeldLine, s.HeldItem = f.heldLine()
	s.TeamHeld = f.st.Held
	s.Scaling = f.scalingSign()
	s.Removed = f.removedSeats()
	s.Fallbacks = f.fallbackRulesLocked()
	s.MockRelay, s.Mock = true, f.mockInfo()
	if s.Fallbacks == nil {
		s.Fallbacks = []FallbackInfo{}
	}
	if s.LeadQueue == nil {
		s.LeadQueue = []LeadTurnInfo{}
	}
	working := false
	for _, r := range f.roles {
		info := f.memberInfo(r)
		s.Members = append(s.Members, info)
		if info.Status == "working" {
			working = true
		}
	}
	convs := f.archN
	s.Done, s.Older = f.archN, f.archN
	for _, it := range f.items {
		if it.Kind != "conversation" || f.inGoal(it) {
			continue
		}
		convs++
		if it.State == "done" {
			s.Done++
		} else if !inBacklog(it) {
			s.Open++
		}
	}
	var runs []*Item
	for _, id := range f.active {
		if it := f.items[id]; it != nil && it.Run != nil && it.Run.Paused == "" {
			runs = append(runs, it)
		}
	}
	var run *Item
	if len(runs) > 0 {
		working = true
		run = runs[0]
	}
	switch {
	case len(s.Waiting) > 0:
		s.Status = "waiting"
		n := len(s.Waiting)
		s.Pill = fmt.Sprintf("Waiting on you · %d decision", n)
		if n > 1 {
			s.Pill += "s"
		}
		w := f.items[s.Waiting[0].Item]
		s.PillMember, s.PillItem = w.Member, w.ID
		// The owner reads the task's id, never a work item's (T-112).
		task := w
		if p := f.items[w.Parent]; w.Parent != "" && p != nil {
			task = p
		}
		s.Activity = fmt.Sprintf("%s: %q needs your answer: %s", task.ID, task.Title, s.Waiting[0].Question)
	case working:
		s.Status = "working"
		s.Pill = "Working"
		s.Activity = "Working."
		if len(runs) > 1 {
			// Several tasks side by side: the pill names the first three
			// with their stage ("3 working: T-31 build, T-32 review, …"),
			// the activity says what each is doing.
			var names, parts []string
			for i, r := range runs {
				if i == 3 {
					names = append(names, "…")
					break
				}
				names = append(names, r.ID+" "+f.named(runWord(r.Run)))
			}
			s.Pill = fmt.Sprintf("%d working: %s", len(runs), strings.Join(names, ", "))
			for _, r := range runs {
				parts = append(parts, r.ID+": "+r.Summary)
			}
			s.Activity = strings.Join(parts, " ")
		} else if run != nil {
			asks, _ := askWait(run) // its stage waits for an answer
			if wi := f.items[run.Run.WorkItem]; wi != nil && run.Run.Step == "work" && asks == "" {
				s.Pill = "Working · " + run.ID + " " + run.Title
				s.PillMember, s.PillItem = wi.Member, wi.ID
				s.Activity = fmt.Sprintf("%s is working on %s %q.", f.memberName(wi.Member), run.ID, run.Title)
			} else {
				s.Pill = "Working · " + run.ID + " " + run.Title
				s.PillMember, s.PillItem = run.Member, run.ID
				s.Activity = run.ID + ": " + run.Summary
			}
		}
	default:
		s.Status = "idle"
		s.Pill = "Idle"
		if convs == 0 {
			s.Activity = f.named("No tasks yet. Open it and tell the Lead what you want.")
		} else {
			s.Activity = "Nothing running."
			var last *Item
			for _, it := range f.items {
				if it.Kind == "conversation" && (last == nil || changedAfter(it, last)) {
					last = it
				}
			}
			if last != nil {
				word := strings.ToLower(stateWord(last.State))
				if up := f.waitsUp(last); up != "" {
					word = "waiting on " + up + "."
				}
				s.Activity = fmt.Sprintf("Last: %s %q, %s", last.ID, last.Title, word)
			}
		}
	}
	f.checkNow(&s)
	return s
}

func stateWord(s string) string {
	switch s {
	case "done":
		return "Done."
	case "waiting":
		return "Waiting on you."
	}
	return "Open."
}

func (f *Factory) memberName(name string) string {
	if m := f.member(name); m != nil {
		return m.displayName()
	}
	return Title(name)
}
