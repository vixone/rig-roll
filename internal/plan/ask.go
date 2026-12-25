package plan

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

var errNoFigures = errors.New("no figures")

// ask gets a provider's limits from its own address. Neither address is
// documented for others, so anything unexpected is a failure.
func (s *Store) ask(ctx context.Context, id string, in signIn) ([]Reading, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	url := s.AnthropicURL
	if id == Codex {
		url = s.CodexURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+in.token)
	req.Header.Set("User-Agent", "rig-roll")
	if id == Codex {
		req.Header.Set("chatgpt-account-id", in.account)
	} else {
		req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errNoFigures
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var rs []Reading
	if id == Codex {
		rs, err = readCodex(b, s.Now())
	} else {
		rs, err = readAnthropic(b)
	}
	if err == nil && len(rs) == 0 {
		err = errNoFigures
	}
	return rs, err
}

// when is a reset time: an RFC 3339 text or seconds since 1970.
func when(v any) time.Time {
	switch x := v.(type) {
	case string:
		t, _ := time.Parse(time.RFC3339, x)
		return t
	case float64:
		if x > 0 {
			return time.Unix(int64(x), 0)
		}
	}
	return time.Time{}
}

func readAnthropic(b []byte) ([]Reading, error) {
	type window struct {
		Utilization *float64 `json:"utilization"`
		ResetsAt    any      `json:"resets_at"`
	}
	var a struct {
		Limits []struct {
			Kind     string   `json:"kind"`
			Percent  *float64 `json:"percent"`
			ResetsAt any      `json:"resets_at"`
			Scope    *struct {
				Model *struct {
					Name string `json:"display_name"`
				} `json:"model"`
			} `json:"scope"`
		} `json:"limits"`
		FiveHour *window `json:"five_hour"`
		SevenDay *window `json:"seven_day"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, err
	}
	var out []Reading
	for _, l := range a.Limits {
		label := ""
		switch {
		case l.Kind == "session":
			label = "5-hour"
		case l.Kind == "weekly_all":
			label = "Weekly"
		case l.Kind == "weekly_scoped" && l.Scope != nil && l.Scope.Model != nil:
			label = Family(l.Scope.Model.Name)
		}
		if label != "" && l.Percent != nil {
			out = append(out, Reading{Label: label, Percent: *l.Percent, ResetAt: when(l.ResetsAt)})
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	for i, w := range []*window{a.FiveHour, a.SevenDay} {
		if w != nil && w.Utilization != nil {
			out = append(out, Reading{Label: []string{"5-hour", "Weekly"}[i], Percent: *w.Utilization, ResetAt: when(w.ResetsAt)})
		}
	}
	return out, nil
}

func readCodex(b []byte, now time.Time) ([]Reading, error) {
	type window struct {
		Used       *float64 `json:"used_percent"`
		Seconds    float64  `json:"limit_window_seconds"`
		ResetAt    float64  `json:"reset_at"`
		ResetAfter float64  `json:"reset_after_seconds"`
	}
	type windows struct {
		Primary   *window `json:"primary_window"`
		Secondary *window `json:"secondary_window"`
	}
	var c struct {
		RateLimit  *windows `json:"rate_limit"`
		Additional []struct {
			Name      string   `json:"limit_name"`
			Feature   string   `json:"metered_feature"`
			RateLimit *windows `json:"rate_limit"`
		} `json:"additional_rate_limits"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	var out []Reading
	add := func(name string, ws *windows) {
		if ws == nil {
			return
		}
		for _, w := range []*window{ws.Primary, ws.Secondary} {
			if w == nil || w.Used == nil || WindowLabel(w.Seconds/60, name) == "" {
				continue
			}
			reset := when(w.ResetAt)
			if reset.IsZero() && w.ResetAfter > 0 {
				reset = now.Add(time.Duration(w.ResetAfter) * time.Second)
			}
			out = append(out, Reading{Label: WindowLabel(w.Seconds/60, name), Percent: *w.Used, ResetAt: reset})
		}
	}
	add("", c.RateLimit)
	for _, a := range c.Additional {
		name := a.Name
		if name == "" {
			name = a.Feature
		}
		add(name, a.RateLimit)
	}
	return out, nil
}
