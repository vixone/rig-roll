package factory

import (
	"testing"
	"time"
)

func TestCronNext(t *testing.T) {
	zone := func(name string) *time.Location {
		l, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	for _, c := range []struct{ line, zone, after, want string }{
		{"0 8 * * *", "UTC", "2026-03-01T07:59:00Z", "2026-03-01T08:00:00Z"},
		{"0 8 * * *", "UTC", "2026-03-01T08:00:00Z", "2026-03-02T08:00:00Z"},
		// 2026-03-06 is a Friday.
		{"0 8 * * 1-5", "UTC", "2026-03-06T09:00:00Z", "2026-03-09T08:00:00Z"},
		{"0 8 * * mon-fri", "UTC", "2026-03-06T09:00:00Z", "2026-03-09T08:00:00Z"},
		{"0 8 * * 7", "UTC", "2026-03-06T09:00:00Z", "2026-03-08T08:00:00Z"},
		{"*/15 9-10 * * *", "UTC", "2026-03-01T09:16:00Z", "2026-03-01T09:30:00Z"},
		{"5/20 * * * *", "UTC", "2026-03-01T09:26:00Z", "2026-03-01T09:45:00Z"},
		{"0 0 1,15 jan,jun *", "UTC", "2026-01-15T00:00:00Z", "2026-06-01T00:00:00Z"},
		// Day of month or day of week when both are given.
		{"0 0 13 * fri", "UTC", "2026-03-07T00:00:00Z", "2026-03-13T00:00:00Z"},
		{"0 0 29 2 *", "UTC", "2026-03-01T00:00:00Z", "2028-02-29T00:00:00Z"},
		{"@daily", "UTC", "2026-03-01T00:00:00Z", "2026-03-02T00:00:00Z"},
		{"@weekly", "UTC", "2026-03-02T00:00:00Z", "2026-03-08T00:00:00Z"},
		{"@every 90m", "UTC", "2026-03-01T00:00:00Z", "2026-03-01T01:30:00Z"},
		// 08:00 in Berlin is 07:00 UTC in winter and 06:00 in summer.
		{"0 8 * * *", "Europe/Berlin", "2026-03-27T12:00:00Z", "2026-03-28T07:00:00Z"},
		{"0 8 * * *", "Europe/Berlin", "2026-03-28T12:00:00Z", "2026-03-29T06:00:00Z"},
		{"0 8 * * *", "Europe/Berlin", "2026-10-25T00:00:00Z", "2026-10-25T07:00:00Z"},
	} {
		line, err := parseCron(c.line)
		if err != nil {
			t.Errorf("%q: %v", c.line, err)
			continue
		}
		after, _ := time.Parse(time.RFC3339, c.after)
		if got := line.next(after, zone(c.zone)).UTC().Format(time.RFC3339); got != c.want {
			t.Errorf("%q in %s after %s: %s, want %s", c.line, c.zone, c.after, got, c.want)
		}
	}
}

// A time the clocks skip in spring, or show twice in autumn, gives one run
// that day.
func TestCronOneRunADayWhenTheClocksChange(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	line, _ := parseCron("30 2 * * *")
	for _, from := range []string{"2026-03-27T12:00:00Z", "2026-10-23T12:00:00Z"} {
		at, _ := time.Parse(time.RFC3339, from)
		var days []string
		for range 4 {
			at = line.next(at, berlin)
			days = append(days, at.In(berlin).Format("01-02"))
		}
		for i := 1; i < len(days); i++ {
			if days[i] == days[i-1] {
				t.Errorf("after %s two runs on %s: %v", from, days[i], days)
			}
		}
		first, _ := time.Parse(time.RFC3339, from)
		if want := first.AddDate(0, 0, 4).In(berlin).Format("01-02"); days[3] != want {
			t.Errorf("after %s a day was left out: %v", from, days)
		}
	}
}

func TestCronRefused(t *testing.T) {
	for _, s := range []string{"", "every morning", "0 8 * *", "0 8 * * * *", "60 * * * *", "0 24 * * *", "0 0 0 * *",
		"0 0 * 13 *", "0 0 * * 8", "5-1 * * * *", "*/0 * * * *", "@sometimes", "@every 10s", "@every soon", "0 0 30 2 *"} {
		if _, err := parseCron(s); err == nil {
			t.Errorf("%q was read", s)
		} else {
			t.Log(err)
		}
	}
}
