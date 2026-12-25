package web

import "testing"

// A piece that is done is on its goal's branch, not merged, until the goal is.
func TestTheChecklistSaysAPieceIsOnTheGoalsBranch(t *testing.T) {
	js := waitsJS(t) + `
console.log(list(card({ needs: [{ id: 'T-2', place: 'Done', met: true, onGoal: true }, { id: 'T-3', place: 'Building' }] })));
`
	if got, want := node(t, js), "Waits for 1 of 2 | T-3 in Building, met:T-2 on the goal’s branch"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
