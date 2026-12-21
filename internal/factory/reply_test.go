package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// leadTurnsWith counts the Lead's prompts that carry text.
func leadTurnsWith(t *testing.T, log, text string) int {
	t.Helper()
	p, _ := leadPrompts(t, log)
	n := 0
	for _, s := range p {
		if strings.Contains(s, text) {
			n++
		}
	}
	return n
}

func blocksWith(it *Item, text string) []Block {
	var out []Block
	for _, b := range it.Blocks {
		if strings.Contains(b.Text, text) {
			out = append(out, b)
		}
	}
	return out
}

// The owner replies in a task while a Builder stage runs: the words reach
// that copy as a steer, no Lead turn is made, and the copy's answer shows
// once in the thread, not its stage hand-over a second time.
func TestAReplyWhileABuilderWorksGoesToThatCopy(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "please also tidy", Reply: "Will tidy too."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 1500, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder at work on T-1", func() bool {
		return f.BusyWith()["builder-1"] == "T-1" && f.Member("builder-1").Busy()
	})
	if to := f.ReplyTo("T-1"); to != "builder-1" {
		t.Fatalf("reply target %q", to)
	}
	to, err := f.Reply("T-1", "please also tidy <b>up</b>", nil, false)
	if err != nil || to != "builder-1" {
		t.Fatalf("Reply = %q, %v", to, err)
	}
	if got := sentTo(t, log, "please also tidy"); len(got) != 1 || !strings.HasPrefix(got[0], "test-builder") {
		t.Fatalf("sent to %v", got)
	}
	mergeCard(t, f, "T-1")
	if n := leadTurnsWith(t, log, "please also tidy"); n != 0 {
		t.Fatalf("the Lead got the reply %d times", n)
	}
	it := item(t, f, "T-1")
	mine := blocksWith(it, "please also tidy")
	if len(mine) != 1 || mine[0].Who != "you" || mine[0].To != "Builder" || mine[0].Text != "please also tidy <b>up</b>" {
		t.Fatalf("your block %+v", mine)
	}
	waitFor(t, "the builder's answer in the thread", func() bool { return len(blocksWith(item(t, f, "T-1"), "Will tidy too.")) == 1 })
	if b := blocksWith(item(t, f, "T-1"), "Will tidy too.")[0]; b.Who != "builder" || b.To != "you" {
		t.Fatalf("answer block %+v", b)
	}
	// The stage's own hand-over is not put in the thread as an answer to you.
	for _, b := range blocksWith(item(t, f, "T-1"), "Built it.") {
		if b.Who == "builder" && b.To == "you" {
			t.Fatalf("the hand-over was shown as the answer: %+v", item(t, f, "T-1").Blocks)
		}
	}
	if to := f.ReplyTo("T-1"); to != "lead" {
		t.Fatalf("with the stage done the reply goes to %q", to)
	}
}

// Between stages (here: the merge card) nobody works on the task, so the
// reply makes exactly one Lead turn, and its answer is shown in the
// thread; the Lead's own chat gets the text marked as about the task.
func TestAReplyBetweenStagesMakesOneLeadTurn(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "zebra question", Reply: "Zebra answer."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	mergeCard(t, f, "T-1")
	to, err := f.Reply("T-1", "zebra question", nil, false)
	if err != nil || to != "lead" {
		t.Fatalf("Reply = %q, %v", to, err)
	}
	waitFor(t, "the Lead's answer in the thread", func() bool { return len(blocksWith(item(t, f, "T-1"), "Zebra answer.")) == 1 })
	if n := leadTurnsWith(t, log, "zebra question"); n != 1 {
		t.Fatalf("Lead turns with the reply: %d", n)
	}
	if got := sentTo(t, log, "zebra question"); len(got) != 1 {
		t.Fatalf("sent to %v", got)
	}
	var texts []Event
	for _, e := range f.Since(0) {
		if e.Kind == "text" && e.Member == "lead" && strings.Contains(e.Text, "Zebra answer.") {
			texts = append(texts, e)
		}
	}
	if len(texts) != 1 || texts[0].About != "T-1" {
		t.Fatalf("the Lead's text events %+v", texts)
	}
	// A Lead turn about nothing in particular is not marked.
	for _, e := range f.Since(0) {
		if e.Kind == "text" && e.Member == "lead" && e.About != "" && !strings.Contains(e.Text, "Zebra answer.") {
			t.Fatalf("a Lead text marked about %s: %q", e.About, e.Text)
		}
	}
}

// The owner's switch: to the Lead although a Builder works.
func TestAReplyCanGoToTheLeadInstead(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	log := pitest.Use(t,
		pitest.Rule{Match: "lead please", Reply: "Yes."},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 1200, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
	)
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder at work on T-1", func() bool {
		return f.BusyWith()["builder-1"] == "T-1" && f.Member("builder-1").Busy()
	})
	to, err := f.Reply("T-1", "lead please", nil, true)
	if err != nil || to != "lead" {
		t.Fatalf("Reply = %q, %v", to, err)
	}
	waitFor(t, "one Lead turn", func() bool { return leadTurnsWith(t, log, "lead please") == 1 })
	for _, s := range sentTo(t, log, "lead please") {
		if strings.HasPrefix(s, "test-builder") {
			t.Fatal("the builder got it too")
		}
	}
}

// A stopped task: nobody works on it, the reply goes to the Lead and the
// task goes on as before.
func TestAReplyInAStoppedTaskGoesToTheLead(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	pitest.Use(t, pitest.Rule{Match: `Stage "build"`, Reply: "Built it.", DelayMs: 800, Write: &pitest.Write{Path: "new.txt", Text: "new\n"}})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the builder on T-1", func() bool { return f.BusyWith()["builder-1"] == "T-1" })
	if err := f.SetItemState("T-1", "done"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the builder let go", func() bool { return f.BusyWith()["builder-1"] == "" })
	to, err := f.Reply("T-1", "go on after all", nil, false)
	if err != nil || to != "lead" {
		t.Fatalf("Reply = %q, %v", to, err)
	}
	waitFor(t, "T-1 open again", func() bool { return item(t, f, "T-1").State != "done" })
}
