package main

// The stand-in model, in this script's own process: an OpenAI chat completions
// endpoint, as scripts/dockertest/standin plays it. It holds every member's
// turn until all of them have asked, so they work at the same moment.

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type obj = map[string]any

// phase is one thing all members do at once. kind is hello (answered at
// once), talk (held, then streamed) or run (held, then a bash call).
type phase struct {
	kind    string
	n       int
	stream  time.Duration
	command func(member string) string

	asked    map[string]bool
	release  chan struct{} // closed once all n have asked
	released time.Time
	served   map[string]time.Time // the member's last answer: for run, its command ended
	exit     map[string]int
	output   map[string]string // the end of a failed command's output
	out      int               // commands running now
	atOnce   int               // the most that ran, or were held, at once
}

type standin struct {
	mu  sync.Mutex
	p   *phase
	url string
	srv *http.Server
}

func startStandin() (*standin, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &standin{url: "http://" + ln.Addr().String() + "/v1"}
	m := http.NewServeMux()
	m.HandleFunc("POST /v1/chat/completions", s.complete)
	s.srv = &http.Server{Handler: m}
	go s.srv.Serve(ln)
	return s, nil
}

func (s *standin) begin(kind string, n int, stream time.Duration, command func(string) string) *phase {
	p := &phase{kind: kind, n: n, stream: stream, command: command, asked: map[string]bool{}, release: make(chan struct{}),
		served: map[string]time.Time{}, exit: map[string]int{}, output: map[string]string{}}
	s.mu.Lock()
	s.p = p
	s.mu.Unlock()
	return p
}

var (
	// The script's messages carry who is asked and for what.
	tagRE  = regexp.MustCompile(`scaletest:(hello|talk|run):(w\d+)`)
	exitRE = regexp.MustCompile(`exit=(\d+)\s*$`)
)

// words is a message's text: Pi sends a string or a list of parts.
func words(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var parts []struct{ Text string }
	json.Unmarshal(content, &parts)
	for _, p := range parts {
		s += p.Text
	}
	return s
}

func (s *standin) complete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Messages []struct {
			Role    string
			Content json.RawMessage
		}
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var user, last string
	results := 0
	for _, m := range req.Messages {
		switch m.Role {
		case "user":
			user, last, results = words(m.Content), "", 0
		case "tool":
			last, results = words(m.Content), results+1
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(delta obj, finish any) {
		c := obj{"id": "standin", "object": "chat.completion.chunk", "created": 0, "model": "stand-in",
			"choices": []obj{{"index": 0, "delta": delta, "finish_reason": finish}}}
		if finish != nil {
			c["usage"] = obj{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}
		}
		b, _ := json.Marshal(c)
		fmt.Fprintf(w, "data: %s\n\n", b)
		http.NewResponseController(w).Flush()
	}
	say := func(text string) {
		send(obj{"role": "assistant", "content": text}, nil)
		send(obj{}, "stop")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}

	tag := tagRE.FindStringSubmatch(user)
	s.mu.Lock()
	p := s.p
	if tag == nil || p == nil || p.kind != tag[1] {
		s.mu.Unlock()
		say("Done.")
		return
	}
	member := tag[2]
	if p.kind == "run" && results > 0 {
		if _, ok := p.served[member]; !ok {
			p.served[member] = time.Now()
			p.out--
			p.exit[member] = -1 // no exit line: the tool did not run it
			if m := exitRE.FindStringSubmatch(last); m != nil {
				p.exit[member], _ = strconv.Atoi(m[1])
			}
			if p.exit[member] != 0 {
				p.output[member] = strings.ToValidUTF8(last[max(0, len(last)-600):], "")
			}
		}
		s.mu.Unlock()
		say("Done.")
		return
	}
	if !p.asked[member] && p.kind != "hello" {
		p.asked[member] = true
		if len(p.asked) == p.n {
			p.released = time.Now()
			p.atOnce = p.n
			if p.kind == "run" {
				p.atOnce, p.out = 0, 0
			}
			close(p.release)
		}
	}
	s.mu.Unlock()

	if p.kind != "hello" {
		send(obj{"role": "assistant", "content": ""}, nil) // Pi hears from the model while it is held
		select {
		case <-p.release:
		case <-r.Context().Done():
			return
		}
	}
	switch p.kind {
	case "talk":
		for end := time.Now().Add(p.stream); time.Now().Before(end); {
			send(obj{"content": "word "}, nil)
			select {
			case <-time.After(200 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
		}
	case "run":
		args, _ := json.Marshal(obj{"command": p.command(member)})
		s.mu.Lock()
		p.out++
		p.atOnce = max(p.atOnce, p.out)
		s.mu.Unlock()
		send(obj{"role": "assistant", "tool_calls": []obj{{"index": 0, "id": "call_" + member, "type": "function",
			"function": obj{"name": "bash", "arguments": string(args)}}}}, nil)
		send(obj{}, "tool_calls")
		fmt.Fprint(w, "data: [DONE]\n\n")
		return
	}
	s.mu.Lock()
	p.served[member] = time.Now()
	s.mu.Unlock()
	say("Ready.")
}
