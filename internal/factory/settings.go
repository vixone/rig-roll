package factory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun"
	"rigroll/internal/store"
	"rigroll/internal/testhub"
)

// MemberPatch is a change to one member's settings. Nil fields are left as
// they are.
type MemberPatch struct {
	DisplayName *string           `json:"displayName"`
	Model       *string           `json:"model"` // "provider/id"
	Thinking    *string           `json:"thinking"`
	HandoverAt  *int              `json:"handoverTokens"` // 0 for never
	ToolsOff    *[]string         `json:"toolsOff"`
	Extensions  *[]string         `json:"extensions"` // the owner's own, on (ownext.go)
	Sections    map[string]string `json:"sections"`
}

var thinkingLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// PatchMember changes a member's settings. Model and thinking apply at once
// through Pi; a new name, prompt or tool switch restarts the member's Pi the
// next time it is idle, and its session continues.
func (f *Factory) PatchMember(name string, p MemberPatch) error {
	m := f.Member(name)
	if m == nil {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	var model *ModelRef
	line := ""
	if p.Model != nil {
		prov, id, ok := strings.Cut(strings.TrimSpace(*p.Model), "/")
		if !ok || prov == "" || id == "" {
			return errors.New("Name the model as provider/id, for example anthropic/claude-haiku-4-5.")
		}
		model = &ModelRef{prov, id}
		if prov == lineChoice {
			on, err := f.pickLatest(id)
			if err != nil {
				return err
			}
			model, line = &on, id
		}
	}
	if p.Thinking != nil && !contains(thinkingLevels, *p.Thinking) {
		return fmt.Errorf("Thinking is one of %s.", strings.Join(thinkingLevels, ", "))
	}
	if p.HandoverAt != nil && *p.HandoverAt < 0 {
		return errors.New("Fresh start at is a number of tokens, or 0 for never.")
	}
	// A prompt that would be refused changes nothing else in the same call.
	if len(p.Sections) > 0 {
		if _, err := f.PromptChange(name, p.Sections); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	f.mu.Lock()
	copies := append([]*Member(nil), m.role.copies...)
	var err error
	if p.Extensions != nil {
		err = checkOwn(m.state().Extensions, *p.Extensions)
	}
	f.mu.Unlock()
	if err != nil {
		return err
	}
	// The model and thinking belong to the role: every running copy takes them.
	for _, c := range copies {
		proc := c.running()
		if proc == nil {
			continue
		}
		if model != nil {
			if _, err := proc.Call(ctx, map[string]any{"type": "set_model", "provider": model.Provider, "modelId": model.ID}); err != nil {
				return err
			}
		}
		if p.Thinking != nil {
			if _, err := proc.Call(ctx, map[string]any{"type": "set_thinking_level", "level": *p.Thinking}); err != nil {
				return err
			}
		}
	}
	restart := false
	f.mu.Lock()
	ms := m.state()
	if model != nil {
		ms.Model, ms.Line = model, line
		ms.Pick++
		for _, c := range copies {
			if line != "" {
				c.pinLocked(*model)
			}
			c.levels = nil // not known for the new model until Pi says
			c.mu.Lock()
			c.fellBack, c.liveModel = nil, model // the owner's pick; the next turn checks its limit
			c.mu.Unlock()
		}
	}
	if p.Thinking != nil {
		ms.Thinking = *p.Thinking
	}
	f.mu.Unlock()
	for _, c := range copies {
		if proc := c.running(); proc != nil && (model != nil || p.Thinking != nil) {
			// Pi lowers the level to what the model can do; keep what it is on.
			f.readLevels(ctx, c, proc)
		}
	}
	f.mu.Lock()
	if p.HandoverAt != nil {
		v := *p.HandoverAt
		ms.HandoverAt = &v
	}
	if p.DisplayName != nil {
		ms.DisplayName = strings.TrimSpace(*p.DisplayName)
		restart = true
	}
	if p.Extensions != nil {
		f.setOwn(m.Name, ms, *p.Extensions)
	}
	if p.ToolsOff != nil {
		rest, ids, only := splitOff(*p.ToolsOff)
		for _, id := range ids {
			ms.Extensions = without(ms.Extensions, id)
		}
		if !only {
			ms.ToolsOff = rest
		}
		restart = true
	}
	f.saveState()
	f.mu.Unlock()
	if line != "" {
		f.sayPaidPick(m, line, *model)
	}
	if len(p.Sections) > 0 {
		if err := f.SetPromptSections(name, p.Sections); err != nil {
			return err
		}
	}
	if restart {
		f.mu.Lock()
		for _, o := range f.members {
			o.mu.Lock()
			o.needRestart = true // every member's prompt names the others
			o.mu.Unlock()
		}
		f.mu.Unlock()
	}
	f.emitMember(m)
	f.changed()
	return nil
}

// LiveModel asks the member's running Pi which model it is on.
func (f *Factory) LiveModel(name string) (string, error) {
	m := f.Member(name)
	if m == nil {
		return "", fmt.Errorf("There is no member %q.", name)
	}
	if err := m.ensure(); err != nil {
		return "", err
	}
	p := m.running()
	if p == nil {
		return "", ErrEnded
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	resp, err := p.Call(ctx, map[string]any{"type": "get_state"})
	if err != nil {
		return "", err
	}
	var st struct {
		Model struct{ ID, Provider string }
	}
	if err := jsonUnmarshal(resp.Data, &st); err != nil {
		return "", err
	}
	return st.Model.Provider + "/" + st.Model.ID, nil
}

// ConfigPatch changes the factory's own settings.
type ConfigPatch struct {
	Name       *string  `json:"name"`
	Check      *string  `json:"check"`
	SpendLimit *float64 `json:"spendLimit"`
	Route      *bool    `json:"route"`
	Auto       *bool    `json:"auto"`
	Scaling    *bool    `json:"scaling"` // the team-wide scaling switch
	// Scaling: the team cap in copies, the idle wait in minutes, and the
	// slow-down point in percent of the daily limit.
	TeamCap       *int     `json:"teamCap"`
	IdleMinutes   *float64 `json:"idleMinutes"`
	SlowAtPercent *int     `json:"slowAtPercent"`
	// LeadFree sets actions the Lead may do without asking (true) or
	// must ask the owner for again (false); others are left as they are.
	LeadFree map[string]bool `json:"leadFree"`
	// BrowserAllow replaces the addresses on this computer a member's
	// browser may open besides its test hub.
	BrowserAllow *[]string `json:"browserAllow"`
	// PageFiles replaces the team's list of page files; an empty list
	// switches the screenshot rule off.
	PageFiles *[]string `json:"pageFiles"`
	// ModelFallback changes or adds the fallback rule of one model.
	ModelFallback *FallbackPatch `json:"modelFallback"`
	// RetroEvery is how many merged tasks a retro comes after; 0 is off.
	RetroEvery *int `json:"retroEvery"`
	// ByLead says the Lead makes this change, at the owner's word.
	ByLead bool `json:"-"`
	// TasksAtOnce is the limit on tasks started at once: a whole number, 1
	// or more, or "" or "auto" for rig-roll to decide (TasksLimit).
	TasksAtOnce json.RawMessage `json:"tasksAtOnce"`
}

// TasksLimit reads TasksAtOnce: given is false when the patch leaves the
// limit as it is, and n is nil when rig-roll is to decide.
func (p ConfigPatch) TasksLimit() (n *int, given bool, err error) {
	switch s := strings.TrimSpace(string(p.TasksAtOnce)); s {
	case "", "null":
		return nil, false, nil
	case `""`, `"auto"`:
		return nil, true, nil
	default:
		v, err := strconv.Atoi(s)
		if err != nil || v < 1 {
			return nil, true, errors.New("Tasks started at once is a whole number, 1 or more, or empty for rig-roll to decide.")
		}
		return &v, true, nil
	}
}

// PatchConfig changes the factory's own settings.
func (f *Factory) PatchConfig(p ConfigPatch) error {
	if p.Route != nil || p.Auto != nil {
		f.yamlMu.Lock()
		defer f.yamlMu.Unlock()
	}
	f.mu.Lock()
	// Every field is checked before any is set, so a bad one changes
	// nothing.
	name := ""
	if p.Name != nil {
		if name = strings.TrimSpace(*p.Name); name == "" {
			f.mu.Unlock()
			return errors.New("Give the factory a name.")
		}
	}
	if p.SpendLimit != nil && *p.SpendLimit < 0 {
		f.mu.Unlock()
		return errors.New("The spend limit is an amount in USD, or 0 for none.")
	}
	if p.TeamCap != nil && *p.TeamCap < 1 {
		f.mu.Unlock()
		return errors.New("The team cap is a number of copies, 1 or more; the Lead counts as one.")
	}
	if p.IdleMinutes != nil && *p.IdleMinutes < 0 {
		f.mu.Unlock()
		return errors.New("Stop idle copies after a number of minutes, 0 or more.")
	}
	if p.SlowAtPercent != nil && (*p.SlowAtPercent < 1 || *p.SlowAtPercent > 100) {
		f.mu.Unlock()
		return errors.New("Slow down at a percent of the daily limit, from 1 to 100.")
	}
	if p.RetroEvery != nil && *p.RetroEvery < 0 {
		f.mu.Unlock()
		return errors.New("A retro comes after a number of merged tasks, 1 or more, or 0 for never by itself.")
	}
	atOnce, atOnceGiven, err := p.TasksLimit()
	if err != nil {
		f.mu.Unlock()
		return err
	}
	var allow []string
	if p.BrowserAllow != nil {
		for _, a := range *p.BrowserAllow {
			u, err := url.Parse(strings.TrimSpace(a))
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || !testhub.Local(u.Hostname()) {
				f.mu.Unlock()
				return fmt.Errorf("%q is not an address on this computer; the browser may only open http://localhost or http://127.0.0.1 addresses.", a)
			}
			allow = append(allow, testhub.Origin(u))
		}
	}
	var pages []string
	if p.PageFiles != nil {
		pages = []string{}
		for _, a := range *p.PageFiles {
			a = filepath.ToSlash(strings.TrimSpace(a))
			if a == "" {
				continue
			}
			if filepath.IsAbs(a) || strings.HasPrefix(a, "/") || a == ".." || strings.HasPrefix(a, "../") || strings.Contains(a, "/../") {
				f.mu.Unlock()
				return fmt.Errorf("%q is not a path inside the project; give page files relative to the project folder, like internal/web/page.html or docs/mockup/.", a)
			}
			pages = append(pages, a)
		}
	}
	var fallbacks []ModelFallback
	if p.ModelFallback != nil {
		var err error
		if fallbacks, err = f.patchFallbackLocked(*p.ModelFallback); err != nil {
			f.mu.Unlock()
			return err
		}
	}
	// The small route and auto mode are kept in the folder only. The
	// members' Pis do not restart for them, so the definition is not
	// loaded again.
	if p.Route != nil || p.Auto != nil {
		if err := ofs.SetSwitches(DefDir(f.Project), p.Route, p.Auto); err != nil {
			f.mu.Unlock()
			return fmt.Errorf("The team's factory.yaml could not take the change, so nothing was changed: %w", err)
		}
	}
	if name != "" {
		f.Name = name
	}
	if p.ModelFallback != nil {
		f.st.Config.ModelFallbacks = fallbacks
	}
	if p.BrowserAllow != nil {
		f.st.Config.BrowserAllow = allow
	}
	if p.PageFiles != nil {
		f.st.Config.PageFiles = &pages
	}
	if p.TeamCap != nil {
		v := *p.TeamCap
		f.st.Config.TeamCap = &v
	}
	if p.IdleMinutes != nil {
		v := *p.IdleMinutes * 60
		f.st.Config.IdleSeconds = &v
	}
	if p.SlowAtPercent != nil {
		v := *p.SlowAtPercent
		f.st.Config.SlowAtPercent = &v
	}
	if p.RetroEvery != nil {
		v := *p.RetroEvery
		f.st.Config.RetroEvery = &v
	}
	if atOnceGiven {
		f.st.Config.TasksAtOnce = atOnce
	}
	if p.Check != nil {
		f.st.Config.Check = strings.TrimSpace(*p.Check)
	}
	if p.SpendLimit != nil {
		v := *p.SpendLimit
		f.st.Config.SpendLimit = &v
		f.st.Config.StoppedOn = ""
	}
	if p.Auto != nil {
		f.st.Config.Auto = *p.Auto
		if *p.Auto {
			f.startPlans() // goalnumbers.go
		} else {
			// The Lead no longer answers for the owner: its open questions
			// go to the owner.
			for _, it := range f.items {
				for _, d := range it.Decisions {
					if d.Answer == "" && !d.Withdrawn && d.To == "lead" && d.Crew == nil {
						d.To = ""
						it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "Auto mode was switched off, so " + d.ID + " now waits on you: " + d.Question, At: now()})
						it.Summary = d.Question
						if s, _ := askWait(it); s != "" {
							it.Summary = s // a stage waits for it (asking.go)
						}
						if runKinds[d.Kind] {
							d.Gen = 0 // the hand-on is the card's own move
							f.seatCard(it)
						}
						f.saveItem(it)
					}
				}
			}
		}
	}
	if p.Route != nil {
		f.st.Config.NoRoute = !*p.Route
	}
	for k, v := range p.LeadFree {
		if f.st.Config.LeadFree == nil {
			f.st.Config.LeadFree = map[string]bool{}
		}
		if v {
			f.st.Config.LeadFree[k] = true
		} else {
			delete(f.st.Config.LeadFree, k)
		}
	}
	if p.Scaling != nil && f.st.Config.NoScale == *p.Scaling {
		f.switchScaling(*p.Scaling, p.ByLead) // switch.go
	}
	if p.SpendLimit != nil && !f.overLimit() {
		// Under the new limit: the cards that asked about the old one are
		// answered by it.
		for _, it := range f.items {
			for _, d := range it.Decisions {
				if d.Answer != "" || d.Withdrawn || d.Kind != "spend" || it.Run == nil {
					continue
				}
				d.Answer, d.Text, d.AnsweredAt, d.Used = "other", "The limit was changed in Settings, Spend.", now(), true
				it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: "The spend limit was changed in Settings, Spend, so the run goes on.", At: now()})
				it.Summary = "Going on under the new spend limit."
				f.seatCard(it)
				f.saveItem(it)
			}
		}
	}
	if atOnceGiven {
		f.freshenLine()
	}
	f.saveState()
	f.wakeScale()
	f.mu.Unlock()
	f.changed()
	f.wakeEngine()
	return nil
}

// Config returns the factory's own settings.
func (f *Factory) Config() Config {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.st.Config
	cp := func(v *int) *int {
		if v == nil {
			return nil
		}
		x := *v
		return &x
	}
	c.TeamCap, c.SlowAtPercent = cp(c.TeamCap), cp(c.SlowAtPercent)
	c.RetroEvery, c.TasksAtOnce = cp(c.RetroEvery), cp(c.TasksAtOnce)
	if c.PageFiles != nil {
		x := append([]string{}, *c.PageFiles...)
		c.PageFiles = &x
	}
	if c.IdleSeconds != nil {
		x := *c.IdleSeconds
		c.IdleSeconds = &x
	}
	c.LeadFree = make(map[string]bool, len(f.st.Config.LeadFree))
	for k, v := range f.st.Config.LeadFree {
		c.LeadFree[k] = v
	}
	c.ModelFallbacks = append([]ModelFallback(nil), f.st.Config.ModelFallbacks...)
	c.Raised = make(map[string]float64, len(f.st.Config.Raised))
	for k, v := range f.st.Config.Raised {
		c.Raised[k] = v
	}
	return c
}

// Stop ends the current turn of a role's copies, or of one copy named by
// its own name. A stage it was working pauses at that stage.
func (f *Factory) Stop(name string) error {
	f.mu.Lock()
	var ms []*Member
	if r := f.role(name); r != nil {
		ms = append(ms, r.copies...)
	} else if m := f.copyNamed(name); m != nil {
		ms = append(ms, m)
	}
	f.mu.Unlock()
	if len(ms) == 0 {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	var first error
	for _, m := range ms {
		if !m.runsOrOpens() {
			continue
		}
		f.forgetPaused(m.Copy)
		f.emit(Event{Kind: "note", Member: m.Name, Copy: m.Copy, Text: f.Named("You stopped this member.")})
		if err := m.stop(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// MemberNames lists the members in tab order.
func (f *Factory) MemberNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.roles {
		out = append(out, r.Name)
	}
	return out
}

// AnyRunning returns a running member's Pi command channel, for questions
// that any Pi can answer, such as the list of models.
func (f *Factory) AnyRunning() *Member {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.members {
		if m.running() != nil {
			return m
		}
	}
	return nil
}

// FreshStart has a member write a handover note and continue in a new session.
func (f *Factory) FreshStart(name string) error {
	m := f.ChatMember(name)
	if m == nil {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	return m.Fresh("you asked for it")
}

// Compact has Pi summarise a member's older messages now.
func (f *Factory) Compact(name, instructions string) error {
	m := f.ChatMember(name)
	if m == nil {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	return m.Compact(instructions)
}

// AddStage puts a new stage into the blueprint after another one: the new
// stage takes over where the earlier one went, and the earlier one goes to
// it. Only a stage with a single plain "to" can be followed this way.
func (f *Factory) AddStage(after, name, worker, prompt string) error {
	name, prompt = strings.TrimSpace(name), strings.TrimSpace(prompt)
	if !stageName.MatchString(name) {
		return errors.New("Name the stage with lower-case letters, digits and dashes, for example test.")
	}
	if prompt == "" {
		return errors.New("Say what the member does in this stage.")
	}
	f.mu.Lock()
	def := f.def
	f.mu.Unlock()
	if def.Workers[worker] == nil {
		return fmt.Errorf("There is no member %q.", worker)
	}
	f.yamlMu.Lock()
	defer f.yamlMu.Unlock()
	path := filepath.Join(DefDir(f.Project), "factory.yaml")
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(old, &doc); err != nil || len(doc.Content) == 0 {
		return errors.New("factory.yaml could not be read.")
	}
	stages := yamlChild(yamlChild(doc.Content[0], "blueprint"), "stages")
	if stages == nil || stages.Kind != yaml.MappingNode {
		return errors.New("The blueprint has no stages to add to.")
	}
	var prev *yaml.Node
	for i := 0; i+1 < len(stages.Content); i += 2 {
		switch stages.Content[i].Value {
		case name:
			return fmt.Errorf("There is already a stage called %q.", name)
		case after:
			prev = stages.Content[i+1]
		}
	}
	if prev == nil {
		return fmt.Errorf("There is no stage %q.", after)
	}
	to := yamlChild(prev, "to")
	if to == nil || to.Kind != yaml.ScalarNode {
		return fmt.Errorf("The stage %q chooses where to go next by condition; change it in factory.yaml.", after)
	}
	next := to.Value
	to.Value = name
	var k, v yaml.Node
	k.SetString(name)
	v.Encode(map[string]string{"worker": worker, "prompt": prompt, "to": next})
	// The new stage goes right after the one it follows.
	for i := 0; i+1 < len(stages.Content); i += 2 {
		if stages.Content[i].Value == after {
			rest := append([]*yaml.Node{&k, &v}, stages.Content[i+2:]...)
			stages.Content = append(stages.Content[:i+2], rest...)
			break
		}
	}
	data, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}
	if err := store.WriteFile(path, data); err != nil {
		return err
	}
	if err := f.Reload(); err != nil {
		store.WriteFile(path, old)
		f.Reload()
		return err
	}
	return nil
}

var stageName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

func yamlChild(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// SetOrder puts the members in the order the owner dragged them into. The
// list must name every member once, with the Lead first.
func (f *Factory) SetOrder(names []string) error {
	f.mu.Lock()
	var have []string
	for _, r := range f.roles {
		have = append(have, r.Name)
	}
	lead := f.def.Foreman
	f.mu.Unlock()
	want := append([]string{}, have...)
	got := append([]string{}, names...)
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(want, "\x00") != strings.Join(got, "\x00") {
		return fmt.Errorf("The order must name every member once: %s.", strings.Join(have, ", "))
	}
	if len(names) == 0 || names[0] != lead {
		return fmt.Errorf("The Lead (%s) stays first.", lead)
	}
	f.mu.Lock()
	f.st.Order = append([]string{}, names...)
	f.buildRoles()
	for _, o := range f.members {
		o.mu.Lock()
		o.needRestart = true // every member's prompt lists the others
		o.mu.Unlock()
	}
	f.saveState()
	f.mu.Unlock()
	f.changed()
	return nil
}

// readLevels asks the member's Pi which thinking levels its model offers.
// It also takes the level Pi is on now as the member's saved one, since Pi
// lowers a level the model cannot do.
func (f *Factory) readLevels(ctx context.Context, m *Member, proc *pirun.Proc) {
	var lv struct {
		Levels []string `json:"levels"`
	}
	if resp, err := proc.Call(ctx, map[string]any{"type": "get_available_thinking_levels"}); err == nil {
		json.Unmarshal(resp.Data, &lv)
	}
	var st struct {
		ThinkingLevel string `json:"thinkingLevel"`
	}
	if resp, err := proc.Call(ctx, map[string]any{"type": "get_state"}); err == nil {
		json.Unmarshal(resp.Data, &st)
	}
	f.mu.Lock()
	m.levels = lv.Levels
	if ms := m.state(); st.ThinkingLevel != "" && contains(thinkingLevels, st.ThinkingLevel) && ms.Thinking != st.ThinkingLevel {
		ms.Thinking = st.ThinkingLevel
		f.saveState()
	}
	f.mu.Unlock()
}
