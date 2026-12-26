package factory

// A new team runs on the latest models of one provider the owner is signed
// in to (T-231): the Lead on its strong line, every other member on its
// worker line. A seat keeps the choice "latest Opus", not one version: each
// fresh session takes the newest one Pi offers. No version stands here.

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"rigroll/internal/ofs"
	"rigroll/internal/store"
)

// lineChoice, in place of a provider, makes a model choice a line:
// latest/opus.
const lineChoice = "latest"

// refusedWait is how long a version the provider refused is left alone.
const refusedWait = 24 * time.Hour

// refusedClock is time.Now; a test sets it.
var refusedClock = time.Now

// modelLine is one family of models a seat can follow. Its expression is
// whole names only, so dated copies and special editions do not count; its
// groups are the version.
type modelLine struct {
	key, name string
	re        *regexp.Regexp
}

var modelLines = []modelLine{
	{"opus", "Opus", regexp.MustCompile(`^claude-opus-(\d+)(?:-(\d{1,2}))?$`)},
	{"sonnet", "Sonnet", regexp.MustCompile(`^claude-sonnet-(\d+)(?:-(\d{1,2}))?$`)},
	{"astra", "Astra", regexp.MustCompile(`^gpt-(\d+)(?:\.(\d+))?-astra$`)},
	{"sol", "Sol", regexp.MustCompile(`^gpt-(\d+)(?:\.(\d+))?-sol$`)},
	{"carbon", "Carbon", regexp.MustCompile(`^gemini-(\d+)(?:\.(\d+))?-carbon$`)},
	{"neon", "Neon", regexp.MustCompile(`^gemini-(\d+)(?:\.(\d+))?-neon$`)},
	{"grok", "Grok", regexp.MustCompile(`^grok-(\d+)(?:\.(\d+))?$`)},
}

// maker is a provider as the owner knows it. providers are Pi's names for
// it, the subscription before the key, which costs extra.
type maker struct {
	key, name      string
	providers      []string
	strong, worker string // the lines of the Lead and of the other members
}

// makers, in the order one is preselected.
var makers = []maker{
	{"anthropic", "Anthropic", []string{"anthropic"}, "opus", "sonnet"},
	{"chatgpt", "ChatGPT", []string{"openai-codex", "openai"}, "astra", "sol"},
	{"gemini", "Gemini", []string{"google-ai-ultra", "google"}, "carbon", "neon"},
	{"grok", "Grok", []string{"xai"}, "grok", "grok"},
}

func lineOf(key string) *modelLine {
	for i := range modelLines {
		if modelLines[i].key == key {
			return &modelLines[i]
		}
	}
	return nil
}

func makerOfLine(key string) *maker {
	for i := range makers {
		if makers[i].strong == key || makers[i].worker == key {
			return &makers[i]
		}
	}
	return nil
}

func makerByKey(key string) *maker {
	for i := range makers {
		if makers[i].key == key {
			return &makers[i]
		}
	}
	return nil
}

// MakerOf is the maker a Pi provider belongs to, or "".
func MakerOf(provider string) string {
	for _, mk := range makers {
		if slices.Contains(mk.providers, provider) {
			return mk.key
		}
	}
	return ""
}

// version is a model's version in a line, or ok false when it is not of it.
func (l *modelLine) version(id string) (v [2]int, words string, ok bool) {
	g := l.re.FindStringSubmatch(id)
	if g == nil {
		return v, "", false
	}
	v[0], _ = strconv.Atoi(g[1])
	words = g[1]
	if len(g) > 2 && g[2] != "" {
		v[1], _ = strconv.Atoi(g[2])
		words += "." + g[2]
	}
	return v, words, true
}

// newest is the newest version of a line in the list, of the first of the
// maker's providers that has one.
func newest(list []ModelRef, key string, refused func(ModelRef) bool) (ModelRef, bool) {
	l, mk := lineOf(key), makerOfLine(key)
	if l == nil || mk == nil {
		return ModelRef{}, false
	}
	for _, p := range mk.providers {
		var best ModelRef
		var at [2]int
		found := false
		for _, m := range list {
			if m.Provider != p || refused != nil && refused(m) {
				continue
			}
			v, _, ok := l.version(m.ID)
			if ok && (!found || v[0] > at[0] || v[0] == at[0] && v[1] > at[1]) {
				best, at, found = m, v, true
			}
		}
		if found {
			return best, true
		}
	}
	return ModelRef{}, false
}

// seatWords is a model of a line as the owner reads it: Astra 6.3.
func seatWords(m ModelRef) string {
	for i := range modelLines {
		if _, v, ok := modelLines[i].version(m.ID); ok {
			return modelLines[i].name + " " + v
		}
	}
	return modelWords(m.String())
}

// movedWords names the two models of a note that says one took the other's
// place. Across providers each gets the sign-in or key it is on, so a move to
// a paid key is seen.
func (f *Factory) movedWords(a, b ModelRef) (string, string) {
	if a.Provider == b.Provider {
		return seatWords(a), seatWords(b)
	}
	return seatWords(a) + " (" + f.paidWith(a.Provider) + ")", seatWords(b) + " (" + f.paidWith(b.Provider) + ")"
}

// paidWith is what a model of a Pi provider is paid with.
func (f *Factory) paidWith(provider string) string {
	switch provider {
	case "openai-codex":
		return "your ChatGPT sign-in"
	case "google-ai-ultra":
		return "your Google AI Ultra sign-in"
	case "google":
		return "your Google API key, which costs extra"
	case "openai": // by ChatGPT sign-in or by key
		if f.opt.Plan != nil && !f.opt.Plan.ByKey(provider) {
			return "your OpenAI sign-in"
		}
		return "your OpenAI API key, which costs extra"
	}
	return provider
}

// latestLabel is the choice of a line as the page shows it.
func latestLabel(key string, on ModelRef) string {
	l := lineOf(key)
	if l == nil {
		return ""
	}
	if _, v, ok := l.version(on.ID); ok {
		return "Latest " + l.name + " (now " + v + ")"
	}
	return "Latest " + l.name
}

// LatestChoice is one line Pi offers a version of, for the model lists.
type LatestChoice struct {
	ID       string `json:"id"`   // latest/opus
	Name     string `json:"name"` // Latest Opus (now 5.6)
	Provider string `json:"provider"`
	Model    string `json:"model"` // the newest now, provider/id
}

// LatestChoices are the lines that the list has a version of.
func LatestChoices(list []ModelRef) []LatestChoice {
	out := []LatestChoice{}
	for _, l := range modelLines {
		if m, ok := newest(list, l.key, nil); ok {
			out = append(out, LatestChoice{lineChoice + "/" + l.key, latestLabel(l.key, m), m.Provider, m.String()})
		}
	}
	return out
}

// Maker is one provider a new team can run on.
type Maker struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// Makers are the providers of the list a new team can run on, the first to
// be preselected first.
func Makers(list []ModelRef) []Maker {
	var out []Maker
	for _, mk := range makers {
		_, a := newest(list, mk.strong, nil)
		_, b := newest(list, mk.worker, nil)
		if a || b {
			out = append(out, Maker{mk.key, mk.name})
		}
	}
	return out
}

// folderModel is the model the team's folder names for a member: its own,
// else the workers' default. Only one Pi offers counts.
func folderModel(def *ofs.Factory, name string, list []ModelRef) string {
	named, _ := def.Workers[name].Front["model"].(string)
	for _, key := range []string{"workerDefaults", "agentDefaults"} {
		if named == "" {
			d, _ := def.Raw[key].(map[string]any)
			named, _ = d["model"].(string)
		}
	}
	named = strings.TrimSpace(named)
	if slices.ContainsFunc(list, func(m ModelRef) bool { return m.String() == named }) {
		return named
	}
	return ""
}

// seatStart is the model, and the line if it follows one, of a member that
// has none yet: in a team being made (creating), or in one that was made on
// a maker. In order: the flags of this start, the folder's own model, the
// maker's line, and what counted before. A team from before has neither and
// gets what it always did.
func (o Options) seatStart(def *ofs.Factory, name string, creating bool, makerKey string, list func() []ModelRef) (model, line string) {
	tier := extOf(def.Workers[name]).Tier
	today := o.DefaultModel
	if t := o.TierModels[tier]; t != "" {
		today = t
	}
	mk := makerByKey(makerKey)
	if !creating && mk == nil {
		return today, ""
	}
	if flag := o.FlagTiers[tier]; flag != "" {
		return flag, ""
	}
	if mk != nil && o.DefaultModel != "" {
		return o.DefaultModel, "" // --model
	}
	var models []ModelRef
	if list != nil {
		models = list()
	}
	if o.DefaultModel == "" {
		if m := folderModel(def, name, models); m != "" {
			return m, ""
		}
	}
	if mk != nil {
		key := mk.worker
		if name == def.Foreman {
			key = mk.strong
		}
		if m, ok := newest(models, key, nil); ok {
			return m.String(), key
		}
	}
	return today, ""
}

// SeatPreview is what one member of a team about to be made starts on.
type SeatPreview struct {
	Name  string `json:"name"`
	Model string `json:"model"` // provider/id; "" is Pi's own default
	Words string `json:"words"`
}

// PreviewSeats says what each of the named members of def starts on in
// project on a maker, by the rule Open follows. A folder that had a team
// keeps that team's models.
func (o Options) PreviewSeats(def *ofs.Factory, names []string, project, makerKey string, list []ModelRef) []SeatPreview {
	var st State
	had := false
	if project != "" {
		had, _ = store.ReadJSON(filepath.Join(StateDir(project), "state.json"), &st)
	}
	if had {
		makerKey = st.Provider
	}
	var out []SeatPreview
	for _, n := range names {
		var model, line string
		if ms := st.Members[n]; ms != nil && ms.Model != nil && ms.Model.Provider != noProvider {
			model, line = ms.Model.String(), ms.Line
		} else {
			model, line = o.seatStart(def, n, !had, makerKey, func() []ModelRef { return list })
		}
		s := SeatPreview{Name: n, Model: model, Words: model}
		if p, id, ok := strings.Cut(model, "/"); ok && line != "" {
			s.Words = latestLabel(line, ModelRef{p, id})
		} else if model == "" {
			s.Words = "Pi's own default"
		}
		out = append(out, s)
	}
	return out
}

// LeadProvider is the provider the Lead of the team in project runs on, or
// "" when it has none stored.
func LeadProvider(project string) string {
	def, err := ofs.Load(DefDir(project))
	if err != nil {
		return ""
	}
	var st State
	store.ReadJSON(filepath.Join(StateDir(project), "state.json"), &st)
	if ms := st.Members[def.Foreman]; ms != nil && ms.Model != nil {
		return ms.Model.Provider
	}
	return ""
}

// --- a running team ---

func (f *Factory) models() []ModelRef {
	if f.opt.Models == nil {
		return nil
	}
	return f.opt.Models()
}

// refusedLocked says whether the provider refused this version lately. Call
// with f.mu held.
func (f *Factory) refusedLocked(m ModelRef) bool {
	at, ok := f.st.Refused[m.String()]
	return ok && refusedClock().Sub(at) < refusedWait
}

// pinnedLocked is the version m's session took, while it still holds: the
// owner picked nothing since and the provider did not refuse it. Call with
// f.mu held.
func (f *Factory) pinnedLocked(m *Member) *ModelRef {
	ms, s := m.state(), f.st.Sessions[m.sessKey()]
	if ms == nil || ms.Line == "" || s == nil || s.Model == nil || s.Pick != ms.Pick || f.refusedLocked(*s.Model) {
		return nil
	}
	return s.Model
}

// seatModelLocked is the model m's session runs on: the role's, or for a
// seat on a line the version its session took. Call with f.mu held.
func (f *Factory) seatModelLocked(m *Member) *ModelRef {
	if p := f.pinnedLocked(m); p != nil {
		return p
	}
	if ms := m.state(); ms != nil {
		return ms.Model
	}
	return nil
}

// pinLocked keeps the version m's session runs on. Call with f.mu held.
func (m *Member) pinLocked(model ModelRef) {
	s := m.sess()
	s.Model, s.Pick = &model, m.state().Pick
}

// takeLatest puts a session of a seat on a line that has no version yet on
// the newest one, before its Pi starts. A session keeps its version, so a
// seat never moves in the middle of a task.
func (m *Member) takeLatest() {
	f := m.f
	f.mu.Lock()
	ms := m.state()
	line, pinned := ms.Line, f.pinnedLocked(m) != nil
	f.mu.Unlock()
	if line == "" || pinned {
		return
	}
	list := f.models()
	f.mu.Lock()
	on, ok := newest(list, line, f.refusedLocked)
	if !ok || ms.Line != line {
		f.mu.Unlock()
		return
	}
	m.pinLocked(on)
	text := ""
	if ms.Model != nil && *ms.Model != on {
		now, was := f.movedWords(on, *ms.Model)
		text = m.shownNameLocked() + " now runs on " + now + ", the newest Pi offers, in place of " + was + "."
	}
	ms.Model = &on
	f.saveState()
	f.mu.Unlock()
	if text != "" {
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: text})
		f.changed()
	}
}

// shownNameLocked is the name the owner knows a copy by. Call with f.mu
// held.
func (m *Member) shownNameLocked() string {
	if len(m.role.copies) <= 1 {
		return m.displayName()
	}
	return m.copyLabel()
}

// freshPinLocked drops the version of a role's own chat that starts fresh.
// A task's session keeps it, also through fresh starts. Call with f.mu held.
func (m *Member) freshPinLocked(key string) {
	if m.ownChat(key) {
		if s := m.f.st.Sessions[key]; s != nil {
			s.Model = nil
		}
	}
}

var (
	// What a provider says of a model it does not serve this account.
	refusedSaid = regexp.MustCompile(`(?i)not[ _]found|does not exist|not supported|unsupported|not have access|no access|not have permission|permission[_ ]denied|permission_error|not available`)
	// What says nothing about the model: it is busy or a limit is spent.
	busySaid = regexp.MustCompile(`(?i)overload|rate.?limit|usage.?limit|quota|\b429\b|\b503\b|\b529\b`)
)

// isRefusal says whether a failed model call refuses the model id itself,
// and is not a spent limit, an overload or a lost sign-in.
func isRefusal(said, id string) bool {
	if isLimitError(said) || busySaid.MatchString(said) || signInWhy(said, "") != "" {
		return false
	}
	l := strings.ToLower(said)
	return strings.Contains(l, "model_not_found") || strings.Contains(l, strings.ToLower(id)) && refusedSaid.MatchString(said)
}

// refusedGoOn is what a member is asked after the provider refused its
// model and it was moved back.
const refusedGoOn = "Your last model call was refused by the provider and was not answered. You now run on another model: carry on with the message before this one."

// modelRefused takes a failed model call of a seat on a line. If the
// provider refused the version, the seat goes back to the one before, and
// m's Pi starts again on it before its next turn.
func (f *Factory) modelRefused(m *Member, said string) {
	m.mu.Lock()
	fell := m.fellBack != nil
	m.mu.Unlock()
	f.mu.Lock()
	ms := m.state()
	line, was := ms.Line, f.seatModelLocked(m)
	f.mu.Unlock()
	if line == "" || fell || was == nil || !isRefusal(said, was.ID) {
		return
	}
	bad := *was
	list := f.models()
	f.mu.Lock()
	if f.st.Refused == nil {
		f.st.Refused = map[string]time.Time{}
	}
	f.st.Refused[bad.String()] = refusedClock()
	back, ok := newest(list, line, f.refusedLocked)
	mk := makerOfLine(line)
	name := m.shownNameLocked()
	text := mk.name + " refused " + seatWords(bad) + " and Pi offers no other version to try, so " + name + " cannot work on " + lineOf(line).name + ". Pick another model in Settings > Members."
	if ok {
		m.pinLocked(back)
		if ms.Model != nil && *ms.Model == bad {
			ms.Model = &back
		}
		badWords, backWords := f.movedWords(bad, back)
		on := " is back on "
		if back.Provider != bad.Provider {
			on = " now runs on " // the same version, perhaps
		}
		text = mk.name + " refused " + badWords + ", so " + name + on + backWords + ". rig-roll tries " + badWords + " again in a day at the earliest."
	}
	f.saveState()
	f.mu.Unlock()
	if ok {
		m.mu.Lock()
		m.moved, m.needRestart, m.liveModel = true, true, &back
		m.mu.Unlock()
	}
	f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: text})
	f.emitMember(m)
	f.changed()
}

// takeMoved reports, once, that m was moved back in its last turn.
func (m *Member) takeMoved() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	moved := m.moved
	m.moved = false
	return moved
}

// goOnAfterRefusal asks again when the refused turn was not one rig-roll
// waits for (the owner's own words): that one retries itself.
func (m *Member) goOnAfterRefusal(replyTo string) {
	m.mu.Lock()
	waited, stops := m.asking, m.sentStops // a Stop of the refused turn holds
	m.mu.Unlock()
	if waited || !m.takeMoved() {
		return
	}
	go func() {
		// Not sayWith: the message before this one may still be on its way,
		// and waiting for it is not the handover note sayWith would name.
		m.idleMu.Lock()
		defer m.idleMu.Unlock()
		if err := m.sayLocked(refusedGoOn, replyTo, nil, stops); err != nil {
			m.f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: "The message could not be given again: " + err.Error()})
		}
	}()
}

// sayPaidPick says in the activity that a line picked by hand starts on a
// paid key although the owner is signed in to the maker's subscription.
func (f *Factory) sayPaidPick(m *Member, key string, on ModelRef) {
	mk := makerOfLine(key)
	sub := mk.providers[0]
	theirs := slices.DeleteFunc(slices.Clone(f.models()), func(o ModelRef) bool { return o.Provider != sub })
	paid := f.paidWith(on.Provider)
	if on.Provider == sub || len(theirs) == 0 || !strings.HasSuffix(paid, "costs extra") {
		return
	}
	why := "Pi offers no " + lineOf(key).name + " model there."
	if was, ok := newest(theirs, key, nil); ok { // passed over, so refused
		why = mk.name + " refused " + seatWords(was) + " there within the last day."
	}
	f.mu.Lock()
	name := m.displayName()
	f.mu.Unlock()
	f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: name + " now runs on " + seatWords(on) + " (" + paid + "), not on " + f.paidWith(sub) + ": " + why})
}

// pickLatest is the model a choice of a line stands for now.
func (f *Factory) pickLatest(key string) (ModelRef, error) {
	l := lineOf(key)
	if l == nil {
		return ModelRef{}, fmt.Errorf("There is no line of models called %q.", key)
	}
	list := f.models()
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := newest(list, key, f.refusedLocked)
	if !ok {
		return ModelRef{}, fmt.Errorf("Pi offers no %s model with this sign-in.", l.name)
	}
	return m, nil
}

// For the New factory chat (internal/builder), which follows a maker's strong
// line as a new team's Lead does.

// RefusedWait is how long a version the provider refused is left alone.
const RefusedWait = refusedWait

// RefusedGoOn is what a Pi is asked after it was moved off a refused model.
const RefusedGoOn = refusedGoOn

// StrongModel is the newest version of a maker's strong line that refused
// does not rule out.
func StrongModel(list []ModelRef, makerKey string, refused func(ModelRef) bool) (ModelRef, bool) {
	mk := makerByKey(makerKey)
	if mk == nil {
		return ModelRef{}, false
	}
	return newest(list, mk.strong, refused)
}

// IsRefusal says whether a failed model call refuses the model id itself.
func IsRefusal(said, id string) bool { return isRefusal(said, id) }
