package pirun

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// long is a made-up text of 64 bytes or more, so a copy of it is left out.
var long = strings.Repeat("the heron stands in the reeds ", 4)

func rec(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestARawLogKeepsEachMessageOnce(t *testing.T) {
	type m = map[string]any
	msg := m{"role": "toolResult", "content": []any{m{"type": "text", "text": long}}}
	for _, c := range []struct{ in, want m }{
		{m{"type": "message_start", "message": msg}, m{"type": "message_start", "message": m{"role": "toolResult"}}},
		{m{"type": "turn_end", "turnIndex": 1, "message": msg, "toolResults": []any{msg}}, m{"type": "turn_end", "turnIndex": 1}},
		{m{"type": "agent_end", "messages": []any{msg}, "willRetry": true}, m{"type": "agent_end", "willRetry": true}},
		{m{"type": "tool_execution_start", "toolCallId": "c1", "toolName": "bash", "args": m{"command": long}},
			m{"type": "tool_execution_start", "toolCallId": "c1", "toolName": "bash"}},
		{m{"type": "tool_execution_update", "toolCallId": "c1", "toolName": "bash", "args": m{"command": "ls"}, "partialResult": m{"content": []any{}}},
			m{"type": "tool_execution_update", "toolCallId": "c1", "toolName": "bash"}},
		{
			m{"type": "tool_execution_end", "toolCallId": "c1", "isError": false, "durationMs": 7, "result": m{
				"content": []any{
					m{"type": "text", "text": "Page: " + long},
					m{"type": "text", "text": "a < b & c, a short text"},
					m{"type": "image", "data": strings.Repeat("iVBOR", 20), "mimeType": "image/png"},
				},
				"details": m{"text": long},
				"structuredContent": m{
					"output": long + "\n\n", "picture": strings.Repeat("iVBOR", 20),
					"short": "a short text", "page": "the whole page, which no content holds: " + long,
					"deep": []any{m{"stdout": long, "exit": 0}, long, "kept"},
					"big":  json.Number("12345678901234567890"),
				},
			}},
			m{"type": "tool_execution_end", "toolCallId": "c1", "isError": false, "durationMs": 7, "result": m{
				"details": m{"text": long},
				"structuredContent": m{
					"short": "a short text", "page": "the whole page, which no content holds: " + long,
					"deep": []any{m{"exit": 0}, "kept"},
					"big":  json.Number("12345678901234567890"),
				},
			}},
		},
		// structuredContent that is itself the copy, and nothing but content.
		{m{"type": "tool_execution_end", "result": m{"content": []any{m{"type": "text", "text": long}}, "structuredContent": long}},
			m{"type": "tool_execution_end", "result": m{}}},
	} {
		in := rec(t, c.in)
		was := bytes.Clone(in)
		got := rawLine(c.in["type"].(string), in)
		if !bytes.Equal(in, was) {
			t.Errorf("%s: the record itself changed", c.in["type"])
		}
		var g, w any
		if err := json.Unmarshal(got, &g); err != nil {
			t.Fatalf("%s: %v in %s", c.in["type"], err, got)
		}
		json.Unmarshal(rec(t, c.want), &w)
		if !reflect.DeepEqual(g, w) || bytes.ContainsRune(got, '\n') {
			t.Errorf("%s:\ngot  %s\nwant %s", c.in["type"], got, rec(t, c.want))
		}
		if c.in["type"] == "tool_execution_end" && bytes.Contains(got, []byte("big")) && !bytes.Contains(got, []byte("12345678901234567890")) {
			t.Errorf("a number changed: %s", got)
		}
	}
}

func TestARawLogKeepsWholeWhatItDoesNotKnow(t *testing.T) {
	for typ, line := range map[string]string{
		"message_end":          `{"type":"message_end","message":{"role":"user","content":"x"}}`,
		"some_new_record":      `{"type":"some_new_record", "message":{"content":"x"}, "args":1}`,
		"message_start":        `{"type":"message_start","message":"not an object"}`,
		"turn_end":             `[1, 2]`,
		"tool_execution_end":   `{"type":"tool_execution_end","result":{"content":"not a list","structuredContent":1}}`,
		"tool_execution_start": `not json`,
	} {
		if got := string(rawLine(typ, []byte(line))); got != line {
			t.Errorf("%s: got %s", typ, got)
		}
	}
}

// Only the file's line is cut: the hub gets each record as Pi wrote it.
func TestTheHubGetsEveryRecordWhole(t *testing.T) {
	var file bytes.Buffer
	var got []string
	p := &Proc{raw: &file, onEvent: func(e Event) { got = append(got, string(e.Line)) }}
	lines := []string{
		`{"type":"message_start","message":{"role":"user","content":"<a & b>"}}`,
		`{"type":"message_update","delta":"x"}`,
		`{"type":"message_end","message":{"role":"user","content":"<a & b>"}}`,
		`{"type":"turn_end","message":{"content":"<a & b>"}}`,
		`{"type":"unheard_of", "x":  1}`,
		`half a rec`,
		`{"type":5}`,
	}
	for _, l := range lines {
		p.handle([]byte(l))
	}
	if want := []string{lines[0], lines[1], lines[2], lines[3], lines[4]}; !reflect.DeepEqual(got, want) {
		t.Errorf("the hub got %q", got)
	}
	want := strings.Join([]string{
		`{"message":{"role":"user"},"type":"message_start"}`,
		lines[2], `{"type":"turn_end"}`, lines[4], lines[5], lines[6],
	}, "\n") + "\n"
	if file.String() != want {
		t.Errorf("the file got\n%s", file.String())
	}
}

// A call another tool made has no message_end: its start and end are the only
// record of its arguments and result.
func TestARawLogKeepsANestedCallsStartAndEndWhole(t *testing.T) {
	for typ, line := range map[string]string{
		"tool_execution_start": `{"type":"tool_execution_start","toolCallId":"c1/1","parentToolCallId":"c1","args":{"command":"ls"}}`,
		"tool_execution_end":   `{"type":"tool_execution_end","toolCallId":"c1/1","parentToolCallId":"c1","result":{"content":[{"type":"text","text":"` + long + `"}]}}`,
	} {
		if got := string(rawLine(typ, []byte(line))); got != line {
			t.Errorf("%s: got %s", typ, got)
		}
	}
	update := `{"type":"tool_execution_update","toolCallId":"c1/1","parentToolCallId":"c1","partialResult":{}}`
	if got := string(rawLine("tool_execution_update", []byte(update))); strings.Contains(got, "partialResult") {
		t.Errorf("tool_execution_update: got %s", got)
	}
}
