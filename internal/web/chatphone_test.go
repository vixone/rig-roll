package web

import (
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram"
	"rigroll/internal/chat/telegram/standin"
	"rigroll/internal/pirun/pitest"
)

const secretToken = "987654321:AAsecretsecretsecretsecretsecret"

type phoneEnv struct {
	*env
	tg     *standin.Server
	answer strings.Builder // every answer the page's API gave
	mu     sync.Mutex
	logs   []string
}

// withPhone is a server with a phone bridge on a stand-in for Telegram.
func withPhone(t *testing.T, opts ...func(*chat.Options)) *phoneEnv {
	return connectPhone(start(t), opts...)
}

// connectPhone wires a phone bridge on a stand-in for Telegram to on.
func connectPhone(on *env, opts ...func(*chat.Options)) *phoneEnv {
	t := on.t
	e := &phoneEnv{env: on, tg: standin.New()}
	ts := httptest.NewServer(e.tg)
	t.Cleanup(ts.Close)
	o := chat.Options{Home: e.hub.Home(), Teams: e.hub, Service: telegram.New(ts.URL), Retry: 5 * time.Millisecond,
		Log: func(s string) { e.mu.Lock(); defer e.mu.Unlock(); e.logs = append(e.logs, s) }}
	for _, opt := range opts {
		opt(&o)
	}
	b, err := chat.New(o)
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Chat = b
	b.Start()
	t.Cleanup(b.Close) // before the hub closes
	return e
}

func (e *phoneEnv) api(method, path string, body any) (int, chat.Status, string) {
	e.t.Helper()
	resp, b := e.do(method, path, e.origin(), body, nil)
	e.answer.Write(b)
	var out struct {
		chat.Status
		Error string
	}
	json.Unmarshal(b, &out)
	return resp.StatusCode, out.Status, out.Error
}

// pair pairs the stand-in phone and returns once the bot has answered it.
func (e *phoneEnv) pair() {
	e.t.Helper()
	if code, _, msg := e.api("PUT", "/api/chat/token", map[string]string{"token": secretToken}); code != 200 {
		e.t.Fatalf("token: %d %q", code, msg)
	}
	_, st, _ := e.api("POST", "/api/chat/code", nil)
	n := len(e.tg.Sent())
	e.tg.Say(standin.From{Text: "/start " + st.Code})
	e.until("the pairing", func() bool { return len(e.tg.Sent()) > n })
}

func (e *phoneEnv) until(what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out waiting for %s: %+v", what, e.tg.Sent())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAPhoneTalksToTheChosenTeamsLead(t *testing.T) {
	e := withPhone(t)
	long := strings.TrimSpace(strings.Repeat("The parser reads every file now.\n", 300))
	promptLog := pitest.Use(t, pitest.Rule{Match: "how is the parser", Reply: long})
	alpha, beta := e.create("Alpha"), e.create("Beta")

	// A token Telegram refuses, then the owner's, then the code.
	if code, _, msg := e.api("PUT", "/api/chat/token", map[string]string{"token": "401000:AAsecretsecretsecretsecretsecret"}); code != 409 || !strings.Contains(msg, "refuses this token") {
		t.Fatalf("a refused token: %d %q", code, msg)
	}
	if code, st, msg := e.api("PUT", "/api/chat/token", map[string]string{"token": secretToken}); code != 200 || !st.Set || st.Bot != "standin_bot" {
		t.Fatalf("token: %d %+v %q", code, st, msg)
	}
	_, st, _ := e.api("POST", "/api/chat/code", nil)
	e.tg.Say(standin.From{Text: "/start " + st.Code})
	e.until("the pairing", func() bool { return len(e.tg.Sent()) == 1 })
	e.tg.Say(standin.From{Text: "/team 2"})
	e.until("the switch", func() bool { return len(e.tg.Sent()) == 2 })
	if _, st, _ = e.api("GET", "/api/chat", nil); !st.Paired || st.Team != "Beta" {
		t.Fatalf("status: %+v", st)
	}

	e.tg.Say(standin.From{Text: "how is the parser?"})
	e.until("the confirmation", func() bool { return len(e.tg.Sent()) >= 3 })
	if got := e.tg.Sent()[2].Text; got != "Sent to Beta." {
		t.Fatalf("confirmation: %q", got)
	}
	var got string
	e.until("the whole answer", func() bool {
		got = ""
		for _, s := range e.tg.Sent()[3:] {
			got += s.Text
		}
		return len(got) > len(long)
	})
	// Only the final reply, after the team's name, whole and in order.
	if got != "Beta:\n"+long {
		t.Fatalf("the phone got %d bytes, want the reply of %d: %.80q", len(got), len(long), got)
	}
	if n := len(e.tg.Sent()); n < 6 {
		t.Fatalf("an answer of %d characters went in %d messages", len(long), n-3)
	}

	marked := func(id string) (n int) {
		for _, ev := range e.hub.Factory(id).Since(0) {
			if ev.Kind == "you" && ev.Via == "phone" && ev.Text == "how is the parser?" {
				n++
			}
		}
		return n
	}
	if marked(beta) != 1 || marked(alpha) != 0 {
		t.Fatalf("on the page: alpha %d, beta %d", marked(alpha), marked(beta))
	}

	// The problems the page shows.
	e.tg.Fail("getUpdates", 409)
	e.tg.Say(standin.From{Text: "/help"})
	e.until("the other reader", func() bool {
		_, st, _ = e.api("GET", "/api/chat", nil)
		return strings.Contains(st.Problem, "second rig-roll")
	})

	out := filepath.Join(t.TempDir(), "exported")
	if code, _, msg := e.api("POST", "/api/f/"+beta+"/export", map[string]string{"dir": out}); code != 200 {
		t.Fatalf("export: %d %s", code, msg)
	}

	// The token is in chat.json and nowhere else.
	secret := strings.Split(secretToken, ":")[1]
	e.mu.Lock()
	said := strings.Join(e.logs, "\n")
	e.mu.Unlock()
	prompts, _ := os.ReadFile(promptLog)
	if !strings.Contains(string(prompts), "how is the parser?") {
		t.Fatal("the prompts were not logged")
	}
	places := map[string]string{"the logs": said, "the page's answers": e.answer.String(), "the prompts": string(prompts)}
	roots := []string{e.hub.Home(), out}
	for _, en := range e.hub.Entries() {
		roots = append(roots, en.Project)
	}
	file := filepath.Join(e.hub.Home(), "chat.json")
	for _, root := range roots {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() && p != file {
				b, _ := os.ReadFile(p)
				places[p] = string(b)
			}
			return nil
		})
	}
	for where, text := range places {
		if strings.Contains(text, secret) {
			t.Errorf("the token is in %s", where)
		}
	}
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("chat.json: %v", err)
	}
}

// The teams' code knows no Telegram: only the adapter and the programs that
// put it together import it.
func TestTheTeamsKnowNoTelegram(t *testing.T) {
	for _, dir := range []string{"../factory", "../hub", "../chat", "."} {
		files, _ := filepath.Glob(dir + "/*.go")
		for _, f := range files {
			b, _ := os.ReadFile(f)
			if !strings.HasSuffix(f, "_test.go") && strings.Contains(string(b), `"rigroll/internal/chat/telegram`) {
				t.Errorf("%s imports the Telegram adapter", f)
			}
		}
	}
}
