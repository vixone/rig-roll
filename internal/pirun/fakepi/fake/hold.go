package fake

import (
	"bytes"
	"cmp"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"time"
)

// hold stands for the held() of rigroll-tools.ts: before a tool call and a
// model call the fake asks rig-roll whether a restart holds it, and waits.
// It reports whether the turn was aborted meanwhile.
func hold(abort <-chan struct{}) (aborted bool) {
	url := os.Getenv("RIGROLL_URL")
	if url == "" {
		return false
	}
	waiting := false
	client := &http.Client{Timeout: 5 * time.Second}
	for {
		req, err := http.NewRequest("POST", url+"/api/agent/hold", bytes.NewReader([]byte("{}")))
		if err != nil {
			return false
		}
		req.Header.Set("Authorization", "Bearer "+os.Getenv("RIGROLL_TOKEN"))
		req.Header.Set("X-Rigroll-Factory", os.Getenv("RIGROLL_FACTORY"))
		req.Header.Set("X-Rigroll-Member", os.Getenv("RIGROLL_MEMBER"))
		var out struct{ Result string }
		res, err := client.Do(req)
		if err == nil {
			if res.StatusCode == 200 {
				err = json.NewDecoder(res.Body).Decode(&out)
			} else {
				err = http.ErrNotSupported
			}
			res.Body.Close()
		}
		switch {
		case err != nil && !waiting:
			return false
		case err == nil && out.Result != "wait":
			return false
		}
		waiting = true
		select {
		case <-time.After(20 * time.Millisecond):
		case <-abort:
			return true
		}
	}
}

// ends holds, by call id, the channel that "/rigroll-end" closes, as the
// extension ends a shell command of its own (rigroll-tools.ts, ender).
var ends = map[string]chan struct{}{}

func endCh(callID string) chan struct{} {
	mu.Lock()
	defer mu.Unlock()
	if ends[callID] == nil {
		ends[callID] = make(chan struct{})
	}
	return ends[callID]
}

func endCalls(ids []string) {
	for _, id := range ids {
		ch := endCh(id)
		mu.Lock()
		select {
		case <-ch:
		default:
			close(ch)
		}
		mu.Unlock()
	}
}

func textResult(s string) any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}}
}

// runTool plays one of a rule's tool calls. A call may carry "until" (a
// gate it runs at, as a rule's), "mark" (a file that gets a line each time
// it runs), "result" (as Pi sends it on tool_execution_end) and "once" (a name; a session that holds it skips the call, as a
// model that reads the result there does not ask again). A call at its gate
// ends when "/rigroll-end" names it; with "finishes" it then ends with its
// own result, as a command that ended by itself in that moment.
func runTool(callID string, t map[string]any, abort <-chan struct{}) (aborted bool) {
	once, _ := t["once"].(string)
	if once != "" && slices.Contains(sess.Done, once) {
		return false
	}
	emit(map[string]any{"type": "tool_execution_start", "toolCallId": callID, "toolName": t["name"], "args": t["args"]})
	if hold(abort) {
		return true
	}
	result := cmp.Or(t["result"], textResult("ok"))
	if gate, _ := t["until"].(string); gate != "" {
		stop, over, end := make(chan struct{}), make(chan struct{}), endCh(callID)
		go func() {
			select {
			case <-abort:
			case <-end:
			case <-over:
				return
			}
			close(stop)
		}()
		stopped := held(&rule{Until: gate}, stop)
		close(over)
		if stopped {
			select {
			case <-abort:
				return true
			default:
			}
			if finishes, _ := t["finishes"].(bool); !finishes {
				result = textResult("The Lead's message ended this command after 1 s.")
			}
		}
	}
	if mark, _ := t["mark"].(string); mark != "" {
		if f, err := os.OpenFile(mark, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			f.WriteString("ran\n")
			f.Close()
		}
	}
	emit(map[string]any{"type": "tool_execution_end", "toolCallId": callID, "toolName": t["name"], "result": result, "isError": false})
	if once != "" {
		mu.Lock()
		sess.Done = append(sess.Done, once)
		saveSession()
		mu.Unlock()
	}
	return false
}
