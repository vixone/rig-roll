package factory

import (
	"os"
	"strings"
	"testing"
)

// A fresh start asked for while a turn is ending is kept for later. The
// message behind it does not overtake it (T-297).
func TestAMessageDoesNotOvertakeAFreshStartAskedFor(t *testing.T) {
	n := openNoteTeam(t, "builder:implement")
	n.turn("builder")
	settled(t, n.Factory, "builder")
	m := n.Member("builder")
	m.askMu.Lock() // the turn that is ending
	if err := m.Fresh("the test asks"); err != nil {
		t.Fatal(err)
	}
	m.askMu.Unlock() // it had looked for requests already
	n.turn("builder")
	b, _ := os.ReadFile(n.log)
	note, said := strings.Index(string(b), "Write a handover note"), strings.Index(string(b), "Turn number 2.")
	if note < 0 || said < note {
		t.Fatalf("the message went to the old session: note at %d, message at %d", note, said)
	}
}
