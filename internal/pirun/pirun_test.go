package pirun

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/platform"
)

func TestMain(m *testing.M) { pitest.Main(m) }

type collector struct {
	mu     sync.Mutex
	events []Event
	settle chan bool
}

func newCollector() *collector { return &collector{settle: make(chan bool, 10)} }

func (c *collector) on(e Event) {
	c.mu.Lock()
	c.events = append(c.events, e)
	c.mu.Unlock()
	if e.Type == "agent_settled" {
		var s struct{ Aborted bool }
		e.Decode(&s)
		c.settle <- s.Aborted
	}
}

func (c *collector) texts() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, e := range c.events {
		if e.Type != "message_end" {
			continue
		}
		var m struct {
			Message struct {
				Role    string
				Content json.RawMessage
			}
		}
		e.Decode(&m)
		if m.Message.Role != "assistant" {
			continue
		}
		var parts []struct{ Type, Text string }
		json.Unmarshal(m.Message.Content, &parts)
		for _, p := range parts {
			out = append(out, p.Text)
		}
	}
	return out
}

func waitSettled(t *testing.T, c *collector) bool {
	t.Helper()
	select {
	case a := <-c.settle:
		return a
	case <-time.After(10 * time.Second):
		t.Fatal("the agent never settled")
		return false
	}
}

func TestPromptStreamsAndSettles(t *testing.T) {
	pitest.Use(t, pitest.Rule{Match: "hello", Reply: "hi there", Tools: []map[string]any{{"name": "bash", "args": map[string]any{"command": "ls"}}}})
	c := newCollector()
	p, err := Start(Config{Dir: t.TempDir()}, c.on)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop(2 * time.Second)
	ctx := context.Background()
	resp, err := p.Call(ctx, map[string]any{"type": "prompt", "message": "hello"})
	if err != nil {
		t.Fatal(err)
	}
	var d struct{ Disposition string }
	json.Unmarshal(resp.Data, &d)
	if d.Disposition != "started" {
		t.Fatalf("disposition %q", d.Disposition)
	}
	waitSettled(t, c)
	if got := c.texts(); len(got) != 1 || got[0] != "hi there" {
		t.Fatalf("texts %q", got)
	}
	var sawTool bool
	for _, e := range c.events {
		if e.Type == "tool_execution_start" {
			sawTool = true
		}
	}
	if !sawTool {
		t.Fatal("no tool event")
	}
	// A refused command comes back as an error with Pi's reason.
	if _, err := p.Call(ctx, map[string]any{"type": "no_such_thing"}); err == nil || !strings.Contains(err.Error(), "Unknown command") {
		t.Fatalf("err %v", err)
	}
}

func TestSteerAndAbort(t *testing.T) {
	slow := pitest.NewGate(t) // held until the steer is in
	pitest.Use(t, pitest.Rule{Match: "slow", Reply: "slow done", Until: slow.File, Once: true}, pitest.Rule{Match: "forever", Reply: "never", DelayMs: 60000})
	c := newCollector()
	p, err := Start(Config{Dir: t.TempDir()}, c.on)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop(2 * time.Second)
	ctx := context.Background()
	p.Call(ctx, map[string]any{"type": "prompt", "message": "slow"})
	if _, err := p.Call(ctx, map[string]any{"type": "steer", "message": "change course"}); err != nil {
		t.Fatal(err)
	}
	slow.Open()
	waitSettled(t, c)
	got := c.texts()
	if len(got) != 2 || got[1] != "Done: change course" {
		t.Fatalf("steer not obeyed: %q", got)
	}
	p.Call(ctx, map[string]any{"type": "prompt", "message": "forever"})
	time.Sleep(50 * time.Millisecond)
	p.Call(ctx, map[string]any{"type": "clear_queue"})
	if _, err := p.Call(ctx, map[string]any{"type": "abort"}); err != nil {
		t.Fatal(err)
	}
	if !waitSettled(t, c) {
		t.Fatal("abort did not report aborted")
	}
}

// A turn waits at its rule's gate: Next lets one go on, Open all of them.
func TestATurnWaitsAtAGate(t *testing.T) {
	gate := pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: "wait", Reply: "went on", Until: gate.File})
	c := newCollector()
	p, err := Start(Config{Dir: t.TempDir()}, c.on)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop(2 * time.Second)
	ctx := context.Background()
	for i, let := range []func(){gate.Next, gate.Next, gate.Open} {
		p.Call(ctx, map[string]any{"type": "prompt", "message": "wait"})
		select {
		case <-c.settle:
			t.Fatalf("turn %d went on before the gate let it", i+1)
		case <-time.After(150 * time.Millisecond):
		}
		let()
		waitSettled(t, c)
	}
	p.Call(ctx, map[string]any{"type": "prompt", "message": "wait"})
	waitSettled(t, c) // the gate is open
	if got := c.texts(); len(got) != 4 || got[3] != "went on" {
		t.Fatalf("texts %q", got)
	}
}

func TestStopLeavesNoProcess(t *testing.T) {
	pitest.Use(t)
	p, err := Start(Config{Dir: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	pid := p.Pid()
	p.Stop(2 * time.Second)
	if platform.Alive(pid) {
		t.Fatal("Pi still running after Stop")
	}
}

func TestUnexpectedExit(t *testing.T) {
	pitest.Use(t, pitest.Rule{Match: "die", Exit: true})
	p, err := Start(Config{Dir: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.Call(context.Background(), map[string]any{"type": "prompt", "message": "die"})
	select {
	case <-p.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("exit not noticed")
	}
	if p.ExitErr() == nil {
		t.Fatal("expected an exit error")
	}
	if _, err := p.Call(context.Background(), map[string]any{"type": "get_state"}); err == nil {
		t.Fatal("call after exit should fail")
	}
}
