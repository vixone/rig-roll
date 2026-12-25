package web

import "testing"

// A handed task says where it is once, in its state pill; the short tag
// beside it stays away (T-266).
func TestAHandedTaskHasNoSecondTag(t *testing.T) {
	js := fn(t, pageScript(t), "lineTag") + `
console.log(JSON.stringify([
  lineTag({ phase: 'handed', place: 'With Crew' }),
  lineTag({ phase: 'handed', place: 'Trouble at Crew' })]));
`
	if got := node(t, js); got != `["",""]` {
		t.Fatalf("got %s", got)
	}
}
