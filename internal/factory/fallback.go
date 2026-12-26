package factory

// Model fallback (T-81): an Anthropic model with a usage limit of its own
// (Fable) moves its members to another model (Opus 5.5) just before that
// limit is reached, and back once it resets.
//
// The number comes from Anthropic's response headers, which Pi hands to
// rig-roll's extension (rigroll-tools.ts, after_provider_response) and the
// extension posts to /api/agent/limit_seen. On a Fable response,
// anthropic-ratelimit-unified-usage-scopes names the model's own limit as
// "claimed" ({usage_scope, utilization 0-1, resets_at epoch, at_limit}); on
// any other model's response the same scope shows under "others", so the
// reading stays fresh while the member runs on the fallback. The account's
// own 5-hour and weekly windows are shared by every model, so moving to
// another model would not help with them; they are not used.
//
// When no reading is there, a turn that fails with Anthropic's 429
// rate_limit_error is the signal: the member moves to the fallback, the turn
// is asked again there, and the first model is tried again after
// limitRetryWait.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun"
)

// ModelFallback is one rule as the owner set it on Settings > Members.
type ModelFallback struct {
	Model    string `json:"model"`    // provider/id, Anthropic only
	Fallback string `json:"fallback"` // provider/id
	Percent  int    `json:"percent,omitempty"`
	Off      bool   `json:"off,omitempty"`
}

func (r ModelFallback) percent() int {
	if r.Percent <= 0 {
		return ofs.DefaultFallbackPercent
	}
	return r.Percent
}

// FallbackPatch changes or adds the rule for Model. Nil fields are left as
// they are (a new rule takes the spec's, or 95 and on).
type FallbackPatch struct {
	Model    string  `json:"model"`
	Fallback *string `json:"fallback"`
	Percent  *int    `json:"percent"`
	On       *bool   `json:"on"`
}

// LimitReading is what rig-roll last learned of a model's own usage limit.
// Only these numbers are kept, never the headers.
type LimitReading struct {
	Percent float64 `json:"percent"`           // 0-100
	ResetAt string  `json:"resetAt,omitempty"` // RFC 3339; empty when not known
	Seen    string  `json:"seen"`
	Scope   string  `json:"scope,omitempty"` // Anthropic's usage_scope of the model's own limit
	// ErrorOnly: no header said it; a 429 did, so ResetAt is rig-roll's own
	// guess (limitRetryWait).
	ErrorOnly bool `json:"errorOnly,omitempty"`
}

// FallbackInfo is one rule for the page, with the model's last reading.
type FallbackInfo struct {
	Model    string  `json:"model"`
	Fallback string  `json:"fallback"`
	Percent  int     `json:"percent"`
	On       bool    `json:"on"`
	FromSpec bool    `json:"fromSpec,omitempty"` // from factory.yaml, not changed by hand
	Used     float64 `json:"used"`               // the last reading in percent, -1 when none
	ResetAt  string  `json:"resetAt,omitempty"`
	Seen     string  `json:"seen,omitempty"`
}

// limitRetryWait is how long a model that failed on its limit, with no
// reset time known, is left before it is tried again.
var limitRetryWait = 30 * time.Minute

// limitClock is the clock of the fallback rule; tests move it.
var limitClock = time.Now

// fallbackRulesLocked are the rules in force: the owner's, then the spec's
// for models the owner has no rule for. Call with f.mu held.
func (f *Factory) fallbackRulesLocked() []FallbackInfo {
	var out []FallbackInfo
	have := map[string]bool{}
	for _, r := range f.st.Config.ModelFallbacks {
		have[r.Model] = true
		out = append(out, FallbackInfo{Model: r.Model, Fallback: r.Fallback, Percent: r.percent(), On: !r.Off})
	}
	if f.def != nil {
		for _, r := range f.def.ModelFallbacks {
			if have[r.Model] {
				continue
			}
			have[r.Model] = true
			out = append(out, FallbackInfo{Model: r.Model, Fallback: r.Fallback, Percent: ModelFallback{Percent: r.Percent}.percent(), On: true, FromSpec: true})
		}
	}
	for i := range out {
		out[i].Used = -1
		if rd := f.st.Limits[out[i].Model]; rd != nil {
			out[i].Used, out[i].ResetAt, out[i].Seen = rd.Percent, rd.ResetAt, rd.Seen
		}
	}
	return out
}

// Fallbacks are the rules in force, for the page and team_read.
func (f *Factory) Fallbacks() []FallbackInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fallbackRulesLocked()
}

// patchFallbackLocked checks p and returns the owner's rules with it. Call
// with f.mu held; nothing is set.
func (f *Factory) patchFallbackLocked(p FallbackPatch) ([]ModelFallback, error) {
	model := strings.TrimSpace(p.Model)
	var cur *ModelFallback
	for _, r := range f.fallbackRulesLocked() {
		if r.Model == model {
			cur = &ModelFallback{Model: r.Model, Fallback: r.Fallback, Percent: r.Percent, Off: !r.On}
		}
	}
	if cur == nil {
		cur = &ModelFallback{Model: model, Percent: ofs.DefaultFallbackPercent}
	}
	if p.Fallback != nil {
		cur.Fallback = strings.TrimSpace(*p.Fallback)
	}
	if p.Percent != nil {
		if *p.Percent < 1 || *p.Percent > 100 {
			return nil, errors.New("Switch at a percent of the model's limit, from 1 to 100.")
		}
		cur.Percent = *p.Percent
	}
	if p.On != nil {
		cur.Off = !*p.On
	}
	if why := ofs.CheckFallback(cur.Model, cur.Fallback, cur.Percent); why != "" {
		return nil, errors.New(why)
	}
	out := []ModelFallback{}
	done := false
	for _, r := range f.st.Config.ModelFallbacks {
		if r.Model == cur.Model {
			r, done = *cur, true
		}
		out = append(out, r)
	}
	if !done {
		out = append(out, *cur)
	}
	return out, nil
}

// LimitHeaders is what the extension posts for one Anthropic response.
type LimitHeaders struct {
	Provider string            `json:"provider"`
	Model    string            `json:"model"`
	Status   int               `json:"status"`
	Headers  map[string]string `json:"headers"`
}

// scopeUse is one entry of anthropic-ratelimit-unified-usage-scopes.
type scopeUse struct {
	Scope       string  `json:"usage_scope"`
	Utilization float64 `json:"utilization"`
	ResetsAt    float64 `json:"resets_at"`
	AtLimit     bool    `json:"at_limit"`
}

// readLimit turns one response's headers into the reading of the model's
// own limit (nil when they name none) and the readings of other models'
// scopes the response also reports, by scope.
func readLimit(h map[string]string, at time.Time) (own *LimitReading, others map[string]LimitReading) {
	get := func(k string) string {
		for key, v := range h {
			if strings.EqualFold(key, k) {
				return v
			}
		}
		return ""
	}
	reading := func(u scopeUse) LimitReading {
		r := LimitReading{Percent: math.Round(u.Utilization*1000) / 10, Seen: at.UTC().Format(time.RFC3339), Scope: u.Scope}
		if u.AtLimit && r.Percent < 100 {
			r.Percent = 100
		}
		if u.ResetsAt > 0 {
			r.ResetAt = time.Unix(int64(u.ResetsAt), 0).UTC().Format(time.RFC3339)
		}
		return r
	}
	if raw := get("anthropic-ratelimit-unified-usage-scopes"); raw != "" {
		var s struct {
			Claimed *scopeUse           `json:"claimed"`
			Others  map[string]scopeUse `json:"others"`
		}
		if json.Unmarshal([]byte(raw), &s) == nil {
			if s.Claimed != nil {
				r := reading(*s.Claimed)
				own = &r
			}
			for id, u := range s.Others {
				u.Scope = id
				if others == nil {
					others = map[string]LimitReading{}
				}
				others[id] = reading(u)
			}
			return own, others
		}
	}
	// No scopes header: a window of the model's own, such as 7d_oi next to
	// the account's 5h and 7d, says it instead.
	for key, v := range h {
		k := strings.ToLower(key)
		name, ok := strings.CutPrefix(k, "anthropic-ratelimit-unified-")
		if !ok || !strings.HasSuffix(name, "-utilization") {
			continue
		}
		win := strings.TrimSuffix(name, "-utilization")
		if !strings.Contains(win, "_") {
			continue // 5h, 7d: the account's, shared by every model
		}
		u, err := strconv.ParseFloat(v, 64)
		if err != nil {
			continue
		}
		reset, _ := strconv.ParseFloat(get("anthropic-ratelimit-unified-"+win+"-reset"), 64)
		r := reading(scopeUse{Utilization: u, ResetsAt: reset, AtLimit: get("anthropic-ratelimit-unified-"+win+"-status") == "rejected"})
		if own == nil || r.Percent > own.Percent {
			own = &r
		}
	}
	return own, nil
}

// LimitSeen takes the rate-limit headers of one model response a member's
// Pi received.
func (f *Factory) LimitSeen(copyName string, in LimitHeaders) (string, error) {
	f.planSeen(in)
	if in.Provider != "anthropic" {
		return "Not an Anthropic model: nothing to keep.", nil
	}
	own, others := readLimit(in.Headers, limitClock())
	model := in.Provider + "/" + in.Model
	f.mu.Lock()
	if f.st.Limits == nil {
		f.st.Limits = map[string]*LimitReading{}
	}
	changed := false
	if own != nil {
		f.st.Limits[model] = own
		changed = true
	}
	for m, rd := range f.st.Limits {
		if o, ok := others[rd.Scope]; ok && rd.Scope != "" && m != model {
			f.st.Limits[m] = &o
			changed = true
		}
	}
	if changed {
		f.saveState()
	}
	f.mu.Unlock()
	if changed {
		f.changed()
	}
	return "Kept.", nil
}

// isLimitError says whether a failed model call was Anthropic's usage limit.
func isLimitError(msg string) bool {
	l := strings.ToLower(msg)
	return strings.Contains(l, "rate_limit_error") || strings.Contains(l, "429") && strings.Contains(l, "limit")
}

// limitHit records that m's model failed on its limit. A reading of the
// last two minutes that is below the rule's percent means the limit hit
// was the account's, which another model shares: nothing is changed then.
// It reports whether the member now has a fallback to go to.
func (f *Factory) limitHit(m *Member) bool {
	at := limitClock()
	f.mu.Lock()
	defer f.mu.Unlock()
	base, rule := f.ruleOfLocked(m)
	if rule == nil {
		return false
	}
	key := base.String()
	rd := f.st.Limits[key]
	if rd != nil {
		seen, _ := time.Parse(time.RFC3339, rd.Seen)
		if at.Sub(seen) < 2*time.Minute && !rd.ErrorOnly {
			return rd.Percent >= float64(rule.Percent)
		}
	}
	if f.st.Limits == nil {
		f.st.Limits = map[string]*LimitReading{}
	}
	nr := &LimitReading{Percent: 100, Seen: at.UTC().Format(time.RFC3339), ErrorOnly: true, ResetAt: at.Add(limitRetryWait).UTC().Format(time.RFC3339)}
	if rd != nil {
		nr.Scope = rd.Scope
	}
	f.st.Limits[key] = nr
	f.saveState()
	return true
}

// ruleOfLocked is m's own model and the rule for it that is on, if any.
// Call with f.mu held.
func (f *Factory) ruleOfLocked(m *Member) (*ModelRef, *FallbackInfo) {
	on := f.seatModelLocked(m)
	if on == nil || on.Provider != "anthropic" {
		return nil, nil
	}
	base := *on
	for _, r := range f.fallbackRulesLocked() {
		if r.Model == base.String() && r.On {
			r := r
			return &base, &r
		}
	}
	return &base, nil
}

// wantLocked is the model m should take its next turn on: its own, or the
// fallback while the own model is at its limit, and why in words. Call
// with f.mu held.
func (f *Factory) wantLocked(m *Member) (want *ModelRef, fallback bool, why string) {
	base, rule := f.ruleOfLocked(m)
	if rule == nil {
		return base, false, ""
	}
	rd := f.st.Limits[base.String()]
	if rd == nil || rd.Percent < float64(rule.Percent) {
		return base, false, ""
	}
	at := limitClock()
	reset, err := time.Parse(time.RFC3339, rd.ResetAt)
	if rd.ResetAt != "" && err == nil && !at.Before(reset) {
		return base, false, "" // it has reset
	}
	prov, id, _ := strings.Cut(rule.Fallback, "/")
	back := ""
	if rd.ResetAt != "" && err == nil {
		loc, zerr := time.LoadLocation(f.ownerZone())
		if zerr != nil {
			loc = time.Local
		}
		back = clockWords(reset.In(loc), at)
	}
	if rd.ErrorOnly {
		why = fmt.Sprintf("%s hit its usage limit", modelWords(base.String()))
		if back != "" {
			why += ", tried again at " + back
		}
	} else {
		why = fmt.Sprintf("%s is at %s%% of its limit", modelWords(base.String()), strconv.FormatFloat(math.Floor(rd.Percent), 'f', -1, 64))
		if back != "" {
			why += ", back at " + back
		}
	}
	return &ModelRef{prov, id}, true, why
}

// clockWords is a time as the owner reads it: 14:00 today, else with the day,
// in t's own zone.
func clockWords(t, now time.Time) string {
	now = now.In(t.Location())
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("Jan 2 15:04")
}

// modelWords is a model's short name: anthropic/claude-opus-5-5 is Opus 5.5.
func modelWords(model string) string {
	_, id, ok := strings.Cut(model, "/")
	if !ok {
		id = model
	}
	parts := strings.Split(strings.TrimPrefix(id, "claude-"), "-")
	var name, nums []string
	for _, p := range parts {
		if _, err := strconv.Atoi(p); err == nil {
			if len(p) >= 6 {
				continue // a date
			}
			nums = append(nums, p)
		} else if p != "" {
			name = append(name, strings.ToUpper(p[:1])+p[1:])
		}
	}
	out := strings.Join(name, " ")
	if len(nums) > 0 {
		out += " " + strings.Join(nums, ".")
	}
	if out == "" {
		return id
	}
	return out
}

// pickModel puts m's Pi on the model its next turn belongs on, before the
// turn starts; the session and the turn in hand are untouched. A switch is
// told on the member's tab and in the team's activity.
func (m *Member) pickModel(p *pirun.Proc) {
	f := m.f
	f.mu.Lock()
	want, fallback, why := f.wantLocked(m)
	name := m.copyLabel()
	if len(m.role.copies) <= 1 {
		name = m.displayName() // one copy: the owner knows it by the role's name
	}
	f.mu.Unlock()
	m.mu.Lock()
	on := m.fellBack
	m.mu.Unlock()
	if want == nil || p == nil {
		return
	}
	if fallback && on != nil && *on == *want || !fallback && on == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := p.Call(ctx, map[string]any{"type": "set_model", "provider": want.Provider, "modelId": want.ID}); err != nil {
		f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: fmt.Sprintf("%s could not be put on %s: %v", name, modelWords(want.String()), err)})
		return
	}
	w := *want
	m.mu.Lock()
	m.liveModel = &w
	if fallback {
		m.fellBack = &w
	} else {
		m.fellBack = nil
	}
	m.mu.Unlock()
	text := name + " is back on " + modelWords(want.String()) + "."
	if fallback {
		text = fmt.Sprintf("%s now runs on %s: %s.", name, modelWords(want.String()), why)
	}
	f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: text})
	f.emitMember(m)
	f.changed()
}

// runsOnLocked is the line on a role's tab while a copy of it runs on a
// fallback, or "". Call with f.mu held.
func (f *Factory) runsOnLocked(m *Member) string {
	var on *ModelRef
	for _, c := range m.role.copies {
		c.mu.Lock()
		if c.fellBack != nil {
			x := *c.fellBack
			on = &x
		}
		c.mu.Unlock()
	}
	if on == nil {
		return ""
	}
	_, _, why := f.wantLocked(m)
	if why == "" {
		return "Runs on " + modelWords(on.String()) + " until its next turn, then back on its own model."
	}
	return "Runs on " + modelWords(on.String()) + " for now: " + why + "."
}

// limitGoOn is what a member is asked after its turn failed on its model's
// limit and it was moved to the fallback.
const limitGoOn = "Your last model call hit its usage limit and was not answered. You now run on another model: carry on with the message before this one."

// onFallbackNext says whether m's next turn goes to a fallback model it is
// not on yet.
func (m *Member) onFallbackNext() bool {
	m.f.mu.Lock()
	want, fallback, _ := m.f.wantLocked(m)
	m.f.mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	return fallback && (m.fellBack == nil || *m.fellBack != *want)
}
