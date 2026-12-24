package web

import "testing"

// A task's tag says both: who reviews, and what the check does (T-200).
func TestATasksTagSaysTheReviewAndItsCheck(t *testing.T) {
	src := pageScript(t)
	js := atTagJS(t, src) + `
const by = (check, since) => slOf({ id: 'T-1', state: 'open', atWork: { kind: 'member', name: 'Reviewer', stage: 'review', check, since } })[0];
console.log([by('waits'), by('runs', ago(20)), by('runs', ago(150))].join(', '));
`
	want := "Reviewer · review · check waits, Reviewer · review · check runs, Reviewer · review · check runs 2 min"
	if got := node(t, js); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
