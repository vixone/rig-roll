package chat_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram"
	"rigroll/internal/chat/telegram/standin"
)

const restLine = "The rest is on the card in rig-roll on your computer."

// formatting gives each entity of a message, in the order they begin, as its
// type and the words it is on, found by counting in UTF-16 units as Telegram
// does.
func formatting(m standin.Sent) (out []string) {
	u := utf16.Encode([]rune(m.Text))
	slices.SortStableFunc(m.Entities, func(a, b standin.Entity) int { return a.Offset - b.Offset })
	for _, e := range m.Entities {
		out = append(out, e.Type+":"+string(utf16.Decode(u[e.Offset:e.Offset+e.Length])))
	}
	return out
}

// untapped is how many units of a message show without a tap.
func untapped(m standin.Sent) int {
	n := len(utf16.Encode([]rune(m.Text)))
	for _, e := range m.Entities {
		if e.Type == "expandable_blockquote" {
			n -= e.Length
		}
	}
	return n
}

func TestACardIsOneMessageWithItsPartsInOrder(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.hub.raise(chat.Card{ID: "D-1", Task: "T-3 Add a parser", Kind: "Merge", Question: "Merge **T-3**?",
		Why: "The review\npassed.", Yes: "It goes into `main`.", No: "It stays on its branch.",
		Facts: []string{"The check passed: `go test`.", "**2 of 2** criteria met."}, Words: true})
	m := r.card("Merge T-3?")
	want := "Alpha · Merge\nT-3 Add a parser\n\nMerge T-3?\n\nWhy: The review passed.\nYes: It goes into main.\nNo: It stays on its branch.\n\nOr reply to this message with your own words."
	details := "- The check passed: go test.\n- 2 of 2 criteria met."
	if m.Text != want+"\n\n"+details || !slices.Equal(m.Labels, []string{"Yes", "No"}) {
		t.Fatalf("card: %q %q", m.Text, m.Labels)
	}
	// Code inside a quote is not allowed there.
	wantMarks := []string{"bold:Alpha · Merge", "bold:Merge T-3?", "bold:T-3", "code:main", "expandable_blockquote:" + details, "bold:2 of 2"}
	if got := formatting(m); !slices.Equal(got, wantMarks) {
		t.Fatalf("formatting: %q", got)
	}

	r.hub.raise(chat.Card{ID: "D-2", Kind: "Question from Builder", Question: "Which library?", Facts: []string{"Two fit."}})
	m = r.card("Which library?")
	if m.Text != "Alpha · Question from Builder\n\nWhich library?\n\n- Two fit." {
		t.Fatalf("card: %q", m.Text)
	}
	r.hub.raise(chat.Card{ID: "D-3", Question: "Go on?"})
	if m = r.card("Go on?"); m.Text != "Alpha\n\nGo on?" || len(m.Entities) != 2 {
		t.Fatalf("card: %q %q", m.Text, formatting(m))
	}
}

func TestACardWithLongFactsIsStillOneMessage(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	long := strings.Repeat("A very **long** fact of the card. 🙂 ", 400)
	r.hub.raise(chat.Card{ID: "D-1", Kind: "Retro proposal", Question: "Adopt the rule?", Facts: []string{long, long}})
	m := r.card("Adopt the rule?")
	r.read()
	n := len(utf16.Encode([]rune(m.Text)))
	if r.count("Adopt the rule?") != 1 || r.count("fact of the card") != 1 || n > 4096 || n < 3000 {
		t.Fatalf("%d units, %d messages", n, len(r.tg.Sent()))
	}
	if !strings.HasSuffix(m.Text, "\n"+restLine) || untapped(m) > 500 || !slices.Equal(m.Buttons, []string{"yes", "no"}) {
		t.Fatalf("card: …%q", m.Text[len(m.Text)-200:])
	}
}

func TestWhatShowsOfACardStaysShort(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.hub.refuse = map[string]error{"D-1": chat.ErrCheckFailed}
	long := func(word string) string { return strings.Repeat(word+" 🙂 ", 60) + "the end of " + word }
	r.hub.raise(chat.Card{ID: "D-1", Team: "alpha", TeamName: long("team"), Task: "T-3 " + long("task"), Kind: "Merge",
		Question: long("question"), Why: long("why"), Yes: long("yes"), No: "Nothing changes.", Words: true, Facts: []string{"A fact."}})
	m := r.card("Why: why")
	if n := untapped(m); n > 468 || n < 400 {
		t.Fatalf("%d units show: %q", n, m.Text)
	}
	// A short field is whole, a long one cut, and it stands in full first
	// in the details.
	has(t, m.Text, "No: Nothing changes.\n", "…\nYes: ", "Or reply to this message", "the end of question", "Why: why 🙂", "the end of why", "the end of yes", "- A fact.")
	all := formatting(m)
	quote := all[len(all)-1]
	if !strings.HasPrefix(quote, "expandable_blockquote:question 🙂") || strings.Index(quote, "the end of yes") > strings.Index(quote, "- A fact.") {
		t.Fatalf("details: %.100q", quote)
	}

	r.tg.Press(standin.From{}, m.ID, "yes")
	asked := r.shows(m.ID, "The check failed. Merge anyway?", "merge", "cancel")
	if n := untapped(asked); n > 500 {
		t.Fatalf("%d units show: %q", n, asked.Text)
	}
	r.tg.Press(standin.From{}, m.ID, "merge")
	end := r.shows(m.ID, "You answered: yes.")
	if untapped(end) > 500 || len(end.Entities) != 2 || strings.Contains(end.Text, "Why:") || strings.Contains(end.Text, "A fact") {
		t.Fatalf("settled: %q %q", end.Text, formatting(end))
	}
	has(t, end.Text, "team 🙂", "T-3 task", "question 🙂", "\n\nYou answered: yes.")
}

func TestASettledCardKeepsItsHeadAndQuestion(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.hub.raise(chat.Card{ID: "D-1", Task: "T-3 Add a parser", Kind: "Merge", Question: "Merge it?", Why: "Done.", Facts: []string{"A fact."}, Words: true})
	m := r.card("Merge it?")
	r.hub.close("D-1", "Closed, not answered: the task was stopped.")
	end := r.shows(m.ID, "Closed, not answered")
	if end.Text != "Alpha · Merge\nT-3 Add a parser\n\nMerge it?\n\nClosed, not answered: the task was stopped." {
		t.Fatalf("settled: %q", end.Text)
	}
	if got := formatting(end); !slices.Equal(got, []string{"bold:Alpha · Merge", "bold:Merge it?"}) {
		t.Fatalf("formatting: %q", got)
	}
}

func TestTheLeadsAnswersAndReportsAreFormatted(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.tg.Say(standin.From{Text: "hello"})
	waitFor(t, "the message", func() bool { return len(r.hub.got()) == 1 })
	n := len(r.tg.Sent())
	r.hub.answer("alpha", 0, chat.Reply{Text: "## Done 🙂\n**🙂 use `x` now**\n- a * b <i>"})
	r.sent(n + 1)
	m := r.tg.Sent()[n]
	if m.Text != "Done 🙂\n🙂 use x now\n- a * b <i>" {
		t.Fatalf("answer: %q", m.Text)
	}
	// Telegram takes no bold around code: it is cut around it.
	if got := formatting(m); !slices.Equal(got, []string{"bold:Done 🙂", "bold:🙂 use ", "code:x", "bold: now"}) {
		t.Fatalf("formatting: %q", got)
	}

	// A long answer keeps its formatting in each piece.
	r.tg.Say(standin.From{Text: "again"})
	waitFor(t, "the message", func() bool { return len(r.hub.got()) == 2 })
	n = len(r.tg.Sent())
	r.hub.answer("alpha", 1, chat.Reply{Text: strings.Repeat("**🙂word** ", 700) + "\n```\ncode here\n```"})
	r.sent(n + 2)
	r.read()
	sent := r.tg.Sent()[n : len(r.tg.Sent())-1]
	bold := 0
	for _, m := range sent {
		for _, f := range formatting(m) {
			if f == "bold:🙂word" {
				bold++
			}
		}
		if strings.Contains(m.Text, "*") {
			t.Fatalf("a sign is left: %.100q", m.Text)
		}
	}
	last := formatting(sent[len(sent)-1])
	if len(sent) != 2 || bold != 700 || last[len(last)-1] != "pre:code here" {
		t.Fatalf("%d pieces, %d bold, %q", len(sent), bold, last[len(last)-1])
	}

	n = len(r.tg.Sent())
	x := news("done")
	x.Send, x.Phone, x.Report, x.Result = false, true, "**Found** `three`.", ""
	r.hub.tell(x)
	r.sent(n + 1)
	m = r.tg.Sent()[n]
	if m.Text != "Alpha · Done\nT-3 Find offers\n\nFound three." || !slices.Equal(formatting(m), []string{"bold:Alpha · Done", "bold:Found", "code:three"}) {
		t.Fatalf("report: %q %q", m.Text, formatting(m))
	}
	n = len(r.tg.Sent())
	x = news("failed")
	x.Send, x.Schedule, x.When, x.Result = true, "Offers", "daily", "# Offers\n**one**"
	r.hub.tell(x)
	r.sent(n + 1)
	m = r.tg.Sent()[n]
	if !strings.HasSuffix(m.Text, "\n\nOffers\none") || !slices.Equal(formatting(m), []string{"bold:Offers", "bold:one"}) {
		t.Fatalf("result: %q %q", m.Text, formatting(m))
	}
}

// The stand-in refuses what Telegram would, so that the tests above mean
// something.
func TestTheStandInRefusesWhatTelegramWould(t *testing.T) {
	r := newRig(t, "Alpha")
	send := func(body map[string]any) int {
		body["chat_id"] = 1
		if body["text"] == nil {
			body["text"] = "ab🙂cd"
		}
		b, _ := json.Marshal(body)
		resp, err := http.Post(r.url+"/bot"+token+"/sendMessage", "application/json", strings.NewReader(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	at := func(kind string, offset, length int) standin.Entity {
		return standin.Entity{Type: kind, Offset: offset, Length: length}
	}
	for name, body := range map[string]map[string]any{
		"parse_mode":       {"parse_mode": "Markdown"},
		"unknown type":     {"entities": []standin.Entity{at("shout", 0, 1)}},
		"past the end":     {"entities": []standin.Entity{at("bold", 4, 3)}},
		"before the start": {"entities": []standin.Entity{at("bold", -1, 2)}},
		"empty":            {"entities": []standin.Entity{at("bold", 1, 0)}},
		"half a character": {"entities": []standin.Entity{at("bold", 3, 2)}},
		"bold on code":     {"entities": []standin.Entity{at("bold", 0, 2), at("code", 1, 1)}},
		"code in a quote":  {"entities": []standin.Entity{at("expandable_blockquote", 0, 6), at("code", 0, 1)}},
		"quote in a quote": {"entities": []standin.Entity{at("expandable_blockquote", 0, 6), at("expandable_blockquote", 0, 2)}},
		"crossing":         {"entities": []standin.Entity{at("bold", 0, 2), at("bold", 1, 2)}},
		"too long":         {"text": strings.Repeat("🙂", 2049)},
	} {
		if got := send(body); got != 400 {
			t.Errorf("%s: %d", name, got)
		}
	}
	if got := send(map[string]any{"entities": []standin.Entity{at("expandable_blockquote", 0, 6), at("bold", 2, 2)}}); got != 200 {
		t.Errorf("bold in a quote: %d", got)
	}
}

// A chat.json saved before cards had a layout: its cards and pieces have no
// formatting.
func TestWhatWasSavedWithoutFormattingIsSentRewrittenAndAnswered(t *testing.T) {
	r := newRig(t, "Alpha")
	r.pair()
	r.read()
	r.b.Close()
	chatID := r.tg.Sent()[0].Chat
	bot := telegram.New(r.url)
	// The messages that were on the phone already.
	old := func(text string, data ...string) int64 {
		var buttons []chat.Button
		for _, d := range data {
			buttons = append(buttons, chat.Button{Text: d, Data: d})
		}
		id, err := bot.Send(t.Context(), token, chatID, chat.Text{Text: text}, buttons)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := old("**Old** half 1")
	open := old("Old open", "yes", "no")
	ask := old("Old merge\n\nThe check failed. Merge anyway?", "merge", "cancel")

	r.hub.refuse = map[string]error{"D-3": chat.ErrCheckFailed}
	for _, id := range []string{"D-1", "D-2", "D-3"} {
		r.hub.raise(chat.Card{ID: id})
	}
	file := filepath.Join(r.home, "chat.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	card := func(id string, more map[string]any) map[string]any {
		more["team"], more["item"], more["id"] = "alpha", "", id
		return more
	}
	st["out"] = []any{map[string]any{"team": "alpha", "text": "An unsent **answer**"}}
	st["cards"] = []any{
		card("D-1", map[string]any{"out": []string{"**Old** half 2"}, "msgs": []int64{first}, "last": "**Old** half 1"}),
		card("D-2", map[string]any{"msgs": []int64{open}, "last": "Old open"}),
		card("D-3", map[string]any{"msgs": []int64{ask}, "last": "Old merge", "confirm": true}),
	}
	raw, _ = json.Marshal(st)
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r.start()

	answer := r.card("**Old** half 2")
	waitFor(t, "the answer", func() bool { return r.count("An unsent **answer**") == 1 })
	if len(answer.Entities) != 0 {
		t.Fatalf("sent: %+v", answer)
	}
	r.tg.Press(standin.From{}, answer.ID, "yes")
	r.shows(answer.ID, "**Old** half 2\n\nYou answered: yes.")
	r.tg.Press(standin.From{}, open, "no")
	r.shows(open, "Old open\n\nYou answered: no.")
	r.tg.Press(standin.From{}, ask, "cancel")
	r.shows(ask, "Old merge", "yes", "no")
	r.tg.Press(standin.From{}, ask, "yes")
	r.shows(ask, "Old merge\n\nThe check failed. Merge anyway?", "merge", "cancel")
	r.tg.Press(standin.From{}, ask, "merge")
	r.shows(ask, "Old merge\n\nYou answered: yes.")
	if got := r.hub.answers(); !slices.Equal(got, []string{"D-1 yes", "D-2 no", "D-3 yes (confirmed)"}) {
		t.Fatalf("answers: %q", got)
	}
}
