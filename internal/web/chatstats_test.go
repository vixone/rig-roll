package web

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"rigroll/internal/chat/telegram/standin"
	"rigroll/internal/pirun/pitest"
)

// seedWeek gives a team spend, merged tasks and both kinds of send-back, some
// today and some three days ago.
func seedWeek(t *testing.T, e *phoneEnv, id string) {
	t.Helper()
	f := e.hub.Factory(id)
	f.TidyNow() // before the sweep would take the sessions of tasks that are not there
	write := func(path, text string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(path), 0o755)
		o, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer o.Close()
		o.WriteString(text + "\n")
	}
	today := time.Now().UTC()
	before := today.AddDate(0, 0, -3)
	session := func(name string, at time.Time, cost float64) {
		ts := at.Format(time.RFC3339)
		write(filepath.Join(f.Dir(), "sessions", "2026-12-01T00-00-00-000Z_"+name+".jsonl"), fmt.Sprintf(
			`{"type":"message","id":"a%d","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"Done"}],"usage":{"input":90,"cacheRead":10,"output":5,"cost":{"total":%v}}}}`,
			at.Unix(), ts, cost))
	}
	session(id+"-builder-T-90", today, 1.25)
	session(id+"-builder-T-90", before, 2)
	session(id+"-lead", today, 0.5)
	session(id+"-reviewer-T-91", before, 0.75)
	session("stray", today, 0.1) // no seat of the team: "Other"
	for task, m := range map[string]struct {
		at      time.Time
		seconds int
	}{"T-90": {today, 7800}, "T-91": {before, 600}} {
		write(filepath.Join(f.Dir(), "items", "archive", task+".json"), fmt.Sprintf(
			`{"id":%q,"kind":"conversation","title":"x","state":"done","lane":"done","result":{"ended":%q,"seconds":%d,"merged":true}}`,
			task, m.at.Format(time.RFC3339), m.seconds))
	}
	move := func(at time.Time, task, from, to, why string) {
		write(filepath.Join(f.Dir(), "logs", "moves-"+at.Format("2006-01")+".jsonl"), fmt.Sprintf(
			`{"at":%q,"task":%q,"from":%q,"to":%q,"who":"rig-roll","why":%q}`, at.Format(time.RFC3339), task, from, to, why))
	}
	for task, at := range map[string]time.Time{"T-90": today, "T-91": before} {
		move(at, task, "build", "review", "Build is done.")
		move(at, task, "review", "build", "Review is done.")
	}
	move(today, "T-90", "build", "merging", "Build is done.")
	move(today, "T-90", "merging", "build", "Fixing a clash with main in a.go.")
}

// pageStats is what the Analytics page's own request gives.
type pageStats struct {
	Read, Total int
	Spend       float64
	Seats       []struct {
		Name  string
		Spend float64
	}
	Flow struct {
		Merged   int
		ToMerge  float64
		SentBack []struct {
			Kind  string
			Count int
		}
	}
}

// pageDur writes seconds as dur() in page.html does.
func pageDur(seconds float64) string {
	s := int(math.Round(seconds))
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %dm", s/3600, s%3600/60)
}

// /stats on the phone says what the Analytics page shows, starts no turn of
// any member and leaves the next message's team alone.
func TestStatsOnThePhoneAreTheAnalyticsPagesFigures(t *testing.T) {
	e := withPhone(t)
	prompts := pitest.Use(t)
	alpha := e.create("Alpha")
	e.create("Beta")
	seedWeek(t, e, alpha)
	e.api("PUT", "/api/chat/token", map[string]string{"token": secretToken})
	_, st, _ := e.api("POST", "/api/chat/code", nil)
	e.tg.Say(standin.From{Text: "/start " + st.Code})
	e.until("the pairing", func() bool { return len(e.tg.Sent()) == 1 })
	say := func(text string) string {
		n := len(e.tg.Sent())
		e.tg.Say(standin.From{Text: text})
		e.until("the answer to "+text, func() bool { return len(e.tg.Sent()) > n })
		return e.tg.Sent()[n].Text
	}
	e.until("the menu", func() bool { return slices.Contains(e.tg.Commands(), "stats") })
	if got := say("/help"); !strings.Contains(got, "/stats") {
		t.Fatalf("help: %q", got)
	}
	say("/team Beta")
	teams := say("/team")

	for _, c := range []struct{ period, word, head, short string }{
		{"7d", "", "last 7 days", "Last 7 days"},
		{"today", " today", "today", "Today"},
	} {
		_, b := e.do("GET", "/api/f/"+alpha+"/analytics?period="+c.period, "", nil, nil)
		var p pageStats
		if err := json.Unmarshal(b, &p); err != nil || p.Read != p.Total || p.Spend == 0 || p.Flow.Merged == 0 || p.Flow.ToMerge == 0 {
			t.Fatalf("%s: %v %s", c.period, err, b)
		}
		back := map[string]int{}
		for _, r := range p.Flow.SentBack {
			back[r.Kind] = r.Count
		}
		if back["verdict"] == 0 || back["clash"] == 0 {
			t.Fatalf("%s: no send-backs: %s", c.period, b)
		}
		short := fmt.Sprintf("Alpha: %d merged, $%.2f spent\nSent back: %d by the review's verdict, %d for a clash",
			p.Flow.Merged, p.Spend, back["verdict"], back["clash"])
		quiet := "Beta: no work today."
		if c.period == "7d" {
			quiet = "Beta: no work in the last 7 days."
		}
		if got, want := say("/stats"+c.word), c.short+"\n\n"+short+"\n\n"+quiet; got != want {
			t.Fatalf("%s:\n%q\n%q", c.period, got, want)
		}
		full := fmt.Sprintf("Alpha, %s\n\nMerged: %d\nSpent: $%.2f\nRequest to merge: %s (median)\nSent back by the review's verdict: %d\nSent back for a clash with merged work: %d\n\nSpend by member:",
			c.head, p.Flow.Merged, p.Spend, pageDur(p.Flow.ToMerge), back["verdict"], back["clash"])
		sort.SliceStable(p.Seats, func(i, j int) bool { return p.Seats[i].Spend > p.Seats[j].Spend })
		for _, s := range p.Seats {
			if s.Spend > 0 {
				full += fmt.Sprintf("\n- %s: $%.2f", s.Name, s.Spend)
			}
		}
		if !strings.Contains(full, "- Builder: $") || !strings.Contains(full, "- Other: $") {
			t.Fatalf("%s: the members: %q", c.period, full)
		}
		if got := say("/stats Alpha" + c.word); got != full {
			t.Fatalf("%s:\n%q\n%q", c.period, got, full)
		}
	}

	if got := say("/team"); got != teams {
		t.Fatalf("/team changed: %q, was %q", got, teams)
	}
	if b, _ := os.ReadFile(prompts); strings.Contains(string(b), `"type":"prompt"`) {
		t.Fatalf("a member's turn started: %s", b)
	}
}
