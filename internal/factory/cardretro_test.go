package factory

// A retro's card asks for the change itself (T-388), with the proposal of
// D-447.

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestARetroCardAsksForTheChangeItself(t *testing.T) {
	const title = "Hub: the study is out of hub's history"
	text := "The study of rig-roll's architecture (T-321) was merged into hub.\n\nWhen this is done:\n- hub has a history without the folder architecture/."
	shows := "The study T-321 was merged into hub on Dec 27 although its request says never, because the project is public: 809 files, about 102,000 lines, 21 files that name your home folder. Your Yes is also your word that hub's history may be rewritten."
	of := func(words map[string]string, change map[string]any) string {
		p := map[string]any{"shows": shows, "figure": "files a push would publish, from 809 to 0", "change": change}
		for k, v := range words {
			p[k] = v
		}
		b, _ := json.Marshal(p)
		return string(b)
	}
	task := map[string]any{"type": "task", "title": title, "text": text}
	long := strings.Repeat("far too many words ", 30)
	f, _, _ := retroRig(t, retroReply("",
		of(map[string]string{"question": "Take the study out of hub's history?", "why": "A private study is in hub, and the next push would publish it.",
			"yes": "A task for it goes in the Backlog.", "no": "The study stays, and hub is not pushed.",
			"risk": "You allow hub's history to be rewritten"}, task),
		of(nil, task),
		of(map[string]string{"question": long, "why": long, "yes": long, "no": long, "risk": "It is risky."},
			map[string]any{"type": "rule", "member": "builder", "text": strings.Repeat("Check it. ", 500)})))
	addMerged(f, 1, 2)
	if _, err := f.RetroNow(); err != nil {
		t.Fatal(err)
	}
	var cards []*Decision
	waitFor(t, "three cards", func() bool { cards = retroCards(f); return len(cards) == 3 })
	for _, d := range cards {
		for _, p := range []struct {
			text string
			most int
		}{{d.Question, questionMost}, {d.Why, whyMost}, {d.Yes, answerMost}, {d.No, answerMost}} {
			if n := utf8.RuneCountInString(p.text); n == 0 || n > p.most {
				t.Errorf("%s: %d characters of %d: %q", d.ID, n, p.most, p.text)
			}
		}
		if strings.HasPrefix(d.Question, "File the task") {
			t.Errorf("%s asks for the filing: %q", d.ID, d.Question)
		}
	}
	byQuestion := func(start string) *Decision {
		for _, d := range cards {
			if strings.HasPrefix(d.Question, start) {
				return d
			}
		}
		t.Fatalf("no card asks %q: %+v", start, cards)
		return nil
	}
	d := byQuestion("Take the study out of hub's history?")
	if !strings.HasPrefix(d.Yes, "You allow hub's history to be rewritten. ") {
		t.Errorf("Yes does not name the risk first: %q", d.Yes)
	}
	// The task's text is a detail only.
	if strings.Contains(d.Question+d.Why+d.Yes+d.No, "The study of rig-roll's architecture") || !strings.Contains(strings.Join(d.Evidence, "\n"), text) {
		t.Errorf("the task's text: %+v", d)
	}
	// Without the Lead's words rig-roll fills each part in.
	d = byQuestion("Make this change: the study is out of hub's history?")
	if !strings.HasPrefix(d.Why, "A retro found: The study T-321") || !strings.HasPrefix(d.Yes, "A task for this goes in the Backlog") || !strings.HasPrefix(d.No, "Nothing changes") {
		t.Errorf("filled in: %+v", d)
	}
	// A long answer and a long rule are cut, and the proposal is kept.
	d = byQuestion("far too many words")
	if !strings.HasPrefix(d.Yes, "It is risky. ") || d.Action != "rule" {
		t.Errorf("cut: %+v", d)
	}
}
