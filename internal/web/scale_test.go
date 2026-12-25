package web

import (
	"regexp"
	"strings"
	"testing"
)

// The page is drawn a quarter larger than its measures. A part of the window
// (vh, vw) is divided by the scale, or a full height would be a quarter too
// high; the breakpoints are widths of the window, so they are not.
func TestThePageIsDrawnLarger(t *testing.T) {
	all := string(page)
	if !strings.Contains(all, "@supports (zoom: 1){:root{--scale:1.25;zoom:var(--scale)}}") {
		t.Error("the page is not drawn larger")
	}
	for _, m := range regexp.MustCompile(`\b\d+v[hw]\b.{0,18}`).FindAllString(all, -1) {
		if !strings.Contains(m, " / var(--scale)") && !strings.Contains(m, "(vh, vw)") {
			t.Errorf("a part of the window is not divided by the scale: %s", m)
		}
	}
}

// A place the browser gives (the pointer, the window, the place of a part) is
// a place on the screen. What is drawn there needs it in the page's pixels.
func TestAPlaceOnTheScreenBecomesOneOnThePage(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "pg") + fn(t, src, "connMid") + fn(t, src, "planPlace") + `
let zoom = 1.25; const panel = { style: {} };
const at = { left: 250, top: 125, right: 1450, width: 50, height: 25 };
const connEl = () => ({ getBoundingClientRect: () => at });
const document = { documentElement: { get currentCSSZoom() { return zoom; }, clientWidth: 1500 }, querySelector: () => ({ getBoundingClientRect: () => at, lastChild: panel }) };
const r = [];
for (zoom of [1.25, 1, undefined]) { const m = connMid('a'); planPlace(); r.push(pg(100) + ' ' + m.x + ',' + m.y + ' ' + panel.style.left); }
console.log(r.join(' | '));`
	want := "80 220,110 640px | 100 275,138 880px | 100 275,138 880px"
	if got := node(t, js); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// Every use of the pointer or the window goes through pg, but for the
	// test of what lies under the pointer, the hint, which turns its own place
	// at the end, and a distance.
	for _, name := range []string{"connDown", "viewTag", "viewLinkPop", "fitBox", "anChart", "tipShow"} {
		if !strings.Contains(fn(t, src, name), "pg(") {
			t.Errorf("%s uses a place on the screen as it is", name)
		}
	}
}
