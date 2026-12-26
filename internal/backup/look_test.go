package backup

import (
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

// The checkout of a retro's look at junk code is built again, so it is not saved.
func TestTheLooksFolderIsLeftOut(t *testing.T) {
	if !out("look", true) || out("cleanup", true) {
		t.Fatal("look is left out, the clean-up's list is kept")
	}
}
