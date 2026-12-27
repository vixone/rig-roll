package factory

// The tasks and the owner's phone (docs/design.md 8.11): a task he makes by
// command, how the team stands, and the ends of tasks that go to the phone.
// All of it is answered by rig-roll itself, without a turn of any member.

import (
	"cmp"
	"errors"
	"slices"
	"strings"
)

// NewOutsideTask opens a task with the owner's words from the phone, in line
// like one from the page, and gives its number. Pictures (phonepictures.go)
// are kept and named in the task as the page keeps an attachment; blind says
// the Lead's model takes no images. A ref makes one task, however often it is
// handed in.
func (f *Factory) NewOutsideTask(text, ref string, pictures [][]byte) (id string, blind bool, err error) {
	words := strings.TrimSpace(text)
	if words == "" {
		return "", false, errors.New("Write what the task is.")
	}
	// lead is who the task is for, nil with the id of the task the ref made
	// before. Call with f.mu held.
	lead := func() (*Member, string, error) {
		for id, it := range f.items {
			if it.PhoneRef == ref {
				return nil, id, nil
			}
		}
		m := f.member(f.def.Foreman)
		switch {
		case m == nil:
			return nil, "", errors.New("This factory has no Lead.")
		case f.shut || f.isClosed():
			return nil, "", errClosed
		case f.st.Held:
			return nil, "", f.errHeld()
		}
		return m, "", nil
	}
	f.mu.Lock()
	m, id, err := lead()
	f.mu.Unlock()
	if m == nil {
		return id, false, err
	}
	full := words
	var files []string
	if len(pictures) > 0 {
		var images []image
		if full, files, images, err = f.phonePictures(m, words, ref, pictures); err != nil {
			return "", false, err
		}
		blind = len(images) == 0
	}
	f.mu.Lock()
	if m, id, err = lead(); m == nil {
		f.mu.Unlock()
		return id, false, err
	}
	id = f.openTask(LaneWaiting, full, words, "you", files, nil, func(it *Item) { it.PhoneRef = ref })
	f.emit(Event{Kind: "you", Member: m.Name, Text: full, About: id, Via: "phone"})
	f.mu.Unlock()
	f.wakeEngine()
	f.changed()
	return id, blind, nil
}

// PhoneStanding is how a team stands, a line per task and card.
type PhoneStanding struct {
	Running, Waiting, Cards []string
	Spent, Limit            float64 // today's, in USD; no limit is 0
	Held                    bool
	Paused                  string // PauseLine (pause.go)
}

// PhoneStanding says what runs and in which stage, what waits in line, the
// cards that wait on the owner and today's spend.
func (f *Factory) PhoneStanding() PhoneStanding {
	cards, paused := f.PhoneCards(), f.PauseLine()
	f.mu.Lock()
	defer f.mu.Unlock()
	s := PhoneStanding{Spent: f.st.Spend[today()], Limit: f.limitToday(), Held: f.st.Held, Paused: paused}
	carded := map[string]bool{} // said under the cards, so not in line too
	for _, c := range cards {
		id, _, _ := strings.Cut(c.Task, " ")
		carded[id] = true
	}
	for _, p := range f.places() {
		if f.items[p.ID].Lane == LaneStopped {
			continue
		}
		line := p.ID + " " + p.Title + " — "
		if p.Phase != PhaseRunning {
			if !carded[p.ID] {
				s.Waiting = append(s.Waiting, line+p.Short)
			}
			continue
		}
		line += strings.TrimPrefix(p.Short, "Running: ")
		if m := f.holder(p.ID); m != nil {
			line += ", " + f.workerLabel(m)
		}
		s.Running = append(s.Running, line)
	}
	for _, c := range cards {
		line := c.Kind + ": " + ClipRunes(firstLine(c.Question), 160)
		if c.Task != "" {
			line = c.Task + " — " + line
		}
		s.Cards = append(s.Cards, line)
	}
	return s
}

// PhoneNews is a task that ended, or a scheduled one that waits on the owner,
// and has not been taken over for the phone.
type PhoneNews struct {
	Item string
	Key  string // tells two pieces of news of one task apart
	Card string // the card it waits on, "" for an end
	Task string // the number and the title
	// Schedule is the schedule that opened the task and When its times,
	// Send its switch "Send me the result". Phone says the owner made the
	// task from the phone.
	Schedule, When string
	Send, Phone    bool
	How            string // done, done (not merged), closed, failed, stopped or waiting
	// Report is the short report, or why the run failed or what it asks.
	// Result is the whole result of a run that is done.
	Report, Result string
	// Of an end with Send off (phoneshort.go): whether its branch was
	// merged, the sentence that shows first and what the owner must do.
	Merged         bool
	Sentence, Need string
}

// markNews notes a task's end for the phone as it moves from one lane to
// another. Closing a task that was stopped is no news of its own. Call with
// f.mu held.
func (it *Item) markNews(from, to string) {
	switch {
	case from == "" || from == to:
	case to == LaneStopped || to == LaneDone && from != LaneStopped:
		it.News = true
	case to != LaneDone:
		it.News = false // it goes on
	}
}

// keepWork keeps the hand-over that is the result of the run: a Reviewer's
// verdict on it is not.
func (r *Run) keepWork(kind, reply string) {
	if kind != "review" && kind != "verify" {
		r.Work = reply
	}
}

// sends says whether a schedule's switch "Send me the result" is on, and
// the times of the schedule. Call with f.mu held.
func (f *Factory) sends(schedule string) (bool, string) {
	_, s, err := f.schedule(schedule)
	if err != nil {
		return false, ""
	}
	return s.Send, s.words()
}

// endNews fills how a task that is done or stopped ended, and its report.
func (f *Factory) endNews(n *PhoneNews, it *Item) {
	n.How = "done"
	switch {
	case it.Lane == LaneStopped && it.Failed:
		n.How = "failed"
	case it.Lane == LaneStopped:
		n.How = "stopped"
	case it.Ended == EndClosed:
		n.How = "closed"
	case it.Ended == EndNotMerged || it.Ended == EndKept:
		n.How = "done (not merged)"
	}
	n.Report = it.Summary
	if it.Lane == LaneDone && n.How != "closed" {
		var criteria []Criterion
		work := cmp.Or(it.Report, it.Summary)
		if r := it.Run; r != nil {
			criteria, work = r.Criteria, cmp.Or(r.Work, r.Handover, it.Report, it.Summary)
		}
		n.Report = cmp.Or(forOthers(it.Report, len(criteria) > 0, it.MergeCommit != ""), it.Summary)
		n.Result = work
	}
}

// EndOf is what a task that is done or stopped says of its end, with the
// sentence and what the owner must do, for its line in the page's news.
func (f *Factory) EndOf(id string) (PhoneNews, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	if !isTask(it) || it.Lane != LaneDone && it.Lane != LaneStopped {
		return PhoneNews{}, false
	}
	n := PhoneNews{Item: it.ID}
	f.endNews(&n, it)
	f.phoneShort(&n, it)
	return n, true
}

// PhoneNews are the ends and waits not yet told, by task number.
func (f *Factory) PhoneNews() []PhoneNews {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []PhoneNews
	news := func(it *Item) PhoneNews {
		n := PhoneNews{Item: it.ID, Task: strings.TrimSpace(it.ID + " " + it.Title), Schedule: it.Schedule, Phone: it.PhoneRef != ""}
		if it.Schedule != "" {
			n.Send, n.When = f.sends(it.Schedule)
		}
		return n
	}
	for _, it := range f.items {
		if !it.News || !isTask(it) || it.Lane != LaneDone && it.Lane != LaneStopped {
			continue
		}
		n := news(it)
		n.Key = it.LaneAt
		f.endNews(&n, it)
		if !n.Send {
			f.phoneShort(&n, it)
		}
		out = append(out, n)
	}
	seen := map[string]bool{}
	for _, c := range f.openCards() {
		if c.d.To != "" || c.d.Kind == "merge" && c.item.Checking {
			continue
		}
		it := f.conversationOf(c.item.ID)
		if it == nil || seen[it.ID] {
			continue
		}
		seen[it.ID] = true // the first that waits; the next one once it is answered
		if it.NewsCard == c.d.ID || it.Lane == LaneDone || it.Lane == LaneStopped || it.Schedule == "" {
			continue
		}
		n := news(it)
		if !n.Send {
			continue
		}
		n.Key, n.Card, n.How = c.d.ID+" "+it.Created, c.d.ID, "waiting"
		n.Report = f.cardKind(c.d) + ": " + c.d.Question
		out = append(out, n)
	}
	out = append(out, f.pauseNews()...)
	slices.SortFunc(out, func(a, b PhoneNews) int { return cmp.Compare(idNum(a.Item), idNum(b.Item)) })
	return out
}

// PhoneNewsSent forgets news that was taken over for the phone.
func (f *Factory) PhoneNewsSent(item, card string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if item == "pause" {
		f.pauseNewsSent()
		return
	}
	it := f.items[item]
	if it == nil {
		return
	}
	if card == "" {
		it.News = false
	} else {
		it.NewsCard = card
	}
	f.saveItem(it)
}
