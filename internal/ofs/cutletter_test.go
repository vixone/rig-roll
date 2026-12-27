package ofs

import "testing"

func TestAWorkersCapitalLetterStaysWhole(t *testing.T) {
	if got := DisplayName("über-team"); got != "Über team" {
		t.Errorf("%q", got)
	}
}
