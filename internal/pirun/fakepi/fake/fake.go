// Package fake is the fake Pi. It speaks Pi's RPC protocol well enough for rig-roll's tests. It answers
// prompts from a script, keeps a named session in a file so a restarted
// process remembers it, and records how it was started. As Pi does, it also
// appends each message of a turn to <time>_<id>.jsonl in the session folder,
// the user's as the turn starts.
//
// The script is a JSON file named by FAKEPI_SCRIPT:
//
//	[{"match": "text in the prompt", "reply": "what to say", "tools": [{"name":"bash","args":{"command":"ls"}}],
//	  "delayMs": 0, "until": "", "exit": false, "once": false, "write": {"path":"a.txt","text":"hi"}}]
//
// A tool may give its own "result", as Pi sends it on tool_execution_end.
//
// The first rule whose match is in the message is used. A rule with "once"
// is used once per process, except "once" with "exit", which is used once
// in all. Without one the reply
// is "Done: " and the first line of the message. "what did you just do" is
// answered from the session: the first line of the previous message.
// It runs as the fakepi command (testhub, the Docker test) and inside the
// test programs themselves (pitest.Main), so a change to it reruns every test
// that uses it.
package fake

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Rule is one line of the script.
type Rule struct {
	Match   string           `json:"match"`
	Reply   string           `json:"reply"`
	Tools   []map[string]any `json:"tools,omitempty"`
	DelayMs int              `json:"delayMs,omitempty"`
	Exit    bool             `json:"exit,omitempty"`
	// Parallel runs the tool calls at once, as Pi does with a reply's calls.
	Parallel bool `json:"parallel,omitempty"`
	Once     bool `json:"once,omitempty"`
	// Fail ends the turn on a failed model call with this message.
	Fail string `json:"fail,omitempty"`
	// Model, when set, is the only model (provider/id) the rule answers on.
	Model string `json:"model,omitempty"`
	Write *Write `json:"write,omitempty"`
	// LingerMs keeps the turn ending for so long: a steer is refused
	// already ("not running") and a prompt still ("already").
	LingerMs int `json:"lingerMs,omitempty"`
	// Context makes the turn report a model call that used this many
	// tokens and called tools, before the turn's delay.
	Context int `json:"context,omitempty"`
	// Cost is dollars the session has spent when the turn's delay starts.
	Cost float64 `json:"cost,omitempty"`
	// SignIn, when set, is the file that stands for Pi's sign-in: a fake
	// started without it refuses prompts that hold Match, and only those,
	// until it is started again (signedOut).
	SignIn string `json:"signIn,omitempty"`
	// Until, when set, is a gate the turn waits at, in place of a delay:
	// see held.
	Until string `json:"until,omitempty"`
	// SettleUntil is a gate the turn waits at after agent_end, as Pi does
	// while an extension's agent_settled handler runs: a steer is then
	// taken, and no run reads it.
	SettleUntil string `json:"settleUntil,omitempty"`
	used        bool
}

// Write is a file the fake writes during a turn.
type Write struct {
	Path string `json:"Path"`
	Text string `json:"Text"`
}

// held waits out the rule's delay, or waits at its gate, and reports
// whether the turn was aborted meanwhile. At a gate the turn goes on when
// the file Until+".open" is there, or when it can take the file Until
// away: one turn for each time that file is put there. It writes
// Until+".reached" once it waits there.
func held(r *Rule, abort <-chan struct{}) (aborted bool) {
	if r.Until == "" {
		select {
		case <-time.After(time.Duration(r.DelayMs) * time.Millisecond):
			return false
		case <-abort:
			return true
		}
	}
	os.WriteFile(r.Until+".reached", nil, 0o644)
	for {
		if _, err := os.Stat(r.Until + ".open"); err == nil || Claim(r.Until) {
			return false
		}
		select {
		case <-time.After(5 * time.Millisecond):
		case <-abort:
			return true
		}
	}
}

// Claim takes the file away and reports whether this caller was the one. It
// renames, because on macOS two removes of one file can both succeed.
func Claim(path string) bool {
	taken := fmt.Sprintf("%s.taken-%d", path, os.Getpid())
	if os.Rename(path, taken) != nil {
		return false
	}
	os.Remove(taken)
	return true
}

type session struct {
	Messages []string `json:"messages"`
	Turns    int      `json:"turns"`
	// Cwd is the folder the session was made in. Like Pi with
	// --session-dir, a session id is only found again from that folder.
	Cwd string `json:"cwd,omitempty"`
	// Done names the "once" tool calls that have their result (hold.go).
	Done []string `json:"done,omitempty"`
}

var (
	outMu     sync.Mutex
	mu        sync.Mutex
	rules     []*Rule
	provider  = "anthropic"
	modelID   = "claude-haiku-4-5"
	thinking  = "medium"
	sessID    string
	sessDir   string
	sess      session
	streaming bool
	ending    bool          // the run takes no more steering
	linger    time.Duration // the rule's LingerMs
	settle    string        // the rule's SettleUntil
	settling  bool          // the run is over and agent_settled not out yet
	steering  []string
	abortCh   chan struct{}
	cost      float64
	onLog     = func() {} // a test looks at the fake as a line is logged
)

func emit(v any) {
	b, _ := json.Marshal(v)
	outMu.Lock()
	os.Stdout.Write(append(b, '\n'))
	outMu.Unlock()
}

func sessPath() string {
	if sessDir == "" || sessID == "" {
		return ""
	}
	return filepath.Join(sessDir, "fake_"+sessID+".json")
}

// logMessage appends a message to the session file, as Pi writes it.
func logMessage(role, text, stop string) {
	if sessDir == "" || sessID == "" {
		return
	}
	now := time.Now().UTC()
	old, _ := filepath.Glob(filepath.Join(sessDir, "*_"+sessID+".jsonl"))
	old = append(old, filepath.Join(sessDir, now.Format("2006-01-02T15-04-05-000Z")+"_"+sessID+".jsonl"))
	m := map[string]any{"role": role, "content": []any{map[string]any{"type": "text", "text": text}}}
	if stop != "" {
		m["stopReason"] = stop
	}
	b, _ := json.Marshal(map[string]any{"type": "message", "timestamp": now.Format(time.RFC3339Nano), "message": m})
	if f, err := os.OpenFile(old[0], os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		f.Write(append(b, '\n'))
		f.Close()
	}
}

func saveSession() {
	if p := sessPath(); p != "" {
		b, _ := json.Marshal(sess)
		os.WriteFile(p, b, 0o644)
	}
}

func modelObj() map[string]any {
	return map[string]any{"id": modelID, "name": modelID, "provider": provider, "input": []string{"text", "image"}, "contextWindow": 200000, "reasoning": true}
}

// fakeModels is the model list: a few providers, a long name, one with no
// name and several that match "opus", so the model search has work to do.
func fakeModels() []any {
	// FAKEPI_MODELS names a JSON file that holds the list instead.
	var given []any
	if b, err := os.ReadFile(os.Getenv("FAKEPI_MODELS")); err == nil && json.Unmarshal(b, &given) == nil {
		return given
	}
	m := func(provider, id, name string, window int, reasoning bool) any {
		o := map[string]any{"id": id, "provider": provider, "input": []string{"text", "image"}, "contextWindow": window, "reasoning": reasoning}
		if name != "" {
			o["name"] = name
		}
		return o
	}
	return []any{
		m("anthropic", "claude-haiku-4-5", "Claude Haiku 4.5", 200000, true),
		m("anthropic", "claude-sonnet-4-5", "Claude Sonnet 4.5", 200000, true),
		m("anthropic", "claude-opus-4-1", "Claude Opus 4.1", 200000, true),
		m("anthropic", "claude-opus-4-5", "Claude Opus 4.5", 200000, true),
		m("anthropic", "claude-opus-4-5-long-context-preview-with-a-very-long-name", "Claude Opus 4.5 (long context preview, with a name long enough to wrap in the list)", 1000000, true),
		m("anthropic", "claude-3-5-haiku-latest", "", 200000, false),
		m("openai", "gpt-5", "GPT-5", 400000, true),
		m("openai", "gpt-5-mini", "GPT-5 mini", 400000, true),
		m("openai", "gpt-4.1", "GPT-4.1", 1000000, false),
		m("openai", "o3", "o3", 200000, true),
		m("openai", "o4-mini", "o4-mini", 200000, true),
		m("openrouter", "anthropic/claude-opus-4", "Anthropic: Claude Opus 4", 200000, true),
		m("openrouter", "google/gemini-2.5-pro", "Google: Gemini 2.5 Pro", 1048576, true),
		m("openrouter", "deepseek/deepseek-r1", "DeepSeek: R1", 128000, true),
		m("openrouter", "meta-llama/llama-4-maverick", "Meta: Llama 4 Maverick", 1048576, false),
		m("openrouter", "mistralai/mistral-large", "Mistral Large", 128000, false),
	}
}

// levelsFor is the thinking levels a model offers: like Pi, xhigh only for
// some models (here the ones called sonnet).
func levelsFor(id string) []string {
	if strings.Contains(id, "sonnet") {
		return []string{"off", "minimal", "low", "medium", "high", "xhigh"}
	}
	return []string{"off", "minimal", "low", "medium", "high"}
}

// clampThinking lowers the level to the highest one the model offers, as Pi
// does when the model changes.
func clampThinking() {
	all := []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
	have := levelsFor(modelID)
	for i, a := range slices.Backward(all) {
		if a != thinking {
			continue
		}
		for j := i; j >= 0; j-- {
			for _, l := range have {
				if l == all[j] {
					thinking = l
					return
				}
			}
		}
	}
}

// Main runs the fake Pi with these arguments (os.Args without the program)
// until its input ends.
func Main(args []string) {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println("1.11.0")
		return
	}
	if len(args) == 4 && args[0] == "--agent-dir" && args[2] == "update" && args[3] == "--models" {
		return // the list is read anew at each get_available_models
	}
	if len(args) == 4 && args[0] == "--agent-dir" && args[2] == "install" {
		install(args[1], args[3])
		return
	}
	var record []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		record = append(record, a)
		val := func() string {
			if i+1 < len(args) {
				i++
				record = append(record, args[i])
				return args[i]
			}
			return ""
		}
		switch a {
		case "--session-id":
			sessID = val()
		case "--session-dir":
			sessDir = val()
		case "--model":
			m := val()
			if p, id, ok := strings.Cut(m, "/"); ok {
				provider, modelID = p, id
			} else {
				modelID = m
			}
		case "--provider":
			provider = val()
		case "--thinking":
			thinking = val()
		case "--append-system-prompt", "--exclude-tools", "-e", "--skill", "--mode", "--agent-dir", "--tools":
			val()
		}
	}
	clampThinking()
	if sessDir != "" {
		os.MkdirAll(sessDir, 0o755)
		cwd, _ := os.Getwd()
		b, _ := json.Marshal(map[string]any{"args": record, "env": os.Getenv("RIGROLL_MEMBER"), "skip": os.Getenv("RIGROLL_SKIP"), "cwd": cwd})
		// Written whole under another name and then renamed, so a test that
		// waits for the file never reads it half written.
		argsPath := filepath.Join(sessDir, "fake_"+sessID+".args.json")
		os.WriteFile(argsPath+".tmp", b, 0o644)
		os.Rename(argsPath+".tmp", argsPath)
		if b, err := os.ReadFile(sessPath()); err == nil {
			json.Unmarshal(b, &sess)
		}
		if sess.Cwd != "" && sess.Cwd != cwd {
			fmt.Fprintf(os.Stderr, "Warning: No project session found with id '%s'; creating a new session with that id.\n", sessID)
			sess = session{}
		}
		sess.Cwd = cwd
	}
	if p := os.Getenv("FAKEPI_SCRIPT"); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			json.Unmarshal(b, &rules)
		}
	}
	startSignIn(record)
	loadExtensions(record)
	in := bufio.NewReaderSize(os.Stdin, 1<<20)
	for {
		line, err := in.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			command(line)
		}
		if err != nil {
			break
		}
	}
	// Orderly shutdown: let a running turn end.
	for range 50 {
		mu.Lock()
		s := streaming
		mu.Unlock()
		if !s {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func respond(id, cmd string, ok bool, data any, errText string) {
	r := map[string]any{"type": "response", "command": cmd, "success": ok}
	if id != "" {
		r["id"] = id
	}
	if data != nil {
		r["data"] = data
	}
	if errText != "" {
		r["error"] = errText
	}
	emit(r)
}

func command(line []byte) {
	var c map[string]any
	if json.Unmarshal(line, &c) != nil {
		respond("", "parse", false, nil, "Failed to parse command")
		return
	}
	id, _ := c["id"].(string)
	typ, _ := c["type"].(string)
	msg, _ := c["message"].(string)
	// write adds the command to $FAKEPI_LOG+suffix.
	write := func(suffix string) {
		if log := os.Getenv("FAKEPI_LOG"); log != "" {
			f, _ := os.OpenFile(log+suffix, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			if f != nil {
				fmt.Fprintf(f, "%s %s\n", sessID, strings.TrimSpace(string(line)))
				f.Close()
			}
		}
	}
	// A test that sees a line in the log goes on at once, so a steer, a
	// follow-up and a prompt are logged only once they are taken or refused.
	logged := func() {
		write("")
		onLog()
	}
	// A refused prompt or steer is also listed in $FAKEPI_LOG.refused, so a
	// test can tell it from words that were taken.
	refuse := func(why string) {
		write(".refused")
		logged()
		respond(id, typ, false, nil, why)
	}
	if typ != "prompt" && typ != "steer" && typ != "follow_up" {
		logged()
	}
	switch typ {
	case "prompt":
		// rig-roll's extension command runs at once, also during a turn.
		if ids, ok := strings.CutPrefix(msg, "/rigroll-end "); ok {
			logged()
			endCalls(strings.Fields(ids))
			respond(id, typ, true, map[string]any{"disposition": "handled"}, "")
			return
		}
		if why := refusal(msg); why != "" {
			refuse(why)
			return
		}
		mu.Lock()
		busy := streaming
		mu.Unlock()
		if busy {
			if sb, _ := c["streamingBehavior"].(string); sb == "" {
				refuse("Agent is already processing. Specify streamingBehavior")
				return
			}
			mu.Lock()
			steering = append(steering, msg)
			logged() // before the turn can read it
			mu.Unlock()
			respond(id, typ, true, map[string]any{"disposition": "queued"}, "")
			return
		}
		mu.Lock()
		streaming = true
		abortCh = make(chan struct{})
		mu.Unlock()
		logged()
		respond(id, typ, true, map[string]any{"disposition": "started"}, "")
		go run(msg)
	case "steer", "follow_up":
		mu.Lock()
		if streaming && !ending || settling {
			steering = append(steering, msg)
			logged()
			mu.Unlock()
			respond(id, typ, true, map[string]any{"disposition": "queued"}, "")
			return
		}
		mu.Unlock()
		refuse("Agent is not running")
	case "abort":
		mu.Lock()
		ch := abortCh
		mu.Unlock()
		if ch != nil {
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
		for range 200 {
			mu.Lock()
			s := streaming
			mu.Unlock()
			if !s {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		respond(id, typ, true, nil, "")
	case "compact":
		// Like Pi, compacting aborts a turn under way first.
		mu.Lock()
		s, ch := streaming, abortCh
		mu.Unlock()
		if s {
			close(ch)
		}
		if sess.Turns == 0 {
			respond(id, typ, false, nil, "Nothing to compact (session too small)")
			return
		}
		done := func() {
			emit(map[string]any{"type": "compaction_start", "reason": "manual"})
			emit(map[string]any{"type": "compaction_end", "reason": "manual", "aborted": false})
			respond(id, typ, true, map[string]any{"summary": "a summary"}, "")
		}
		// A rule for "/compact" holds it at its gate, or with Fail refuses it.
		if r := pick("/compact"); r != nil && r.Match == "/compact" {
			go func() {
				held(r, nil)
				if r.Fail != "" {
					respond(id, typ, false, nil, r.Fail)
					return
				}
				done()
			}()
			return
		}
		done()
	case "clear_queue":
		mu.Lock()
		q := steering
		steering = nil
		mu.Unlock()
		if q == nil {
			q = []string{}
		}
		respond(id, typ, true, map[string]any{"steering": q, "followUp": []string{}}, "")
	case "get_state":
		mu.Lock()
		s := streaming
		mu.Unlock()
		respond(id, typ, true, map[string]any{"model": modelObj(), "thinkingLevel": thinking, "isStreaming": s, "sessionId": sessID, "sessionFile": sessPath(), "messageCount": len(sess.Messages)}, "")
	case "get_session_stats":
		mu.Lock()
		cst := cost
		mu.Unlock()
		respond(id, typ, true, map[string]any{"sessionId": sessID, "cost": cst, "tokens": map[string]any{"total": 1000 * sess.Turns},
			"contextUsage": map[string]any{"tokens": 1000 * (sess.Turns + 1), "contextWindow": 200000, "percent": 0.5 * float64(sess.Turns+1)}}, "")
	case "get_available_models":
		respond(id, typ, true, map[string]any{"models": fakeModels()}, "")
	case "set_model":
		mu.Lock()
		provider, _ = c["provider"].(string)
		modelID, _ = c["modelId"].(string)
		clampThinking()
		mu.Unlock()
		respond(id, typ, true, modelObj(), "")
	case "set_thinking_level":
		mu.Lock()
		thinking, _ = c["level"].(string)
		clampThinking()
		mu.Unlock()
		respond(id, typ, true, nil, "")
	case "get_available_thinking_levels":
		mu.Lock()
		lv := levelsFor(modelID)
		mu.Unlock()
		respond(id, typ, true, map[string]any{"levels": lv}, "")
	case "extension_ui_response":
		if id == "ext-ask" {
			no, _ := c["cancelled"].(bool)
			select {
			case answers <- no:
			default:
			}
		}
	default:
		respond(id, typ, false, nil, "Unknown command: "+typ)
	}
}

func pick(msg string) *Rule {
	mu.Lock()
	defer mu.Unlock()
	for i, r := range rules {
		if r.used || !strings.Contains(msg, r.Match) || r.Model != "" && r.Model != provider+"/"+modelID {
			continue
		}
		if r.Once && r.Exit {
			// The process ends with this rule, so "once" is kept on disk
			// for the Pi that is started after it.
			mark := fmt.Sprintf("%s.exited-%d", os.Getenv("FAKEPI_SCRIPT"), i)
			if _, err := os.Stat(mark); err == nil {
				continue
			}
			os.WriteFile(mark, nil, 0o644)
		}
		if r.Once {
			r.used = true
		}
		return r
	}
	return nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// run works one prompt, then any steering that arrived meanwhile.
func run(msg string) {
	emit(map[string]any{"type": "agent_start"})
	aborted := false
	for {
		if turn(msg) {
			aborted = true
			break
		}
		mu.Lock()
		if len(steering) == 0 {
			// From here on a steer is refused: taken, it would be lost.
			ending = true
			mu.Unlock()
			break
		}
		msg = steering[0]
		steering = steering[1:]
		mu.Unlock()
	}
	emit(map[string]any{"type": "agent_end", "messages": []any{}, "willRetry": false})
	time.Sleep(linger)
	mu.Lock()
	if gate := settle; gate != "" {
		streaming, settling = false, true
		mu.Unlock()
		held(&Rule{Until: gate}, nil)
		mu.Lock()
	}
	streaming, ending, settling, linger, settle = false, false, false, 0, ""
	mu.Unlock()
	emit(map[string]any{"type": "agent_settled", "aborted": aborted})
	if aborted {
		extensionsAfter()
	}
}

// aborted ends a turn that was aborted.
func aborted() bool {
	logMessage("assistant", "", "aborted")
	emit(map[string]any{"type": "message_end", "message": map[string]any{"role": "assistant", "content": []any{}, "stopReason": "aborted"}})
	emit(map[string]any{"type": "turn_end"})
	return true
}

// turn answers one message; it reports whether it was aborted.
func turn(msg string) bool {
	emit(map[string]any{"type": "turn_start"})
	emit(map[string]any{"type": "message_start", "message": map[string]any{"role": "user", "content": msg}})
	emit(map[string]any{"type": "message_end", "message": map[string]any{"role": "user", "content": msg}})
	logMessage("user", msg, "")
	r := pick(msg)
	reply := "Done: " + firstLine(msg)
	if strings.Contains(strings.ToLower(msg), "what did you just do") {
		prev := "nothing yet"
		if n := len(sess.Messages); n > 0 {
			prev = firstLine(sess.Messages[n-1])
		}
		reply = "I last worked on: " + prev
	}
	if r != nil {
		if r.Exit {
			fmt.Fprintln(os.Stderr, "fakepi: exiting as the script asked")
			os.Exit(3)
		}
		reply = r.Reply
		linger = time.Duration(r.LingerMs) * time.Millisecond
		settle = r.SettleUntil
		if r.Fail != "" {
			// A model call that fails at once, as with a lapsed subscription.
			logMessage("assistant", "", "error")
			emit(map[string]any{"type": "message_end", "message": map[string]any{"role": "assistant", "content": []any{}, "stopReason": "error", "errorMessage": r.Fail}})
			emit(map[string]any{"type": "turn_end"})
			return false
		}
		mu.Lock()
		abort := abortCh
		mu.Unlock()
		var calls sync.WaitGroup
		var cut atomic.Bool
		for i, t := range r.Tools {
			id := fmt.Sprintf("call-%d-%d", sess.Turns, i)
			if r.Parallel {
				calls.Go(func() {
					if runTool(id, t, abort) {
						cut.Store(true)
					}
				})
			} else if runTool(id, t, abort) {
				return aborted()
			}
		}
		calls.Wait()
		if cut.Load() {
			return aborted()
		}
		if r.Write != nil {
			os.MkdirAll(filepath.Dir(r.Write.Path), 0o755)
			os.WriteFile(r.Write.Path, []byte(r.Write.Text), 0o644)
		}
		if r.Context > 0 {
			emit(map[string]any{"type": "message_end", "message": map[string]any{"role": "assistant", "content": []any{}, "stopReason": "toolUse", "usage": map[string]any{"totalTokens": r.Context}}})
		}
		mu.Lock()
		cost += r.Cost
		mu.Unlock()
		if (r.DelayMs > 0 || r.Until != "") && held(r, abort) {
			return aborted()
		}
	}
	if extensionsAct() {
		return aborted()
	}
	// The model call that writes the reply.
	mu.Lock()
	ch := abortCh
	mu.Unlock()
	if hold(ch) {
		return aborted()
	}
	emit(map[string]any{"type": "message_start", "message": map[string]any{"role": "assistant", "content": []any{}}})
	for _, part := range strings.SplitAfter(reply, " ") {
		emit(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "text_delta", "contentIndex": 0, "delta": part}})
	}
	logMessage("assistant", reply, "stop")
	emit(map[string]any{"type": "message_end", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": reply}}, "stopReason": "stop"}})
	emit(map[string]any{"type": "turn_end"})
	mu.Lock()
	cost += 0.001
	sess.Messages = append(sess.Messages, msg)
	sess.Turns++
	saveSession()
	mu.Unlock()
	return false
}

// signedOut are the rules whose sign-in file was not there at the start.
var signedOut []*Rule

// startSignIn takes the sign-in rules out of the script. Without the file
// and a model on the command line the model is unknown, as in Pi.
func startSignIn(args []string) {
	var rest []*Rule
	for _, r := range rules {
		if r.SignIn == "" {
			rest = append(rest, r)
		} else if _, err := os.Stat(r.SignIn); err != nil {
			signedOut = append(signedOut, r)
		}
	}
	rules = rest
	if len(signedOut) > 0 && !slices.Contains(args, "--model") {
		provider, modelID, thinking = "unknown", "unknown", "off"
	}
}

// refusal is Pi's answer to a prompt it has no sign-in for, or "".
func refusal(msg string) string {
	for _, r := range signedOut {
		if !strings.Contains(msg, r.Match) {
			continue
		}
		p := provider
		if p == "unknown" {
			p = "the selected model"
		}
		return "No API key found for " + p + ".\n\nUse /login to log into a provider via OAuth or API key. See:\n  /pi/docs/providers.md\n  /pi/docs/models.md"
	}
	return ""
}
