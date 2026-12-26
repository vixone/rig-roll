package web

import (
	"strings"
	"testing"
)

func TestABuildsLastLinesKeepTheirLettersWhole(t *testing.T) {
	// 201 bytes: the last 100 start in the middle of a letter.
	got := lastLines(strings.Repeat("ä", 100)+"a", 15, 100)
	if want := strings.Repeat("ä", 49) + "a"; got != want {
		t.Errorf("%q", got)
	}
}
