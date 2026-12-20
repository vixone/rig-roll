package factory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// MemberPatch is a change to one member's settings. Nil fields are left as
// they are.
type MemberPatch struct {
	DisplayName *string           `json:"displayName"`
	Model       *string           `json:"model"` // "provider/id"
	Thinking    *string           `json:"thinking"`
	ToolsOff    *[]string         `json:"toolsOff"`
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
	if p.Model != nil {
		prov, id, ok := strings.Cut(strings.TrimSpace(*p.Model), "/")
		if !ok || prov == "" || id == "" {
			return errors.New("Name the model as provider/id, for example anthropic/claude-haiku-4-5.")
		}
		model = &ModelRef{prov, id}
	}
	if p.Thinking != nil && !contains(thinkingLevels, *p.Thinking) {
		return fmt.Errorf("Thinking is one of %s.", strings.Join(thinkingLevels, ", "))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if proc := m.running(); proc != nil {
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
		ms.Model = model
	}
	if p.Thinking != nil {
		ms.Thinking = *p.Thinking
	}
	if p.DisplayName != nil {
		ms.DisplayName = strings.TrimSpace(*p.DisplayName)
		restart = true
	}
	if p.ToolsOff != nil {
		ms.ToolsOff = append([]string{}, (*p.ToolsOff)...)
		restart = true
	}
	f.saveState()
	f.mu.Unlock()
	if p.Sections != nil {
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
	Name       *string `json:"name"`
	Mission    *string `json:"mission"`
	HandoverAt *int    `json:"handoverTokens"`
}

// PatchConfig changes the factory's name or mission. It returns the new name.
func (f *Factory) PatchConfig(p ConfigPatch) error {
	f.mu.Lock()
	if p.Name != nil {
		n := strings.TrimSpace(*p.Name)
		if n == "" {
			f.mu.Unlock()
			return errors.New("Give the factory a name.")
		}
		f.Name = n
	}
	if p.HandoverAt != nil {
		if *p.HandoverAt < 0 {
			f.mu.Unlock()
			return errors.New("The handover limit is a number of tokens, or 0 for never.")
		}
		v := *p.HandoverAt
		f.st.Config.HandoverAt = &v
	}
	if p.Mission != nil {
		f.st.Config.Mission = strings.TrimSpace(*p.Mission)
		for _, m := range f.members {
			m.mu.Lock()
			m.needRestart = true
			m.mu.Unlock()
		}
	}
	f.saveState()
	f.mu.Unlock()
	f.changed()
	return nil
}

// Config returns the factory's own settings.
func (f *Factory) Config() Config {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st.Config
}

// Stop ends a member's current turn. If it was working a stage, the run
// pauses at that stage.
func (f *Factory) Stop(name string) error {
	m := f.Member(name)
	if m == nil {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	f.emit(Event{Kind: "note", Member: name, Text: "You stopped this member."})
	return m.stop()
}

// MemberNames lists the members in tab order.
func (f *Factory) MemberNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, m := range f.members {
		out = append(out, m.Name)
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
	m := f.Member(name)
	if m == nil {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	return m.Fresh("you asked for it")
}

// Compact has Pi summarise a member's older messages now.
func (f *Factory) Compact(name, instructions string) error {
	m := f.Member(name)
	if m == nil {
		return fmt.Errorf("This factory has no member called %q.", name)
	}
	return m.Compact(instructions)
}
