package web

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

// pastTense are first words that would make a card read as done already.
var pastTense = map[string]bool{"changed": true, "switched": true, "updated": true, "removed": true,
	"linked": true, "exported": true, "added": true, "undid": true, "made": true}

// Every action that can raise an approve card has its own asking text, in
// the present tense, apart from its past-tense activity line.
func TestEveryAskingActionHasAPresentTenseQuestion(t *testing.T) {
	yes, no := true, false
	limit := 25.0
	n := 0
	for _, a := range actions {
		if a.Ask == "" || a.run == nil {
			continue
		}
		n++
		if a.want == nil {
			t.Errorf("%s can ask the owner but has no asking text (want)", a.Name)
			continue
		}
		for _, ask := range []*bool{&yes, &no} {
			in := &actArgs{Dir: "factory/", Link: "L-1", From: "a", To: "b", Ask: ask, Prompts: *ask}
			in.Auto, in.SpendLimit = ask, &limit
			c := &actCtx{a: in, f: &factory.Factory{ID: "team-a"}}
			q := a.want(c)
			first := strings.ToLower(strings.Fields(q + " x")[0])
			if q == "" || pastTense[first] || strings.HasSuffix(first, "ed") {
				t.Errorf("%s asks %q: it starts in the past tense", a.Name, q)
			}
			if a.did != nil && q == a.did(c) {
				t.Errorf("%s asks with its activity line %q", a.Name, q)
			}
		}
	}
	if n < 9 {
		t.Fatalf("only %d asking actions found", n)
	}
}

// At most five files, then how many more.
func TestCapFiles(t *testing.T) {
	var seven []string
	for i := 1; i <= 7; i++ {
		seven = append(seven, fmt.Sprint("f", i))
	}
	got := capFiles(seven)
	if len(got) != 6 || got[4] != "f5" || got[5] != "and 2 more" {
		t.Fatalf("seven: %q", got)
	}
	if got := capFiles(seven[:5]); len(got) != 5 {
		t.Fatalf("five: %q", got)
	}
}

// The card for a definition update is a plain question and lists the
// files that would change.
func TestTheDefinitionUpdateCardListsTheFiles(t *testing.T) {
	e := startLead(t)
	withSource(t, e.f())
	out := e.lead("team_settings", map[string]any{"action": "definition_update", "reason": "give the team its browser"})
	m := regexp.MustCompile(`card (D-\d+) \((C-\d+)\)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no card: %s", out)
	}
	it, _ := e.f().Item(m[2])
	want := "The Lead asks: update the team's definition from factory/?"
	if it.Title != want || it.Decisions[0].Question != want {
		t.Fatalf("title %q, question %q", it.Title, it.Decisions[0].Question)
	}
	ev := strings.Join(it.Decisions[0].Evidence, "\n")
	if !strings.Contains(ev, "These files would change:\nBuilder (workers/builder/worker.md)") {
		t.Fatalf("evidence: %s", ev)
	}
	e.activity("The Lead asks you to approve: update the team's definition from factory/ (" + m[1] + ")")
}
