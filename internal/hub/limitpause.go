package hub

// A team pauses by itself at its account's limit (T-380, docs/design.md
// 8.12). The figures are the hub's, so the hub looks: a team before its
// crews, which a pause takes along as the owner's does.

import (
	"slices"
	"time"

	"rigroll/internal/factory"
)

// limitEvery is how often the limits are looked at; tests shorten it.
var limitEvery = 5 * time.Second

func (h *Hub) limitLoop() {
	t := time.NewTicker(limitEvery)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			h.pauseAtLimits()
		}
	}
}

// pauseAtLimits pauses each team whose account reached its percent.
func (h *Hub) pauseAtLimits() {
	view, entries := h.plan.View(), h.Entries()
	// above are the teams e is a crew of.
	above := func(e Entry) (out []string) {
		for up := e.CrewOf; up != "" && len(out) < len(entries); {
			i := slices.IndexFunc(entries, func(x Entry) bool { return x.ID == up })
			if i < 0 {
				break
			}
			out, up = append(out, up), entries[i].CrewOf
		}
		return out
	}
	order := slices.Clone(entries)
	slices.SortStableFunc(order, func(a, b Entry) int { return len(above(a)) - len(above(b)) })
	for _, e := range order {
		f := h.Factory(e.ID)
		if f == nil {
			continue
		}
		var done []map[string]string
		for _, id := range above(e) {
			if up := h.Factory(id); up != nil {
				done = append(done, up.LimitWindows())
			}
		}
		hit := f.LimitDue(view, done...)
		if hit == nil || !f.PauseAtLimit(hit, "") {
			continue
		}
		for _, c := range h.crewsUnder(e.ID) {
			if crew := h.Factory(c.ID); crew != nil {
				if p := crew.Paused(); p == nil || goesWith(p, e.ID, hit.Until) {
					crew.PauseAtLimit(hit, e.ID)
				}
			}
		}
	}
}

// goesWith says whether a paused crew is taken along by a pause of the team
// id that ends at end, "" for never: one paused with it already, or one a
// limit paused that would not go on any later. Any other stays as it is.
func goesWith(p *factory.Pause, id, end string) bool {
	return p.From == id || p.Why != "" && (end == "" || p.Until <= end)
}
