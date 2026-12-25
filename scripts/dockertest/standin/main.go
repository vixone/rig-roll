// standin plays the models for dockertest's run on the image's real Pi: an
// OpenAI chat completions endpoint with fixed answers, so nobody signs in and
// no provider is called. It keeps no state: the answer follows from the last
// user message and the number of tool results after it.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:4700", "where to answer")
	delay := flag.Duration("delay", 0, "how long each answer takes, to restart a server in the middle of one")
	flag.Parse()
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening on %s", l.Addr())
	http.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(*delay)
		complete(w, r)
	})
	log.Fatal(http.Serve(l, nil))
}

var (
	stageRE    = regexp.MustCompile(`Stage "(\w+)" of the blueprint`)
	worktreeRE = regexp.MustCompile(`Work on the branch \S+ in (.+?) and commit your changes there`)
)

type obj = map[string]any

// reply is the turn's next step: a tool call, or words that end the turn.
func reply(user string, results int) (stage, tool string, args obj, text string) {
	if strings.Contains(user, "Choose where the run goes next") {
		return "route", "", nil, "Ready.\nNEXT: end"
	}
	if m := stageRE.FindStringSubmatch(user); m != nil {
		stage = m[1]
	}
	if stage == "review" {
		return stage, "", nil, "Looks right.\nVERDICT: ready"
	}
	wt := worktreeRE.FindStringSubmatch(user)
	if stage != "build" || wt == nil {
		return stage, "", nil, "Done."
	}
	// dockertest looks for this file, commit and note.
	switch results {
	case 0:
		return stage, "write", obj{"path": wt[1] + "/parser.txt", "content": "parser, by the stand-in model\n"}, ""
	case 1:
		return stage, "bash", obj{"command": "cd '" + wt[1] + "' && git add parser.txt && git commit -m 'Add the parser (stand-in)'"}, ""
	case 2:
		return stage, "note_add", obj{"text": "The stand-in built the parser."}, ""
	}
	return stage, "", nil, "Built parser.txt, committed it and kept a note."
}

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

func complete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Messages []struct {
			Role    string
			Content json.RawMessage
		}
		Tools []struct{ Function struct{ Name string } }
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
	stage, tool, args, text := reply(user, results)

	offered := []string{}
	for _, t := range req.Tools {
		offered = append(offered, t.Function.Name)
	}
	// One JSON line per request: dockertest reads them.
	line, _ := json.Marshal(obj{"stage": stage, "results": results, "tools": offered, "last": fmt.Sprintf("%.300s", last)})
	fmt.Println(string(line))

	delta, finish := obj{"role": "assistant", "content": text}, "stop"
	if tool != "" {
		a, _ := json.Marshal(args)
		delta = obj{"role": "assistant", "tool_calls": []obj{{"index": 0, "id": fmt.Sprintf("call_%d", len(req.Messages)), "type": "function",
			"function": obj{"name": tool, "arguments": string(a)}}}}
		finish = "tool_calls"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, c := range []obj{
		{"choices": []obj{{"index": 0, "delta": delta, "finish_reason": nil}}},
		{"choices": []obj{{"index": 0, "delta": obj{}, "finish_reason": finish}}},
		{"choices": []obj{}, "usage": obj{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}},
	} {
		c["id"], c["object"], c["created"], c["model"] = "standin", "chat.completion.chunk", 0, "stand-in"
		b, _ := json.Marshal(c)
		fmt.Fprintf(w, "data: %s\n\n", b)
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}
