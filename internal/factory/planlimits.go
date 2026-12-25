package factory

// The owner's subscription limits (T-229). Members' model answers tell them;
// the hub's one plan store (internal/plan) keeps the numbers, apart from the
// model fallback's readings in the team's own state.

import (
	"math"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/plan"
)

// planSeen gives the plan store what one model answer's headers say.
func (f *Factory) planSeen(in LimitHeaders) {
	if f.opt.Plan == nil {
		return
	}
	h := map[string]string{}
	for k, v := range in.Headers {
		h[strings.ToLower(k)] = v
	}
	switch in.Provider {
	case plan.Anthropic:
		f.opt.Plan.Seen(in.Provider, anthropicLimits(in.Model, h))
	case plan.Codex:
		f.opt.Plan.Seen(in.Provider, codexLimits(h))
	}
}

// Plan is the subscription limits, nil where there is no hub to keep them.
func (f *Factory) Plan() *plan.Store { return f.opt.Plan }

// anthropicLimits are the account's 5-hour and weekly limits, and the limits
// of single models, from one response's headers.
func anthropicLimits(model string, h map[string]string) []plan.Reading {
	const prefix = "anthropic-ratelimit-unified-"
	var out []plan.Reading
	for _, w := range [][2]string{{"5h", "5-hour"}, {"7d", "Weekly"}} {
		use, err := strconv.ParseFloat(h[prefix+w[0]+"-utilization"], 64)
		if err != nil {
			continue
		}
		if h[prefix+w[0]+"-status"] == "rejected" {
			use = max(use, 1)
		}
		out = append(out, plan.Reading{Label: w[1], Percent: use * 100, ResetAt: unixTime(h[prefix+w[0]+"-reset"])})
	}
	own, others := readLimit(h, time.Time{})
	scoped := func(label, scope string, r LimitReading) {
		reset, _ := time.Parse(time.RFC3339, r.ResetAt)
		out = append(out, plan.Reading{Label: label, Scope: scope, Percent: r.Percent, ResetAt: reset})
	}
	if own != nil {
		scoped(plan.Family(model), own.Scope, *own)
	}
	for id, r := range others {
		scoped("", id, r)
	}
	return out
}

// codexLimits reads ChatGPT's x-codex headers: x-codex[-name]-primary and
// -secondary, each with a used percent, a window and a reset time.
func codexLimits(h map[string]string) []plan.Reading {
	var out []plan.Reading
	for k, v := range h {
		window, ok := strings.CutSuffix(k, "-used-percent")
		if !ok {
			continue
		}
		base, ok := strings.CutSuffix(window, "-primary")
		if !ok {
			base, ok = strings.CutSuffix(window, "-secondary")
		}
		name, codex := strings.CutPrefix(base, "x-codex")
		use, err := strconv.ParseFloat(v, 64)
		if !ok || !codex || err != nil || math.IsNaN(use) {
			continue
		}
		if name = strings.TrimPrefix(name, "-"); h[base+"-limit-name"] != "" {
			name = h[base+"-limit-name"]
		}
		minutes, _ := strconv.ParseFloat(h[window+"-window-minutes"], 64)
		if label := plan.WindowLabel(minutes, name); label != "" {
			out = append(out, plan.Reading{Label: label, Percent: use, ResetAt: unixTime(h[window+"-reset-at"])})
		}
	}
	return out
}

// unixTime is a header's seconds since 1970, or no time.
func unixTime(s string) time.Time {
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(n), 0)
}
