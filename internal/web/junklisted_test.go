package web

import "testing"

// A needed task that ended as Listed was never merged, and the checklist says
// so.
func TestTheChecklistCallsAListedNeedListed(t *testing.T) {
	js := waitsJS(t) + `
console.log(list(card({ needs: [{ id: 'T-1', place: 'Done', met: true, listed: true }, { id: 'T-2', place: 'Building' }] })));
`
	if got, want := node(t, js), "Waits for 1 of 2 | T-2 in Building, met:T-1 listed"; got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
