package factory

import (
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// What the chat says when a copy's Pi ends by itself is what then happens (T-427).

const (
	endedAgain = "This member's Pi ended unexpectedly. The next message starts it again with the same session. "
	endedWrite = "This member's Pi ended unexpectedly. Write to builder: your message reaches a copy, this one or another. "
)

// endPi has the copy take a message, ends its Pi and gives the chat line.
func endPi(t *testing.T, f *Factory, dir, from, name string) string {
	t.Helper()
	words := "Warm up, " + name + "."
	if _, err := f.MessageMember(from, name, words, "", false); err != nil {
		t.Fatal(err)
	}
	m := f.Member(name)
	waitFor(t, name+" to answer", func() bool {
		return slices.ContainsFunc(userLines(dir), func(l string) bool { return strings.Contains(l, words) }) && !m.Busy()
	})
	m.running().Stop(10 * time.Second)
	said := ""
	waitFor(t, "the line about "+name, func() bool {
		for _, e := range f.Since(0) {
			if e.Kind == "error" && e.Copy == m.Copy {
				said = e.Text
			}
		}
		return said != ""
	})
	return said
}

func TestAnEndedCopyOfSeveralIsNotPromisedBack(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement:1:3", "reviewer:review")
	pitest.Use(t, pitest.Rule{Reply: "ok"})
	f := open(t, dir)
	f.mu.Lock()
	f.scaleQuiet = true
	f.addCopy(f.role("builder")) // the extra one: above the lowest, no work waiting
	f.members = f.allCopies()
	f.mu.Unlock()

	said := endPi(t, f, dir, "lead", "builder-2")
	if !strings.HasPrefix(said, endedWrite) || !strings.Contains(said, "stderr") {
		t.Errorf("the line for an extra copy: %q", said)
	}
	f.mu.Lock()
	f.scaleQuiet = false
	f.mu.Unlock()
	f.scaleOnce()
	if f.Member("builder-2") != nil {
		t.Fatal("the extra copy was not dropped")
	}
	if _, err := f.MessageMember("lead", "builder", "Still there?", "", false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the message to the role to arrive", func() bool {
		return slices.ContainsFunc(userLines(dir), func(l string) bool { return strings.Contains(l, "Still there?") })
	})
}

func TestAnEndedOnlyCopyIsPromisedBack(t *testing.T) {
	dir := project(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	pitest.Use(t, pitest.Rule{Reply: "ok"})
	f := open(t, dir)
	for name, from := range map[string]string{"analyst": "lead", "lead": "analyst"} {
		if said := endPi(t, f, dir, from, name); !strings.HasPrefix(said, endedAgain) {
			t.Errorf("the line for %s: %q", name, said)
		}
	}
}
