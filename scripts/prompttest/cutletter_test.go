package main

import (
	"strings"
	"testing"
)

func TestAHiddenTestsEndKeepsItsLettersWhole(t *testing.T) {
	// 201 bytes: the last 100 start in the middle of a letter.
	got := tail(strings.Repeat("ä", 100)+"a", 100)
	if want := "... " + strings.Repeat("ä", 49) + "a"; got != want {
		t.Errorf("%q", got)
	}
}
