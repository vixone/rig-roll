package factory

// Schedules: tasks that open by themselves, at a time or all the time. They
// are kept in .rig-roll/schedules.json; watchLoop looks at them.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/store"
)

// The kinds of a schedule's time.
const (
	EveryDay    = "daily"    // At, each day
	Weekdays    = "weekdays" // At, Monday to Friday
	EveryHours  = "every"    // each Every hours
	AllTheTime  = "always"   // Pause minutes after the last task ended
	CronTime    = "cron"     // the Cron line
	failsForOff = 3          // runs in a row
)

// scheduleNow is the clock of the schedules; tests set it.
var scheduleNow = time.Now

// Schedule is one task that opens by itself.
type Schedule struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Kind    string `json:"kind"`
	At      string `json:"at,omitempty"`    // HH:MM
	Every   int    `json:"every,omitempty"` // hours
	Pause   int    `json:"pause,omitempty"` // minutes
	Cron    string `json:"cron,omitempty"`
	Zone    string `json:"zone"`
	Enabled bool   `json:"enabled"`
	// Next is when the clock opens the next task; for "all the time" it is
	// since when the schedule is on.
	Next string `json:"next,omitempty"`
	// Last is the last task it opened.
	Last string `json:"last,omitempty"`
	// Skipped is a time that passed while a task of it was still open.
	Skipped string `json:"skipped,omitempty"`
	// Failed are the tasks of the runs that failed, since the last good one.
	Failed []string `json:"failed,omitempty"`
	// Restored says a restore from a save switched it off.
	Restored bool `json:"restored,omitempty"`
	// Send is the switch "Send me the result" (phonetasks.go).
	Send bool `json:"send,omitempty"`
}

// ScheduleChange is what a new schedule is made of, or what changes in one:
// nil leaves it as it is.
type ScheduleChange struct {
	Text    *string `json:"text"`
	Kind    *string `json:"kind"`
	At      *string `json:"at"`
	Every   *int    `json:"every"`
	Pause   *int    `json:"pause"`
	Cron    *string `json:"cron"`
	Zone    *string `json:"zone"`
	Enabled *bool   `json:"enabled"`
	Send    *bool   `json:"send"`
}

// ScheduleRun is how the last task of a schedule stands.
type ScheduleRun struct {
	Task string  `json:"task"`
	How  string  `json:"how"`
	At   string  `json:"at"`
	Cost float64 `json:"cost"`
}

// ScheduleView is a schedule as the page and the Lead see it.
type ScheduleView struct {
	Schedule
	When string       `json:"when"`
	Run  *ScheduleRun `json:"run,omitempty"`
	// Note says why nothing starts now, in plain words.
	Note string `json:"note,omitempty"`
}

type scheduleFile struct {
	Next      int         `json:"next"` // the number of the last id
	Schedules []*Schedule `json:"schedules"`
}

func schedulePath(dir string) string { return filepath.Join(dir, "schedules.json") }

func readSchedules(dir string) (scheduleFile, bool, error) {
	var s scheduleFile
	ok, err := store.ReadJSON(schedulePath(dir), &s)
	if err != nil {
		err = fmt.Errorf("%s is damaged: %w", schedulePath(dir), err)
	}
	return s, ok, err
}

func (f *Factory) saveSchedules() error {
	if f.shut {
		return nil
	}
	if err := store.WriteJSON(schedulePath(f.dir), f.sched); err != nil {
		f.log.add(Event{Kind: "error", Text: "The schedules could not be saved: " + err.Error()})
		return fmt.Errorf("The schedules could not be saved: %w", err)
	}
	f.changed()
	return nil
}

// SwitchOffSchedules switches off the schedules of a team just restored, so
// that two copies of one team do not both run them. It names those that were on.
func SwitchOffSchedules(project string) (off []string, err error) {
	dir := StateDir(project)
	file, _, err := readSchedules(dir)
	if err != nil {
		return nil, err
	}
	for _, s := range file.Schedules {
		if s.Enabled {
			s.Enabled, s.Restored = false, true
			off = append(off, s.ID)
		}
	}
	if len(off) == 0 {
		return nil, nil
	}
	return off, store.WriteJSON(schedulePath(dir), file)
}

// line is the schedule's times as a cron line; nil for "all the time".
func (s *Schedule) line() (*cronLine, error) {
	switch s.Kind {
	case EveryDay, Weekdays:
		t, err := time.Parse("15:04", s.At)
		if err != nil {
			return nil, fmt.Errorf("%q is not a time of day. Write it as 08:00.", s.At)
		}
		days := "*"
		if s.Kind == Weekdays {
			days = "1-5"
		}
		return parseCron(fmt.Sprintf("%d %d * * %s", t.Minute(), t.Hour(), days))
	case EveryHours:
		if s.Every < 1 || s.Every > 24*366 {
			return nil, errors.New("Say every how many hours, 1 or more.")
		}
		return &cronLine{every: time.Duration(s.Every) * time.Hour}, nil
	case CronTime:
		return parseCron(s.Cron)
	case AllTheTime:
		if s.Pause < 1 || s.Pause > 366*24*60 {
			return nil, errors.New("Say how long the pause is, 1 minute or more.")
		}
		return nil, nil
	}
	return nil, fmt.Errorf("A schedule runs daily, weekdays, every n hours, always or as a cron line, not %q.", s.Kind)
}

func (s *Schedule) location() *time.Location {
	if z, err := time.LoadLocation(s.Zone); err == nil {
		return z
	}
	return time.Local
}

// nextAfter is the clock's next time after now. A line of "every so long"
// keeps to the times it started with: prev is the last of them.
func (s *Schedule) nextAfter(prev, now time.Time) string {
	c, err := s.line()
	if err != nil || c == nil {
		return utcText(now)
	}
	if c.every > 0 {
		if prev.IsZero() {
			return utcText(now.Add(c.every))
		}
		return utcText(prev.Add((now.Sub(prev)/c.every + 1) * c.every))
	}
	return utcText(c.next(now, s.location()))
}

func utcText(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func parsed(at string) time.Time {
	t, _ := time.Parse(time.RFC3339, at)
	return t
}

// words says when the schedule runs.
func (s *Schedule) words() string {
	switch s.Kind {
	case EveryDay:
		return "Every day at " + s.At
	case Weekdays:
		return "Weekdays at " + s.At
	case EveryHours:
		if s.Every == 1 {
			return "Every hour"
		}
		return fmt.Sprintf("Every %d hours", s.Every)
	case AllTheTime:
		return fmt.Sprintf("All the time, %d min after the last task ended", s.Pause)
	}
	return "Cron " + s.Cron
}

// apply puts a change on a copy of s and checks it; f.mu is held.
func (f *Factory) apply(s Schedule, in ScheduleChange) (*Schedule, error) {
	old := s
	set := func(to *string, v *string) {
		if v != nil {
			*to = strings.TrimSpace(*v)
		}
	}
	set(&s.Text, in.Text)
	set(&s.Kind, in.Kind)
	set(&s.At, in.At)
	set(&s.Cron, in.Cron)
	set(&s.Zone, in.Zone)
	if in.Every != nil {
		s.Every = *in.Every
	}
	if in.Pause != nil {
		s.Pause = *in.Pause
	}
	if in.Enabled != nil {
		s.Enabled = *in.Enabled
	}
	if in.Send != nil {
		s.Send = *in.Send
	}
	if s.Text == "" {
		return nil, errors.New("Write what the task is.")
	}
	if s.Zone == "" {
		s.Zone = f.ownerZone()
	}
	if _, err := time.LoadLocation(s.Zone); err != nil || s.Zone == "Local" {
		return nil, fmt.Errorf("There is no time zone %q. Write one such as Europe/Berlin.", s.Zone)
	}
	if _, err := s.line(); err != nil {
		return nil, err
	}
	on := s.Enabled && !old.Enabled
	if s.Kind == AllTheTime && s.Enabled && (on || old.Kind != AllTheTime) && f.st.Config.spendLimit() == 0 {
		return nil, errors.New("\"All the time\" needs a daily spend limit, or it spends without end. Set one in Settings, Spend, then switch it on.")
	}
	if on {
		s.Failed, s.Restored = nil, false
	}
	if on || s.Kind != old.Kind || s.At != old.At || s.Every != old.Every || s.Pause != old.Pause || s.Cron != old.Cron || s.Zone != old.Zone {
		s.Skipped = ""
		if now := scheduleNow(); s.Kind == AllTheTime {
			s.Next = utcText(now)
		} else {
			s.Next = s.nextAfter(time.Time{}, now)
		}
	}
	return &s, nil
}

func (f *Factory) schedule(id string) (int, *Schedule, error) {
	for i, s := range f.sched.Schedules {
		if strings.EqualFold(s.ID, strings.TrimSpace(id)) {
			return i, s, nil
		}
	}
	return 0, nil, fmt.Errorf("There is no schedule %s.", id)
}

// Schedules are the team's schedules, in the order they were made.
func (f *Factory) Schedules() []ScheduleView {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []ScheduleView{}
	for _, s := range f.sched.Schedules {
		out = append(out, f.viewSchedule(s))
	}
	return out
}

// AddSchedule makes a schedule; it is on unless the change says not.
func (f *Factory) AddSchedule(in ScheduleChange) (ScheduleView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if in.Enabled == nil {
		on := true
		in.Enabled = &on
	}
	s, err := f.apply(Schedule{}, in)
	if err != nil {
		return ScheduleView{}, err
	}
	f.sched.Next++
	s.ID = "SC-" + strconv.Itoa(f.sched.Next)
	f.sched.Schedules = append(f.sched.Schedules, s)
	return f.viewSchedule(s), f.saveSchedules()
}

// ChangeSchedule changes a schedule, or switches it on or off.
func (f *Factory) ChangeSchedule(id string, in ScheduleChange) (ScheduleView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, old, err := f.schedule(id)
	if err != nil {
		return ScheduleView{}, err
	}
	s, err := f.apply(*old, in)
	if err != nil {
		return ScheduleView{}, err
	}
	f.sched.Schedules[i] = s
	if s.Enabled && !old.Enabled {
		f.dropScheduleCards(s.ID)
	}
	return f.viewSchedule(s), f.saveSchedules()
}

// RemoveSchedule takes a schedule away. Its tasks stay.
func (f *Factory) RemoveSchedule(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, s, err := f.schedule(id)
	if err != nil {
		return err
	}
	f.sched.Schedules = append(f.sched.Schedules[:i], f.sched.Schedules[i+1:]...)
	f.dropScheduleCards(s.ID)
	return f.saveSchedules()
}

// RunSchedule opens a task of the schedule now, unless one is still open.
func (f *Factory) RunSchedule(id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, s, err := f.schedule(id)
	if err != nil {
		return "", err
	}
	if f.shut || f.isClosed() {
		return "", errors.New("the factory is stopping")
	}
	f.settle(s)
	if it := f.openRun(s.ID); it != nil {
		return "", fmt.Errorf("%s is still open, so %s starts no second task.", it.ID, s.ID)
	}
	task := f.startRun(s, "")
	return task, f.saveSchedules()
}

// openRun is the schedule's task that is not finished yet, or nil. One that
// stopped on an error does not count: it failed.
func (f *Factory) openRun(id string) *Item {
	var out *Item
	for _, it := range f.items {
		if it.Schedule == id && isTask(it) && it.Lane != LaneDone && (it.Lane != LaneStopped || it.Ended == "" && !it.Failed) {
			if out == nil || idNum(it.ID) < idNum(out.ID) {
				out = it
			}
		}
	}
	return out
}

// startRun opens the schedule's task, in line like the owner's own. due is
// the clock's time it is for, "" for one asked by hand. f.mu is held.
func (f *Factory) startRun(s *Schedule, due string) string {
	title, _, _ := strings.Cut(s.Text, "\n")
	s.Last = f.openTask(LaneWaiting, s.Text, title, "rig-roll", nil, nil, func(it *Item) {
		it.Schedule, it.Due = s.ID, due
	})
	s.Skipped = ""
	return s.Last
}

// settle counts how the last task ended: three failed runs in a row switch
// the schedule off, with a card that says why. It says if s changed.
func (f *Factory) settle(s *Schedule) bool {
	if s.Last == "" {
		return false
	}
	it := f.find(s.Last)
	switch {
	case it == nil:
	case it.Lane == LaneDone && it.Ended != EndClosed && it.Ended != EndRefused && it.Ended != EndNotMerged:
		if len(s.Failed) > 0 {
			s.Failed = nil
			return true
		}
	case it.Lane == LaneStopped && it.Failed && !inList(s.Failed, it.ID):
		s.Failed = append(s.Failed, it.ID)
		if len(s.Failed) >= failsForOff && s.Enabled {
			s.Enabled = false
			f.scheduleCard(s)
		}
		return true
	}
	return false
}

// scheduleCard tells the owner why a schedule is off.
func (f *Factory) scheduleCard(s *Schedule) {
	id := f.nextID("C")
	it := &Item{ID: id, Kind: "team", Member: f.def.Foreman, Title: "Schedule " + s.ID + " is switched off", State: "open", Created: now()}
	d := &Decision{Kind: "schedule", Args: s.ID, Question: fmt.Sprintf("Schedule %s failed %d times in a row, so it is switched off. Switch it on again?", s.ID, len(s.Failed))}
	for _, task := range s.Failed {
		if t := f.find(task); t != nil {
			d.Evidence = append(d.Evidence, ClipRunes(task+": "+t.Summary, 300))
		}
	}
	d.Evidence = append(d.Evidence, "The task: "+ClipRunes(s.Text, 200), "Yes switches it on again. No leaves it off; you can switch it on in Settings, Schedules.")
	it.Blocks = []Block{{Who: "rig-roll", To: "you", Text: d.Question, At: now()}}
	f.items[id] = it
	f.raiseCard(it, d)
}

// dropScheduleCards withdraws the open cards of a schedule.
func (f *Factory) dropScheduleCards(id string) {
	for _, it := range f.items {
		if d := it.pending(); d != nil && d.Kind == "schedule" && d.Args == id {
			d.Withdrawn, d.Used = true, true
			f.setState(it, "done")
			f.saveItem(it)
		}
	}
}

// scheduleAnswer carries out the owner's answer on a schedule's card.
func (f *Factory) scheduleAnswer(id, answer string) error {
	if answer == "other" {
		return errors.New("Answer this card with Yes or No.")
	}
	i, old, err := f.schedule(id)
	if err != nil || answer == "no" {
		return nil // a removed schedule has nothing to switch on
	}
	on := true
	s, err := f.apply(*old, ScheduleChange{Enabled: &on})
	if err != nil {
		return err
	}
	f.sched.Schedules[i] = s
	return f.saveSchedules()
}

// runsAlways is when an "all the time" schedule opens its next task, once
// none is open: the pause after the last one ended, not before it was on.
func (f *Factory) runsAlways(s *Schedule) time.Time {
	due := parsed(s.Next)
	if it := f.find(s.Last); it != nil {
		if end := parsed(it.LaneAt).Add(time.Duration(s.Pause) * time.Minute); end.After(due) {
			return end
		}
	}
	return due
}

// tickSchedules opens the tasks whose time has come. A time missed while
// rig-roll was off or the computer slept runs once. f.mu is held.
func (f *Factory) tickSchedules() {
	if f.shut || f.isClosed() || f.st.Held || f.st.Pause != nil {
		return
	}
	now, changed := scheduleNow(), false
	for _, s := range f.sched.Schedules {
		changed = f.settle(s) || changed
		if !s.Enabled {
			continue
		}
		due := parsed(s.Next)
		if s.Kind == AllTheTime {
			if f.openRun(s.ID) != nil || f.st.Config.spendLimit() == 0 || f.overLimit() {
				continue
			}
			due = f.runsAlways(s)
		}
		if due.IsZero() || now.Before(due) {
			continue
		}
		at := utcText(due)
		if s.Kind != AllTheTime {
			s.Next, changed = s.nextAfter(due, now), true
		}
		had := ""
		for _, it := range f.items {
			if it.Schedule == s.ID && it.Due == at {
				had = it.ID // opened before a stop cut the save short
			}
		}
		switch {
		case had != "":
			s.Last = had
		case f.openRun(s.ID) != nil:
			s.Skipped = at
		default:
			f.startRun(s, at)
		}
		changed = true
	}
	if changed {
		f.saveSchedules()
	}
}

func (f *Factory) viewSchedule(s *Schedule) ScheduleView {
	v := ScheduleView{Schedule: *s, When: s.words()}
	if it := f.find(s.Last); it != nil {
		r := &ScheduleRun{Task: it.ID, At: it.LaneAt, Cost: it.Cost}
		switch {
		case it.Lane == LaneDone && it.Ended == EndClosed:
			r.How = "closed"
		case it.Lane == LaneDone && (it.Ended == EndRefused || it.Ended == EndNotMerged):
			r.How = "done, not merged"
		case it.Lane == LaneDone:
			r.How = "done"
		case it.Lane == LaneStopped && it.Failed:
			r.How = "failed"
		case it.Lane == LaneStopped:
			r.How = "stopped"
		case it.ownerPending() != nil:
			r.How = "waiting on you"
		default:
			r.How = "open"
		}
		v.Run = r
	}
	open := f.openRun(s.ID)
	switch {
	case !s.Enabled && len(s.Failed) >= failsForOff:
		v.Note = fmt.Sprintf("Switched off after %d runs in a row failed.", len(s.Failed))
	case !s.Enabled && s.Restored:
		v.Note = "Switched off when the team was restored from a save, so that two copies do not both run it."
	case open != nil:
		v.Note = open.ID + " is still open, so no second task starts."
	case !s.Enabled:
	case s.Kind == AllTheTime && f.st.Config.spendLimit() == 0:
		v.Note = "Held: there is no daily spend limit. Set one in Settings, Spend."
	case s.Kind == AllTheTime && f.overLimit():
		v.Note = "Held: today's spend limit is reached."
	}
	// Next is shown only when the clock will open a task then.
	switch {
	case !s.Enabled || s.Kind == AllTheTime && (open != nil || v.Note != ""):
		v.Next = ""
	case s.Kind == AllTheTime:
		v.Next = utcText(f.runsAlways(s))
	}
	return v
}

// SeenZone keeps the time zone of the owner's browser, for schedules made
// without one: a server often runs on another zone.
func (f *Factory) SeenZone(zone string) {
	if _, err := time.LoadLocation(zone); err != nil || zone == "" || zone == "Local" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.st.OwnerZone != zone {
		f.st.OwnerZone = zone
		f.saveState()
	}
}

// ownerZone is the zone a schedule gets when none is named. f.mu is held.
func (f *Factory) ownerZone() string {
	if f.st.OwnerZone != "" {
		return f.st.OwnerZone
	}
	return computerZone()
}

// computerZone is the name of this computer's time zone, UTC when it has none.
func computerZone() string {
	names := []string{os.Getenv("TZ")}
	if to, err := os.Readlink("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(to, "zoneinfo/"); ok {
			names = append(names, name)
		}
	}
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		names = append(names, strings.TrimSpace(string(b)))
	}
	for _, n := range names {
		if _, err := time.LoadLocation(n); err == nil && n != "" && n != "Local" {
			return n
		}
	}
	return "UTC"
}

// ImportSchedules makes the schedules of an imported folder's cron
// automations, all switched off. It keeps schedules the project has already,
// and answers with notes for the owner.
func ImportSchedules(project string, crons []ofs.Cron) []string {
	f := &Factory{dir: filepath.Join(project, ".rig-roll")}
	if _, have, err := readSchedules(f.dir); have || err != nil || len(crons) == 0 {
		return nil
	}
	var notes []string
	off := false
	for _, c := range crons {
		in := ScheduleChange{Text: &c.Text, Kind: &c.Kind, At: &c.At, Every: &c.Every, Pause: &c.Pause, Cron: &c.Line, Zone: &c.Zone, Enabled: &off}
		kind, zone := CronTime, "UTC" // the spec reads cron as UTC
		if c.Kind == "" {
			in.Kind = &kind
		}
		if c.Zone == "" {
			in.Zone = &zone
		}
		if *in.Kind != CronTime {
			in.Cron = nil // the line only says it again, for other readers
		}
		s, err := f.apply(Schedule{}, in)
		if err != nil {
			notes = append(notes, fmt.Sprintf("The automation %s did not become a schedule: %v", c.Automation, err))
			continue
		}
		f.sched.Next++
		s.ID = "SC-" + strconv.Itoa(f.sched.Next)
		f.sched.Schedules = append(f.sched.Schedules, s)
	}
	n := len(f.sched.Schedules)
	if n == 0 {
		return notes
	}
	if err := store.WriteJSON(schedulePath(f.dir), f.sched); err != nil {
		return append(notes, fmt.Sprintf("The folder's schedules could not be saved: %v.", err))
	}
	return append(notes, fmt.Sprintf("%d schedule%s came with the folder, switched off. Switch on the ones you want in Settings, Schedules.", n, plural(n)))
}

// ExportSchedules writes the project's schedules into the exported folder
// dir as cron automations. A project that never had any keeps the folder's
// own automations.
func ExportSchedules(project, dir string) error {
	file, have, err := readSchedules(filepath.Join(project, ".rig-roll"))
	if err != nil || !have {
		return err
	}
	var crons []ofs.Cron
	for _, s := range file.Schedules {
		c := ofs.Cron{Automation: "schedule-" + strings.ToLower(s.ID), Text: s.Text, Line: s.Cron, Zone: s.Zone, Kind: s.Kind, At: s.At, Every: s.Every, Pause: s.Pause}
		switch s.Kind {
		case EveryDay, Weekdays:
			t, _ := time.Parse("15:04", s.At)
			c.Line = fmt.Sprintf("%d %d * * *", t.Minute(), t.Hour())
			if s.Kind == Weekdays {
				c.Line = fmt.Sprintf("%d %d * * 1-5", t.Minute(), t.Hour())
			}
		case EveryHours:
			c.Line = fmt.Sprintf("@every %dh", s.Every)
		case AllTheTime:
			c.Line = fmt.Sprintf("@every %dm", s.Pause)
		}
		crons = append(crons, c)
	}
	return ofs.WriteCrons(dir, crons)
}
