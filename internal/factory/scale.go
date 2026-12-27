package factory

import (
	"fmt"
	"math"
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

// ScaleInput is everything one pass of the loop looks at.
type ScaleInput struct {
	Now      time.Time
	TeamCap  int           // most copies of the whole team, the Lead included; 0 means no cap
	IdleWait time.Duration // how long a copy sits idle before it is stopped
	Spend    float64       // today's spend
	Limit    float64       // today's limit, with what the owner raised; 0 is none
	SlowAt   int           // percent of Limit from which no copy above lowest starts
	Roles    []ScaleRole   // in the team's order, the Lead included
	// Off is scaling switched off for the team: every role stays at its
	// lowest (or its pin); a copy that ends is still replaced.
	Off bool
}

// ScaleRole is one role as the loop sees it.
type ScaleRole struct {
	Name, Label     string // builder, Builder
	Lead            bool
	Lowest, Highest int
	Pin             *ScalePin
	Waiting         int       // stages and messages waiting for a copy
	OldestWait      time.Time // when the oldest of them began to wait
	Running         int       // stages and turns a copy is working on
	Copies          []ScaleCopy
	Fails           int // start failures in a row
	FailAt          time.Time
	FailErr         string
	LastDemand      time.Time // the last time something waited for the role
}

// ScalePin is a count set by hand.
type ScalePin struct {
	N  int
	By string // owner | lead
	At time.Time
}

// ScaleCopy is one copy of a role.
type ScaleCopy struct {
	Name, Label string // builder-2, Builder-2
	N           int
	Busy        bool // in a stage, in a turn, or with a question card of its own open
	Ended       bool // its Pi ended by itself while it was idle
	IdleSince   time.Time
}

// ScaleOutput is what one pass decided.
type ScaleOutput struct {
	Starts []ScaleStart
	Stops  []ScaleStop
	Holds  []ScaleHold
	Unpins []ScaleUnpin
}

// ScaleStart is a new copy of a role.
type ScaleStart struct {
	Role, Copy string
	N          int
	Reason     string
}

// ScaleStop is a copy to stop.
type ScaleStop struct {
	Role, Copy string
	Reason     string
}

// ScaleHold is a role whose waiting work cannot get a new copy now.
type ScaleHold struct {
	Role  string `json:"role"`
	Kind  string `json:"kind"`  // cap | slow | limit | failing; highest is added by the runner
	Log   string `json:"log"`   // for the Scaling list
	Wait  string `json:"wait"`  // for the waiting task's line
	Short string `json:"short"` // for the Lead's team line
}

// ScaleUnpin is a pin by the Lead that ended by itself.
type ScaleUnpin struct {
	Role, Reason string
}

// startBackoff is how long the loop waits before it starts a copy of a role
// again after fails start failures in a row: three tries at once, then 1,
// 2, 4 and 8 minutes, then 10 minutes each time.
func startBackoff(fails int) time.Duration {
	if fails < 3 {
		return 0
	}
	d := time.Minute << (fails - 3)
	if fails-3 > 4 || d > 10*time.Minute {
		d = 10 * time.Minute
	}
	return d
}

// lowest is the fewest copies the loop keeps. With Scaling off that is at
// least one, or a role with a lowest of 0 would never get to its tasks.
func (r *ScaleRole) lowest(off bool) int {
	if off {
		return max(r.Lowest, 1)
	}
	return r.Lowest
}

// Scale is one pass of the loop.
func Scale(in ScaleInput) ScaleOutput {
	var out ScaleOutput
	type plan struct {
		r      *ScaleRole
		live   []ScaleCopy
		ended  map[int]bool // numbers of copies stopped because they ended
		free   int
		wanted int
		pin    *ScalePin
		order  int
	}
	slowFrom := 0.0
	if in.Limit > 0 {
		slowFrom = in.Limit * float64(in.SlowAt) / 100
	}
	atLimit := in.Limit > 0 && in.Spend >= in.Limit
	slow := in.Limit > 0 && in.SlowAt > 0 && in.Spend >= slowFrom
	total := 0
	var plans []*plan
	for i := range in.Roles {
		r := &in.Roles[i]
		if r.Lead {
			total += len(r.Copies)
			continue
		}
		p := &plan{r: r, pin: r.Pin, ended: map[int]bool{}, order: i}
		if pin := r.Pin; pin != nil && pin.By == "lead" {
			last := r.LastDemand
			if pin.At.After(last) {
				last = pin.At
			}
			if r.Waiting == 0 && !in.Now.Before(last.Add(in.IdleWait)) {
				out.Unpins = append(out.Unpins, ScaleUnpin{Role: r.Name,
					Reason: fmt.Sprintf("%s is back to %s: the Lead's fixed number ended, as nothing waited for %s for %s.", r.Label, wordDecides, r.Label, idleWords(in.IdleWait))})
				p.pin = nil
			}
		}
		p.wanted = clampInt(r.Running+r.Waiting, r.Lowest, r.Highest)
		if in.Off {
			p.wanted = r.lowest(true)
		}
		if p.pin != nil {
			p.wanted = p.pin.N
		}
		for _, c := range r.Copies {
			if c.Ended && !c.Busy {
				p.ended[c.N] = true
				out.Stops = append(out.Stops, ScaleStop{Role: r.Name, Copy: c.Name, Reason: fmt.Sprintf("Stopped %s: it ended unexpectedly.", c.Label)})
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

	// Scale up, one copy per role per pass. Roles with work waiting take
	// turns by their oldest waiting stage; the rest follow in team order.
	order := append([]*plan(nil), plans...)
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i].r, order[j].r
		if (a.Waiting > 0) != (b.Waiting > 0) {
			return a.Waiting > 0
		}
		if a.Waiting > 0 && !a.OldestWait.Equal(b.OldestWait) {
			return a.OldestWait.Before(b.OldestWait)
		}
		return order[i].order < order[j].order
	})
	for _, p := range order {
		r := p.r
		n := len(p.live)
		lowest := r.lowest(in.Off)
		below := n < lowest && (p.pin == nil || n < p.pin.N)
		need := !in.Off && r.Waiting > p.free && n < p.wanted
		pinUp := p.pin != nil && n < p.pin.N
		if !below && !need && !pinUp {
			continue
		}
		num := 1
		for taken := true; taken; {
			taken = false
			for _, c := range p.live {
				if c.N == num {
					taken = true
					num++
					break
				}
			}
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
				out.Holds = append(out.Holds, ScaleHold{Role: r.Name, Kind: kind, Log: fmt.Sprintf("Held %s: %s", label, log), Wait: fmt.Sprintf("Waiting for %s: %s", r.Label, wait), Short: short})
			case pinUp:
				out.Holds = append(out.Holds, ScaleHold{Role: r.Name, Kind: kind, Log: fmt.Sprintf("Held %s: %s", label, log),
					Wait: fmt.Sprintf("%s is fixed at %d but only %d %s: %s", r.Label, p.pin.N, n, plural2(n, "runs", "run"), fixed), Short: short})
			}
		}
		if back := startBackoff(r.Fails); back > 0 && in.Now.Before(r.FailAt.Add(back)) {
			left := r.FailAt.Add(back).Sub(in.Now)
			hold("failing", fmt.Sprintf("%s cannot start: %s.", r.Label, strings.TrimSuffix(r.FailErr, ".")),
				fmt.Sprintf("it cannot start (%s). Fix it in Models; rig-roll tries again in %s.", strings.TrimSuffix(r.FailErr, "."), durWords(left)),
				"it cannot start", fmt.Sprintf("it cannot start (%s). Fix it in Models; rig-roll tries again in %s.", strings.TrimSuffix(r.FailErr, "."), durWords(left)))
			continue
		}
		if !below {
			switch {
			case in.TeamCap > 0 && total >= in.TeamCap:
				hold("cap", fmt.Sprintf("the team is at its cap of %d.", in.TeamCap),
					fmt.Sprintf("the team is at its cap of %d copies. Raise it in Settings, Scaling, or it goes on when a copy is free.", in.TeamCap),
					fmt.Sprintf("the team cap of %d", in.TeamCap),
					fmt.Sprintf("the team is at its cap of %d copies. Raise the team cap in Settings, Scaling.", in.TeamCap))
				continue
			case atLimit:
				hold("limit", "today's spend limit is reached.",
					"today's spend limit is reached, so no extra copies start. Raise it in Settings, Spend.",
					"the daily spend limit",
					"today's spend limit is reached, so no extra copies start. Raise it in Settings, Spend.")
				continue
			case slow:
				hold("slow", fmt.Sprintf("today's spend is %s of %s, past the slow-down point of %d%%.", Dollars(in.Spend), Dollars(in.Limit), in.SlowAt),
					fmt.Sprintf("today's spend is %s of %s, so no extra copies start. Raise the limit in Settings, Spend.", Dollars(in.Spend), Dollars(in.Limit)),
					"the daily limit is near",
					fmt.Sprintf("today's spend is %s of %s, past the slow-down point, so no extra copies start. Raise the limit in Settings, Spend.", Dollars(in.Spend), Dollars(in.Limit)))
				continue
			}
		}
		out.Starts = append(out.Starts, ScaleStart{Role: r.Name, Copy: fmt.Sprintf("%s-%d", r.Name, num), N: num, Reason: reason})
		total++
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
		may := mayRun(fixed, in.Off, p.r.Lowest, p.r.Highest)
		past := len(p.live) - may
		var idle []ScaleCopy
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
			if stopped >= past && in.Now.Before(c.IdleSince.Add(in.IdleWait)) {
				continue
			}
			reason := fmt.Sprintf("Stopped %s: idle for %s.", c.Label, idleWords(in.IdleWait))
			switch {
			case in.Off && p.pin == nil:
				reason = fmt.Sprintf("Stopped %s: scaling is switched off, so %s stays at its lowest of %d.", c.Label, p.r.Label, may)
			case p.pin != nil:
				reason = fmt.Sprintf("Stopped %s: %s is fixed at %d.", c.Label, p.r.Label, may)
			case stopped < past:
				reason = fmt.Sprintf("Stopped %s: %d is %s's highest now.", c.Label, may, p.r.Label)
			}
			out.Stops = append(out.Stops, ScaleStop{Role: p.r.Name, Copy: c.Name, Reason: reason})
			stopped++
		}
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		v = lo
	}
	if v > hi {
		v = hi
	}
	return v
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
		m := int(d.Round(time.Minute) / time.Minute)
		return fmt.Sprintf("%d %s", m, plural2(m, "minute", "minutes"))
	}
	s := d.Seconds()
	if s == float64(int(s)) {
		return fmt.Sprintf("%d %s", int(s), plural2(int(s), "second", "seconds"))
	}
	return fmt.Sprintf("%.1f seconds", s)
}
