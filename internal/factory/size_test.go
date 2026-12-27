package factory

import (
	"errors"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// pinOf is the fixed number of a role in the Scaling list, nil for none.
func pinOf(f *Factory, role string) *Pin {
	for _, r := range f.Scale().Roles {
		if r.Name == role {
			return r.Pin
		}
	}
	return nil
}

// SetSize saves the whole scale control at once: the range and the
// choice. A refusal changes nothing; only what changed is logged.
func TestSetSizeSavesTheRangeAndTheChoiceTogether(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:2", "reviewer:review")
	pitest.Use(t)
	f := open(t, dir)
	bounds := func() (int, int) {
		for _, r := range f.Scale().Roles {
			if r.Name == "builder" {
				return r.Lowest, r.Highest
			}
		}
		return -1, -1
	}
	pin := func() *Pin { return pinOf(f, "builder") }
	// The owner's lines only: "Started Builder-2: ..." and "Stopped ..." come
	// from the scale pass, in its own time, and may land between two looks.
	lines := func() int {
		n := 0
		for _, e := range f.Scale().Entries {
			if !strings.HasPrefix(e.Text, "Started ") && !strings.HasPrefix(e.Text, "Stopped ") {
				n++
			}
		}
		return n
	}

	// The range and a fixed number in one call.
	out, err := f.SetSize("builder", 1, 3, new(2), false)
	if err != nil {
		t.Fatal(err)
	}
	if lo, hi := bounds(); lo != 1 || hi != 3 || pin() == nil || pin().N != 2 || pin().By != "owner" {
		t.Fatalf("bounds %d..%d pin %+v", lo, hi, pin())
	}
	if !strings.Contains(out, "Builder runs between 1 and 3 copies.") || !strings.Contains(out, "Builder is fixed at 2") {
		t.Fatalf("result %q", out)
	}
	if !hasLine(f, "Builder's lowest is now 1 and its highest 3, by you.") || !hasLine(f, "Fixed Builder at 2, by you.") {
		t.Fatalf("%v", sizeLog(f))
	}

	// Nothing changed: no new line.
	n := lines()
	if out, err := f.SetSize("builder", 1, 3, new(2), false); err != nil || out != "Nothing changed." || lines() != n {
		t.Fatalf("%q %v, %d lines (was %d)", out, err, lines(), n)
	}

	// Past the new highest asks first, and changes nothing until asked.
	_, err = f.SetSize("builder", 1, 2, new(3), false)
	var past *PastHighest
	if !errors.As(err, &past) || past.Ask != "Builder's highest is 2. Fix it at 3 anyway?" {
		t.Fatalf("got %v", err)
	}
	if lo, hi := bounds(); lo != 1 || hi != 3 || pin().N != 2 || lines() != n {
		t.Fatalf("half applied: %d..%d pin %+v", lo, hi, pin())
	}
	// Over the cap, and a bad range: refused, nothing changed.
	for _, c := range []struct {
		lo, hi int
		n      *int
		want   string
	}{
		{1, 3, new(6), "The team cap is 6 copies, the Lead included, so Builder cannot be fixed at 6. Raise the team cap in Settings, Members, under Scaling first."},
		{3, 2, nil, "Builder: highest must be at least lowest."},
		{-1, 2, nil, "Builder: lowest must be 0 or more."},
		{0, 0, nil, "Builder: highest must be at least 1."},
		{1, 3, new(-1), "A fixed number is 0 or more."},
	} {
		if _, err := f.SetSize("builder", c.lo, c.hi, c.n, true); err == nil || err.Error() != c.want {
			t.Fatalf("%+v: got %v", c, err)
		}
		if lo, hi := bounds(); lo != 1 || hi != 3 || pin().N != 2 || lines() != n {
			t.Fatalf("%+v half applied: %d..%d pin %+v", c, lo, hi, pin())
		}
	}
	if _, err := f.SetSize("lead", 1, 2, nil, false); err == nil || !strings.Contains(err.Error(), "always runs as exactly one") {
		t.Fatalf("lead: %v", err)
	}

	// Anyway: past the highest is taken.
	if _, err := f.SetSize("builder", 1, 2, new(3), true); err != nil {
		t.Fatal(err)
	}
	if lo, hi := bounds(); lo != 1 || hi != 2 || pin().N != 3 {
		t.Fatalf("anyway: %d..%d pin %+v", lo, hi, pin())
	}

	// Back to rig-roll decides with the range unchanged: one line only.
	n = lines()
	if _, err := f.SetSize("builder", 1, 2, nil, false); err != nil {
		t.Fatal(err)
	}
	if pin() != nil || lines() != n+1 || !hasLinePrefix(f, "Builder is back to rig-roll decides, by you.") { // a started copy adds that it stops
		t.Fatalf("pin %+v, %v", pin(), sizeLog(f))
	}
}

// If the fixed number cannot be written after the range was, the old
// range comes back and the call fails.
func TestSetSizePutsTheRangeBackWhenTheSecondStepFails(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement:1:2")
	pitest.Use(t)
	f := open(t, dir)
	sizePinFails = func() error { return errors.New("the disk is full") }
	defer func() { sizePinFails = nil }()
	if _, err := f.SetSize("builder", 0, 3, new(2), false); err == nil || err.Error() != "the disk is full" {
		t.Fatalf("got %v", err)
	}
	for _, r := range f.Scale().Roles {
		if r.Name == "builder" && (r.Lowest != 1 || r.Highest != 2 || r.Pin != nil) {
			t.Fatalf("not put back: %+v", r)
		}
	}
}
