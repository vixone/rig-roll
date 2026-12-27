package web

import "testing"

// The bottom bar stays on the screen in a window 700 and 600 px high: part low
// of testdata/rules.js, checked as browser_check_test.go checks every part.
func TestLayoutInALowWindow(t *testing.T) { checkLayout(t, 1440, "low") }
