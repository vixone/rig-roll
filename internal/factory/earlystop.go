package factory

import (
	"context"
	"errors"

	"rigroll/internal/pirun"
)

// A stop that comes while a turn is on its way to Pi has nothing to abort
// there. So every turn keeps the count of stops it began with, and its words
// go to Pi only while that count stands.

// errStopped says the member was stopped, so the words were not sent.
var errStopped = errors.New("stopped before it was sent")

// toPiStep is a test's hook into a turn on its way to Pi: "start" before its
// Pi is made sure of, "send" before the last look at the stops, "checked"
// after it, "left" before it looks for words a turn left unread.
var toPiStep = func(m *Member, step, text string) {}

// send gives Pi a turn's words, unless the member was stopped since stops was
// read, or a steer finds its turn over (unread.go). stop waits for sendMu, so its abort comes after words sent here.
func (m *Member) send(ctx context.Context, p *pirun.Proc, cmd map[string]any, stops int) (pirun.Response, error) {
	text, _ := cmd["message"].(string)
	toPiStep(m, "send", text)
	m.sendMu.Lock()
	defer m.sendMu.Unlock()
	m.mu.Lock()
	stopped := m.stops != stops
	if !stopped && cmd["type"] == "prompt" {
		m.sentStops = stops
	}
	var steer *steeredWords
	var over error
	if !stopped && cmd["type"] == "steer" {
		steer, over = m.noteSteer(cmd)
	}
	m.mu.Unlock()
	if stopped {
		return pirun.Response{}, errStopped
	}
	if over != nil {
		return pirun.Response{}, over
	}
	toPiStep(m, "checked", text)
	resp, err := p.Call(ctx, cmd)
	if err != nil && steer != nil {
		m.forgetSteer(steer)
	}
	return resp, err
}

// openTurn marks a turn as on its way until the returned func is called, so
// that a Stop counts it while the member has no Pi yet.
func (m *Member) openTurn() func() {
	m.mu.Lock()
	m.opening++
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		m.opening--
		m.mu.Unlock()
	}
}

// runsOrOpens reports whether a Stop has something to end: a Pi, or a turn
// on its way to one.
func (m *Member) runsOrOpens() bool {
	if m.running() != nil {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opening > 0
}

// stageMoved reports that the task of the stage m was given has moved since:
// a Stop or a move by hand while the stage waited behind a chat turn.
func (m *Member) stageMoved(stage string) bool {
	m.mu.Lock()
	task, gen := m.stageTask, m.stageGen
	m.mu.Unlock()
	if stage == "" || task != stage {
		return false
	}
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	it := m.f.items[stage]
	return it == nil || it.Gen != gen
}
