package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

const nativeSignIn = "pi --agent-dir /home/u/.rig-roll/agent   (then type /login)"
const dockerSignIn = "docker compose exec -it rig-roll pi --agent-dir /data/agent   (then type /login)"

// The texts are Pi 1.11's own. "auth-guidance" is pi-coding-agent's
// dist/core/auth-guidance.js, "agent-session" its dist/core/agent-session.js,
// "resolve" pi-ai's dist/auth/resolve.js, "api" pi-ai's dist/api/*.js.
// "real" came out of Pi in RPC mode, run with a bogus sign-in on Dec 23.
func TestPisSignInFaultsInPlainWords(t *testing.T) {
	const help = "\n\nUse /login to log into a provider via OAuth or API key. See:\n  /usr/lib/pi/docs/providers.md\n  /usr/lib/pi/docs/models.md"
	missing := "Pi is not signed in. To sign in, run: CMD."
	forAnthropic := "Pi is not signed in to anthropic. To sign in, run: CMD."
	renew := "Pi could not renew the sign-in for anthropic: it may have expired, or the network is down. To sign in again, run: CMD."
	refused := "the sign-in has expired or was refused. To sign in again, run: CMD."
	for name, c := range map[string]struct{ said, want string }{
		"auth-guidance, no model (real)":  {"Pi refused prompt: No API key found for the selected model." + help, missing},
		"auth-guidance, a saved model":    {"Pi refused prompt: No API key found for anthropic." + help, forAnthropic},
		"auth-guidance, in a steer":       {"Pi refused steer: No API key found for anthropic." + help, forAnthropic},
		"api":                             {"No API key for provider: anthropic", forAnthropic},
		"auth-guidance, no model at all":  {"No model selected.\n\n" + help, missing},
		"auth-guidance, none to use":      {"No models available." + help, missing},
		"agent-session, OAuth":            {`Authentication failed for "anthropic". Credentials may have expired or network is unavailable. Run '/login anthropic' to re-authenticate.`, renew},
		"resolve, bad refresh (real)":     {`OAuth refresh failed for anthropic: Anthropic token refresh request failed. url=https://platform.claude.com/v1/oauth/token; details=Error: HTTP request failed. status=400; body={"error": "invalid_grant"}; stack=Error: at /usr/lib/pi/x.js`, renew},
		"Anthropic, bad key (real)":       {`401 {"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"},"request_id":"req_011CiJm1XpsYUvoNnwrjsGFA"}`, refused},
		"Anthropic, revoked token (real)": {`401 {"type":"error","error":{"type":"authentication_error","message":"OAuth access token is invalid."},"request_id":"req_011CiJm5EooEbSfwmsX8taHF"}`, refused},
		"OpenAI and OpenRouter (real)":    {`401: {"message":"Missing Authentication header","code":401}`, refused},
		"Google, bad key (real)":          {`{"error":{"message":"{\n  \"error\": {\n    \"code\": 400,\n    \"message\": \"API key not valid. Please pass a valid API key.\",\n    \"details\": [{\"reason\": \"API_KEY_INVALID\"}]}}"}}`, refused},
		// Every other fault keeps its words.
		"usage limit":     {`429 {"type":"error","error":{"type":"rate_limit_error","message":"limit"}}`, ""},
		"overloaded":      {`529 {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`, ""},
		"forbidden":       {`403 {"type":"error","error":{"type":"permission_error"}}`, ""},
		"busy":            {"Pi refused prompt: Agent is already processing.", ""},
		"a 4010 in words": {"4010 is not a status", ""},
		"said in passing": {"The build printed: No API key found for anthropic.", ""},
	} {
		if got := signInWhy(c.said, "CMD"); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// openSigned opens a factory whose Pi has no sign-in until the file that
// stands for it is written.
func openSigned(t *testing.T, command, model, match string) (*Factory, string) {
	t.Helper()
	dir := project(t, linear, "analyst:spec", "builder:implement")
	auth := filepath.Join(t.TempDir(), "auth.json")
	pitest.Use(t, pitest.Rule{SignIn: auth, Match: match})
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, SignIn: command, DefaultModel: model})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f, auth
}

func signIn(t *testing.T, auth string) {
	t.Helper()
	if err := os.WriteFile(auth, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func stopped(t *testing.T, f *Factory) *Item {
	t.Helper()
	f.Say("lead", "First", "")
	deadline := time.Now().Add(25 * time.Second)
	for item(t, f, "T-1").Lane != LaneStopped {
		if time.Now().After(deadline) {
			it := item(t, f, "T-1")
			t.Fatalf("T-1 did not stop: %s %q %v\n%s", it.State, it.Summary, errorsInFeed(f), stopWords(it))
		}
		time.Sleep(20 * time.Millisecond)
	}
	return item(t, f, "T-1")
}

// said is every word the task shows about why it stopped.
func stopWords(it *Item) string {
	s := it.Summary
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" {
			s += "\n" + b.Text
		}
	}
	return s
}

func errorsInFeed(f *Factory) (out []string) {
	for _, e := range f.Since(0) {
		if e.Kind == "error" {
			out = append(out, e.Text)
		}
	}
	return out
}

func TestNoSignInStopsTheFirstTurnAndContinueGoesOn(t *testing.T) {
	for name, c := range map[string]struct{ command, model, to string }{
		"native":        {nativeSignIn, "", ""},
		"Docker":        {dockerSignIn, "", ""},
		"a saved model": {nativeSignIn, "anthropic/claude-haiku-4-5", " to anthropic"},
	} {
		t.Run(name, func(t *testing.T) {
			f, auth := openSigned(t, c.command, c.model, "")
			it := stopped(t, f)
			words := "Lead cannot work: Pi is not signed in" + c.to + ". To sign in, run: " + c.command + "."
			got := stopWords(it)
			if it.Summary != "Stopped: "+words || !strings.Contains(got, "The run stopped: "+words+" Press Continue") {
				t.Fatalf("the task says:\n%s", got)
			}
			feed := errorsInFeed(f)
			if len(feed) != 1 || feed[0] != words {
				t.Fatalf("the chat's errors: %q", feed)
			}
			for _, s := range []string{got, strings.Join(feed, "\n")} {
				if strings.Contains(s, "providers.md") || strings.Contains(s, "models.md") {
					t.Fatalf("Pi's file paths are shown:\n%s", s)
				}
			}
			f.mu.Lock()
			ms := *f.st.Members["lead"]
			f.mu.Unlock()
			if c.model == "" && (ms.Model != nil || ms.Thinking != "") {
				t.Fatalf("saved without a sign-in: model %v, thinking %q", ms.Model, ms.Thinking)
			}
			signIn(t, auth)
			if err := f.Continue("T-1"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "T-1 to go on", func() bool { return item(t, f, "T-1").State == "done" })
		})
	}
}

func TestNoSignInStopsAStageWithoutAnotherTry(t *testing.T) {
	f, auth := openSigned(t, dockerSignIn, "", `Stage "build"`)
	it := stopped(t, f)
	words := "Builder cannot work: Pi is not signed in. To sign in, run: " + dockerSignIn + ". Then press Continue."
	if it.Summary != words || !strings.Contains(stopWords(it), words) {
		t.Fatalf("the task says:\n%s", stopWords(it))
	}
	if feed := errorsInFeed(f); len(feed) != 1 {
		t.Fatalf("the chat's errors, one refusal expected: %q", feed)
	}
	for _, e := range f.Since(0) {
		if strings.Contains(e.Text, "(try 2 of") {
			t.Fatal("the stage was tried again: " + e.Text)
		}
	}
	signIn(t, auth)
	if err := f.Continue("T-1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "T-1 to go on", func() bool { return item(t, f, "T-1").State == "done" })
}

func TestARefusedSignInStopsTheStageInPlainWords(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Fail: `401 {"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`})
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, SignIn: nativeSignIn})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	it := stopped(t, f)
	words := "Builder cannot work: the sign-in has expired or was refused. To sign in again, run: " + nativeSignIn + "."
	if it.Summary != words+" Then press Continue." {
		t.Fatalf("summary: %s", it.Summary)
	}
	if feed := errorsInFeed(f); len(feed) != 1 || feed[0] != words {
		t.Fatalf("the chat's errors: %q", feed)
	}
}

// A Pi that started with no sign-in and was asked nothing is started again,
// so its first prompt after the sign-in already works.
func TestAPiStartedWithNoSignInStartsAgain(t *testing.T) {
	f, auth := openSigned(t, nativeSignIn, "", "")
	m := f.Member("lead")
	if err := m.ensure(); err != nil {
		t.Fatal(err)
	}
	signIn(t, auth)
	if _, _, err := m.ask("hello"); err != nil {
		t.Fatal(err)
	}
}

// A model that was saved as Pi's "unknown" before this was told apart is
// dropped when the factory opens: Pi ends if it is asked to start on it.
func TestASavedUnknownModelIsForgotten(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := heldOpen(t, dir)
	f.mu.Lock()
	f.st.Members["lead"].Model, f.st.Members["lead"].Thinking = &ModelRef{"unknown", "unknown"}, "off"
	f.saveState()
	f.mu.Unlock()
	f.Close()
	f = heldOpen(t, dir)
	f.mu.Lock()
	defer f.mu.Unlock()
	if ms := f.st.Members["lead"]; ms.Model != nil || ms.Thinking != "" {
		t.Fatalf("kept: model %v, thinking %q", ms.Model, ms.Thinking)
	}
}

// The lane card holds the whole command too: the owner copies it from there.
func TestTheLaneKeepsTheWholeSignInCommand(t *testing.T) {
	const command = "docker compose exec -it rig-roll pi --agent-dir /home/rigroll/.rig-roll/pi-agent   (then type /login)"
	for name, rule := range map[string]pitest.Rule{
		"missing": {SignIn: filepath.Join(t.TempDir(), "auth.json")},
		"renew":   {Fail: "OAuth refresh failed for anthropic: Anthropic token refresh request failed."},
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, linear, "analyst:spec", "builder:implement")
			rule.Match = `Stage "build"`
			pitest.Use(t, rule)
			f, err := Open(Options{ID: "test", Name: "Test", Project: dir, SignIn: command})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(f.Close)
			it := stopped(t, f)
			if it.LaneWhy != it.Summary || !strings.Contains(it.LaneWhy, command) {
				t.Fatalf("the lane says:\n%s\nthe task:\n%s", it.LaneWhy, it.Summary)
			}
		})
	}
}

// A message that waited for a free copy and meets no sign-in is one error in
// the chat, not two.
func TestAWaitingMessageSaysTheSignInOnce(t *testing.T) {
	f, _ := openSigned(t, nativeSignIn, "", "")
	f.mu.Lock()
	f.box.Mail = []*mail{{ID: "W-1", To: "builder", Text: "hello", Mark: "m-00000001", State: mailWaiting}}
	f.countMail()
	f.mu.Unlock()
	f.mailStep()
	waitFor(t, "the message to be tried", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.box.Mail[0].free() && !f.box.Mail[0].notBefore.IsZero()
	})
	if feed := errorsInFeed(f); len(feed) != 1 {
		t.Fatalf("the chat's errors: %q", feed)
	}
}
