// Package pirun runs one Pi agent as a child process in RPC mode: it starts
// it, sends commands with ids and matches the answers, hands every event to
// the caller in order, and stops it.
package pirun

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"rigroll/internal/platform"
)

// Command is the program used to start Pi: the words of the RIGROLL_PI
// environment variable, or "pi".
func Command() []string {
	if v := strings.Fields(os.Getenv("RIGROLL_PI")); len(v) > 0 {
		return v
	}
	return []string{"pi"}
}

// Config says how to start one Pi.
type Config struct {
	Args   []string  // flags after "--mode rpc"
	Dir    string    // working folder
	Env    []string  // added to this process's environment
	Stderr io.Writer // Pi's diagnostics
	Raw    io.Writer // every record Pi writes but streamed pieces, as rawLine cuts it
}

// Event is one record Pi wrote that is not an answer to a command.
type Event struct {
	Type string
	Line []byte
}

// Decode reads the event's fields into v.
func (e Event) Decode(v any) error { return json.Unmarshal(e.Line, v) }

// Response is Pi's answer to one command.
type Response struct {
	Success bool            `json:"success"`
	Error   string          `json:"error"`
	Data    json.RawMessage `json:"data"`
}

// ErrEnded matches every error that says Pi has ended, or that a command
// could not be written to it.
var ErrEnded = errors.New("Pi has ended")

// ended is an error that matches ErrEnded and keeps its own words.
type ended struct{ error }

func (e ended) Unwrap() error { return e.error }
func (ended) Is(t error) bool { return t == ErrEnded }

// Proc is one running Pi.
type Proc struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	onEvent func(Event)
	raw     io.Writer

	wmu     sync.Mutex // one writer at a time
	mu      sync.Mutex
	waiting map[string]chan Response
	next    atomic.Int64
	done    chan struct{}
}

// Start starts Pi and begins reading what it writes. onEvent is called for
// every event, one at a time, in the order Pi wrote them.
func Start(cfg Config, onEvent func(Event)) (*Proc, error) {
	argv := Command()
	args := append(append(argv[1:len(argv):len(argv)], "--mode", "rpc"), cfg.Args...)
	cmd := exec.Command(argv[0], args...)
	cmd.Dir = cfg.Dir
	cmd.Env = append(os.Environ(), cfg.Env...)
	if cfg.Stderr != nil {
		cmd.Stderr = cfg.Stderr
	}
	platform.Group(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("Pi could not be started (%s): %w", argv[0], err)
	}
	if onEvent == nil {
		onEvent = func(Event) {}
	}
	p := &Proc{cmd: cmd, stdin: in, onEvent: onEvent, raw: cfg.Raw, waiting: map[string]chan Response{}, done: make(chan struct{})}
	go p.read(out)
	return p, nil
}

// Done is closed when Pi has exited.
func (p *Proc) Done() <-chan struct{} { return p.done }

func (p *Proc) read(out io.Reader) {
	r := bufio.NewReaderSize(out, 1<<20)
	for {
		line, err := r.ReadBytes('\n') // records end at LF only
		line = bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
		if len(line) > 0 {
			p.handle(line)
		}
		if err != nil {
			break
		}
	}
	p.cmd.Wait()
	p.mu.Lock()
	for id, c := range p.waiting {
		close(c)
		delete(p.waiting, id)
	}
	p.mu.Unlock()
	close(p.done)
}

func (p *Proc) handle(line []byte) {
	var head struct {
		Type   string `json:"type"`
		ID     string `json:"id"`
		Method string `json:"method"`
	}
	err := json.Unmarshal(line, &head)
	if p.raw != nil && (err != nil || head.Type != "message_update") {
		kept := line
		if err == nil {
			kept = rawLine(head.Type, line)
		}
		p.raw.Write(append(slices.Clip(kept), '\n'))
	}
	if err != nil {
		return
	}
	switch head.Type {
	case "response":
		var resp Response
		json.Unmarshal(line, &resp)
		p.mu.Lock()
		c := p.waiting[head.ID]
		delete(p.waiting, head.ID)
		p.mu.Unlock()
		if c != nil {
			c <- resp
			return
		}
	case "extension_ui_request":
		// Nobody sits at this Pi, so a question from an extension is turned down at once.
		switch head.Method {
		case "select", "confirm", "input", "editor":
			p.write(map[string]any{"type": "extension_ui_response", "id": head.ID, "cancelled": true})
		}
	}
	p.onEvent(Event{Type: head.Type, Line: line})
}

func (p *Proc) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	p.wmu.Lock()
	defer p.wmu.Unlock()
	select {
	case <-p.done:
		return ErrEnded
	default:
	}
	if _, err := p.stdin.Write(append(b, '\n')); err != nil {
		return ended{err} // the pipe is broken or closed: Pi has ended
	}
	return nil
}

// Call sends one command and waits for its answer. A command Pi refuses
// returns an error with Pi's reason.
func (p *Proc) Call(ctx context.Context, cmd map[string]any) (Response, error) {
	id := "rr-" + strconv.FormatInt(p.next.Add(1), 10)
	c := make(chan Response, 1)
	p.mu.Lock()
	p.waiting[id] = c
	p.mu.Unlock()
	msg := make(map[string]any, len(cmd)+1)
	maps.Copy(msg, cmd)
	msg["id"] = id
	if err := p.write(msg); err != nil {
		p.mu.Lock()
		delete(p.waiting, id)
		p.mu.Unlock()
		return Response{}, err
	}
	select {
	case resp, ok := <-c:
		if !ok {
			return Response{}, ended{errors.New("Pi ended before it answered")}
		}
		if !resp.Success {
			return resp, fmt.Errorf("Pi refused %s: %s", cmd["type"], resp.Error)
		}
		return resp, nil
	case <-ctx.Done():
		p.mu.Lock()
		delete(p.waiting, id)
		p.mu.Unlock()
		return Response{}, ctx.Err()
	}
}

// Stop ends Pi in order: stdin is closed so it can finish, then it is asked
// to stop, then it is killed if it still has not gone after wait.
func (p *Proc) Stop(wait time.Duration) {
	p.wmu.Lock()
	p.stdin.Close()
	p.wmu.Unlock()
	select {
	case <-p.done:
		return
	case <-time.After(wait / 2):
	}
	platform.Terminate(p.cmd)
	select {
	case <-p.done:
		return
	case <-time.After(wait / 2):
	}
	platform.Kill(p.cmd)
	<-p.done
}
