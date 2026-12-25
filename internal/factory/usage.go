package factory

import (
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/usage"
)

// What the team used, read from its session files (the analytics design,
// §6). Spend has one meaning everywhere: every request Pi made, by the time
// it was made. A task's cost is that of the conversations that carry its
// id; the Lead's own chat belongs to no single task.

// AnalyticsPage is the team view of the Analytics page.
type AnalyticsPage struct {
	Period string `json:"period"`
	Day    string `json:"day,omitempty"` // one day, 2026-12-23, instead of the period
	// Read of Total conversations are in the figures; the rest are still
	// being read.
	Read  int `json:"read"`
	Total int `json:"total"`

	Spend     float64 `json:"spend"`
	Requests  int     `json:"requests"`
	Cached    float64 `json:"cached"` // the share of the tokens sent that came from the cache
	Merged    int     `json:"merged"`
	PerMerged float64 `json:"perMerged"`

	Hourly bool        `json:"hourly"` // the bars are hours, not days
	Bars   []UsageBar  `json:"bars"`
	Seats  []UsageSeat `json:"seats"`
	Tasks  []UsageTask `json:"tasks"` // the ten with the most spend
	Tools  []UsageTool `json:"tools"` // most called first
	Flow   *FlowPage   `json:"flow,omitempty"`
}

// UsageBar is the spend of one hour or day, by seat.
type UsageBar struct {
	At    int64              `json:"at"` // its start, ms
	Seats map[string]float64 `json:"seats"`
}

// UsageSeat is one seat's part. Active is its copies that run now, whatever
// the period.
type UsageSeat struct {
	Seat   string  `json:"seat"` // "" for sessions of no seat of the team
	Name   string  `json:"name"`
	Spend  float64 `json:"spend"`
	Cached float64 `json:"cached"`
	// HandoverAt is the seat's fresh-start number; 0 is never.
	HandoverAt int          `json:"handoverTokens"`
	Active     []UsageAlive `json:"active"`
}

// UsageAlive is a copy whose Pi runs.
type UsageAlive struct {
	Copy    string `json:"copy"`
	Task    string `json:"task,omitempty"`
	Conv    string `json:"conv"`
	Context int    `json:"context"`
}

// UsageTask is one task's spend.
type UsageTask struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Spend    float64 `json:"spend"`
	SentBack int     `json:"sentBack"` // how often it went back to a stage
}

// UsageTool counts one tool's results.
type UsageTool struct {
	Name   string `json:"name"`
	Calls  int    `json:"calls"`
	Failed int    `json:"failed"`
}

// UsageConv is one conversation in a seat's list.
type UsageConv struct {
	ID       string  `json:"id"`
	Task     string  `json:"task,omitempty"`
	Title    string  `json:"title,omitempty"`
	N        int     `json:"n"` // how many fresh starts came before it
	From     int64   `json:"from"`
	To       int64   `json:"to"`
	Cost     float64 `json:"cost"`
	Requests int     `json:"requests"`
	Context  int     `json:"context"`        // at its last request
	Peak     int     `json:"peak"`           // the most it held
	Copy     string  `json:"copy,omitempty"` // the copy that is on it now
}

// usageWait is how long a page waits for files that are new or changed. The
// figures that are ready are given then.
const usageWait = 1500 * time.Millisecond

// costWait is the same where a cost is written down once (Results, a
// retro): it waits for all of them, within reason.
const costWait = 20 * time.Second

// usageArchive holds the figures of the session files the sweep deleted.
const usageArchive = "usage-archive"

func (f *Factory) usageDirs() {
	f.usage.Dir, f.usage.Removed = filepath.Join(f.dir, "sessions"), filepath.Join(f.dir, usageArchive)
}

func (f *Factory) sessions(wait time.Duration) ([]*usage.Session, int, int) {
	f.usageOnce.Do(f.usageDirs)
	return f.usage.Sessions(wait)
}

var copyRE = regexp.MustCompile(`^\d+$`)
var taskIDRE = regexp.MustCompile(`^[A-Z]-\d+$`)

// owners tells whose a session is by its id: <factory>-<seat>, then the
// task or, for a copy's scratch line, its number, then .<n> after n fresh
// starts. seat is "" for a session of no seat known.
func (f *Factory) owners() func(id string) (seat, task string, n int) {
	f.mu.Lock()
	var seats []string
	for s := range f.def.Workers {
		seats = append(seats, s)
	}
	for s := range f.st.Members {
		if _, ok := f.def.Workers[s]; !ok {
			seats = append(seats, s) // a seat that was removed
		}
	}
	f.mu.Unlock()
	// The longest name first: "qa-lead" before "qa".
	sort.Slice(seats, func(i, j int) bool {
		return len(seats[i]) > len(seats[j]) || len(seats[i]) == len(seats[j]) && seats[i] < seats[j]
	})
	return func(id string) (string, string, int) {
		rest, ok := strings.CutPrefix(id, f.ID+"-")
		if !ok {
			return "", "", 0
		}
		n := 0
		if i := strings.LastIndex(rest, "."); i >= 0 {
			if v, err := strconv.Atoi(rest[i+1:]); err == nil {
				rest, n = rest[:i], v
			}
		}
		for _, s := range seats {
			if rest == s {
				return s, "", n
			}
			if tail, ok := strings.CutPrefix(rest, s+"-"); ok {
				if taskIDRE.MatchString(tail) {
					return s, tail, n
				}
				if copyRE.MatchString(tail) {
					return s, "", n
				}
			}
		}
		return "", "", 0
	}
}

// taskCosts is what each task cost, from its conversations. Nil when the
// team has no session with a cost: then the costs kept with the tasks stand.
func (f *Factory) taskCosts() map[string]float64 {
	all, _, _ := f.sessions(costWait)
	whose := f.owners()
	var out map[string]float64
	for _, s := range all {
		if s.Cost == 0 {
			continue
		}
		if out == nil {
			out = map[string]float64{}
		}
		if _, task, _ := whose(s.ID); task != "" {
			out[task] += s.Cost
		}
	}
	return out
}

// spendBetween is the team's spend from since to at; ok is false when there
// is no session with a cost.
func (f *Factory) spendBetween(since, at time.Time) (spend float64, ok bool) {
	all, _, _ := f.sessions(costWait)
	for _, s := range all {
		ok = ok || s.Cost > 0
		for _, u := range s.Spends {
			if !u.At.Before(since) && !u.At.After(at) {
				spend += u.Cost
			}
		}
	}
	return spend, ok
}

// flowSpent puts the team's real spend in a flow window's figures.
func (f *Factory) flowSpent(p FlowPage, since, at time.Time) FlowPage {
	if spend, ok := f.spendBetween(since, at); ok {
		p.Spend, p.PerMerged = round2(spend), 0
		if p.Merged > 0 {
			p.PerMerged = round2(spend / float64(p.Merged))
		}
	}
	return p
}

// alive is the copies whose Pi runs, by seat.
func (f *Factory) alive() map[string][]UsageAlive {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string][]UsageAlive{}
	for _, m := range f.members {
		c := f.copyInfo(m)
		if !c.Running {
			continue
		}
		m.mu.Lock()
		n := m.ctx.Tokens
		m.mu.Unlock()
		out[m.Name] = append(out[m.Name], UsageAlive{Copy: c.DisplayName, Task: c.Task, Conv: c.Session, Context: n})
	}
	return out
}

// window is the time a period or a day covers; end is now, or the day's.
func window(period, day string, at time.Time) (since, end time.Time, name string) {
	if d, err := time.ParseInLocation("2006-01-02", day, time.Local); err == nil {
		end = d.AddDate(0, 0, 1).Add(-time.Nanosecond)
		if end.After(at) {
			end = at
		}
		return d, end, day
	}
	return flowSince(period, at), at, ""
}

// Analytics gives the team view for a period (today, 7d or all), or for one
// day written 2026-12-23.
func (f *Factory) Analytics(period, day string) AnalyticsPage {
	period = FlowPeriod(period)
	at := flowNow()
	since, end, day := window(period, day, at)
	p := AnalyticsPage{Period: period, Day: day, Hourly: day != "" || period == FlowToday, Bars: []UsageBar{}, Tasks: []UsageTask{}, Tools: []UsageTool{}}
	all, read, total := f.sessions(usageWait)
	p.Read, p.Total = read, total
	whose, alive := f.owners(), f.alive()
	f.loadArchive()

	seats, order := map[string]*UsageSeat{}, []string{}
	seat := func(name string) *UsageSeat {
		if seats[name] == nil {
			seats[name] = &UsageSeat{Seat: name, Active: []UsageAlive{}}
			order = append(order, name)
		}
		return seats[name]
	}
	f.mu.Lock()
	titles, back := map[string]string{}, map[string]int{}
	for _, it := range f.withArchived() {
		titles[it.ID] = it.Title
		if it.Run != nil {
			back[it.ID] = f.sentBack(it.Run.Log)
		} else if it.Result != nil && it.Result.SentBack != nil {
			back[it.ID] = *it.Result.SentBack
		}
	}
	for _, r := range f.roles {
		seat(r.Name).Active = append([]UsageAlive{}, alive[r.Name]...)
	}
	f.mu.Unlock()

	bars := map[int64]map[string]float64{}
	sent, cached := map[string]int{}, map[string]int{}
	tasks, tools := map[string]float64{}, map[string]*UsageTool{}
	in := func(t time.Time) bool { return !t.Before(since) && !t.After(end) }
	sentAll, cachedAll := 0, 0
	for _, s := range all {
		name, task, _ := whose(s.ID)
		for _, u := range s.Spends {
			if !in(u.At) {
				continue
			}
			p.Spend += u.Cost
			seat(name).Spend += u.Cost
			sent[name] += u.Context
			cached[name] += u.CacheRead
			sentAll += u.Context
			cachedAll += u.CacheRead
			if u.Request {
				p.Requests++
			}
			if task != "" {
				tasks[task] += u.Cost
			}
			k := barStart(u.At, p.Hourly).UnixMilli()
			if bars[k] == nil {
				bars[k] = map[string]float64{}
			}
			bars[k][name] += u.Cost
		}
		for _, r := range s.Results {
			if !in(r.At) {
				continue
			}
			if tools[r.Tool] == nil {
				tools[r.Tool] = &UsageTool{Name: r.Tool}
			}
			tools[r.Tool].Calls++
			if r.Failed {
				tools[r.Tool].Failed++
			}
		}
	}

	for _, name := range order {
		s := seats[name]
		s.Name = "Other"
		if name != "" {
			f.mu.Lock()
			s.Name = f.memberName(name)
			s.HandoverAt = f.st.Members[name].handoverAt()
			f.mu.Unlock()
		}
		s.Cached = share(cached[name], sent[name])
		p.Seats = append(p.Seats, *s)
	}
	p.Cached = share(cachedAll, sentAll)
	p.Bars = fillBars(bars, p.Hourly, since)
	for id, c := range tasks {
		p.Tasks = append(p.Tasks, UsageTask{id, titles[id], c, back[id]})
	}
	sort.Slice(p.Tasks, func(i, j int) bool {
		a, b := p.Tasks[i], p.Tasks[j]
		return a.Spend > b.Spend || a.Spend == b.Spend && idNum(a.ID) < idNum(b.ID)
	})
	p.Tasks = p.Tasks[:min(10, len(p.Tasks))]
	for _, t := range tools {
		p.Tools = append(p.Tools, *t)
	}
	sort.Slice(p.Tools, func(i, j int) bool {
		a, b := p.Tools[i], p.Tools[j]
		return a.Calls > b.Calls || a.Calls == b.Calls && a.Name < b.Name
	})

	lanes, moves, list := f.flowInputs()
	fl := flowBetween(lanes, since, end, moves, list)
	fl.Period = period
	p.Flow, p.Merged = &fl, fl.Merged
	if p.Merged > 0 {
		p.PerMerged = p.Spend / float64(p.Merged)
	}
	return p
}

func share(part, whole int) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole)
}

func barStart(t time.Time, hourly bool) time.Time {
	t = t.Local()
	h := 0
	if hourly {
		h = t.Hour()
	}
	return time.Date(t.Year(), t.Month(), t.Day(), h, 0, 0, 0, time.Local)
}

// fillBars puts the bars in order, with an empty one where nothing was
// spent: all 24 hours of a day, or every day from the first to the last.
func fillBars(bars map[int64]map[string]float64, hourly bool, since time.Time) []UsageBar {
	out := []UsageBar{}
	put := func(t time.Time) {
		b := UsageBar{At: t.UnixMilli(), Seats: bars[t.UnixMilli()]}
		if b.Seats == nil {
			b.Seats = map[string]float64{}
		}
		out = append(out, b)
	}
	if hourly {
		for h := 0; h < 24; h++ {
			put(time.Date(since.Year(), since.Month(), since.Day(), h, 0, 0, 0, time.Local))
		}
		return out
	}
	if len(bars) == 0 {
		return out
	}
	var first, last int64
	for k := range bars {
		if first == 0 || k < first {
			first = k
		}
		last = max(last, k)
	}
	for t := time.UnixMilli(first); t.UnixMilli() <= last; t = t.AddDate(0, 0, 1) {
		put(t)
	}
	return out
}

// UsageConvs lists a seat's conversations, the one used last first.
func (f *Factory) UsageConvs(seat string) []UsageConv {
	all, _, _ := f.sessions(usageWait)
	whose := f.owners()
	on := map[string]string{}
	for _, cs := range f.alive() {
		for _, c := range cs {
			on[c.Conv] = c.Copy
		}
	}
	out := []UsageConv{}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range all {
		name, task, n := whose(s.ID)
		if name != seat || s.Requests == 0 {
			continue
		}
		c := UsageConv{ID: s.ID, Task: task, N: n, From: s.First.UnixMilli(), To: s.Last.UnixMilli(), Cost: s.Cost, Requests: s.Requests, Context: s.Context, Peak: s.Peak, Copy: on[s.ID]}
		if it := f.find(task); it != nil {
			c.Title = it.Title
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].To > out[j].To || out[i].To == out[j].To && out[i].ID > out[j].ID })
	return out
}

// Conversation reads one of the team's conversations in full.
func (f *Factory) Conversation(id string) (*usage.Conv, error) {
	f.usageOnce.Do(f.usageDirs)
	return f.usage.Conversation(id)
}
