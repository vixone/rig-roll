package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// What only the tests call: short forms of the program's functions, and
// LiveModel.

// EditTask is EditTaskWith for a new title, a new request or an added
// paragraph.
func (f *Factory) EditTask(member, id, title, text, add string) (string, error) {
	return f.EditTaskWith(member, id, TaskEdit{Title: title, Text: text, Add: add})
}

// EditTaskByOwner is EditTaskByOwnerWith for a new title or request.
func (f *Factory) EditTaskByOwner(id, title, text string) (string, error) {
	return f.EditTaskByOwnerWith(id, TaskEdit{Title: title, Text: text})
}

// AddSpend counts spend for today, as if Pi had reported it.
func (f *Factory) AddSpend(v float64) {
	f.mu.Lock()
	f.st.Spend[today()] += v
	f.saveState()
	f.wakeScale()
	f.mu.Unlock()
}

// ask is askWith outside a stage.
func (m *Member) ask(text string) (reply string, aborted bool, err error) {
	return m.askWith(text, "")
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
		return "", errEnded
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
	if err := json.Unmarshal(resp.Data, &st); err != nil {
		return "", err
	}
	return st.Model.Provider + "/" + st.Model.ID, nil
}
