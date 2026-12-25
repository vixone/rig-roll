package factory

import (
	"path/filepath"
	"testing"

	"rigroll/internal/pirun/pitest"
	"rigroll/internal/store"
)

// saidIn says text to a member and returns the one session it was given to.
func saidIn(t *testing.T, f *Factory, log, member, text string) string {
	t.Helper()
	if _, err := f.Say(member, text, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, text, func() bool {
		m := f.Member(member)
		return len(sentTo(t, log, text)) > 0 && m != nil && !m.Busy()
	})
	got := sentTo(t, log, text)
	if len(got) != 1 {
		t.Fatalf("%q was given to %v", text, got)
	}
	return got[0]
}

// Two copies with no task, each written to by its name, never share a chat,
// also after a restart.
func TestCopiesWithoutATaskKeepTheirOwnChats(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement:2")
	log := pitest.Use(t)
	f := heldOpen(t, dir)
	one := saidIn(t, f, log, "builder-1", "for the first")
	two := saidIn(t, f, log, "builder-2", "for the second")
	if one == two {
		t.Fatalf("builder-1 and builder-2 share the chat %s", one)
	}
	f.Close()
	f = heldOpen(t, dir)
	// The second first: the order the owner writes in picks nothing.
	if got := saidIn(t, f, log, "builder-2", "second again"); got != two {
		t.Fatalf("builder-2 was in %s, is in %s", two, got)
	}
	if got := saidIn(t, f, log, "builder-1", "first again"); got != one {
		t.Fatalf("builder-1 was in %s, is in %s", one, got)
	}
}

// The member's own chat stays with the member: a copy takes it over when the
// one that held it is in a stage or has stopped, and holds it after a restart.
func TestAMessageToTheMemberReachesItsOwnChat(t *testing.T) {
	const chat = "test-builder"
	dir := project(t, linear, "analyst:spec", "builder:implement:2")
	log := pitest.Use(t)
	f := heldOpen(t, dir)
	if got := saidIn(t, f, log, "builder", "hello"); got != chat {
		t.Fatalf("with two copies: %s", got)
	}

	// builder-1 goes into a stage, on the task's session.
	f.mu.Lock()
	f.busy["builder-1"] = "T-9"
	f.putOnSession(f.copyNamed("builder-1"), f.ConversationSession("builder", "T-9"), "")
	f.mu.Unlock()
	if got := saidIn(t, f, log, "builder", "while one is busy"); got != chat {
		t.Fatalf("holder busy: %s", got)
	}
	f.mu.Lock()
	delete(f.busy, "builder-1")
	f.backToChat(f.copyNamed("builder-1")) // the chat is taken
	f.mu.Unlock()

	f.Close()
	f = heldOpen(t, dir)
	if got := saidIn(t, f, log, "builder-2", "still yours"); got != chat {
		t.Fatalf("builder-2 held the chat, after a restart it is in %s", got)
	}
	if got := saidIn(t, f, log, "builder-1", "and yours"); got != "test-builder-1" {
		t.Fatalf("builder-1 is in %s", got)
	}

	// The copy that holds the chat stops.
	f.mu.Lock()
	m := f.copyNamed("builder-2")
	f.dropCopy(m)
	f.mu.Unlock()
	m.shutdown()
	if got := saidIn(t, f, log, "builder", "after it stopped"); got != chat {
		t.Fatalf("holder stopped: %s", got)
	}
	// A new copy under the stopped one's name goes on with that name's line.
	f.mu.Lock()
	f.addCopy(f.role("builder"))
	f.members = f.allCopies()
	f.mu.Unlock()
	if got := saidIn(t, f, log, "builder-2", "new copy"); got != "test-builder-2" {
		t.Fatalf("the new builder-2 is in %s", got)
	}
}

// Chats saved before copies had their own are where they were.
func TestChatsOfAnOldStateStay(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement:2")
	old := map[string]any{
		"members": map[string]any{
			"builder": map[string]any{"worker": "builder", "sessionId": "test-builder.3", "fresh": 3, "handover": "Where we were."},
		},
		"sessions": map[string]any{
			"test-builder-T-9": map[string]any{"id": "test-builder-T-9.2", "fresh": 2, "work": "tasks/T-9"},
		},
		"config": map[string]any{}, "counters": map[string]any{}, "queue": []string{}, "running": "", "spend": map[string]any{},
	}
	if err := store.WriteJSON(filepath.Join(dir, ".rig-roll", "state.json"), old); err != nil {
		t.Fatal(err)
	}
	log := pitest.Use(t)
	f := heldOpen(t, dir)
	f.mu.Lock()
	chat, task := *f.st.Sessions["test-builder"], *f.st.Sessions["test-builder-T-9"]
	f.mu.Unlock()
	if chat.ID != "test-builder.3" || chat.Fresh != 3 || chat.Handover != "Where we were." {
		t.Fatalf("the chat: %+v", chat)
	}
	if task.ID != "test-builder-T-9.2" || task.Fresh != 2 || task.Work != "tasks/T-9" {
		t.Fatalf("the task's session: %+v", task)
	}
	if got := saidIn(t, f, log, "builder-1", "are you there"); got != "test-builder.3" {
		t.Fatalf("builder-1 is in %s", got)
	}
	if got := saidIn(t, f, log, "builder", "and the member"); got != "test-builder.3" {
		t.Fatalf("the member's chat is %s", got)
	}
}
