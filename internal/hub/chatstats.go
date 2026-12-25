package hub

import (
	"cmp"
	"slices"

	"rigroll/internal/chat"
)

// The hub's side of the phone's /stats (internal/chat/stats.go).

// Stats are a team's figures of a period, those of its Analytics page.
func (h *Hub) Stats(team, period string) (chat.Stats, bool) {
	f := h.Factory(team)
	if f == nil {
		return chat.Stats{}, false
	}
	a := f.Analytics(period, "")
	s := chat.Stats{Spend: a.Spend, Requests: a.Requests, Unread: a.Read < a.Total, Merged: a.Flow.Merged, ToMerge: a.Flow.ToMerge}
	for _, row := range a.Flow.SentBack {
		if s.Back == nil {
			s.Back = &chat.SentBack{}
		}
		if row.Kind == "clash" {
			s.Back.Clash = row.Count
		} else {
			s.Back.Verdict = row.Count
		}
	}
	for _, seat := range a.Seats {
		if seat.Spend > 0 {
			s.Members = append(s.Members, chat.MemberSpend{Name: seat.Name, Spend: seat.Spend})
		}
	}
	slices.SortStableFunc(s.Members, func(x, y chat.MemberSpend) int { return cmp.Compare(y.Spend, x.Spend) })
	return s, true
}
