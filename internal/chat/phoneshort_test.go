package chat_test

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram/standin"
)

// endRig sends one end at a time and gives the message of it.
func endRig(t *testing.T) func(chat.News) standin.Sent {
	r := newRig(t, "Alpha")
	r.pair()
	i := 0
	return func(n chat.News) standin.Sent {
		t.Helper()
		i++
		n.Phone, n.Key = true, strings.Repeat("k", i)
		before := len(r.tg.Sent())
		r.hub.tell(n)
		r.sent(before + 1)
		r.read() // one message and no second piece of it
		if got := len(r.tg.Sent()) - before; got != 2 {
			t.Fatalf("%d messages", got-1)
		}
		return r.tg.Sent()[before]
	}
}

func TestAnEndIsAFewLinesWithTheReportCollapsed(t *testing.T) {
	send := endRig(t)
	for _, c := range []struct {
		how, head, need string
		merged          bool
	}{
		{"done", "Alpha · Done and merged", "restart rig-roll.", true},
		{"done (not merged)", "Alpha · Done and not merged", "", false},
		{"failed", "Alpha · Failed", "look at the task in rig-roll.", false},
		{"stopped", "Alpha · Stopped", "", false},
		{"closed", "Alpha · Closed", "", false},
		{"done", "Alpha · Done", "", false},
	} {
		x := news(c.how)
		x.Merged, x.Sentence, x.Need, x.Report = c.merged, "The `start` page is fast.", c.need, "**Done:** cached.\nChecked: tests."
		m := send(x)
		want := c.head + "\nT-3 Find offers\n\nThe start page is fast."
		if c.need != "" {
			want += "\n\nYou need to: " + c.need
		}
		report := "Done: cached.\nChecked: tests."
		got := formatting(m)
		if m.Text != want+"\n\n"+report || untapped(m) != len(utf16.Encode([]rune(want+"\n\n"))) ||
			!slices.Equal(got, []string{"bold:" + c.head, "code:start", "expandable_blockquote:" + report, "bold:Done:"}) {
			t.Errorf("%s: %q %q", c.how, m.Text, got)
		}
	}
	// A reason that says it all has nothing under it.
	x := news("stopped")
	x.Sentence, x.Report = "Stopped by you.", ""
	if m := send(x); m.Text != "Alpha · Stopped\nT-3 Find offers\n\nStopped by you." {
		t.Errorf("stopped: %q", m.Text)
	}
}

func TestAnEndTooLongForOneMessageIsCutAtASentence(t *testing.T) {
	x := news("done")
	x.Sentence, x.Report = "It works.", strings.Repeat("This is one more sentence of 🙂 the report. It goes on", 200)
	m := endRig(t)(x)
	if n := len(utf16.Encode([]rune(m.Text))); n > 4096 || n < 3900 || !strings.HasSuffix(m.Text, "the report.\nThe rest is on the page.") {
		t.Fatalf("%d units: …%s", n, m.Text[len(m.Text)-80:])
	}
}

func TestAnEndWithoutASentenceShowsTheStartOfItsReport(t *testing.T) {
	send := endRig(t)
	x := news("done")
	x.Report = "## The end\n**What was done**\n" + strings.Repeat("The tests no longer fail, e.g. the slow one.\n", 2) + "Also:\n1. " + strings.Repeat("word ", 80) + "end."
	m := send(x)
	start := "Alpha · Done\nT-3 Find offers\n\nThe tests no longer fail, e.g. the slow one.\nThe tests no longer fail, e.g. the slow one."
	if visible := string(utf16.Decode(utf16.Encode([]rune(m.Text))[:untapped(m)])); visible != start+"\n\n" {
		t.Fatalf("shows: %q", visible)
	}
	if !strings.Contains(m.Text, "\n\nThe end\nWhat was done\n") {
		t.Fatalf("the whole report: %q", m.Text)
	}
	// A short one is said once.
	x.Report = "Found three."
	if m = send(x); m.Text != "Alpha · Done\nT-3 Find offers\n\nFound three." {
		t.Fatalf("short: %q", m.Text)
	}
}
