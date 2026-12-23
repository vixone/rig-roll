package factory

import (
	"regexp"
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
