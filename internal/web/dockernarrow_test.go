package web

import (
	"os"
	"strings"
	"testing"
)

// The "In Docker" pop-up hangs on the window, not on its button: on a narrow
// window the button is far from the right edge and the pop-up left the screen.
func TestDockerPopUpStaysOnANarrowScreen(t *testing.T) {
	page, err := os.ReadFile("page.html")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(page), "'aria-label': 'rig-roll in Docker', style: '")
	style, _, _ := strings.Cut(after, "'")
	for _, want := range []string{"position: fixed", "right: 12px", "max-width: calc(100vw - 54px)"} {
		if !ok || !strings.Contains(style, want) {
			t.Errorf("the pop-up's style has no %q: %s", want, style)
		}
	}
}
