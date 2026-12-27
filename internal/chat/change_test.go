package chat_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A change from the page that cannot be saved is not made.
func TestAFailedSaveKeepsTheOldValue(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	awake(r, true)
	file := filepath.Join(r.home, "chat.json")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0o700); err != nil { // nothing can be written over it
		t.Fatal(err)
	}
	was := r.b.Status()
	for name, change := range map[string]func() error{
		"awake":   func() error { return r.b.SetAwake(true) },
		"cards":   func() error { return r.b.SetCards(false) },
		"reports": func() error { return r.b.SetReports("all") },
		"unpair":  r.b.Unpair,
	} {
		if err := change(); err == nil {
			t.Fatalf("%s: saved over a folder", name)
		}
		if st := r.b.Status(); st.Awake != was.Awake || st.Cards != was.Cards || st.Reports != was.Reports || !st.Paired {
			t.Fatalf("%s: %+v, was %+v", name, st, was)
		}
	}
}

// A saved file with a paired phone, a message not yet handed over and a piece
// not yet sent goes on where it was.
func TestASavedChatFileSendsWhatWaited(t *testing.T) {
	r := newRig(t, "Shop", "Books")
	r.b.Close()
	s := `{"token":"` + token + `","phone":{"chat":1000,"user":1000},` +
		`"pending":{"team":"shop","text":"waiting","ref":"old:1"},"out":[{"team":"shop","text":"a piece that waited"}]}`
	if err := os.WriteFile(filepath.Join(r.home, "chat.json"), []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	r.start()
	got := r.sent(2)
	r.said("shop: waiting")
	if !slices.Contains(got, "a piece that waited") || !slices.Contains(got, "Sent to Shop.") {
		t.Fatalf("sent: %q", got)
	}
}
