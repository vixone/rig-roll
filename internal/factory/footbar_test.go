package factory

import "testing"

// The page's bar counts what is under way from any view, so each task's line
// says its lane, as its card on the Board does (T-399).
func TestATasksLineSaysItsLane(t *testing.T) {
	it := &Item{ID: "T-1", Kind: "conversation", Lane: LaneMerging}
	if got := it.summary().TaskLane; got != LaneMerging {
		t.Fatalf("the line's lane is %q", got)
	}
}
