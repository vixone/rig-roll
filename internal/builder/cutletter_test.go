package builder

import (
	"strings"
	"testing"
)

func TestAPromptsFirstLineKeepsItsLettersWhole(t *testing.T) {
	got := firstLine("# Title\n\na" + strings.Repeat("ä", 200))
	if want := "a" + strings.Repeat("ä", 158) + "…"; got != want {
		t.Errorf("%q", got)
	}
}
