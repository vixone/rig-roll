package factory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// The Flow page (T-132, slice F1 of the flow design, §4): where tasks
// stand, for how long, and what each seat costs. Everything is computed on
// each read from the moves log and the task files; nothing new is stored.

// Flow periods.
const (
	FlowToday = "today"
	FlowWeek  = "7d"
	FlowAll   = "all"
)

// FlowPage is every figure of the Flow page for one period.
type FlowPage struct {
	Period string `json:"period"` // today | 7d | all
	Since  string `json:"since,omitempty"`
	// Tiles. Merged counts tasks merged in the period; ToMerge is the
	// median seconds from the owner's request to the merge; WorkShare is
	// the share of lane time in the stages' own lanes of the tasks
	// that ended in the period; PerMerged is their task spend over
	// the tasks merged.
	Merged    int     `json:"merged"`
	Ended     int     `json:"ended"`
	ToMerge   float64 `json:"toMerge"`
	WorkShare float64 `json:"workShare"`
	Spend     float64 `json:"spend"`
	PerMerged float64 `json:"perMerged"`
	// Lanes is one row per lane in the board's order (Backlog, Done and
	// Stopped are not rows). Amber is the lane with the largest total, "" when
	// no lane has any time.
	Lanes []FlowLane `json:"lanes"`
	Amber string     `json:"amber"`
	// SentBack counts the moves from a review or the merge back to an
	// implement stage in the period;
	// CheckFailed the tasks whose last check failed in it.
	SentBack    []FlowBack `json:"sentBack"`
	CheckFailed int        `json:"checkFailed"`
	// Seats is the spend of each seat over all time (it is not kept per
	// period), with that spend over every merged task.
	Seats       []FlowSeat `json:"seats"`
	MergedEver  int        `json:"mergedEver"`
	SeatsPeriod string     `json:"seatsPeriod"` // always "all time"
	// Longest is the open tasks standing longest in their lane now.
	Longest []FlowStand `json:"longest"`
}

// FlowLane is one row of the lane table. Seconds: Median and Under90 are
// over the stays that ended in the period; Total is the time of every stay
// inside the period, the open ones up to now.
type FlowLane struct {
	LaneID  string  `json:"lane"`
	Name    string  `json:"name"`
	Now     int     `json:"now"`
	Oldest  string  `json:"oldest,omitempty"`
	OldestS float64 `json:"oldestSeconds,omitempty"`
	Stays   int     `json:"stays"`
	Median  float64 `json:"median"`
	Under90 float64 `json:"under90"`
	Total   float64 `json:"total"`
}

// FlowBack is one kind of move back to an implement stage; the names are
// for the page.
type FlowBack struct {
	From     string `json:"from"`
	To       string `json:"to"`
	FromName string `json:"fromName"`
	ToName   string `json:"toName"`
	Count    int    `json:"count"`
	Worst    string `json:"worst,omitempty"` // the task sent back most
	Times    int    `json:"times,omitempty"` // how often it was
}

// FlowSeat is one seat's spend over all time.
type FlowSeat struct {
	Seat      string  `json:"seat"`
	Name      string  `json:"name"`
	Cost      float64 `json:"cost"`
	PerMerged float64 `json:"perMerged"`
}

// FlowStand is an open task and how long it has stood in its lane.
type FlowStand struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	LaneID  string  `json:"lane"`
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
}

// flowNow is the clock of the Flow page; tests set it.
var flowNow = time.Now

// FlowPeriod gives the period a word names; a bad or empty one is all.
func FlowPeriod(p string) string {
	switch p {
	case FlowToday, FlowWeek:
		return p
	}
	return FlowAll
}

// flowSince is where a period starts; zero for all.
func flowSince(period string, at time.Time) time.Time {
	switch period {
	case FlowToday:
		l := at.Local()
		return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.Local)
	case FlowWeek:
		return at.Add(-7 * 24 * time.Hour)
	}
	return time.Time{}
}

// flowTask is what the Flow page needs of one task, copied under f.mu.
type flowTask struct {
	id, title, lane, laneAt string
	ended                   string // Result.Ended, "" while open
	seconds, cost           float64
	merged                  bool
	checkAt                 string
	checkOK                 bool
	checked                 bool
}

// flowStay is one stay of a task in a lane.
type flowStay struct {
	task, lane string
	from, to   time.Time
	open       bool
}

// Flow gives the Flow page's figures for a period: today, 7d or all.
func (f *Factory) Flow(period string) FlowPage {
	period = FlowPeriod(period)
	at := flowNow()
	lanes, moves, tasks := f.flowInputs()
	type seat struct {
		role, name string
		cost       float64
	}
	var seats []seat
	f.mu.Lock()
	for name, ms := range f.st.Members {
		if ms != nil && ms.Cost > 0 {
			seats = append(seats, seat{name, f.memberName(name), ms.Cost})
		}
	}
	f.mu.Unlock()
	// One order each time: of two tasks as old as each other, the page names
	// the same one on every look.
	sort.Slice(tasks, func(i, j int) bool { return idNum(tasks[i].id) < idNum(tasks[j].id) })
	p := f.flowSpent(flowOf(lanes, period, at, moves, tasks), flowSince(period, at), at)
	for _, s := range seats {
		row := FlowSeat{Seat: s.role, Name: s.name, Cost: round2(s.cost)}
		if p.MergedEver > 0 {
			row.PerMerged = round2(s.cost / float64(p.MergedEver))
		}
		p.Seats = append(p.Seats, row)
	}
	sort.Slice(p.Seats, func(i, j int) bool {
		if p.Seats[i].Cost != p.Seats[j].Cost {
			return p.Seats[i].Cost > p.Seats[j].Cost
		}
		return p.Seats[i].Seat < p.Seats[j].Seat
	})
	return p
}

// flowInputs is what the figures are worked out from: the team's lanes, the
// moves between them, and what is needed of each task.
func (f *Factory) flowInputs() ([]teamLane, []MoveLine, []flowTask) {
	moves, costs := f.readMoves(), f.taskCosts()
	f.loadArchive()
	f.mu.Lock()
	defer f.mu.Unlock()
	var tasks []flowTask
	for _, it := range f.withArchived() {
		if it.Kind != "conversation" {
			continue
		}
		t := flowTask{id: it.ID, title: it.Title, lane: it.Lane, laneAt: it.LaneAt}
		if it.Result != nil {
			t.ended, t.seconds, t.cost, t.merged = it.Result.Ended, it.Result.Seconds, it.Result.Cost, it.Result.Merged
			if c, ok := costs[it.ID]; ok {
				t.cost = c
			}
		}
		if it.Check != nil {
			t.checked, t.checkOK, t.checkAt = true, it.Check.OK, it.Check.At
		}
		tasks = append(tasks, t)
	}
	lanes := f.lanes()
	return lanes, todaysLanes(lanes, moves), tasks
}

// readMoves reads every move that happened, from every month of the moves
// log, oldest first.
func (f *Factory) readMoves() []MoveLine {
	files, _ := monthFiles(filepath.Join(f.dir, "logs"), "moves-", ".jsonl")
	var out []MoveLine
	for _, p := range files {
		if b, err := os.ReadFile(p); err == nil {
			out = append(out, parseMoves(b)...)
		}
	}
	return out
}

// parseMoves reads the moves in one file of the moves log; refused ones and
// lines that do not parse, such as a cut last line, are left out.
func parseMoves(b []byte) []MoveLine {
	var out []MoveLine
	for _, line := range bytes.Split(b, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var l MoveLine
		if json.Unmarshal(line, &l) != nil || l.Refused || l.Task == "" {
			continue
		}
		out = append(out, l)
	}
	return out
}

// flowOf is the pure part of Flow: every figure but the seats' names.
func flowOf(lanes []teamLane, period string, at time.Time, moves []MoveLine, tasks []flowTask) FlowPage {
	p := flowBetween(lanes, flowSince(period, at), at, moves, tasks)
	p.Period = period
	return p
}

// flowBetween is flowOf for any window, since (zero: the beginning) to at.
// Moves after its end are left out, so a window that is over reads as it did
// then; only where the tasks stand (Now, Oldest, Longest) is always as it is
// now.
func flowBetween(lanes []teamLane, since, at time.Time, moves []MoveLine, tasks []flowTask) FlowPage {
	in := func(s string) bool {
		t, err := time.Parse(time.RFC3339, s)
		return err == nil && !t.Before(since) && !t.After(at)
	}
	p := FlowPage{SeatsPeriod: "all time", SentBack: []FlowBack{}, Seats: []FlowSeat{}, Longest: []FlowStand{}}
	if !since.IsZero() {
		p.Since = since.UTC().Format(time.RFC3339)
	}
	byID := map[string]*flowTask{}
	for i := range tasks {
		byID[tasks[i].id] = &tasks[i]
	}

	// Stays: each task's lane from one move to the next; the last one is
	// open while the task is.
	perTask := map[string][]MoveLine{}
	var order []string
	for _, l := range moves {
		if t, err := time.Parse(time.RFC3339, l.At); err == nil && t.After(at) {
			continue
		}
		if _, ok := perTask[l.Task]; !ok {
			order = append(order, l.Task)
		}
		perTask[l.Task] = append(perTask[l.Task], l)
	}
	var stays []flowStay
	for _, id := range order {
		ls := perTask[id]
		sort.SliceStable(ls, func(i, j int) bool { return ls[i].At < ls[j].At })
		lane, start := "", time.Time{}
		for _, l := range ls {
			t, err := time.Parse(time.RFC3339, l.At)
			if err != nil || l.To == lane {
				continue // a note on the lane, not a move
			}
			if lane != "" && lane != LaneBacklog && lane != LaneHanded {
				stays = append(stays, flowStay{task: id, lane: lane, from: start, to: t})
			}
			lane, start = l.To, t
		}
		if lane != "" && lane != LaneDone && lane != LaneStopped && lane != LaneBacklog && lane != LaneHanded {
			stays = append(stays, flowStay{task: id, lane: lane, from: start, to: at, open: true})
		}
	}

	// The lane table.
	rows := map[string]*FlowLane{}
	for _, l := range lanes {
		if l.Kind == KindEnd || l.ID == LaneBacklog || l.ID == LaneHanded {
			continue
		}
		p.Lanes = append(p.Lanes, FlowLane{LaneID: l.ID, Name: l.Name})
	}
	for i := range p.Lanes {
		rows[p.Lanes[i].LaneID] = &p.Lanes[i]
	}
	lengths := map[string][]float64{}
	work, all := map[string]float64{}, map[string]float64{} // per task, for the work share
	for _, s := range stays {
		full := s.to.Sub(s.from).Seconds()
		all[s.task] += full
		if workLane(s.lane) {
			work[s.task] += full
		}
		r := rows[s.lane]
		if r == nil {
			continue
		}
		from := s.from
		if from.Before(since) {
			from = since
		}
		if s.to.After(from) {
			r.Total += s.to.Sub(from).Seconds()
		}
		if !s.open && !s.to.Before(since) {
			lengths[s.lane] = append(lengths[s.lane], full)
		}
	}
	for _, t := range tasks {
		if t.lane == "" {
			continue
		}
		r := rows[t.lane]
		if r == nil {
			continue
		}
		r.Now++
		age := ageOf(t.laneAt, at)
		if r.Oldest == "" || age > r.OldestS {
			r.Oldest, r.OldestS = t.id, age
		}
		p.Longest = append(p.Longest, FlowStand{ID: t.id, Title: t.title, LaneID: t.lane, Name: r.Name, Seconds: age})
	}
	best := 0.0
	for i := range p.Lanes {
		r := &p.Lanes[i]
		ls := lengths[r.LaneID]
		sort.Float64s(ls)
		r.Stays = len(ls)
		r.Median, r.Under90 = math.Round(quantile(ls, 0.5)), math.Round(quantile(ls, 0.9))
		r.Total = math.Round(r.Total)
		if r.Total > best {
			best, p.Amber = r.Total, r.LaneID
		}
	}
	sort.SliceStable(p.Longest, func(i, j int) bool {
		if p.Longest[i].Seconds != p.Longest[j].Seconds {
			return p.Longest[i].Seconds > p.Longest[j].Seconds
		}
		return p.Longest[i].ID < p.Longest[j].ID
	})
	if len(p.Longest) > 5 {
		p.Longest = p.Longest[:5]
	}

	// Tiles: the tasks that ended in the period.
	var toMerge []float64
	var workS, allS float64
	for _, t := range tasks {
		if t.merged {
			p.MergedEver++
		}
		if t.checked && !t.checkOK && in(t.checkAt) {
			p.CheckFailed++
		}
		if t.ended == "" || !in(t.ended) {
			continue
		}
		p.Ended++
		p.Spend += t.cost
		workS += work[t.id]
		allS += all[t.id]
		if t.merged {
			p.Merged++
			toMerge = append(toMerge, t.seconds)
		}
	}
	sort.Float64s(toMerge)
	p.ToMerge = math.Round(quantile(toMerge, 0.5))
	if allS > 0 {
		p.WorkShare = math.Round(workS/allS*1000) / 1000
	}
	p.Spend = round2(p.Spend)
	if p.Merged > 0 {
		p.PerMerged = round2(p.Spend / float64(p.Merged))
	}

	// Sent back in the period.
	for _, b := range sendBacks(lanes) {
		count := map[string]int{}
		for _, l := range moves {
			if l.From == b.From && l.To == b.To && in(l.At) {
				b.Count++
				count[l.Task]++
			}
		}
		for id, n := range count {
			if n > b.Times || n == b.Times && taskLess(id, b.Worst) {
				b.Worst, b.Times = id, n
			}
		}
		p.SentBack = append(p.SentBack, b)
	}
	return p
}

// sendBacks are the moves of a team that send a task back: from a review
// stage or the merge to an implement stage.
func sendBacks(lanes []teamLane) []FlowBack {
	var out []FlowBack
	for _, from := range lanes {
		if from.Role != "review" && from.Role != "verify" && from.Kind != KindMerge {
			continue
		}
		for _, to := range lanes {
			if to.Role == "implement" {
				out = append(out, FlowBack{From: from.ID, To: to.ID, FromName: from.Name, ToName: to.Name})
			}
		}
	}
	return out
}

// quantile is the q-th quantile of sorted values (nearest rank), 0 when
// there are none.
func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(math.Ceil(q*float64(len(sorted)))) - 1
	return sorted[max(0, min(i, len(sorted)-1))]
}

func ageOf(at string, now time.Time) float64 {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return 0
	}
	return math.Max(0, now.Sub(t).Round(time.Second).Seconds())
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

// taskLess orders task ids by number (T-9 before T-10); "" is last.
func taskLess(a, b string) bool {
	if b == "" {
		return true
	}
	if a == "" {
		return false
	}
	var na, nb int
	var pa, pb string
	fmt.Sscanf(a, "%1s-%d", &pa, &na)
	fmt.Sscanf(b, "%1s-%d", &pb, &nb)
	if pa != pb || na == nb {
		return a < b
	}
	return na < nb
}
