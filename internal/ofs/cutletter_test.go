package ofs

import "testing"

func TestAWorkersCapitalLetterStaysWhole(t *testing.T) {
	if got := displayName("über-team"); got != "Über team" {
		t.Errorf("%q", got)
	}
}
