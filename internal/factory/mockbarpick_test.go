package factory

import (
	"regexp"
	"strings"
	"testing"
)

// impeccable's picker takes every click on a page but those inside an
// element of its own, told by an id that starts with "impeccable-live". The
// bar sits inside one, or a press on Pick or Send never reaches the bar.
func TestImpeccablesPickerLeavesTheBarAlone(t *testing.T) {
	if !regexp.MustCompile(`<div id="impeccable-live[^"]*"><div id="rigroll-bar"[^>]*></div></div>`).MatchString(barHTML("index.html", "t")) {
		t.Fatal("the bar is not inside an element impeccable leaves alone")
	}
}

// impeccable's toolbar sits at the bottom of the page, where the bar is: it is
// lifted above the bar, by the bar's own height, which grows when it wraps.
func TestImpeccablesToolbarSitsAboveTheBar(t *testing.T) {
	bar := barHTML("index.html", "t")
	for _, want := range []string{"#impeccable-live-global-bar{bottom:", "ResizeObserver", "bar.offsetHeight"} {
		if !strings.Contains(bar, want) {
			t.Errorf("the bar has no %q", want)
		}
	}
}
