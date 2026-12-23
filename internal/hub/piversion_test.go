package hub

import (
	"os"
	"regexp"
	"testing"
)

// The image installs the Pi rig-roll is tested with, or the setup panel in a
// container would call its own Pi old, or members would run one nobody tried.
func TestTheImageInstallsTheTestedPi(t *testing.T) {
	b, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^ARG PI_VERSION=(\S+)$`).FindSubmatch(b)
	if m == nil {
		t.Fatal("the Dockerfile has no ARG PI_VERSION=... line")
	}
	if string(m[1]) != TestedPi {
		t.Fatalf("the Dockerfile installs Pi %s, TestedPi is %s", m[1], TestedPi)
	}
}
