package factory

// The pause at an account's limit (T-380, docs/design.md 8.12): when the
// 5-hour or the weekly window of an account the members run on reaches the
// team's percent, the team pauses until that window's reset. The hub looks
// (internal/hub/limitpause.go). Each window pauses a team once, so the
// owner's Resume wins.

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"rigroll/internal/plan"
)

// DefaultPauseAt is the percent a team pauses at unless set.
const DefaultPauseAt = 90

// sameWindow: a provider's address and a model's answer may name one window's
// reset a little apart; the next window's is hours later.
const sameWindow = 30 * time.Minute

func (c Config) pauseAt() int {
	if c.PauseAtPercent == nil {
		return DefaultPauseAt
	}
	return *c.PauseAtPercent
}

// LimitHit is a pause at a limit that is due.
type LimitHit struct {
	Until, Why string
	Windows    map[string]string // "provider/window" -> its reset
}

// LimitWindows are the windows the team has paused for, with their resets.
func (f *Factory) LimitWindows() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.st.LimitPaused)
}

// LimitDue is the pause the team's accounts ask for now, or nil. above are
// the windows the teams it is a crew of have paused for.
func (f *Factory) LimitDue(view plan.View, above ...map[string]string) *LimitHit {
	f.mu.Lock()
	defer f.mu.Unlock()
	at := f.st.Config.pauseAt()
	if at <= 0 || f.st.Pause != nil || f.st.Held || f.shut || f.isClosed() {
		return nil
	}
	providers := map[string]bool{}
	for _, m := range f.members {
		if on := f.seatModelLocked(m); on != nil {
			providers[on.Provider] = true
		}
	}
	above = append(above, f.st.LimitPaused)
	hit := &LimitHit{Windows: map[string]string{}}
	var why []string
	var until time.Time
	weekly := false
	for _, p := range view.Providers {
		if !providers[p.ID] {
			continue
		}
	windows:
		for _, l := range p.Limits {
			reset, err := time.Parse(time.RFC3339, l.ResetAt)
			if !accountWindow(l.Label) || l.Percent == nil || *l.Percent < float64(at) || err != nil || !reset.After(pauseNow()) {
				continue
			}
			key := p.ID + "/" + l.Label
			for _, done := range above {
				if was, err := time.Parse(time.RFC3339, done[key]); err == nil && !reset.After(was.Add(sameWindow)) {
					continue windows
				}
			}
			hit.Windows[key] = l.ResetAt
			why = append(why, fmt.Sprintf("The %s account's %s limit is at %.0f%%.", p.Name, strings.ToLower(l.Label), *l.Percent))
			weekly = weekly || l.Label == "Weekly"
			if reset.After(until) {
				until = reset
			}
		}
	}
	if until.IsZero() {
		return nil
	}
	if weekly {
		why = append(why, "The weekly reset can be days away; Resume goes on now and uses up what is left.")
	}
	hit.Until, hit.Why = until.UTC().Format(time.RFC3339), strings.Join(why, " ")
	return hit
}

// PauseAtLimit pauses the team for hit, from as in Pause, and keeps its
// windows. It reports whether it did: a pause the team got meanwhile stays.
func (f *Factory) PauseAtLimit(hit *LimitHit, from string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shut || from == "" && f.st.Pause != nil {
		return false
	}
	if f.st.LimitPaused == nil {
		f.st.LimitPaused = map[string]string{}
	}
	maps.Copy(f.st.LimitPaused, hit.Windows)
	f.pauseLocked("rig-roll", hit.Until, from, hit.Why)
	return true
}
