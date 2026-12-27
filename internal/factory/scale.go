package factory

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The scaling loop (autoscaling design, section 5) as a
// pure function: the state and the clock go in; the copies to start and to
// stop, the pins that end and the holds come out, each with its reason in
// plain words. The runner (scaling.go) carries them out; nothing else in
// rig-roll starts or stops a copy.

// scaleInput is everything one pass of the loop looks at.
type scaleInput struct {
	now      time.Time
	teamCap  int           // most copies of the whole team, the Lead included; 0 means no cap
	idleWait time.Duration // how long a copy sits idle before it is stopped
	spend    float64       // today's spend
	limit    float64       // today's limit, with what the owner raised; 0 is none
	slowAt   int           // percent of Limit from which no copy above lowest starts
	roles    []scaleRole   // in the team's order, the Lead included
	// Off is scaling switched off for the team: every role stays at its
	// lowest (or its pin); a copy that ends is still replaced.
	off bool
}

// scaleRole is one role as the loop sees it.
type scaleRole struct {
	Name, Label     string // builder, Builder
	Lead            bool
	Lowest, Highest int
	Pin             *scalePin
	Waiting         int       // stages and messages waiting for a copy
	OldestWait      time.Time // when the oldest of them began to wait
	Running         int       // stages and turns a copy is working on
	Copies          []scaleCopy
	Fails           int // start failures in a row
	FailAt          time.Time
	FailErr         string
	LastDemand      time.Time // the last time something waited for the role
}

// scalePin is a count set by hand.
type scalePin struct {
	N  int
	By string // owner | lead
	At time.Time
}

// scaleCopy is one copy of a role.
type scaleCopy struct {
	Name, Label string // builder-2, Builder-2
	N           int
	Busy        bool // in a stage, in a turn, or with a question card of its own open
	Ended       bool // its Pi ended by itself while it was idle
	IdleSince   time.Time
}

// scaleOutput is what one pass decided.
type scaleOutput struct {
	starts []scaleStart
	stops  []scaleStop
	holds  []ScaleHold
	unpins []scaleUnpin
}

// scaleStart is a new copy of a role.
type scaleStart struct {
	Role   string
	Reason string
}

// scaleStop is a copy to stop.
type scaleStop struct {
	role, copy string
	reason     string
}

// ScaleHold is a role whose waiting work cannot get a new copy now.
type ScaleHold struct {
	Role  string `json:"role"`
	Kind  string `json:"kind"`  // cap | slow | limit | failing; highest is added by the runner
	Log   string `json:"log"`   // for the Scaling list
	Wait  string `json:"wait"`  // for the waiting task's line
	Short string `json:"short"` // for the Lead's team line
}

// scaleUnpin is a pin by the Lead that ended by itself.
type scaleUnpin struct {
	role, reason string
}

// startBackoff is how long the loop waits before it starts a copy of a role
// again after fails start failures in a row: three tries at once, then 1,
// 2, 4 and 8 minutes, then 10 minutes each time.
func startBackoff(fails int) time.Duration {
	if fails < 3 {
		return 0
	}
	return min(time.Minute<<min(fails-3, 4), 10*time.Minute)
}

// lowest is the fewest copies the loop keeps. With Scaling off that is at
// least one, or a role with a lowest of 0 would never get to its tasks.
func (r *scaleRole) lowest(off bool) int {
	if off {
		return max(r.Lowest, 1)
	}
	return r.Lowest
}

// scale is one pass of the loop.
func scale(in scaleInput) scaleOutput {
	var out scaleOutput
	type plan struct {
		r      *scaleRole
		live   []scaleCopy
		added  []scaleCopy  // started by this pass
		ended  map[int]bool // numbers of copies stopped because they ended
		free   int
		wanted int
		pin    *scalePin
	}
	slowFrom := 0.0
	if in.limit > 0 {
		slowFrom = in.limit * float64(in.slowAt) / 100
	}
	atLimit := in.limit > 0 && in.spend >= in.limit
	slow := in.limit > 0 && in.slowAt > 0 && in.spend >= slowFrom
	total := 0
	var plans []*plan
	for i := range in.roles {
		r := &in.roles[i]
		if r.Lead {
			total += len(r.Copies)
			continue
		}
		p := &plan{r: r, pin: r.Pin, ended: map[int]bool{}}
		if pin := r.Pin; pin != nil && pin.By == "lead" {
			last := r.LastDemand
			if pin.At.After(last) {
				last = pin.At
			}
			if r.Waiting == 0 && !in.now.Before(last.Add(in.idleWait)) {
				out.unpins = append(out.unpins, scaleUnpin{role: r.Name,
					reason: fmt.Sprintf("%s is back to %s: the Lead's fixed number ended, as nothing waited for %s for %s.", r.Label, wordDecides, r.Label, idleWords(in.idleWait))})
				p.pin = nil
			}
		}
		p.wanted = min(max(r.Running+r.Waiting, r.Lowest), r.Highest)
		if in.off {
			p.wanted = r.lowest(true)
		}
		if p.pin != nil {
			p.wanted = p.pin.N
		}
		for _, c := range r.Copies {
			if c.Ended && !c.Busy {
				p.ended[c.N] = true
				out.stops = append(out.stops, scaleStop{role: r.Name, copy: c.Name, reason: fmt.Sprintf("Stopped %s: it ended unexpectedly.", c.Label)})
				continue
			}
			p.live = append(p.live, c)
			if !c.Busy {
				p.free++
			}
		}
		total += len(p.live)
		plans = append(plans, p)
	}

	// Scale up, one copy per role per pass; ended copies are all replaced in
	// the pass that drops them, so none is away when a message comes. Roles
	// with work waiting take turns by their oldest waiting stage; the rest
	// follow in team order.
	order := append([]*plan(nil), plans...)
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i].r, order[j].r
		if (a.Waiting > 0) != (b.Waiting > 0) {
			return a.Waiting > 0
		}
		if a.Waiting > 0 && !a.OldestWait.Equal(b.OldestWait) {
			return a.OldestWait.Before(b.OldestWait)
		}
		return false
	})
	for i := 0; i < len(order); i++ {
		p := order[i]
		r := p.r
		live := slices.Concat(p.live, p.added)
		n := len(live)
		lowest := r.lowest(in.off)
		below := n < lowest && (p.pin == nil || n < p.pin.N)
		need := !in.off && r.Waiting > p.free && n < p.wanted
		pinUp := p.pin != nil && n < p.pin.N
		if !below && !need && !pinUp {
			continue
		}
		num := 1
		for slices.ContainsFunc(live, func(c scaleCopy) bool { return c.N == num }) {
			num++
		}
		if len(p.added) > 0 && !(p.ended[num] && (below || pinUp)) {
			continue
		}
		label := fmt.Sprintf("%s-%d", r.Label, num)
		var reason string
		switch {
		case below && p.ended[num]:
			reason = fmt.Sprintf("Started %s again: %s ended unexpectedly.", label, label)
		case below:
			reason = fmt.Sprintf("Started %s: %s's lowest is %d.", label, r.Label, lowest)
		case need:
			reason = fmt.Sprintf("Started %s: %d %s waiting for %s.", label, r.Waiting, plural2(r.Waiting, "stage", "stages"), r.Label)
		default:
			reason = fmt.Sprintf("Started %s: %s is fixed at %d.", label, r.Label, p.pin.N)
		}
		// hold says why no copy starts: for work that waits, or for a
		// fixed number that is not reached (fixed says what to change).
		hold := func(kind, log, wait, short, fixed string) {
			switch {
			case r.Waiting > p.free:
				out.holds = append(out.holds, ScaleHold{Role: r.Name, Kind: kind, Log: fmt.Sprintf("Held %s: %s", label, log), Wait: fmt.Sprintf("Waiting for %s: %s", r.Label, wait), Short: short})
			case pinUp:
				out.holds = append(out.holds, ScaleHold{Role: r.Name, Kind: kind, Log: fmt.Sprintf("Held %s: %s", label, log),
					Wait: fmt.Sprintf("%s is fixed at %d but only %d %s: %s", r.Label, p.pin.N, n, plural2(n, "runs", "run"), fixed), Short: short})
			}
		}
		if back := startBackoff(r.Fails); back > 0 && in.now.Before(r.FailAt.Add(back)) {
			left := r.FailAt.Add(back).Sub(in.now)
			wait := fmt.Sprintf("it cannot start (%s). Fix it in Models; rig-roll tries again in %s.", strings.TrimSuffix(r.FailErr, "."), durWords(left))
			hold("failing", fmt.Sprintf("%s cannot start: %s.", r.Label, strings.TrimSuffix(r.FailErr, ".")), wait, "it cannot start", wait)
			continue
		}
		if !below {
			switch {
			case in.teamCap > 0 && total >= in.teamCap:
				hold("cap", fmt.Sprintf("the team is at its cap of %d.", in.teamCap),
					fmt.Sprintf("the team is at its cap of %d copies. Raise it in Settings, Members, under Scaling, or it goes on when a copy is free.", in.teamCap),
					fmt.Sprintf("the team cap of %d", in.teamCap),
					fmt.Sprintf("the team is at its cap of %d copies. Raise the team cap in Settings, Members, under Scaling.", in.teamCap))
				continue
			case atLimit:
				wait := "today's spend limit is reached, so no extra copies start. Raise it in Settings, Members, under Limits."
				hold("limit", "today's spend limit is reached.", wait, "the daily spend limit", wait)
				continue
			case slow:
				hold("slow", fmt.Sprintf("today's spend is %s of %s, past the slow-down point of %d%%.", Dollars(in.spend), Dollars(in.limit), in.slowAt),
					fmt.Sprintf("today's spend is %s of %s, so no extra copies start. Raise the limit in Settings, Members, under Limits.", Dollars(in.spend), Dollars(in.limit)),
					"the daily limit is near",
					fmt.Sprintf("today's spend is %s of %s, past the slow-down point, so no extra copies start. Raise the limit in Settings, Members, under Limits.", Dollars(in.spend), Dollars(in.limit)))
				continue
			}
		}
		out.starts = append(out.starts, scaleStart{Role: r.Name, Reason: reason})
		total++
		p.added = append(p.added, scaleCopy{N: num})
		i-- // the same role again: another ended copy may need replacing
	}

	// Scale down, the highest-numbered idle copy first: at once while the
	// role runs more than it may (scaledown.go), else after the idle wait
	// while it has more than it wants. A busy copy is never stopped.
	for _, p := range plans {
		excess := len(p.live) - p.wanted
		if excess <= 0 {
			continue
		}
		var fixed *int
		if p.pin != nil {
			fixed = &p.pin.N
		}
		may := mayRun(fixed, in.off, p.r.Lowest, p.r.Highest)
		past := len(p.live) - may
		var idle []scaleCopy
		for _, c := range p.live {
			if !c.Busy {
				idle = append(idle, c)
			}
		}
		sort.Slice(idle, func(i, j int) bool { return idle[i].N > idle[j].N })
		stopped := 0
		for _, c := range idle {
			if stopped >= excess {
				break
			}
			if stopped >= past && in.now.Before(c.IdleSince.Add(in.idleWait)) {
				continue
			}
			reason := fmt.Sprintf("Stopped %s: idle for %s.", c.Label, idleWords(in.idleWait))
			switch {
			case in.off && p.pin == nil:
				reason = fmt.Sprintf("Stopped %s: scaling is switched off, so %s stays at its lowest of %d.", c.Label, p.r.Label, may)
			case p.pin != nil:
				reason = fmt.Sprintf("Stopped %s: %s is fixed at %d.", c.Label, p.r.Label, may)
			case stopped < past:
				reason = fmt.Sprintf("Stopped %s: %d is %s's highest now.", c.Label, may, p.r.Label)
			}
			out.stops = append(out.stops, scaleStop{role: p.r.Name, copy: c.Name, reason: reason})
			stopped++
		}
	}
	return out
}

// idleWords says the idle wait as it was set: 2.5 minutes is not rounded.
func idleWords(d time.Duration) string {
	m := math.Round(d.Minutes()*100) / 100
	if d < time.Minute || m == math.Trunc(m) {
		return durWords(d)
	}
	return strconv.FormatFloat(m, 'f', -1, 64) + " minutes"
}

// durWords says a duration plainly: "10 minutes", "1 minute", "30 seconds".
func durWords(d time.Duration) string {
	if d >= time.Minute {
		return minutes(d.Round(time.Minute))
	}
	s := d.Seconds()
	if s == float64(int(s)) {
		return fmt.Sprintf("%d %s", int(s), plural2(int(s), "second", "seconds"))
	}
	return fmt.Sprintf("%.1f seconds", s)
}
