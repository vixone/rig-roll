package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func TestOnlyTheFactoryOnRigRollsCheckoutCanRebuild(t *testing.T) {
	turn := pitest.NewGate(t) // never opened: the Builder is at work all through
	log := pitest.Use(t, pitest.Rule{Match: "slow", Reply: "ok", Until: turn.File})
	self, other := defined(t, true), defined(t, true)
	h, err := New(Options{Home: t.TempDir(), SelfSource: self + string(filepath.Separator)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	for name, dir := range map[string]string{"Self": self, "Other": other} {
		if _, err := h.Create(CreateRequest{Name: name, Project: dir}); err != nil {
			t.Fatal(err)
		}
	}
	if !h.Factory("self").CanRebuild() || h.Factory("other").CanRebuild() {
		t.Fatal("CanRebuild is on the wrong factory")
	}

	// Busy is every factory's.
	if b := h.Busy(); len(b) != 0 {
		t.Fatalf("busy at start: %v", b)
	}
	h.Factory("other").SayWith("builder", "slow", "", nil, false)
	waitFor(t, "busy", func() bool {
		b := h.Busy()
		return len(b) == 1 && strings.HasPrefix(b[0], "Other: Builder is working")
	})

	// The note left before a restart is told once, to the Lead who asked.
	if err := h.SaveRebuildNote("self"); err != nil {
		t.Fatal(err)
	}
	h.AfterRestart("0123456789abcdef")
	if _, err := os.Stat(filepath.Join(h.Home(), "rebuild-note.json")); !os.IsNotExist(err) {
		t.Fatal("the note file is still there")
	}
	line := h.RebuildNote()
	if !strings.Contains(line, "rig-roll was rebuilt and restarted at ") || !strings.Contains(line, "now at 0123456") || !strings.Contains(line, "Lead of Self") {
		t.Fatalf("page line %q", line)
	}
	waitFor(t, "the Lead was told", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), "now at 0123456")
	})
	b, _ := os.ReadFile(log)
	if strings.Count(string(b), "now at 0123456") != 1 {
		t.Fatalf("told %d times", strings.Count(string(b), "now at 0123456"))
	}
	// A second start has nothing to tell.
	h.AfterRestart("0123456789abcdef")
	time.Sleep(300 * time.Millisecond)
	b, _ = os.ReadFile(log)
	if n := strings.Count(string(b), "now at 0123456"); n != 1 {
		t.Fatalf("told again: %d", n)
	}

	// A dropped note tells nothing.
	h.SaveRebuildNote("self")
	h.DropRebuildNote()
	if _, err := os.Stat(filepath.Join(h.Home(), "rebuild-note.json")); !os.IsNotExist(err) {
		t.Fatal("dropped note still there")
	}
}

func TestTheRestartSaysWhatItStops(t *testing.T) {
	for _, c := range []struct {
		members, checks int
		want            string
	}{
		{0, 0, "Stopping"},
		{1, 0, "Stopping 1 member"},
		{3, 0, "Stopping 3 members"},
		{0, 1, "Stopping 1 check"},
		{2, 1, "Stopping 2 members and 1 check"},
	} {
		if got := stopWords(c.members, c.checks); got != c.want {
			t.Errorf("stopWords(%d, %d) = %q, want %q", c.members, c.checks, got, c.want)
		}
	}
}
