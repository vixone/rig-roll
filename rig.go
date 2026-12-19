package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"rigroll/internal/ofs"
)

// Event is one thing the page shows. The page gets all of them, in order.
type Event struct {
	Seq   int    `json:"seq"`
	Agent string `json:"agent,omitempty"`
	Kind  string `json:"kind"` // state | delta | text | tool | tool_end | you | error | done
	Text  string `json:"text,omitempty"`
	Tool  string `json:"tool,omitempty"`
	ID    string `json:"id,omitempty"`
	Bad   bool   `json:"bad,omitempty"`
	At    string `json:"at"`
}

// Agent is one seat: a stage of the team and the Pi process that works it.
type Agent struct {
	Name   string `json:"name"`   // the stage
	Worker string `json:"worker"` // the worker that sits there
	Brief  string `json:"brief"`  // the stage's own line from factory.yaml
	prompt string

	mu      sync.Mutex
	state   string // waiting | working | idle | failed
	stdin   io.WriteCloser
	cmd     *exec.Cmd
	last    string // the last thing it said: the hand-over
	settled chan struct{}
	once    sync.Once
}

type Rig struct {
	Dir, Task, TeamName string
	PiArgs              []string
	Agents              []*Agent

	mu     sync.Mutex
	events []Event
	subs   map[chan struct{}]struct{}
}

// loadRig reads the team folder and lines the seats up in the order the
// blueprint runs them.
func loadRig(dir, team, task string, piArgs []string) (*Rig, error) {
	f, err := ofs.Load(team)
	if err != nil {
		return nil, err
	}
	r := &Rig{Dir: dir, Task: task, TeamName: f.Name, PiArgs: piArgs, subs: map[chan struct{}]struct{}{}}
	if f.Blueprint == nil || f.Blueprint.Root == nil || len(f.Blueprint.Root.Start) == 0 {
		return nil, errors.New("the team has no blueprint with a start, so I do not know who goes first")
	}
	stages := map[string]*ofs.Stage{}
	for _, s := range f.Blueprint.Root.Stages {
		stages[s.Name] = s
	}
	// shortcut: one seat at a time, following the first edge of each stage.
	// Conditions, gates and nested stages are read by the spec reader and not run yet.
	seen := map[string]bool{}
	for next := f.Blueprint.Root.Start[0].Stage; ; {
		s, ok := stages[next]
		if !ok || seen[next] {
			break
		}
		seen[next] = true
		if s.Nested != nil {
			return nil, fmt.Errorf("the stage %q has stages inside it, which I cannot run yet", s.Name)
		}
		w := f.Workers[s.Worker]
		if w == nil {
			return nil, fmt.Errorf("the stage %q names the worker %q, and the team has no such worker", s.Name, s.Worker)
		}
		r.Agents = append(r.Agents, &Agent{Name: s.Name, Worker: s.Worker, Brief: s.Prompt, prompt: w.Prompt, state: "waiting", settled: make(chan struct{})})
		if len(s.To) == 0 {
			break
		}
		next = s.To[0].Stage
	}
	if len(r.Agents) == 0 {
		return nil, errors.New("the team's blueprint starts at a stage it does not have")
	}
	return r, nil
}

func (r *Rig) emit(e Event) {
	r.mu.Lock()
	e.Seq = len(r.events) + 1
	e.At = time.Now().UTC().Format(time.RFC3339)
	r.events = append(r.events, e)
	for c := range r.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	r.mu.Unlock()
}

// since returns the events after seq.
func (r *Rig) since(seq int) []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	if seq < 0 || seq >= len(r.events) {
		return nil
	}
	return append([]Event(nil), r.events[seq:]...)
}

func (r *Rig) subscribe() (chan struct{}, func()) {
	c := make(chan struct{}, 1)
	r.mu.Lock()
	r.subs[c] = struct{}{}
	r.mu.Unlock()
	return c, func() { r.mu.Lock(); delete(r.subs, c); r.mu.Unlock() }
}

func (r *Rig) agent(name string) *Agent {
	for _, a := range r.Agents {
		if a.Name == name {
			return a
		}
	}
	return nil
}

func (a *Agent) State() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

func (r *Rig) setState(a *Agent, s string) {
	a.mu.Lock()
	changed := a.state != s
	a.state = s
	a.mu.Unlock()
	if changed {
		r.emit(Event{Agent: a.Name, Kind: "state", Text: s})
	}
}

// run works the seats one after another. Each is handed what the one
// before it said last.
func (r *Rig) run() {
	handover, from := "", ""
	for _, a := range r.Agents {
		var b strings.Builder
		b.WriteString(strings.TrimSpace(a.prompt))
		fmt.Fprintf(&b, "\n\n# Your stage: %s\n\n%s\n\n# The task\n\n%s\n", a.Name, strings.TrimSpace(a.Brief), r.Task)
		if handover != "" {
			fmt.Fprintf(&b, "\n# Handed to you by %s\n\n%s\n", from, handover)
		}
		if err := r.start(a, b.String()); err != nil {
			r.emit(Event{Agent: a.Name, Kind: "error", Text: err.Error()})
			r.setState(a, "failed")
			return
		}
		<-a.settled
		if a.State() == "failed" {
			return
		}
		a.mu.Lock()
		handover, from = a.last, a.Worker
		a.mu.Unlock()
	}
	r.emit(Event{Kind: "done"})
}

func (r *Rig) start(a *Agent, prompt string) error {
	logs := filepath.Join(r.Dir, ".rig-roll", "agents")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		return err
	}
	raw, err := os.Create(filepath.Join(logs, a.Name+".jsonl"))
	if err != nil {
		return err
	}
	errs, err := os.Create(filepath.Join(logs, a.Name+".stderr.log"))
	if err != nil {
		return err
	}
	cmd := exec.Command("pi", append([]string{"--mode", "rpc", "--no-session"}, r.PiArgs...)...)
	cmd.Dir, cmd.Stderr = r.Dir, errs
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("I could not start Pi: %w", err)
	}
	a.mu.Lock()
	a.stdin, a.cmd = in, cmd
	a.mu.Unlock()
	r.setState(a, "working")
	go r.read(a, out, raw)
	return a.send(map[string]any{"type": "prompt", "message": prompt})
}

func (a *Agent) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stdin == nil {
		return errors.New("this seat has no running agent")
	}
	_, err = a.stdin.Write(append(b, '\n'))
	return err
}

// read follows everything the agent's Pi writes, keeps it all in a file,
// and turns the parts a person reads into events.
func (r *Rig) read(a *Agent, out io.Reader, raw *os.File) {
	defer raw.Close()
	in := bufio.NewReaderSize(out, 1<<20)
	for {
		line, err := in.ReadBytes('\n')
		if len(line) > 1 {
			// Each streamed piece repeats the whole message so far; the finished message is kept instead.
			if !bytes.Contains(line, []byte(`"type":"message_update"`)) {
				raw.Write(line)
			}
			r.handle(a, line)
		}
		if err != nil {
			break
		}
	}
	a.cmd.Wait()
	a.mu.Lock()
	a.stdin = nil
	a.mu.Unlock()
	r.emit(Event{Agent: a.Name, Kind: "error", Text: "This agent's Pi ended. What it wrote last is in .rig-roll/agents/" + a.Name + ".stderr.log."})
	r.setState(a, "failed")
	a.once.Do(func() { close(a.settled) })
}

func (r *Rig) handle(a *Agent, line []byte) {
	var e struct {
		Type, ID, Method, Command, Error string
		Success                          *bool
		Message                          struct {
			Role         string
			Content      json.RawMessage
			StopReason   string `json:"stopReason"`
			ErrorMessage string `json:"errorMessage"`
		}
		Update     struct{ Type, Delta string } `json:"assistantMessageEvent"`
		ToolCallID string                       `json:"toolCallId"`
		ToolName   string                       `json:"toolName"`
		Args       map[string]any
		IsError    bool `json:"isError"`
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	switch e.Type {
	case "agent_start":
		r.setState(a, "working")
	case "agent_settled":
		r.setState(a, "idle")
		a.once.Do(func() { close(a.settled) })
	case "message_update":
		if e.Update.Type == "text_delta" && e.Update.Delta != "" {
			r.emit(Event{Agent: a.Name, Kind: "delta", Text: e.Update.Delta})
		}
	case "message_end":
		if e.Message.Role != "assistant" {
			return
		}
		var parts []struct{ Type, Text string }
		json.Unmarshal(e.Message.Content, &parts)
		var said []string
		for _, p := range parts {
			if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
				said = append(said, p.Text)
			}
		}
		if text := strings.Join(said, "\n\n"); text != "" {
			a.mu.Lock()
			a.last = text
			a.mu.Unlock()
			r.emit(Event{Agent: a.Name, Kind: "text", Text: text})
		}
		if e.Message.StopReason == "error" {
			r.emit(Event{Agent: a.Name, Kind: "error", Text: "The model call failed: " + e.Message.ErrorMessage})
		}
	case "tool_execution_start":
		r.emit(Event{Agent: a.Name, Kind: "tool", Tool: e.ToolName, ID: e.ToolCallID, Text: argsSaid(e.Args)})
	case "tool_execution_end":
		r.emit(Event{Agent: a.Name, Kind: "tool_end", ID: e.ToolCallID, Bad: e.IsError})
	case "response":
		if e.Success != nil && !*e.Success {
			r.emit(Event{Agent: a.Name, Kind: "error", Text: "Pi refused " + e.Command + ": " + e.Error})
		}
	case "extension_ui_request":
		// Nobody sits at this Pi, so a question from an extension is turned down at once.
		switch e.Method {
		case "select", "confirm", "input", "editor":
			a.send(map[string]any{"type": "extension_ui_response", "id": e.ID, "cancelled": true})
		}
	}
}

// argsSaid is the one argument of a tool call a person wants to see.
func argsSaid(args map[string]any) string {
	for _, k := range []string{"command", "path", "file_path", "code", "pattern", "query", "url"} {
		if v, ok := args[k].(string); ok && v != "" {
			return clip(v, 2000)
		}
	}
	if len(args) == 0 {
		return ""
	}
	b, _ := json.Marshal(args)
	return clip(string(b), 2000)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + " ..."
}

// say gives a person's words to one agent: at once when it is working,
// as a new request when it has finished.
func (r *Rig) say(name, text string) error {
	a := r.agent(name)
	if a == nil {
		return errors.New("there is no such seat")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("there is nothing to say")
	}
	var msg map[string]any
	switch a.State() {
	case "working":
		msg = map[string]any{"type": "steer", "message": text}
	case "idle":
		msg = map[string]any{"type": "prompt", "message": text}
	case "waiting":
		return errors.New("this agent has not started yet")
	default:
		return errors.New("this agent has ended")
	}
	if err := a.send(msg); err != nil {
		return err
	}
	r.emit(Event{Agent: name, Kind: "you", Text: text})
	return nil
}

func (r *Rig) stop() {
	for _, a := range r.Agents {
		a.mu.Lock()
		if a.cmd != nil && a.cmd.Process != nil {
			a.cmd.Process.Kill()
		}
		a.mu.Unlock()
	}
}
