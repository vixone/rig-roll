package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// T-270: a card the Lead held in auto mode and that then goes to the owner
// takes the owner's answer: the hand-on moves the task, and the card moves
// with it.

// heldCard waits for T-1's open card of a kind held for the Lead.
func heldCard(t *testing.T, f *Factory, kind string) *Decision {
	t.Helper()
	waitFor(t, "a "+kind+" card held for the Lead", func() bool {
		d := pending(item(t, f, "T-1"))
		return d != nil && d.Kind == kind && d.To == "lead"
	})
	return pending(item(t, f, "T-1"))
}

// handOns are the ways a held card reaches the owner.
var handOns = []struct {
	name    string
	restart bool
	do      func(f *Factory, card string) error
}{
	{"team_card pass", false, func(f *Factory, card string) error {
		_, err := f.LeadPass(card, "Only you can say.")
		return err
	}},
	{"card_answer owner", false, func(f *Factory, card string) error {
		_, err := f.CardAnswer("lead", card, "owner", "Only you can say.")
		return err
	}},
	{"auto mode off", false, func(f *Factory, card string) error {
		return f.PatchConfig(ConfigPatch{Auto: ptr(false)})
	}},
	{"pass and a restart", true, func(f *Factory, card string) error {
		_, err := f.LeadPass(card, "Only you can say.")
		return err
	}},
}

func TestAHandedOnMergeCardTakesTheOwnersAnswer(t *testing.T) {
	const words = "Check the file once more."
	for _, h := range handOns {
		for _, answer := range []string{"yes", "no", "other"} {
			t.Run(h.name+"/"+answer, func(t *testing.T) {
				dir := project(t, linear, "analyst:spec", "builder:implement")
				log := pitest.Use(t,
					pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
				)
				f := open(t, dir)
				if err := f.PatchConfig(ConfigPatch{Check: ptr("exit 3"), Auto: ptr(true)}); err != nil {
					t.Fatal(err)
				}
				f.Say("lead", "Add a file", "")
				card := heldCard(t, f, "merge").ID
				if err := h.do(f, card); err != nil {
					t.Fatal(err)
				}
				if h.restart {
					f.Close()
					f = open(t, dir)
				}
				if err := f.AnswerWith(card, answer, words, answer == "yes"); err != nil {
					t.Fatal(err)
				}
				switch answer {
				case "yes":
					waitFor(t, "merged", func() bool { return item(t, f, "T-1").State == "done" })
					if c := item(t, f, "T-1"); c.Ended != EndMerged {
						t.Fatalf("ended %q: %s", c.Ended, c.Summary)
					}
				case "no":
					waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
					c := item(t, f, "T-1")
					if c.Ended != EndNotMerged || git(t, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+c.Branch) == "" {
						t.Fatalf("ended %q: %s", c.Ended, c.Summary)
					}
				case "other":
					waitFor(t, "back to the Builder with the words", func() bool { return count(t, log, words) > 0 })
					// The run goes round again and ends at a new card.
					waitFor(t, "a new merge card", func() bool {
						d := pending(item(t, f, "T-1"))
						return d != nil && d.Kind == "merge" && d.ID != card
					})
				}
			})
		}
	}
}

// Another card the run waits on: the limit card that auto mode leaves to
// the Lead.
func TestAHandedOnLimitCardTakesTheOwnersAnswer(t *testing.T) {
	const words = "Make the ending shorter."
	for _, h := range handOns {
		for _, answer := range []string{"yes", "no", "other"} {
			t.Run(h.name+"/"+answer, func(t *testing.T) {
				dir := project(t, loop, "analyst:spec")
				log := pitest.Use(t, pitest.Rule{Match: "Choose where the run goes next", Reply: "Again.\nNEXT: revise"})
				f := open(t, dir)
				if err := f.PatchConfig(ConfigPatch{Auto: ptr(true)}); err != nil {
					t.Fatal(err)
				}
				f.Say("lead", "Polish it", "")
				card := heldCard(t, f, "limit").ID
				if err := h.do(f, card); err != nil {
					t.Fatal(err)
				}
				if h.restart {
					f.Close()
					f = open(t, dir)
				}
				if err := f.Answer(card, answer, words); err != nil {
					t.Fatal(err)
				}
				if answer == "other" {
					waitFor(t, "the stage run again with the words", func() bool { return count(t, log, "The owner said: "+words) > 0 })
				}
				if answer != "no" {
					// The loop runs on until it is at the limit again.
					waitFor(t, "the next limit card", func() bool {
						d := pending(item(t, f, "T-1"))
						return d != nil && d.Kind == "limit" && d.ID != card
					})
				} else {
					waitFor(t, "done", func() bool { return item(t, f, "T-1").State == "done" })
				}
			})
		}
	}
}

// A real move after the hand-on still drops the answer.
func TestALaterMoveDropsTheAnswerToAHandedOnCard(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	autoOn(t, f)
	id, card := cardTask(t, f, "Add a file")
	if _, err := f.LeadPass(card, "Only you can say."); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.shift(f.items[id], LaneBuilding, "test", "moved without closing the card")
	f.mu.Unlock()
	if err := f.Answer(card, "no", ""); err == nil || !strings.Contains(err.Error(), "moved since") {
		t.Fatalf("answer taken: %v", err)
	}
}

// A check that a restart cut short and that passes the second time: auto
// mode does not answer a card the Lead said only the owner should decide.
func TestAutoModeLeavesAHandedOnCardToTheOwnerAfterARecheck(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	autoOn(t, f)
	git(t, dir, "checkout", "-q", "-b", "work") // auto mode never merges into main
	raise := func(title string) (string, string) {
		id := newTask(f, title)
		hand(t, f, id, LaneBuilding, HandMove{})
		hand(t, f, id, LaneMerging, HandMove{})
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items[id]
		it.Branch, it.Run.Base, it.CheckStopped = "rig-roll/"+id, "work", true
		d := &Decision{Kind: "merge", Question: "Merge " + it.Branch + "?"}
		f.raise(it, d)
		return id, d.ID
	}
	passed := &CheckResult{Command: "true", OK: true}
	// A card the Lead still holds is one auto mode answers: the setup holds.
	id, card := raise("Held")
	f.finishRecheck(id, passed, true)
	if d := cardOf(f, card); d.Answer != "yes" || !d.Auto {
		t.Fatalf("auto mode did not answer: %+v", d)
	}
	id, card = raise("Handed on")
	if _, err := f.LeadPass(card, "Only you can say."); err != nil {
		t.Fatal(err)
	}
	f.finishRecheck(id, passed, true)
	if d := cardOf(f, card); d.Answer != "" || d.Auto || d.Check == nil {
		t.Fatalf("card %+v", d)
	}
	if err := f.Answer(card, "no", ""); err != nil {
		t.Fatal(err)
	}
}
