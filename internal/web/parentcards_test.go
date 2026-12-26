package web

import "testing"

// A card of another team says who it waits on (T-311).
func TestThePageSaysWhichLeadACardWaitsOn(t *testing.T) {
	src := pageScript(t)
	js := atTagJS(t, src) + fn(t, src, "decHead") + fn(t, src, "cardWords") + `
const card = { kind: 'merge', to: 'parent', up: 'A' };
console.log([
  slOf({ state: 'waiting', decisions: [card] })[0],
  slOf({ state: 'waiting', wait: 'parent', up: 'A' })[0],
  decHead(card, true, (x) => x),
  decHead({ kind: 'crew', to: 'lead', crew: { name: 'B' } }, true, (x) => x),
  cardWords({ kind: 'crew', crew: { kind: 'cap' } }, {})[0],
  cardWords({ kind: 'crew', crew: { kind: 'merge' } }, {})[0],
].join('|'));
`
	want := "Waiting on A's Lead|Waiting on A's Lead|Decision, waiting on A's Lead|B asks, waiting on the Lead|Raise the cap|Merge"
	if got := node(t, js); got != want {
		t.Fatalf("got %s", got)
	}
}
