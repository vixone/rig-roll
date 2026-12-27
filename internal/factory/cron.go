package factory

// The cron line of a schedule (schedules.go): read, and its next time in a
// time zone.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // time zones also where the computer has none
)

// cronLine is a read line: every is set for "@every", else each field is the
// set of its allowed values as bits.
type cronLine struct {
	every                      time.Duration
	min, hour, dom, month, dow uint64
	domAny, dowAny             bool
}

var cronNicknames = map[string]string{
	"@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *", "@monthly": "0 0 1 * *", "@weekly": "0 0 * * 0",
	"@daily": "0 0 * * *", "@midnight": "0 0 * * *", "@hourly": "0 * * * *",
}

var (
	monthNames = strings.Fields("jan feb mar apr may jun jul aug sep oct nov dec")
	dayNames   = strings.Fields("sun mon tue wed thu fri sat")
)

// parseCron reads five fields (minute, hour, day of month, month, day of
// week), a nickname such as @daily, or "@every 90m". Its errors are for the
// owner.
func parseCron(line string) (*cronLine, error) {
	s := strings.ToLower(strings.TrimSpace(line))
	bad := func(why string) (*cronLine, error) {
		return nil, fmt.Errorf("The cron line %q cannot be read: %s.", line, why)
	}
	if rest, ok := strings.CutPrefix(s, "@every "); ok {
		d, err := time.ParseDuration(strings.TrimSpace(rest))
		if err != nil || d < time.Minute {
			return bad("after @every comes a time of a minute or more, such as 90m or 2h")
		}
		return &cronLine{every: d}, nil
	}
	if full, ok := cronNicknames[s]; ok {
		s = full
	}
	f := strings.Fields(s)
	if len(f) != 5 {
		return bad("it needs five fields (minute, hour, day, month, weekday), such as \"0 8 * * 1\"")
	}
	c := &cronLine{domAny: strings.HasPrefix(f[2], "*"), dowAny: strings.HasPrefix(f[4], "*")}
	for i, to := range []struct {
		set      *uint64
		name     string
		lo, hi   int
		words    []string
		wordBase int
	}{
		{&c.min, "minute", 0, 59, nil, 0},
		{&c.hour, "hour", 0, 23, nil, 0},
		{&c.dom, "day of the month", 1, 31, nil, 0},
		{&c.month, "month", 1, 12, monthNames, 1},
		{&c.dow, "weekday", 0, 7, dayNames, 0},
	} {
		value := func(v string) (int, bool) {
			if n := slices.Index(to.words, v); n >= 0 {
				return n + to.wordBase, true
			}
			n, err := strconv.Atoi(v)
			return n, err == nil && n >= to.lo && n <= to.hi
		}
		for part := range strings.SplitSeq(f[i], ",") {
			span, step, stepped := strings.Cut(part, "/")
			by := 1
			if stepped {
				n, err := strconv.Atoi(step)
				if err != nil || n < 1 {
					return bad("the step in the " + to.name + " is not a number above 0")
				}
				by = n
			}
			lo, hi := to.lo, to.hi
			if span != "*" {
				from, until, ranged := strings.Cut(span, "-")
				a, ok := value(from)
				b := a
				if ranged && ok {
					b, ok = value(until)
				} else if stepped {
					b = to.hi // "5/15": from 5, every 15
				}
				if !ok || b < a {
					return bad(fmt.Sprintf("the %s goes from %d to %d, not %q", to.name, to.lo, to.hi, part))
				}
				lo, hi = a, b
			}
			for n := lo; n <= hi; n += by {
				*to.set |= 1 << n
			}
		}
	}
	if c.dow&(1<<7) != 0 { // 7 is Sunday too
		c.dow |= 1
	}
	if c.next(time.Now(), time.UTC).IsZero() {
		return bad("that day never comes")
	}
	return c, nil
}

func (c *cronLine) onDay(d time.Time) bool {
	if c.month&(1<<int(d.Month())) == 0 {
		return false
	}
	dom, dow := c.dom&(1<<d.Day()) != 0, c.dow&(1<<int(d.Weekday())) != 0
	if c.domAny || c.dowAny {
		return dom && dow
	}
	return dom || dow // as cron does it when both are given
}

// next is the first time of the line after the given one, in zone; zero when
// there is none. A wall time the clocks skip runs an hour beside it, and one
// they show twice runs once.
func (c *cronLine) next(after time.Time, zone *time.Location) time.Time {
	if c.every > 0 {
		return after.Add(c.every)
	}
	t := after.In(zone)
	day := time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC) // calendar days only
	for range 9 * 366 {                                                   // 29 February can be 8 years off
		if c.onDay(day) {
			var best time.Time
			for h := range 24 {
				for m := range 60 {
					if c.hour&(1<<h) == 0 || c.min&(1<<m) == 0 {
						continue
					}
					x := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, zone)
					if x.After(after) && (best.IsZero() || x.Before(best)) {
						best = x
					}
				}
			}
			if !best.IsZero() {
				return best
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return time.Time{}
}
