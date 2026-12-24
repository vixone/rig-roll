package factory

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A mock nobody uses stops by itself, the site and impeccable's helper:
// soon after an option is picked, later when none is.
//
// Over the guard's 3 s line: it waits out real unused times, about ten
// seconds of them. A use that must come before the mock's time is up has a
// second to spare.
func TestTheMockStopsByItselfWhenUnused(t *testing.T) {
	oldIdle, oldPicked := mockIdle, mockPickedIdle
	// Registered first, so it runs after the team has closed.
	t.Cleanup(func() { mockIdle, mockPickedIdle = oldIdle, oldPicked })
	skill := fakeImpeccable(t)
	// A live-poll that waits while the mocks folder has a file "slow".
	slow := strings.Replace(fakeLauncher, "live-poll) echo", "live-poll) while [ -f slow ]; do sleep 0.1; done; echo", 1)
	os.WriteFile(filepath.Join(skill, "scripts", "impeccable"), []byte(slow), 0o755)
	dir := designTeam(t)
	pitest.Use(t)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	mocks := filepath.Join(dir, ".rig-roll", "mocks")

	times := func(unused, picked time.Duration) {
		f.design.mu.Lock()
		mockIdle, mockPickedIdle = unused, picked
		f.design.mu.Unlock()
	}
	design := func(action string, args ...string) {
		t.Helper()
		if _, err := f.Design("lead", action, "", "", args); err != nil {
			t.Fatal(err)
		}
	}
	// runs looks without using the mock.
	runs := func() bool {
		f.design.mu.Lock()
		defer f.design.mu.Unlock()
		return f.design.site != nil
	}
	stops := func(what string) {
		t.Helper()
		waitFor(t, "the mock stopped "+what, func() bool { return !runs() })
	}
	stays := func(what string, d time.Duration) {
		t.Helper()
		time.Sleep(d)
		if !runs() {
			t.Fatal("the mock stopped " + what)
		}
	}
	at := func() (string, string) {
		f.design.mu.Lock()
		defer f.design.mu.Unlock()
		return f.design.url, f.design.token
	}
	say := func(body, token string) int {
		t.Helper()
		site, good := at()
		return mockPost(t, site, "/__rigroll/say", "POST", "", site, good+token, "application/json", body)
	}
	pick, comment := `{"page":"index.html","pick":"C"}`, `{"page":"index.html","text":"hi"}`
	load := func() string {
		t.Helper()
		site, _ := at()
		res, err := http.Get(site + "/index.html")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}

	if _, err := f.Design("lead", "write", "index.html", `<html><body><p data-pick="C">c</p></body></html>`, nil); err != nil {
		t.Fatal(err)
	}
	times(500*time.Millisecond, time.Hour)
	design("start")
	pid := helperPID(t, mocks)
	stops("with nothing picked")
	waitGone(t, pid)

	times(time.Hour, 300*time.Millisecond)
	design("start") // the same page again
	for _, want := range []string{"You picked ", "You can close this tab.", "This mock has closed. Write to the Lead in the chat, or ask for the page again."} {
		if page := load(); !strings.Contains(page, want) {
			t.Fatalf("the bar lacks %q:\n%s", want, page)
		}
	}
	// A refused pick is no pick, and a comment is none either.
	if c := say(pick, "x"); c != 403 {
		t.Fatalf("a wrong token: %d", c)
	}
	if c := say(comment, ""); c != 200 {
		t.Fatalf("the comment: %d", c)
	}
	stays("after a refused pick and a comment", 600*time.Millisecond)
	pid = helperPID(t, mocks)
	if c := say(pick, ""); c != 200 {
		t.Fatalf("the pick: %d", c)
	}
	stops("after a pick on the bar")
	waitGone(t, pid)

	design("start")
	design("run", "live-poll") // the fake answers: accept
	stops("after a pick in impeccable's controls")

	// start and open go back to the long time.
	times(time.Hour, 500*time.Millisecond)
	for _, again := range []string{"open", "start"} {
		design("start")
		if c := say(pick, ""); c != 200 {
			t.Fatalf("the pick: %d", c)
		}
		design(again)
		stays("after "+again, time.Second)
		design("stop")
	}

	// A page load, or something sent, starts the time again: each kind of
	// use keeps the mock for longer than its time, with a second to spare
	// between two uses.
	times(1200*time.Millisecond, 1200*time.Millisecond)
	design("open")
	for i := 0; i < 7; i++ {
		stays("although a page was loaded", 200*time.Millisecond)
		load()
	}
	for i := 0; i < 7; i++ {
		stays("although the owner sent something", 200*time.Millisecond)
		if c := say(pick, ""); c != 200 {
			t.Fatalf("a pick again: %d", c)
		}
	}
	stops("once left alone")

	// A live-poll still waiting is use.
	os.WriteFile(filepath.Join(mocks, "slow"), nil, 0o644)
	times(time.Second, time.Second)
	design("open")
	done := make(chan error, 1)
	go func() {
		_, err := f.Design("lead", "run", "", "", []string{"live-poll"})
		done <- err
	}()
	stays("while live-poll waited", 1300*time.Millisecond)
	os.Remove(filepath.Join(mocks, "slow"))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !runs() {
		t.Fatal("the mock stopped as live-poll ended")
	}
	stops("after live-poll ended")
}
