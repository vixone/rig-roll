package web

import (
	"regexp"
	"strings"
	"testing"
)

// The mission store is gone (T-110): the page says nothing of a mission,
// and only "permission" (the browser's notifications) has "ission" in it.
func TestThePageSaysNothingOfAMission(t *testing.T) {
	text := strings.ToLower(string(page))
	text = strings.ReplaceAll(text, "permission", "")
	if i := strings.Index(text, "ission"); i >= 0 {
		lo, hi := max(0, i-60), min(len(text), i+60)
		t.Fatalf("the page still says %q", text[lo:hi])
	}
	for _, m := range regexp.MustCompile(`\bmx\b`).FindAllStringIndex(text, -1) {
		// The decisions log shows an old import's source without its mx: tag.
		if !strings.HasPrefix(text[m[0]:], "mx:/, '')") {
			t.Errorf("the page still says mx: %q", text[max(0, m[0]-60):min(len(text), m[1]+60)])
		}
	}
}
