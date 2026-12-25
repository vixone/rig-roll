package web

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"

	"rigroll/internal/chat/telegram/standin"
	"rigroll/internal/pirun/pitest"
)

func TestPicturesFromThePhoneReachTheLeadAsImages(t *testing.T) {
	e := withPhone(t)
	promptLog := pitest.Use(t)
	id := e.create("Alpha")
	if code, _, msg := e.api("PUT", "/api/chat/token", map[string]string{"token": secretToken}); code != 200 {
		t.Fatalf("token: %d %q", code, msg)
	}
	_, st, _ := e.api("POST", "/api/chat/code", nil)
	e.tg.Say(standin.From{Text: "/start " + st.Code})
	e.until("the pairing", func() bool { return len(e.tg.Sent()) == 1 })

	one, two := []byte("\x89PNG\r\n\x1a\nfirst"), []byte("\xff\xd8\xffsecond")
	e.tg.Say(standin.From{Kind: "photo", File: two, Text: "both of these", Album: "a"})
	e.tg.Say(standin.From{Kind: "document", File: one, Album: "a"})
	var said []string
	e.until("the page's line", func() bool {
		said = nil
		for _, ev := range e.hub.Factory(id).Since(0) {
			if ev.Kind == "you" && ev.Via == "phone" {
				said = append(said, ev.Text)
			}
		}
		return len(said) > 0
	})
	e.until("the prompt", func() bool {
		b, _ := os.ReadFile(promptLog)
		for _, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, "both of these") && strings.Contains(l, base64.StdEncoding.EncodeToString(one)) &&
				strings.Contains(l, base64.StdEncoding.EncodeToString(two)) {
				return true
			}
		}
		return false
	})
	if len(said) != 1 || !strings.Contains(said[0], "[image-1] [image-2]") {
		t.Fatalf("on the page: %q", said)
	}
}
