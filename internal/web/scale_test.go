package web

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The page is drawn at the size of its measures, as Chrome's 80% zoom showed it
// while it was a quarter larger (T-424). A part of the window (vh, vw) is still
// divided by the scale; a width or height of the window in a rule is not.
func TestThePageIsDrawnAtItsScale(t *testing.T) {
	all := string(page)
	for _, want := range []string{"--scale:1;", "@supports (zoom: 1){:root{zoom:var(--scale)}}"} {
		if !strings.Contains(all, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	for _, m := range regexp.MustCompile(`\b\d+v[hw]\b.{0,18}`).FindAllString(all, -1) {
		if !strings.Contains(m, " / var(--scale)") && !strings.Contains(m, "(vh, vw)") {
			t.Errorf("a part of the window is not divided by the scale: %s", m)
		}
	}
}

// Every limit compared with the window is a quarter smaller than it was: 1475
// is 1180, 1125 is 900, a height of 800 is 640.
func TestTheWindowLimitsOfThePage(t *testing.T) {
	all := string(page)
	found := map[string]bool{}
	for _, rule := range regexp.MustCompile(`@media[^{]*\{`).FindAllString(all, -1) {
		for _, m := range regexp.MustCompile(`(?:max|min)-(?:width|height): *\d+px`).FindAllString(rule, -1) {
			found[m] = true
		}
	}
	for _, m := range regexp.MustCompile(`inner(?:Width|Height) *[<>]=? *\d+`).FindAllString(all, -1) {
		found[m] = true
	}
	got := slices.Sorted(maps.Keys(found))
	want := []string{
		"innerWidth <= 900", "innerWidth > 1180",
		"max-height: 639px", "max-height: 640px",
		"max-width: 1100px", "max-width: 1180px", "max-width: 1520px", "max-width: 360px", "max-width: 448px", "max-width: 560px",
		"max-width: 608px", "max-width: 620px", "max-width: 736px", "max-width: 760px", "max-width: 900px", "max-width: 960px",
		"min-width: 761px", "min-width: 901px",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %s\nwant %s", strings.Join(got, ", "), strings.Join(want, ", "))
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
