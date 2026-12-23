package factory

import (
	"strings"
	"testing"
)

// Tasks at once follows the building seats, unless a custom seat, a seat that
// works before them (or, with no building seat, any seat) may run more copies
// than all of them together.
func TestTasksAtOnceFollowsTheSeatWithTheCopies(t *testing.T) {
	for name, c := range map[string]struct {
		workers []string
		slots   int
		why     string
	}{
		"a custom worker":      {[]string{"builder:custom:1:10", "reviewer:review"}, 10, "10 is Builder's highest"},
		"no building seat":     {[]string{"builder:spec:1:10", "reviewer:review"}, 10, "10 is Builder's highest"},
		"a seat before it":     {[]string{"builder:spec:1:10", "reviewer:implement"}, 10, "10 is Builder's highest"},
		"a custom seat beside": {[]string{"builder:implement:1:2", "reviewer:custom:1:5"}, 5, "5 is Reviewer's highest"},
		"a reviewer with more": {[]string{"builder:implement", "reviewer:review:1:2"}, 1, "1 is Builder's highest"},
		"as many copies":       {[]string{"builder:implement:1:2", "reviewer:custom:1:2"}, 2, "2 is Builder's highest"},
		"the latest on a tie":  {[]string{"builder:custom:1:4", "reviewer:custom:1:4"}, 4, "4 is Reviewer's highest"},
		"no copies":            {[]string{"builder:custom", "reviewer:review"}, 1, ""},
	} {
		f := heldOpen(t, project(t, buildReview, c.workers...))
		f.mu.Lock()
		n, why := f.slots(), f.slotsWhy()
		f.mu.Unlock()
		if n != c.slots || !strings.Contains(why, c.why) {
			t.Errorf("%s: %d places, %q", name, n, why)
		}
		f.Close()
	}
}
