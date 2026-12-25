// Package plan keeps how much of the owner's subscription limits is used
// (T-229). The figures belong to the account, so there is one store for the
// hub. Members' own model answers fill it; a provider's address is asked
// only for what they do not give.
//
// Sign-in tokens are only read, never renewed (only Pi does that), and only
// numbers, reset times and labels are kept.
package plan

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"rigroll/internal/store"
)

// The two providers, by Pi's names.
const (
	Anthropic = "anthropic"
	Codex     = "openai-codex"
)

// WarnAt is the percent from which the top bar shows a limit unasked.
const WarnAt = 80

const (
	// askEvery: a provider's address is asked when a figure is older than
	// this, and at most once in this time.
	askEvery = 5 * time.Minute
	// fresh: the same figure seen again within this is not written again.
	fresh = time.Minute
)

var timeout = 10 * time.Second

var ids = []string{Anthropic, Codex}

var names = map[string]string{Anthropic: "Claude", Codex: "ChatGPT"}

// Reading is one limit as a model answer or a provider's address told it.
type Reading struct {
	Label string // "5-hour", "Weekly", a model family such as "Fable"
	// Scope is Anthropic's id of a model's own limit. A reading with a scope
	// and no label takes the label the scope was seen with before.
	Scope   string
	Percent float64 // 0-100
	ResetAt time.Time
}

// View is what the page and team_read show.
type View struct {
	Providers []Provider `json:"providers"`
	WarnAt    int        `json:"warnAt"`
}

// Provider is one provider's sign-in and limits.
type Provider struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`           // plan, key or none
	Seen   string  `json:"seen,omitempty"` // the oldest figure shown
	Note   string  `json:"note,omitempty"`
	Limits []Limit `json:"limits"`
}

// Limit is one limit; Percent is nil when it is not known.
type Limit struct {
	Label   string   `json:"label"`
	Percent *float64 `json:"percent"`
	ResetAt string   `json:"resetAt,omitempty"`
	Seen    string   `json:"seen,omitempty"`
}

// Store is the hub's one record of the limits.
type Store struct {
	// The addresses and the clock; tests replace them.
	AnthropicURL, CodexURL string
	Now                    func() time.Time

	file, authDir string
	onChange      func()

	mu    sync.Mutex
	kept  map[string]*kept
	tried map[string]time.Time
	busy  map[string]bool
	notes map[string]string
}

type kept struct {
	// Full: the provider's address has said which limits the plan has.
	Full   bool               `json:"full,omitempty"`
	Limits map[string]*figure `json:"limits,omitempty"` // by label
	Scopes map[string]string  `json:"scopes,omitempty"` // Anthropic's scope id -> label
}

type figure struct {
	Percent float64 `json:"percent"`
	ResetAt string  `json:"resetAt,omitempty"`
	Seen    string  `json:"seen"`
}

// Open reads the store in file. authDir is the Pi agent directory whose
// auth.json says how the owner is signed in; onChange may be nil.
func Open(file, authDir string, onChange func()) *Store {
	s := &Store{AnthropicURL: "https://api.anthropic.com/api/oauth/usage", CodexURL: "https://chatgpt.com/backend-api/wham/usage",
		Now: time.Now, file: file, authDir: authDir, onChange: onChange,
		kept: map[string]*kept{}, tried: map[string]time.Time{}, busy: map[string]bool{}, notes: map[string]string{}}
	// A damaged file is no loss: the figures are read again.
	if _, err := store.ReadJSON(file, &s.kept); err != nil || s.kept == nil {
		s.kept = map[string]*kept{}
	}
	return s
}

func (s *Store) of(id string) *kept {
	k := s.kept[id]
	if k == nil {
		k = &kept{}
		s.kept[id] = k
	}
	if k.Limits == nil {
		k.Limits = map[string]*figure{}
	}
	return k
}

// Seen takes the readings of one of a member's model answers.
func (s *Store) Seen(id string, rs []Reading) {
	if names[id] == "" || len(rs) == 0 {
		return
	}
	now := s.Now()
	s.mu.Lock()
	k := s.of(id)
	changed := false
	for _, r := range rs {
		if r.Scope != "" {
			if r.Label == "" {
				r.Label = k.Scopes[r.Scope]
			} else if k.Scopes[r.Scope] != r.Label {
				if k.Scopes == nil {
					k.Scopes = map[string]string{}
				}
				k.Scopes[r.Scope] = r.Label
				changed = true
			}
		}
		if r.Label == "" {
			continue
		}
		f := newFigure(r, now)
		if old := k.Limits[r.Label]; old != nil && old.Percent == f.Percent && old.ResetAt == f.ResetAt {
			if seen, _ := time.Parse(time.RFC3339, old.Seen); now.Sub(seen) < fresh {
				continue
			}
		}
		k.Limits[r.Label] = f
		changed = true
	}
	if changed {
		delete(s.notes, id)
		s.save()
	}
	s.mu.Unlock()
	if changed {
		s.changed()
	}
}

func newFigure(r Reading, at time.Time) *figure {
	f := &figure{Percent: math.Round(min(max(r.Percent, 0), 100)*10) / 10, Seen: at.UTC().Format(time.RFC3339)}
	if !r.ResetAt.IsZero() {
		f.ResetAt = r.ResetAt.UTC().Format(time.RFC3339)
	}
	return f
}

// save writes the store. Call with s.mu held.
func (s *Store) save() { store.WriteJSON(s.file, s.kept) }

func (s *Store) changed() {
	if s.onChange != nil {
		s.onChange()
	}
}

// View is the limits as they stand now.
func (s *Store) View() View {
	auth := s.auth()
	s.mu.Lock()
	defer s.mu.Unlock()
	v := View{WarnAt: WarnAt}
	for _, id := range ids {
		v.Providers = append(v.Providers, s.viewLocked(id, s.signIn(auth, id)))
	}
	return v
}

func (s *Store) viewLocked(id string, in signIn) Provider {
	p := Provider{ID: id, Name: names[id], Kind: in.kind, Limits: []Limit{}}
	if in.kind != "plan" {
		return p
	}
	now := s.Now()
	switch {
	case in.token == "":
		p.Note = "rig-roll cannot ask for figures with this " + names[id] + " sign-in."
	case in.expired(now):
		p.Note = "The sign-in has expired, so newer figures are not known now. Pi renews it when a member next runs."
	default:
		p.Note = s.notes[id]
	}
	k := s.of(id)
	var labels []string
	if !k.Full {
		labels = []string{"Weekly"}
		if id == Anthropic {
			labels = []string{"5-hour", "Weekly", "Fable"}
		}
	}
	for l := range k.Limits {
		if !slices.Contains(labels, l) {
			labels = append(labels, l)
		}
	}
	slices.SortFunc(labels, func(a, b string) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	for _, label := range labels {
		l := Limit{Label: label}
		if f := k.Limits[label]; f != nil {
			l.ResetAt, l.Seen = f.ResetAt, f.Seen
			if reset, err := time.Parse(time.RFC3339, f.ResetAt); err != nil || now.Before(reset) {
				v := f.Percent
				l.Percent = &v
				if p.Seen == "" || f.Seen < p.Seen {
					p.Seen = f.Seen
				}
			}
		}
		p.Limits = append(p.Limits, l)
	}
	return p
}

func rank(label string) int {
	switch label {
	case "5-hour":
		return 0
	case "Weekly":
		return 1
	}
	return 2
}

// Refresh asks a provider's own address where the owner has a plan there and
// a figure is missing, past its reset or old. It returns once the answers
// are in; a provider already being asked is left to that.
func (s *Store) Refresh(ctx context.Context) {
	auth := s.auth()
	var wg sync.WaitGroup
	for _, id := range ids {
		in := s.signIn(auth, id)
		now := s.Now()
		s.mu.Lock()
		ask := in.kind == "plan" && in.token != "" && !in.expired(now) && !s.busy[id] &&
			(s.tried[id].IsZero() || now.Sub(s.tried[id]) >= askEvery) && s.oldLocked(id, in, now)
		if ask {
			s.busy[id], s.tried[id] = true, now
		}
		s.mu.Unlock()
		if !ask {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			rs, err := s.ask(ctx, id, in)
			s.mu.Lock()
			delete(s.busy, id)
			if err != nil {
				// The error is not shown: nothing of the request goes out.
				s.notes[id] = "Could not ask " + map[string]string{Anthropic: "Anthropic", Codex: "ChatGPT"}[id] + " for newer figures just now."
			} else {
				s.replaceLocked(id, rs, now)
			}
			s.mu.Unlock()
			s.changed()
		}()
	}
	wg.Wait()
}

func (s *Store) oldLocked(id string, in signIn, now time.Time) bool {
	for _, l := range s.viewLocked(id, in).Limits {
		seen, _ := time.Parse(time.RFC3339, l.Seen)
		if l.Percent == nil || now.Sub(seen) > askEvery {
			return true
		}
	}
	return false
}

// replaceLocked takes a provider's whole answer, asked at at: it says which
// limits the plan has. A member's figure newer than the question stays.
func (s *Store) replaceLocked(id string, rs []Reading, at time.Time) {
	k := s.of(id)
	next := map[string]*figure{}
	for _, r := range rs {
		next[r.Label] = newFigure(r, at)
	}
	asked := at.UTC().Format(time.RFC3339)
	for l, f := range k.Limits {
		if f.Seen > asked {
			next[l] = f
		}
	}
	k.Limits, k.Full = next, true
	delete(s.notes, id)
	s.save()
}

type signIn struct {
	kind, token, account string
	expires              int64 // ms since 1970; 0 when not known
}

func (in signIn) expired(now time.Time) bool { return in.expires > 0 && now.UnixMilli() >= in.expires }

type authEntry struct {
	Type      string  `json:"type"`
	Access    string  `json:"access"`
	Expires   float64 `json:"expires"`
	AccountID string  `json:"accountId"`
}

// auth is Pi's auth.json, read and never written.
func (s *Store) auth() map[string]authEntry {
	m := map[string]authEntry{}
	b, err := os.ReadFile(filepath.Join(s.authDir, "auth.json"))
	if err != nil || json.Unmarshal(b, &m) != nil {
		return map[string]authEntry{}
	}
	return m
}

// signIn is how the owner is signed in to a provider, as Pi would take it:
// auth.json first, then the environment.
func (s *Store) signIn(auth map[string]authEntry, id string) signIn {
	if e := auth[id]; e.Type == "oauth" {
		return signIn{kind: "plan", token: e.Access, account: e.AccountID, expires: int64(e.Expires)}
	} else if e.Type != "" {
		return signIn{kind: "key"}
	}
	if id == Anthropic {
		if t := os.Getenv("ANTHROPIC_OAUTH_TOKEN"); t != "" {
			return signIn{kind: "plan", token: t}
		}
		if os.Getenv("ANTHROPIC_API_KEY") != "" {
			return signIn{kind: "key"}
		}
		return signIn{kind: "none"}
	}
	// Pi's "openai" provider also signs in with ChatGPT; its token is not
	// for the usage address, so it is never sent there.
	switch e := auth["openai"]; {
	case e.Type == "oauth":
		return signIn{kind: "plan"}
	case e.Type != "" || os.Getenv("OPENAI_API_KEY") != "":
		return signIn{kind: "key"}
	}
	return signIn{kind: "none"}
}

// Family is a model's family: claude-fable-5-2 and "Claude Fable" are Fable.
func Family(model string) string {
	for _, w := range strings.FieldsFunc(model, func(r rune) bool { return r == '-' || r == ' ' || r == '/' }) {
		if _, err := strconv.Atoi(w); err == nil || strings.EqualFold(w, "claude") || strings.EqualFold(w, "anthropic") {
			continue
		}
		return strings.ToUpper(w[:1]) + w[1:]
	}
	return ""
}

// WindowLabel names a ChatGPT limit by the length of its window; name is
// the limit's own, empty for the plan's main one.
func WindowLabel(minutes float64, name string) string {
	m := int(math.Round(minutes))
	label := ""
	switch {
	case m <= 0:
		return ""
	case m == 10080:
		label = "Weekly"
	case m%1440 == 0:
		label = strconv.Itoa(m/1440) + "-day"
	case m%60 == 0:
		label = strconv.Itoa(m/60) + "-hour"
	default:
		label = strconv.Itoa(m) + "-minute"
	}
	if name != "" && !strings.EqualFold(name, "codex") {
		label += " · " + name
	}
	return label
}

// ByKey says whether Pi calls provider with an API key, paid by use, and not
// with a subscription sign-in.
func (s *Store) ByKey(provider string) bool {
	return s.signIn(s.auth(), provider).kind == "key"
}

var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// AuthDir is the folder whose auth.json says how the owner is signed in.
func (s *Store) AuthDir() string { return s.authDir }
