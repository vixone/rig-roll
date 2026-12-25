package web

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rigroll/internal/chat/telegram/standin"
	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// card waits for the card message with buttons that holds part.
func (e *phoneEnv) card(part string) (got standin.Sent) {
	e.t.Helper()
	e.until("the card "+part, func() bool {
		for _, m := range e.tg.Sent() {
			if strings.Contains(m.Text, part) && len(m.Buttons) > 0 {
				got = m
				return true
			}
		}
		return false
	})
	return got
}

func (e *phoneEnv) shows(id int64, part string, buttons ...string) {
	e.t.Helper()
	e.until("the message to show "+part, func() bool {
		return slices.ContainsFunc(e.tg.Sent(), func(m standin.Sent) bool {
			return m.ID == id && strings.Contains(m.Text, part) && slices.Equal(m.Buttons, buttons)
		})
	})
}

// A real team's cards on the phone: a gate, then a merge whose check failed;
// and a question the Lead holds in auto mode is sent only once passed on.
func TestAPhoneAnswersATeamsCards(t *testing.T) {
	e := withPhone(t)
	pitest.Use(t,
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: `Stage "review"`, Reply: "Fine.\nVERDICT: ready"})
	id := e.create("Alpha")
	f := e.hub.Factory(id)
	check := "false"
	if err := f.PatchConfig(factory.ConfigPatch{Check: &check}); err != nil {
		t.Fatal(err)
	}
	e.api("PUT", "/api/chat/token", map[string]string{"token": secretToken})
	_, st, _ := e.api("POST", "/api/chat/code", nil)
	e.tg.Say(standin.From{Text: "/start " + st.Code})
	e.until("the pairing", func() bool { return len(e.tg.Sent()) == 1 })

	f.Say("lead", "Add a file", "")
	gate := e.card("Show the owner the plan")
	if !strings.HasPrefix(gate.Text, "Alpha: T-1 Add a file\n") {
		t.Fatalf("the card: %q", gate.Text)
	}
	e.tg.Press(standin.From{}, gate.ID, "yes")
	e.shows(gate.ID, "You answered: Yes")

	merge := e.card("Check failed: false (exit 1)")
	e.tg.Press(standin.From{}, merge.ID, "yes")
	e.shows(merge.ID, "Merge anyway?", "merge", "cancel")

	// The check runs again while "Merge anyway" waits: the press merges
	// nothing. The new check runs until the gate file is there, then fails.
	gateFile := filepath.Join(t.TempDir(), "gate")
	release := func() { os.WriteFile(gateFile, nil, 0o600) }
	t.Cleanup(release)
	slow := "while [ ! -f '" + filepath.ToSlash(gateFile) + "' ]; do sleep 0.1; done; false"
	if err := f.PatchConfig(factory.ConfigPatch{Check: &slow}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Recheck("T-1"); err != nil {
		t.Fatal(err)
	}
	e.tg.Press(standin.From{}, merge.ID, "merge")
	e.until("the refusal", func() bool {
		return slices.ContainsFunc(e.tg.Sent(), func(m standin.Sent) bool { return strings.HasPrefix(m.Text, "The check is still running.") })
	})
	e.shows(merge.ID, "Check failed", "yes", "no")
	if it, _ := f.Item("T-1"); it.State == "done" {
		t.Fatal("merged while the check ran")
	}
	release()
	e.until("the new result", func() bool { it, _ := f.Item("T-1"); return !it.Checking })
	e.tg.Press(standin.From{}, merge.ID, "yes")
	e.shows(merge.ID, "Merge anyway?", "merge", "cancel")
	e.tg.Press(standin.From{}, merge.ID, "merge")
	e.shows(merge.ID, "You answered: Yes")
	e.until("the merge", func() bool {
		it, ok := f.Item("T-1")
		return ok && it.State == "done" && it.Result != nil && it.Result.Merged
	})

	// Auto mode: the question waits on the Lead and is not sent.
	auto := true
	if err := f.PatchConfig(factory.ConfigPatch{Auto: &auto}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AskOwner("builder", "Which colour?", []string{"Two fit."}, ""); err != nil {
		t.Fatal(err)
	}
	cards := f.PhoneCards()
	if len(cards) != 0 {
		t.Fatalf("a held card waits on the owner: %+v", cards)
	}
	var held string
	for _, it := range f.Items() {
		full, _ := f.Item(it.ID)
		for _, d := range full.Decisions {
			if d.Answer == "" {
				held = d.ID
			}
		}
	}
	if _, err := f.CardAnswer("lead", held, "owner", "the brand is yours"); err != nil {
		t.Fatal(err)
	}
	ask := e.card("Which colour?")
	if !strings.Contains(ask.Text, "- The Lead handed this to you: the brand is yours.\n- Two fit.") {
		t.Fatalf("the card: %q", ask.Text)
	}
	// Answered on the page.
	if code, _, msg := e.api("POST", "/api/f/"+id+"/decisions/"+held, map[string]string{"answer": "other", "text": "blue"}); code != 200 {
		t.Fatalf("answer: %d %s", code, msg)
	}
	e.shows(ask.ID, "You answered: blue")
	for _, m := range e.tg.Sent() {
		if strings.Count(m.Text, "Which colour?") > 0 && m.ID != ask.ID {
			t.Fatalf("sent twice: %+v", m)
		}
	}

	// The switch.
	if code, st, msg := e.api("PUT", "/api/chat/cards", map[string]bool{"on": false}); code != 200 || st.Cards {
		t.Fatalf("switch: %d %+v %s", code, st, msg)
	}
	if _, st, _ := e.api("GET", "/api/chat", nil); st.Cards {
		t.Fatal("still on")
	}
}
