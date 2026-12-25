package chat_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/chat/telegram/standin"
)

// TestACodeHasTheSameLimitsTypedOrInALink: a code typed by hand and one in
// the bot's link ("/start <code>") work once, for 10 minutes and until 5
// wrong tries.
func TestACodeHasTheSameLimitsTypedOrInALink(t *testing.T) {
	for name, before := range map[string]string{"typed": "", "link": "/start "} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, "Alpha")
			// say sends a code and waits until the bridge has read it, so that
			// it is never counted against the next one.
			read := func() int64 {
				var st struct{ Seq int64 }
				b, _ := os.ReadFile(filepath.Join(r.home, "chat.json"))
				json.Unmarshal(b, &st)
				return st.Seq
			}
			say := func(code string) {
				was := read()
				r.tg.Say(standin.From{Text: before + code})
				waitFor(t, "the code to be read", func() bool { return read() > was })
			}
			fresh := func() (code, wrong string) {
				if err := r.b.NewCode(); err != nil {
					t.Fatal(err)
				}
				code, wrong = r.b.Status().Code, "000000"
				if code == wrong {
					wrong = "111111"
				}
				return code, wrong
			}

			// Five wrong tries end it.
			r.code()
			code, wrong := fresh()
			for range 5 {
				say(wrong)
			}
			waitFor(t, "the code to end", func() bool { return r.b.Status().Spent == "wrong" })
			say(code)

			// So do 10 minutes.
			code, _ = fresh()
			r.forward(10 * time.Minute)
			say(code)
			if st := r.b.Status(); st.Spent != "old" || st.Paired {
				t.Fatalf("status: %+v", st)
			}

			// Four wrong tries and 9 minutes do not.
			code, wrong = fresh()
			for range 4 {
				say(wrong)
			}
			r.forward(9 * time.Minute)
			say(code)
			paired := func(n int) {
				waitFor(t, "the welcome", func() bool {
					got := 0
					for _, s := range r.tg.Sent() {
						if strings.HasPrefix(s.Text, "This phone is paired") {
							got++
						}
					}
					return got == n
				})
			}
			paired(1)
			if st := r.b.Status(); !st.Paired || st.Code != "" {
				t.Fatalf("status: %+v", st)
			}

			// It works once: after unpairing it pairs nobody.
			if err := r.b.Unpair(); err != nil {
				t.Fatal(err)
			}
			say(code)
			next, _ := fresh()
			say(next)
			paired(2)
		})
	}
}
