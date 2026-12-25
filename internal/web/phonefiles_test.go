package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/chat/telegram/standin"
)

// send_file of a Lead reaches the paired phone as a file; another member's
// does not.
func TestTheLeadsFileReachesThePhone(t *testing.T) {
	e := withPhone(t)
	alpha := e.create("Alpha")
	path := filepath.Join(e.hub.Entries()[0].Project, "design.md")
	if err := os.WriteFile(path, []byte("# Swarm"), 0o644); err != nil {
		t.Fatal(err)
	}
	send := func(member, want string) {
		t.Helper()
		code, got := e.tool(alpha, member, "send_file", map[string]string{"path": path, "caption": "The swarm design", "about": "T-1"})
		if code != 200 || !strings.Contains(got, want) {
			t.Fatalf("send_file by %s: %d %q", member, code, got)
		}
	}
	if code, got := e.tool(alpha, "lead", "task_create", map[string]string{"text": "Design the swarm.", "lane": "backlog"}); code != 200 {
		t.Fatalf("task_create: %d %s", code, got)
	}
	send("lead", "none is paired")

	e.api("PUT", "/api/chat/token", map[string]string{"token": secretToken})
	_, st, _ := e.api("POST", "/api/chat/code", nil)
	e.tg.Say(standin.From{Text: "/start " + st.Code})
	e.until("the pairing", func() bool { return len(e.tg.Sent()) == 1 })
	send("builder-1", "only the Lead's files do")
	send("lead", "also being sent to the owner's phone")
	e.until("the file", func() bool { return len(e.tg.Sent()) == 2 })
	got := e.tg.Sent()[1]
	if got.Method != "sendDocument" || got.File != "design.md" || string(got.Data) != "# Swarm" || got.Text != "Alpha:\nThe swarm design" {
		t.Fatalf("on the phone: %+v", got)
	}
	f := e.hub.Factory(alpha)
	wait(t, "the file to be forgotten", func() bool { return len(f.PhoneFiles()) == 0 })
	it, _ := f.Item("T-1")
	n := 0
	for _, b := range it.Blocks {
		n += len(b.Files)
	}
	if n != 3 {
		t.Fatalf("T-1 shows %d files", n)
	}
}
