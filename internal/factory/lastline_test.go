package factory

import (
	"fmt"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// idleWith is an idle factory that holds exactly these items.
func idleWith(t *testing.T, items ...*Item) *Factory {
	t.Helper()
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, it := range items {
		f.items[it.ID] = it
	}
	return f
}

// Finished tasks saved in the same second (T-151): the idle card's "Last:"
// line stays on the newest one instead of changing from call to call.
func TestTheLastLineStaysOnTheNewestTask(t *testing.T) {
	const same = "2026-12-22T10:00:00Z"
	done := func(id, updated, created string) *Item {
		return &Item{ID: id, Kind: "conversation", Member: "lead", Title: "Task " + id, State: "done", Updated: updated, Created: created}
	}
	for _, c := range []struct {
		name, want string
		items      []*Item
	}{
		{"the newest Created", "C-2", []*Item{
			done("C-1", same, "2026-12-01T10:00:00Z"), done("C-2", same, "2026-12-05T10:00:00Z"), done("C-3", same, "2026-12-03T10:00:00Z"),
			done("C-4", same, "2026-12-04T10:00:00Z"), done("C-5", same, "2026-12-02T10:00:00Z")}},
		{"then the highest number", "C-10", []*Item{
			done("C-1", same, same), done("C-2", same, same), done("C-9", same, same), done("C-10", same, same), done("C-3", same, same)}},
		{"the newest Updated goes first", "C-1", []*Item{
			done("C-1", "2026-12-22T10:00:01Z", "2026-12-01T10:00:00Z"), done("C-2", same, same), done("C-3", same, same)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := idleWith(t, c.items...)
			want := fmt.Sprintf("Last: %s %q, done.", c.want, "Task "+c.want)
			for i := 0; i < 50; i++ {
				if got := f.Summary().Activity; got != want {
					t.Fatalf("call %d: %q, want %q", i+1, got, want)
				}
			}
		})
	}
}

// The Lead's list holds tasks (T-n) and team cards (C-n), which count on
// their own: two items of one number keep their order too.
func TestItemsOfOneNumberKeepTheirOrder(t *testing.T) {
	var items []*Item
	for n := 1; n <= 4; n++ {
		at := func(h int) string { return fmt.Sprintf("2026-12-0%dT%02d:00:00Z", n, h) }
		c, k := at(9), at(8) // the card is the newer one of an odd number
		if n%2 == 0 {
			c, k = at(8), at(8) // of one second: by id
		}
		items = append(items,
			&Item{ID: fmt.Sprintf("C-%d", n), Kind: "team", Member: "lead", State: "done", Created: c},
			&Item{ID: fmt.Sprintf("T-%d", n), Kind: "conversation", Member: "lead", State: "done", Created: k})
	}
	f := idleWith(t, items...)
	for i := 0; i < 50; i++ {
		var ids []string
		for _, s := range f.Items() {
			ids = append(ids, s.ID)
		}
		if got, want := strings.Join(ids, " "), "T-4 C-4 C-3 T-3 T-2 C-2 C-1 T-1"; got != want {
			t.Fatalf("call %d: %s, want %s", i+1, got, want)
		}
	}
}
