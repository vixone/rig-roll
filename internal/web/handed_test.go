package web

import (
	"strings"
	"testing"
)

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

// The window of a new link fits a narrow screen on the larger page, also with
// the longer words of a link that hands work over.
func TestTheNewLinkWindowFitsANarrowScreen(t *testing.T) {
	js := fn(t, pageScript(t), "viewTag")
	box := fn(t, pageScript(t), "popStyle")
	if !strings.Contains(js, "style: popStyle(340, at)") || !strings.Contains(box, "width: min(' + w + 'px, calc(100vw / var(--scale) - 16px)); max-height: calc(100vh / var(--scale) - 16px); overflow: auto") {
		t.Fatal("the window of a new link can be larger than the screen")
	}
	if !strings.Contains(js, "popAt(end.x, end.y, 340, 470,") {
		t.Fatal("the window of a new link is placed too low for its height, so its buttons are cut off")
	}
}
