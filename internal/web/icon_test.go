package web

import (
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

// The tab shows the logo of the page: the same ring and dot in the same two
// colours. A browser keeps a tab's icon for days, so a new drawing needs a new
// address: the page asks for it by the sum of the drawing.
func TestTheTabIconIsTheLogo(t *testing.T) {
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(icon)))[:8]
	want := `<link rel="icon" href="/favicon.svg?v=` + sum + `" type="image/svg+xml">`
	if !strings.Contains(string(page), want) {
		t.Errorf("the page asks for an older icon, it should have %s", want)
	}
	for _, token := range []string{"--bg:", "--ink:", "--accent:"} {
		_, after, ok := strings.Cut(string(page), token)
		if !ok || !strings.Contains(icon, `"`+after[:7]+`"`) {
			t.Errorf("the icon does not have the page's %s", token)
		}
	}
	w := httptest.NewRecorder()
	favicon(w, nil)
	if w.Header().Get("Content-Type") != "image/svg+xml" || w.Header().Get("Cache-Control") != "no-cache" || w.Body.String() != icon {
		t.Errorf("the icon is sent as %v", w.Header())
	}
}
