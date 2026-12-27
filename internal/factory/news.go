package factory

import (
	"cmp"
	"slices"
)

// NewsKept is how many ended tasks each team gives All factories.
const NewsKept = 20

// News is one ended task, as All factories lists it.
type News struct {
	ID      string `json:"id"`
	Member  string `json:"member"`
	Title   string `json:"title"`
	Summary string `json:"summary,omitempty"`
	Lane    string `json:"lane"`
	Failed  bool   `json:"failed,omitempty"`
	EndedAt string `json:"endedAt"`
}

// News is the team's newest ended tasks, a goal's pieces left out.
func (f *Factory) News() []News {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []News
	for _, it := range f.items {
		if it.Kind != "conversation" || f.inGoal(it) {
			continue
		}
		if s := it.summary(); s.EndedAt != "" {
			out = append(out, News{it.ID, it.Member, it.Title, it.Summary, it.Lane, s.Failed, s.EndedAt})
		}
	}
	slices.SortFunc(out, func(a, b News) int {
		return cmp.Or(cmp.Compare(b.EndedAt, a.EndedAt), cmp.Compare(idNum(b.ID), idNum(a.ID)))
	})
	return out[:min(len(out), NewsKept)]
}
