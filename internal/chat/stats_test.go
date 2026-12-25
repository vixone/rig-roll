package chat_test

import (
	"slices"
	"strings"
	"testing"

	"rigroll/internal/chat"
)

func (s *hubStub) Stats(team, period string) (chat.Stats, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, team+" "+period)
	st, ok := s.figures[team]
	return st, ok
}

func (s *hubStub) statsAsked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	got := s.asked
	s.asked = nil
	return got
}

func busyWeek() chat.Stats {
	return chat.Stats{Spend: 4.125, Requests: 40, Merged: 3, ToMerge: 7800, Back: &chat.SentBack{Verdict: 2, Clash: 1},
		Members: []chat.MemberSpend{{Name: "Builder", Spend: 3}, {Name: "Lead", Spend: 1.125}}}
}

func TestStatsGivesEveryTeamAFewLines(t *testing.T) {
	r := newRig(t, "Alpha", "Beta", "Gamma", "Delta", "Docs")
	r.hub.mu.Lock()
	r.hub.figures = map[string]chat.Stats{
		"alpha": busyWeek(),
		"beta":  {Back: &chat.SentBack{}},
		// Nothing read yet is not "no work".
		"delta": {Unread: true, Back: &chat.SentBack{}},
		// A team with no implement stage has no send-backs, as on the page.
		"docs": {Spend: 0.5, Requests: 1},
	}
	r.hub.mu.Unlock()
	r.pair()
	const unread = "Still reading conversation files, so these figures are not complete. Send /stats again."
	want := "Last 7 days\n\n" +
		"Alpha: 3 merged, $4.12 spent\nSent back: 2 by the review's verdict, 1 for a clash\n\n" +
		"Beta: no work in the last 7 days.\n\n" +
		"Gamma: cannot be opened. See rig-roll on your computer.\n\n" +
		"Delta: 0 merged, $0.00 spent\nSent back: 0 by the review's verdict, 0 for a clash\n" + unread + "\n\n" +
		"Docs: 0 merged, $0.50 spent"
	if got := r.say("/stats"); got != want {
		t.Fatalf("stats:\n%q\n%q", got, want)
	}
	if got := r.say("/stats@standin_bot Today"); !strings.HasPrefix(got, "Today\n\n") || !strings.Contains(got, "Beta: no work today.") {
		t.Fatalf("today: %q", got)
	}
	if got := r.hub.statsAsked(); !slices.Contains(got, "alpha 7d") || !slices.Contains(got, "alpha today") || len(got) != 10 {
		t.Fatalf("asked: %q", got)
	}
}

func TestStatsOfOneTeamInFull(t *testing.T) {
	r := newRig(t, "Alpha", "Web shop", "Today")
	r.hub.mu.Lock()
	r.hub.figures = map[string]chat.Stats{"alpha": {Back: &chat.SentBack{}}, "web shop": busyWeek(), "today": {Spend: 1, Requests: 1, Unread: true}}
	r.hub.mu.Unlock()
	r.pair()
	full := "Web shop, last 7 days\n\n" +
		"Merged: 3\nSpent: $4.12\nRequest to merge: 2h 10m (median)\n" +
		"Sent back by the review's verdict: 2\nSent back for a clash with merged work: 1\n\n" +
		"Spend by member:\n- Builder: $3.00\n- Lead: $1.12"
	for _, words := range []string{"web shop", "Web shop:", "2"} {
		if got := r.say("/stats " + words); got != full {
			t.Fatalf("%q:\n%q\n%q", words, got, full)
		}
	}
	has(t, r.say("/stats web shop today"), "Web shop, today\n\n")
	has(t, r.say("/stats web shop, TODAY"), "Web shop, today\n\n")
	// A team called so is meant, not the day.
	got := r.say("/stats today")
	has(t, got, "Today, last 7 days\n\n", "Merged: 0", "not complete")
	if strings.Contains(got, "Request to merge") || strings.Contains(got, "Sent back") || strings.Contains(got, "Spend by member") {
		t.Fatalf("lines with nothing behind them: %q", got)
	}
	if got := r.say("/stats alpha"); got != "Alpha: no work in the last 7 days." {
		t.Fatalf("quiet: %q", got)
	}
	r.hub.statsAsked()
	for _, words := range []string{"shop", "9", "0", "shop today"} {
		has(t, r.say("/stats "+words), "There is no team", "1. Alpha", "2. Web shop", "3. Today", "/stats")
	}
	if got := r.hub.statsAsked(); len(got) != 0 {
		t.Fatalf("figures read for no team: %q", got)
	}
}

// /stats never asks which team, and leaves the pin and the talk as they were.
func TestStatsChangesNotWhereMessagesGo(t *testing.T) {
	r := newRig(t, "Alpha", "Beta")
	r.hub.mu.Lock()
	r.hub.teams = append(r.hub.teams, chat.Team{ID: "beta-2", Name: "beta"})
	r.hub.figures = map[string]chat.Stats{"alpha": busyWeek()}
	r.hub.mu.Unlock()
	r.pair()
	has(t, r.say("/stats Beta"), "More than one team", "2. Beta (beta)")
	before := r.say("/team")
	has(t, r.say("/stats 1"), "Alpha, last 7 days")
	r.say("/stats")
	if after := r.say("/team"); after != before {
		t.Fatalf("/team changed: %q, was %q", after, before)
	}
	has(t, r.say("/help"), "/stats")
	if len(r.hub.got()) != 0 || len(r.hub.madeTasks()) != 0 {
		t.Fatalf("the Lead got %q, tasks %q", r.hub.got(), r.hub.madeTasks())
	}
}

func TestStatsWithOneTeamOrNone(t *testing.T) {
	r := newRig(t, "Alpha")
	r.hub.mu.Lock()
	r.hub.figures = map[string]chat.Stats{"alpha": busyWeek()}
	r.hub.mu.Unlock()
	r.pair()
	has(t, r.say("/stats"), "Alpha, last 7 days", "Spend by member:")
	has(t, r.say("/stats today"), "Alpha, today")
	r.hub.mu.Lock()
	r.hub.teams = nil
	r.hub.mu.Unlock()
	has(t, r.say("/stats"), "There is no team yet")
	has(t, r.say("/stats Alpha"), "There is no team yet")
}
