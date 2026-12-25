package web

import "testing"

// The Lead's second session only sizes tasks: the hub refuses it every
// call that would act on a task, a card or the team (T-272).
func TestTheLeadsSecondSessionMayOnlyLookAndNote(t *testing.T) {
	e := start(t)
	l := &leadEnv{env: e, id: e.create("Tools")}
	own := e.hub.Factory(l.id).Lead()
	aside := own + "-2"
	for _, tool := range []string{"task_create", "task_move", "card_answer", "scale_role", "ask_owner", "message_member", "send_file", "note_remove", "item_update"} {
		if code, out := l.call(aside, tool, map[string]any{"text": "x", "to": "builder", "question": "x?"}); code != 409 {
			t.Errorf("%s: %d %s", tool, code, out)
		}
	}
	for _, tool := range []string{"note_add", "note_list", "log_search"} {
		if code, out := l.call(aside, tool, map[string]any{"text": "Build with make.", "words": "make"}); code != 200 {
			t.Errorf("%s: %d %s", tool, code, out)
		}
	}
	// Its short tool list must not replace the Lead's.
	l.call(own, "tools", map[string]any{"tools": []map[string]any{{"name": "read"}, {"name": "bash"}}})
	if code, out := l.call(aside, "tools", map[string]any{"tools": []map[string]any{{"name": "read"}}}); code != 200 {
		t.Fatalf("tools: %d %s", code, out)
	}
	for _, m := range e.hub.Factory(l.id).Members() {
		if m.Name == own && len(m.Tools) != 2 {
			t.Fatalf("the Lead's tools: %+v", m.Tools)
		}
	}
}
