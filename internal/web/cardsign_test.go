package web

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// T-124: in auto mode a merge card whose check failed goes to the Lead, and
// the yellow "Waiting on you" sign in the top bar counts only cards that
// wait on the owner: none while the Lead holds the card, one once the Lead
// hands it on with a reason. The sign is drawn by the page's own ownerSign
// from the team as the server sends it.
func TestTheSignCountsOnlyCardsOnTheOwner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the check command is for sh")
	}
	e := start(t)
	pitest.Use(t,
		pitest.Rule{Match: "Choose where the run goes next", Reply: "Ready.\nNEXT: end"},
		pitest.Rule{Match: `Stage "review"`, Reply: "Looks right. VERDICT ready"},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "parser.txt", Text: "parser\n"}},
		// The Lead's turn on the card runs long, so the card stays held.
		pitest.Rule{Match: "rig-roll could not answer this card by itself", Reply: "Looking.", DelayMs: 30000},
	)
	fid := e.create("Cards")
	f := e.hub.Factory(fid)
	check, on := "false", true
	if err := f.PatchConfig(factory.ConfigPatch{Check: &check, Auto: &on}); err != nil {
		t.Fatal(err)
	}
	if resp, b := e.do("POST", "/api/f/"+fid+"/say", e.origin(), map[string]any{"member": "lead", "text": "Build the parser", "new": true}, nil); resp.StatusCode != 200 {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
	var card string
	waitUntil(t, "the merge card held for the Lead", func() bool {
		it, ok := f.Item("T-1")
		if !ok {
			return false
		}
		for _, d := range it.Decisions {
			if d.Kind == "merge" && d.Answer == "" && d.To == "lead" {
				card = d.ID
				return true
			}
		}
		return false
	})
	sign := func() string {
		resp, b := e.do("GET", "/api/f/"+fid, "", nil, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("team: %d %s", resp.StatusCode, b)
		}
		js := signJS + fn(t, pageScript(t), "ownerSign") + "const s = ownerSign(" + string(b) + ");\nconsole.log(s ? s.text : 'none');\n"
		return node(t, js)
	}
	if got := sign(); got != "none" {
		t.Fatalf("with the card held by the Lead the sign says %q", got)
	}
	if _, err := f.LeadPass(card, "Only the owner knows whether the failing test matters"); err != nil {
		t.Fatal(err)
	}
	if got := sign(); got != "Waiting on you · 1 decision" {
		t.Fatalf("after the hand-on the sign says %q", got)
	}
	it, _ := f.Item("T-1")
	b, _ := json.Marshal(it)
	if !strings.Contains(string(b), "The Lead handed this to you: Only the owner knows whether the failing test matters.") {
		t.Fatalf("the card lacks the Lead's reason: %s", b)
	}
}

// The card's heading says who it waits on: the Lead while it holds the
// card, the owner once the Lead hands it on.
func TestTheCardHeadingSaysWhoItWaitsOn(t *testing.T) {
	js := fn(t, pageScript(t), "decHead") + `
const name = (x) => x;
console.log([
  decHead({ kind: 'merge', to: 'lead' }, true, name),
  decHead({ kind: 'merge', passed: true }, true, name),
  decHead({ kind: 'merge' }, true, name),
  decHead({ kind: 'merge', to: 'lead' }, false, name),
  decHead({ kind: 'ask', from: 'builder', to: 'lead' }, true, name),
  decHead({ kind: 'talk', to: 'lead' }, true, name),
].join('|'));
`
	want := "Decision, waiting on the Lead|Decision for you, handed on by the Lead|Decision for you|Decision for you|Question from builder, waiting on the Lead|Team talk paused, waiting on the Lead"
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
