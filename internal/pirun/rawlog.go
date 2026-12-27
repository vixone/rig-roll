package pirun

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

// copyFrom is the shortest text in structuredContent that is left out of a
// raw log when content holds it too; a shorter one costs next to nothing.
const copyFrom = 64

// rawLine is what a raw log keeps of a record. A message stands there once,
// in message_end, so the records that carry it again are written without it.
// A record it does not know, or cannot read, is written whole. line itself,
// which the hub reads, is never changed.
func rawLine(typ string, line []byte) []byte {
	var cut []string
	switch typ {
	case "message_start", "tool_execution_end":
	case "turn_end":
		cut = []string{"message", "toolResults"}
	case "agent_end":
		cut = []string{"messages"}
	case "tool_execution_start":
		cut = []string{"args"}
	case "tool_execution_update":
		cut = []string{"args", "partialResult"}
	default:
		return line
	}
	var rec, part map[string]json.RawMessage
	if json.Unmarshal(line, &rec) != nil {
		return line
	}
	// A call another tool made has no message_end: its start and end are
	// the only record of its arguments and result.
	var parent string
	json.Unmarshal(rec["parentToolCallId"], &parent) // absent for the model's own calls
	if parent != "" && typ != "tool_execution_update" {
		return line
	}
	for _, k := range cut {
		delete(rec, k)
	}
	switch typ {
	case "message_start": // of the message, only who it is from
		if json.Unmarshal(rec["message"], &part) != nil || part == nil {
			return line
		}
		maps.DeleteFunc(part, func(k string, _ json.RawMessage) bool { return k != "role" })
		rec["message"] = encode(part)
	case "tool_execution_end":
		if json.Unmarshal(rec["result"], &part) != nil || part == nil || !dropContent(part) {
			return line
		}
		rec["result"] = encode(part)
	}
	return encode(rec)
}

// dropContent takes content out of a tool's result, and out of
// structuredContent the copies of what it held. What only this record holds,
// such as a fetched page's full text, stays. It says false for a result it
// cannot read.
func dropContent(result map[string]json.RawMessage) bool {
	var content []struct{ Type, Text, Data string }
	if c, ok := result["content"]; ok && json.Unmarshal(c, &content) != nil {
		return false
	}
	delete(result, "content")
	raw, ok := result["structuredContent"]
	if !ok {
		return true
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return false
	}
	var text strings.Builder
	pictures := map[string]bool{}
	for _, c := range content {
		switch c.Type {
		case "text":
			text.WriteString(c.Text)
		case "image":
			pictures[c.Data] = true
		}
	}
	all := text.String()
	held := func(v any) bool {
		s, ok := v.(string)
		return ok && len(s) >= copyFrom && (pictures[s] || strings.Contains(all, strings.TrimRight(s, "\n")))
	}
	if held(v) {
		delete(result, "structuredContent")
	} else {
		result["structuredContent"] = encode(dropHeld(v, held))
	}
	return true
}

// dropHeld is v without the values held says to leave out, at any depth.
func dropHeld(v any, held func(any) bool) any {
	switch x := v.(type) {
	case map[string]any:
		maps.DeleteFunc(x, func(_ string, e any) bool { return held(e) })
		for k, e := range x {
			x[k] = dropHeld(e, held)
		}
	case []any:
		x = slices.DeleteFunc(x, held)
		for i, e := range x {
			x[i] = dropHeld(e, held)
		}
		return x
	}
	return v
}

// encode writes what was just decoded back, on one line, with <, > and & as
// they were.
func encode(v any) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(v) // cannot fail: v was decoded from JSON
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}
