package chat

// The phone's /stats (docs/design.md 8.11): each team's figures for the last
// 7 days or today, as its Analytics page has them. rig-roll answers it
// itself, without a turn of any member.

import (
	"fmt"
	"math"
	"strings"
)

// Stats are a team's figures of one period.
type Stats struct {
	Spend    float64
	Requests int
	Unread   bool // not every conversation file is read yet
	Merged   int
	ToMerge  float64       // seconds from request to merge, the median
	Back     *SentBack     // nil: the team builds nothing
	Members  []MemberSpend // those that spent, the most first
}

// SentBack is how often work went back to be built again.
type SentBack struct{ Verdict, Clash int }

// MemberSpend is one member's part of the spend.
type MemberSpend struct {
	Name  string
	Spend float64
}

func (s Stats) quiet() bool {
	return !s.Unread && s.Spend == 0 && s.Requests == 0 && s.Merged == 0 && (s.Back == nil || *s.Back == SentBack{})
}

const unreadStats = "\nStill reading conversation files, so these figures are not complete. Send /stats again."

// statsAsked reads the words after /stats: a team, "today", both or neither.
// Without a team and with several, team is empty. bad says why the words
// name no team.
func statsAsked(teams []Team, words string) (period string, team teamKey, bad string) {
	period, words = "7d", strings.Trim(words, ":, ")
	// A team whose name ends in "today" is meant, not the day.
	if f := strings.Fields(words); len(f) > 0 && strings.EqualFold(f[len(f)-1], "today") && len(named(teams, words)) == 0 {
		period, words = "today", strings.TrimRight(words[:len(words)-len(f[len(f)-1])], ":, \n\t")
	}
	if words == "" {
		if len(teams) == 1 {
			team = keyOf(teams[0])
		}
		return period, team, ""
	}
	found := picked(teams, words)
	switch {
	case len(found) == 1:
		return period, keyOf(found[0]), ""
	case len(teams) == 0:
		return period, team, teamList(teams, teamKey{}, teamKey{})
	case len(found) > 1:
		bad = "More than one team is called that."
	default:
		bad = "There is no team " + quote(words) + "."
	}
	bad += "\n\nYour teams:\n"
	for i, t := range teams {
		bad += fmt.Sprintf("%d. %s\n", i+1, label(teams, t))
	}
	return period, team, bad + "Send /stats with a number or a name, for example /stats 1."
}

// stats is the answer to /stats: a few lines per team, or the chosen team in
// full.
func (b *Bridge) stats(teams []Team, chosen teamKey, period string) string {
	head, in := "last 7 days", "in the last 7 days"
	if period == "today" {
		head, in = "today", "today"
	}
	if chosen.Team != "" {
		t, ok := find(teams, chosen)
		if !ok {
			return "That team was removed."
		}
		name := label(teams, t)
		s, said := b.figures(t.ID, name, period, in)
		if said != "" {
			return said
		}
		return fullStats(name+", "+head, s)
	}
	if len(teams) == 0 {
		return teamList(teams, teamKey{}, teamKey{})
	}
	out := strings.ToUpper(head[:1]) + head[1:]
	for _, t := range teams {
		name := label(teams, t)
		s, said := b.figures(t.ID, name, period, in)
		if said == "" {
			said = fmt.Sprintf("%s: %d merged, $%.2f spent", name, s.Merged, s.Spend)
			if s.Back != nil {
				said += fmt.Sprintf("\nSent back: %d by the review's verdict, %d for a clash", s.Back.Verdict, s.Back.Clash)
			}
			if s.Unread {
				said += unreadStats
			}
		}
		out += "\n\n" + said
	}
	return out
}

// figures are a team's, or the one line to say when there are none.
func (b *Bridge) figures(team, name, period, in string) (Stats, string) {
	s, ok := b.opt.Teams.Stats(team, period)
	switch {
	case !ok:
		return s, name + ": cannot be opened. See rig-roll on your computer."
	case s.quiet():
		return s, name + ": no work " + in + "."
	}
	return s, ""
}

func fullStats(head string, s Stats) string {
	out := head + fmt.Sprintf("\n\nMerged: %d\nSpent: $%.2f", s.Merged, s.Spend)
	if s.Merged > 0 {
		out += "\nRequest to merge: " + lasted(s.ToMerge) + " (median)"
	}
	if s.Back != nil {
		out += fmt.Sprintf("\nSent back by the review's verdict: %d\nSent back for a clash with merged work: %d", s.Back.Verdict, s.Back.Clash)
	}
	if len(s.Members) > 0 {
		out += "\n\nSpend by member:"
		for _, m := range s.Members {
			out += fmt.Sprintf("\n- %s: $%.2f", m.Name, m.Spend)
		}
	}
	if s.Unread {
		out += "\n" + unreadStats
	}
	return out
}

// lasted writes seconds as the page does (dur in page.html).
func lasted(seconds float64) string {
	s := int(math.Round(seconds))
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %dm", s/3600, s%3600/60)
}
