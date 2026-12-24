package usage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ask is an assistant's line: what was sent and what came back.
func ask(id, at string, context int, content string) string {
	return `{"type":"message","id":"` + id + `","timestamp":"` + at + `","message":{"role":"assistant","content":[` + content + `],"usage":{"input":10,"output":5,"cacheRead":` + itoa(context-10) + `,"cacheWrite":0,"cost":{"total":0.5}}}}` + "\n"
}

func itoa(n int) string {
	b := []byte{}
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

const (
	open1  = `{"type":"session","id":"team-lead","timestamp":"2026-12-22T10:00:00Z"}` + "\n" + `{"type":"model_change","id":"m","timestamp":"2026-12-22T10:00:00Z","modelId":"opus"}` + "\n" + `{"type":"thinking_level_change","id":"l","timestamp":"2026-12-22T10:00:00Z","thinkingLevel":"high"}` + "\n"
	system = `{"type":"message","id":"s1","timestamp":"2026-12-22T10:00:00Z","message":{"role":"system","content":"","sections":{"preamble":"You are Pi.","addendum":"<addendum>\n## Role\n\nYou lead.\n\n## Your notes\n\n- one\n</addendum>"},"toolsAdded":[{"name":"bash","description":"Run"},{"name":"browser","description":"Look"}]}}` + "\n"
	owner  = `{"type":"message","id":"u1","timestamp":"2026-12-22T10:00:01Z","message":{"role":"user","content":[{"type":"text","text":"[T-7 · L-1 · size]\n\nTeam: one\n\n# T-7: Make it blue\n\nPlease."}]}}` + "\n"
	result = `{"type":"message","id":"r1","timestamp":"2026-12-22T10:00:03Z","message":{"role":"toolResult","toolCallId":"c1","toolName":"bash","isError":true,"content":[{"type":"text","text":"no such file, <b>needle</b>"}]}}` + "\n"
	resend = `{"type":"message","id":"s2","timestamp":"2026-12-22T10:05:00Z","message":{"role":"system","sections":{"addendum":"<addendum>\n## Role\n\nYou lead.\n\n## Your notes\n\n- one\n- two\n</addendum>"}}}` + "\n"
	call   = `{"type":"toolCall","id":"c1","name":"bash","arguments":{"command":"cat x\nrm y"}}`
)

func TestTheIndexSumsEachSession(t *testing.T) {
	dir := t.TempDir()
	warm := `{"type":"usage","id":"w","timestamp":"2026-12-22T11:30:00Z","kind":"cache_warm","usage":{"input":0,"cacheRead":2000,"cost":{"total":0.25}}}` + "\n"
	write(t, dir, "2026-12-22T10-00-00-000Z_team-lead.jsonl", open1+system+owner+ask("a1", "2026-12-22T10:00:02Z", 1000, call)+result+"not json\n"+ask("a2", "2026-12-22T10:00:04Z", 2000, `{"type":"text","text":"Done"}`)+warm+`{"type":"message","id":"cut`)
	write(t, dir, "notes.txt", "x")
	x := &Index{Dir: dir}
	all, read, total := x.Sessions(time.Minute)
	if len(all) != 1 || read != 1 || total != 1 {
		t.Fatalf("%d sessions, read %d of %d", len(all), read, total)
	}
	s := all[0]
	if s.ID != "team-lead" || s.Requests != 2 || s.Cost != 1.25 || s.Context != 2000 || len(s.Spends) != 3 {
		t.Fatalf("%+v", s)
	}
	if p := s.Spends[0]; !p.Request || p.Context != 1000 || p.CacheRead != 990 || s.Spends[2].Request || s.Spends[2].Cost != .25 {
		t.Fatalf("spends: %+v", s.Spends)
	}
	if len(s.Results) != 1 || s.Results[0].Tool != "bash" || !s.Results[0].Failed {
		t.Fatalf("tool results: %+v", s.Results)
	}

	// Only a changed file is read again; one that is gone is forgotten.
	f, _ := os.OpenFile(filepath.Join(dir, "2026-12-22T10-00-00-000Z_team-lead.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("\n" + ask("a3", "2026-12-22T12:00:00Z", 3000, ""))
	f.Close()
	if again, _, _ := x.Sessions(time.Minute); again[0].Requests != 3 || again[0].Context != 3000 {
		t.Fatalf("after a new request: %+v", again[0])
	}
	os.Remove(filepath.Join(dir, "2026-12-22T10-00-00-000Z_team-lead.jsonl"))
	if gone, _, total := x.Sessions(time.Minute); len(gone) != 0 || total != 0 {
		t.Fatalf("still there: %v", gone)
	}
	if none, _, _ := (&Index{Dir: filepath.Join(dir, "none")}).Sessions(time.Minute); len(none) != 0 {
		t.Fatal("sessions without a folder")
	}
}

func TestAConversationSaysWhatEachRequestHeld(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "2026-12-22T10-00-00-000Z_team-lead.jsonl", open1+system+owner+ask("a1", "2026-12-22T10:00:02Z", 1000, call)+result+ask("a2", "2026-12-22T10:00:04Z", 2000, `{"type":"text","text":"Done"}`)+resend+ask("a3", "2026-12-22T10:05:02Z", 3000, `{"type":"thinking","thinking":""}`))
	x := &Index{Dir: dir}
	c, err := x.Conversation("team-lead")
	if err != nil || c.Model != "opus" || c.Thinking != "high" || len(c.Requests) != 3 {
		t.Fatalf("%v %+v", err, c)
	}
	for i, q := range c.Requests {
		sum := 0
		for _, n := range q.By {
			sum += n
		}
		if d := sum - q.Context; d < -cats || d > cats {
			t.Errorf("request %d: the parts are %d, Pi said %d", i, sum, q.Context)
		}
	}
	if c.Requests[0].By[CatRes] != 0 || c.Requests[1].By[CatRes] == 0 || c.Requests[0].By[CatTools] == 0 {
		t.Errorf("a result is held from the request after it: %+v", c.Requests)
	}
	var got []string
	for _, it := range c.Items {
		s := []string{itoa(it.Cat + 1), it.Label, itoa(it.From + 1)}
		if it.Copy > 1 {
			s = append(s, map[bool]string{true: "changed", false: "same"}[it.Changed])
		}
		got = append(got, strings.Join(s, "|"))
	}
	want := "1|Opening words|1 3|Role|1 3|Your notes|1 2|bash|1 2|browser|1 4|T-7: Make it blue|1 5|bash cat x|2 6|bash cat x|2 5|Done|3 3|Role|3|same 3|Your notes|3|changed 5|Thinking, not shown by the model|4"
	if strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
	if m := c.Marks; len(m) != 2 || m[0].Task != "T-7" || m[0].Why != "size" || m[1].Kind != "resend" || m[1].Request != 2 {
		t.Errorf("marks %+v", m)
	}
	if text, ok := c.Text(7); !ok || !strings.Contains(text, "<b>needle</b>") {
		t.Errorf("the result's text: %q", text)
	}
	if _, ok := c.Text(99); ok {
		t.Error("a text for no item")
	}
	if ids := c.Find("NEEDLE"); len(ids) != 1 || ids[0] != 7 {
		t.Errorf("found %v", ids)
	}
}

func TestACompactionEmptiesTheContext(t *testing.T) {
	dir := t.TempDir()
	compact := `{"type":"compaction","id":"k","timestamp":"2026-12-22T10:06:00Z","summary":"We made it blue.","firstKeptEntryId":"a2","usage":{"input":1,"cost":{"total":0.1}},"systemMessage":{"role":"system","sections":{"preamble":"You are Pi."}}}` + "\n"
	edit := `{"type":"context_edit","id":"e","timestamp":"2026-12-22T10:06:30Z","targetId":"a2","replacement":null}` + "\n"
	write(t, dir, "2026-12-22T10-00-00-000Z_team-lead.jsonl", open1+system+owner+ask("a1", "2026-12-22T10:00:02Z", 1000, call)+result+ask("a2", "2026-12-22T10:00:04Z", 2000, `{"type":"text","text":"Done"}`)+compact+ask("a3", "2026-12-22T10:06:10Z", 500, "")+edit+ask("a4", "2026-12-22T10:07:00Z", 400, ""))
	c, err := (&Index{Dir: dir}).Conversation("team-lead")
	if err != nil {
		t.Fatal(err)
	}
	held := func(i int) string {
		var s []string
		for _, it := range c.Items {
			if it.From <= i && (it.Until < 0 || it.Until > i) {
				s = append(s, it.Label)
			}
		}
		return strings.Join(s, ", ")
	}
	if got := held(2); got != "Done, Opening words, Summary of what was compacted" {
		t.Errorf("after the compaction: %s", got)
	}
	if got := held(3); got != "Opening words, Summary of what was compacted" {
		t.Errorf("after the edit: %s", got)
	}
}

// A tool that is taken away, or defined again, keeps its first definition in
// the context: Pi only adds to a conversation.
func TestAToolTakenAwayStaysInTheContext(t *testing.T) {
	dir := t.TempDir()
	change := `{"type":"message","id":"s2","timestamp":"2026-12-22T10:05:00Z","message":{"role":"system","toolsAdded":[{"name":"bash","description":"Run it"}],"toolsRemoved":[{"name":"browser"},{"name":"never"}]}}` + "\n"
	write(t, dir, "2026-12-22T10-00-00-000Z_team-lead.jsonl", open1+system+owner+ask("a1", "2026-12-22T10:00:02Z", 1000, "")+change+ask("a2", "2026-12-22T10:05:02Z", 2000, ""))
	c, err := (&Index{Dir: dir}).Conversation("team-lead")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range c.Items {
		if it.Cat == CatTools {
			got = append(got, it.Label+"|"+itoa(it.From+1)+"|"+itoa(it.Until+2)+"|"+itoa(it.Removed+1))
		}
	}
	if want := "bash|1|1|1 browser|1|1|3 bash|2|1|1"; strings.Join(got, " ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestAConversationIsFoundByNameOnly(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "sessions"), 0o755)
	write(t, dir, "x_secret.jsonl", open1)
	x := &Index{Dir: filepath.Join(dir, "sessions")}
	for _, id := range []string{"", "secret", "../x_secret", "..", "/etc/passwd"} {
		if _, err := x.Conversation(id); err != ErrNoConversation {
			t.Errorf("%q: %v", id, err)
		}
	}
}

// What the owner's team really wrote is read with RIGROLL_SESSIONS=<folder>.
func TestRealSessions(t *testing.T) {
	dir := os.Getenv("RIGROLL_SESSIONS")
	if dir == "" {
		t.Skip("no folder given")
	}
	x := &Index{Dir: dir}
	at := time.Now()
	all, read, total := x.Sessions(time.Minute)
	sum := 0.0
	for _, s := range all {
		sum += s.Cost
	}
	t.Logf("%d of %d in %v, %.2f USD", read, total, time.Since(at), sum)
	at = time.Now()
	x.Sessions(time.Minute)
	t.Logf("again in %v", time.Since(at))
	for _, s := range all {
		c, err := x.Conversation(s.ID)
		if err != nil {
			t.Fatal(err)
		}
		if d := c.Cost - s.Cost; d > .0001 || d < -.0001 || len(c.Requests) != s.Requests {
			t.Errorf("%s: %.4f and %.4f USD, %d and %d requests", s.ID, c.Cost, s.Cost, len(c.Requests), s.Requests)
		}
	}
}
