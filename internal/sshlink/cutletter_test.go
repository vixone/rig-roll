package sshlink

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSSHsLastWordsKeepTheirLettersWhole(t *testing.T) {
	w := &tail{}
	w.Write([]byte(strings.Repeat("ä", 10000) + "a")) // the last 16 KB start in the middle of a letter
	if got := w.String(); !utf8.ValidString(got) || len(got) != 16<<10-1 {
		t.Errorf("valid %v, %d bytes", utf8.ValidString(got), len(got))
	}
}
