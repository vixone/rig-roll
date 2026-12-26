package factory

import (
	"sync"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// holdStatsRead keeps the first idle reading of role's context size after a
// turn open until release is called.
func holdStatsRead(t *testing.T, role string) (reading <-chan struct{}, release func()) {
	t.Helper()
	in, out := make(chan struct{}), make(chan struct{})
	var first sync.Once
	release = sync.OnceFunc(func() { close(out) })
	old := afterIdleStats
	afterIdleStats = func(m *Member) {
		if m.Name != role {
			return
		}
		held := false
		first.Do(func() { held = true })
		if held {
			close(in)
			<-out
		}
	}
	t.Cleanup(func() { release(); afterIdleStats = old })
	return in, release
}

// answered waits for a Fresh start's answer.
func freshStartAnswer(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("Fresh start never answered")
		return nil
	}
}

func freshStart(f *Factory, role string) <-chan error {
	ch := make(chan error, 1)
	go func() { ch <- f.FreshStart(role) }()
	return ch
}

// Reading the context size after a turn is no work: a Fresh start asked for
// meanwhile happens, once, under the limit and past it.
func TestFreshStartWhileTheContextSizeIsRead(t *testing.T) {
	for name, limit := range map[string]int{"under the limit": 100000, "past the limit": 1500} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, linear, "analyst:spec", "builder:implement")
			log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply})
			f := open(t, dir)
			setHandover(t, f, limit)
			reading, release := holdStatsRead(t, "builder")
			saidIn(t, f, log, "builder", "hello")
			<-reading
			asked := freshStart(f, "builder")
			time.Sleep(200 * time.Millisecond)
			release()
			if err := freshStartAnswer(t, asked); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the fresh session", func() bool { return sessionOf(f, "builder") == "test-builder.1" })
			quiet(t, log, "test-builder", 1)
		})
	}
}

// No note is written while the size is read, so the chat does not say one is.
func TestAMessageWhileTheContextSizeIsReadNamesNoNote(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t)
	f := open(t, dir)
	setHandover(t, f, 100000)
	reading, release := holdStatsRead(t, "builder")
	saidIn(t, f, log, "builder", "hello")
	<-reading
	saidIn(t, f, log, "builder", "again")
	release()
	if hasNote(f, "builder", "Writing its handover note first") {
		t.Fatal("the chat names a handover note that nobody writes")
	}
}

// A member in a stage or in a turn takes the press at once, not when its
// work ends, and keeps it for after the step under way (asked.go).
func TestFreshStartOfAMemberAtWorkIsAskedFor(t *testing.T) {
	for name, start := range map[string]func(f *Factory){
		"a stage": func(f *Factory) { go f.Member("builder").ask("slow words") },
		"a turn":  func(f *Factory) { f.Say("builder", "slow words", "") },
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, linear, "analyst:spec", "builder:implement")
			turn := pitest.NewGate(t)
			log := pitest.Use(t, pitest.Rule{Match: "slow words", Until: turn.File})
			f := open(t, dir)
			start(f)
			waitFor(t, "the prompt", func() bool { return len(sentTo(t, log, "slow words")) == 1 })
			if err := freshStartAnswer(t, freshStart(f, "builder")); err != nil {
				t.Fatalf("Fresh start answered %v", err)
			}
			if !f.Member("builder").Busy() || f.Asked("builder") != "fresh" {
				t.Fatalf("busy %v, asked %q", f.Member("builder").Busy(), f.Asked("builder"))
			}
		})
	}
}

// Fresh start during an idle handover note starts no second one, and does
// not say the member is busy with a stage: the fresh start is on its way.
func TestFreshStartDuringAnIdleNoteStartsNoSecond(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	log := pitest.Use(t, pitest.Rule{Match: "fresh session", Reply: noteReply})
	f := open(t, dir)
	setHandover(t, f, 1500)
	writing, goOn := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(goOn) })
	hookIdleNote(t, func(m *Member) {
		close(writing)
		<-goOn
	})
	t.Cleanup(release)
	saidIn(t, f, log, "builder", "hello")
	<-writing
	setHandover(t, f, 0) // the fresh session stays under no limit
	if err := freshStartAnswer(t, freshStart(f, "builder")); err != nil {
		t.Fatalf("Fresh start: %v", err)
	}
	release()
	waitFor(t, "the fresh session", func() bool { return sessionOf(f, "builder") == "test-builder.1" })
	quiet(t, log, "test-builder", 1)
}
