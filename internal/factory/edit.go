package factory

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Edit is one earlier version of a task's title and request, kept when the
// task was edited before it started, so nothing the owner wrote is lost.
type Edit struct {
	By    string `json:"by"` // "the Lead" or "you"
	At    string `json:"at"`
	Title string `json:"title"`
	Text  string `json:"text"`
	// Needs are the tasks it needed before, when the edit changed them.
	Needs []string `json:"needs,omitempty"`
}

// TaskEdit is one edit of a task. Text replaces the whole request; Add
// appends a dated paragraph to it. Needs are the tasks it waits for: nil
// leaves them, an empty list drops them.
type TaskEdit struct {
	Title, Text, Add string
	Needs            *[]string
	// NoMerge sets or removes the mark "not for merging" (nomerge.go).
	NoMerge *bool
	// Criteria replaces what counts as done for a started task, with Reason
	// (criteria.go). It goes with no other field.
	Criteria []string
	Reason   string
}

// EditTask is the Lead's task_edit: it changes the title or the request of
// a task that waits in line and has not started. text replaces the whole
// request; add appends a dated paragraph to it.
func (f *Factory) EditTask(member, id, title, text, add string) (string, error) {
	return f.EditTaskWith(member, id, TaskEdit{Title: title, Text: text, Add: add})
}

// EditTaskWith is EditTask that can change what the task needs too.
func (f *Factory) EditTaskWith(member, id string, e TaskEdit) (string, error) {
	if member != f.def.Foreman {
		return "", errors.New("Only the Lead can edit tasks.")
	}
	if e.Criteria != nil {
		if e.Title != "" || e.Text != "" || e.Add != "" || e.Needs != nil || e.NoMerge != nil {
			return "", errors.New("Change the criteria on their own: send id, criteria and reason only.")
		}
		return f.editCriteria(id, e.Criteria, e.Reason)
	}
	return f.editTask(f.Named("the Lead"), id, e)
}

// EditTaskByOwner is the owner's Edit on a waiting task on the page.
func (f *Factory) EditTaskByOwner(id, title, text string) (string, error) {
	return f.EditTaskByOwnerWith(id, TaskEdit{Title: title, Text: text})
}

// EditTaskByOwnerWith is EditTaskByOwner that can change what the task needs
// too.
func (f *Factory) EditTaskByOwnerWith(id string, e TaskEdit) (string, error) {
	return f.editTask("you", id, e)
}

// titleOf makes a task's title from the words given: the first line, no
// closing full stop, at most 60 characters.
func titleOf(s string) string {
	title := strings.TrimSpace(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0])
	return ClipRunes(strings.TrimRight(title, ".!?"), 60)
}

// renamed says a task's title is no longer the one made from a piece's.
func renamed(title, piece string) bool {
	// Titles saved before the mark was "…" end in "...".
	old, cut := strings.CutSuffix(title, "...")
	return title != titleOf(piece) && !(cut && strings.HasPrefix(strings.TrimSpace(piece), old))
}

// editTask checks and applies an edit in one hold of f.mu. The engine takes
// a task off the line under the same lock (nextRunnable), so an edit either
// lands before the task starts, and the first brief carries it, or is
// refused whole. The branch name is made from the title only when the task
// starts, so an edited title also names the branch; nothing else to change.
func (f *Factory) editTask(who, id string, e TaskEdit) (string, error) {
	if e.NoMerge != nil {
		return f.editMarked(who, id, e)
	}
	id = taskID(id)
	title, add := strings.TrimSpace(e.Title), strings.TrimSpace(e.Add)
	textSent := e.Text != ""
	text := strings.TrimSpace(e.Text)
	switch {
	case title == "" && !textSent && add == "" && e.Needs == nil:
		return "", errors.New("Say what to change: a new title, a new text, a line to add, or what it needs.")
	case textSent && text == "":
		return "", errors.New("The text of a task cannot be empty.")
	case text != "" && add != "":
		return "", errors.New("Send either a new text for the whole request or a line to add, not both.")
	}
	f.mu.Lock()
	if started, err := f.canEdit(id); err != nil {
		if started && !textSent && add == "" {
			if e.Needs == nil {
				defer f.mu.Unlock()
				return f.retitle(who, f.items[id], title)
			}
			if !unstarted(f.items[id]) || f.isActive(id) {
				err = errNeedsLocked(id)
			}
		}
		f.mu.Unlock()
		return "", err
	}
	it := f.items[id]
	if title != "" {
		if title = titleOf(title); title == "" {
			f.mu.Unlock()
			return "", errors.New("The title cannot be empty.")
		}
	}
	var needs []string
	if e.Needs != nil {
		var err error
		if needs, err = f.checkNeeds(id, *e.Needs); err != nil {
			f.mu.Unlock()
			return "", err
		}
	}
	at := now()
	old := Edit{By: who, At: at, Title: it.Title, Text: it.Run.Request}
	request := it.Run.Request
	var what []string
	if text != "" && text != strings.TrimSpace(request) {
		request = text
		what = append(what, "the request")
	}
	if add != "" {
		request = strings.TrimRight(request, "\n ") + "\n\nChanged on " + time.Now().Format("Jan 2") + ": " + add
		what = append(what, "a line added to the request")
	}
	newTitle := it.Title
	if title != "" && title != it.Title {
		newTitle = title
		what = append([]string{"the title"}, what...)
	}
	words := len(what) > 0
	// The page sends the needs with every save: the same ones again are no
	// change, so a task that was started anyway stays in line.
	newNeeds := e.Needs != nil && !sameSet(needs, it.Needs)
	if newNeeds {
		old.Needs = it.Needs
		what = append(what, "what it needs")
	}
	if len(what) == 0 {
		f.mu.Unlock()
		return "Nothing changed: " + id + " already says that.", nil
	}
	if inBacklog(it) && started(it) && request != it.Run.Request {
		// Parked part way: its brief and hand-overs were made from the old words.
		it.Run.Notes = append(it.Run.Notes, "The request of this task was changed while it was in the Backlog. Where the brief or an earlier hand-over says something else, follow the request.")
	}
	it.Edits = append(it.Edits, old)
	it.Title = newTitle
	if it.Kept != nil && request != old.Text {
		it.Kept = nil // the Lead judges the new words
		if strings.HasPrefix(it.Summary, keptPrefix) {
			it.Summary = backlogText
		}
		f.wakeEngine()
	}
	if request != old.Text {
		replanPart(it) // parts.go
	}
	it.Run.Request = request
	if len(it.Blocks) > 0 && (it.Blocks[0].Who != "rig-roll" || it.Schedule != "") { // a schedule writes its task as rig-roll
		it.Blocks[0].Text = request
	}
	by := f.named("the Lead")
	if who == "you" {
		by = "you"
	}
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: fmt.Sprintf("Edited by %s at %s: %s.", by, time.Now().Format("15:04"), strings.Join(what, " and ")), At: at})
	from := it.Lane
	if newNeeds {
		by := "lead"
		if who == "you" {
			by = "owner"
		}
		f.setNeeds(it, needs, by)
	}
	keeps := "It keeps its place in line"
	switch {
	case inBacklog(it):
		keeps = "It stays in the Backlog"
	case it.Lane == LaneBlocked:
		keeps = "It waits in Blocked until what it needs is merged"
	case from == LaneBlocked:
		keeps = "Nothing it needs is still open, so it goes to the end of the line"
	}
	if words {
		keeps += ", and its first stage gets the new words"
	}
	f.saveItem(it) // tells the page at once
	if it.Lane != from {
		f.tidyStarting()
		f.saveState()
	}
	f.mu.Unlock()
	return fmt.Sprintf("Edited %s: %s. %s.", id, strings.Join(what, " and "), keeps), nil
}

// sameSet says whether two lists hold the same names, in any order.
func sameSet(a, b []string) bool {
	for _, x := range a {
		if !contains(b, x) {
			return false
		}
	}
	return len(a) == len(b)
}

// canEdit says why a task's text cannot be edited, or nil. A task can be
// edited while it waits in line, or in Blocked for others, and has not
// started: step start, no stage run yet. Any task in the Backlog can be edited too, one
// parked there part way as well: nobody works on it. Every refusal but a finished or missing task
// says started: its title can still change. The caller holds f.mu.
func (f *Factory) canEdit(id string) (started bool, err error) {
	it := f.items[id]
	switch {
	case it == nil || it.Kind != "conversation":
		return false, f.noItem("task", id)
	case it.ended():
		return false, fmt.Errorf("%s is finished, so it cannot be edited.", id)
	case inBacklog(it):
		return false, nil
	case f.isActive(id) || it.Run.Step != "start" || len(it.Run.Log) > 0 || it.Branch != "":
		return true, errors.New(f.named(fmt.Sprintf("%s has already started, so its text is locked. Its title can still be changed. Send the change to the member working on it, or stop it.", id)))
	case it.Lane == LaneStopped:
		return true, fmt.Errorf("%s is stopped. Continue it first if it should run, or start a new task. Its title can still be changed.", id)
	case it.Lane != LaneWaiting && it.Lane != LaneBlocked:
		return true, fmt.Errorf("%s is not waiting in line. Its title can still be changed.", id)
	}
	return false, nil
}

// retitle changes only the title of a task whose text is locked. The
// Lead's title must follow the convention; the owner's may be anything.
// The caller holds f.mu.
func (f *Factory) retitle(who string, it *Item, title string) (string, error) {
	var err error
	if who == "you" {
		title = titleOf(title)
	} else if title, err = checkTitle(title); err != nil {
		return "", errors.New(err.Error() + " " + titleConvention)
	}
	if title == "" {
		return "", errors.New("The title cannot be empty.")
	}
	if title == it.Title {
		return "Nothing changed: " + it.ID + " already has that title.", nil
	}
	f.renameTask(it, title, who)
	return fmt.Sprintf("Renamed %s to %q. Its text stays as it was.", it.ID, title), nil
}
