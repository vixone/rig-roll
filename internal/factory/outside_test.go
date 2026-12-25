package factory

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func leadGot(log, words string) int {
	b, _ := os.ReadFile(log)
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, `"prompt"`) && strings.Contains(l, words) {
			n++
		}
	}
	return n
}

func replies(t *testing.T, f *Factory, n int) []OutsideReply {
	t.Helper()
	waitFor(t, "the Lead's answer", func() bool { return len(f.OutsideReplies()) >= n })
	return f.OutsideReplies()
}

func TestSayOutsideReachesTheLeadOnceAndKeepsItsAnswer(t *testing.T) {
	log := pitest.Use(t, pitest.Rule{Match: "how is it going", Reply: "All is well."})
	dir := project(t, linear, "lead:foreman", "analyst:spec", "builder:implement")
	f := open(t, dir)
	if waits, err := f.SayOutside("how is it going", "7:1:1"); err != nil || waits {
		t.Fatalf("say: waits %v, %v", waits, err)
	}
	got := replies(t, f, 1)
	if got[0] != (OutsideReply{Ref: "7:1:1", Text: "All is well."}) {
		t.Fatalf("reply: %+v", got)
	}
	var you []Event
	for _, e := range f.Since(0) {
		if e.Kind == "you" {
			you = append(you, e)
		}
	}
	if len(you) != 1 || you[0].Via != "phone" || you[0].Text != "how is it going" || you[0].Member != f.Lead() {
		t.Fatalf("the page's line: %+v", you)
	}
	if n := len(f.Items()); n != 0 {
		t.Fatalf("%d tasks were made", n)
	}

	// Handed in again, after a restart too: taken once.
	f.Close()
	f = open(t, dir)
	if _, err := f.SayOutside("how is it going", "7:1:1"); err != nil {
		t.Fatal(err)
	}
	if n := leadGot(log, "how is it going"); n != 1 {
		t.Fatalf("the Lead was given it %d times", n)
	}
	if got := f.OutsideReplies(); len(got) != 1 {
		t.Fatalf("the answer is kept until it is sent: %+v", got)
	}
	if err := f.OutsideSent("7:1:1"); err != nil {
		t.Fatal(err)
	}
	if got := f.OutsideReplies(); len(got) != 0 {
		t.Fatalf("after it was sent: %+v", got)
	}
}

func TestSayOutsideAcrossARestartInTheLeadsTurn(t *testing.T) {
	gate := pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: "slow one", Reply: "Done now.", Until: gate.File}, pitest.Rule{Match: "second", Reply: "Second answered."})
	dir := project(t, linear, "lead:foreman", "analyst:spec", "builder:implement")
	f := open(t, dir)
	if _, err := f.SayOutside("slow one", "7:1:1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the turn to run", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.st.LeadQueue) == 1 && f.st.LeadQueue[0].Running
	})
	if waits, err := f.SayOutside("second", "7:1:2"); err != nil || !waits {
		t.Fatalf("a busy Lead: waits %v, %v", waits, err)
	}
	f.Close()
	if _, err := f.SayOutside("too late", "7:1:3"); err == nil {
		t.Fatal("a stopping team took a message and would drop it")
	}
	gate.Open()
	f = open(t, dir)
	got := replies(t, f, 2)
	if got[0].Text != "Done now." || got[1].Text != "Second answered." {
		t.Fatalf("replies: %+v", got)
	}
}

func TestSayOutsideTellsWhenTheLeadGaveNoAnswer(t *testing.T) {
	pitest.Use(t, pitest.Rule{Match: "break", Fail: "the model is down"})
	f := open(t, project(t, linear, "lead:foreman", "analyst:spec", "builder:implement"))
	if _, err := f.SayOutside("break", "7:1:1"); err != nil {
		t.Fatal(err)
	}
	if got := replies(t, f, 1); !got[0].Failed || got[0].Text != "" {
		t.Fatalf("reply: %+v", got)
	}
}
