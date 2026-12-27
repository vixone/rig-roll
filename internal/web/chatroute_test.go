package web

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"rigroll/internal/chat/telegram/standin"
	"rigroll/internal/pirun/pitest"
)

// With two real teams, neither a message nor a task starts anything before
// the owner taps its team.
func TestNothingStartsBeforeAPhoneMessageHasATeam(t *testing.T) {
	e := withPhone(t)
	prompts := pitest.Use(t)
	alpha, beta := e.create("Alpha"), e.create("Beta")
	e.api("PUT", "/api/chat/token", map[string]string{"token": secretToken})
	_, st, _ := e.api("POST", "/api/chat/code", nil)
	e.tg.Say(standin.From{Text: "/start " + st.Code})
	e.until("the pairing", func() bool { return len(e.tg.Sent()) == 1 })
	ask := func(n int, text string) standin.Sent {
		e.tg.Say(standin.From{Text: text})
		e.until("the question", func() bool { return len(e.tg.Sent()) == n })
		q := e.tg.Sent()[n-1]
		if !strings.HasPrefix(q.Text, "Which team?") || strings.Join(q.Labels, ",") != "Alpha,Beta" {
			t.Fatalf("question: %+v", q)
		}
		return q
	}
	said, task := ask(2, "count the pages"), ask(3, "/task Sort the pages")
	// The bot answers /help after both, so both are read and handled.
	e.tg.Say(standin.From{Text: "/help"})
	e.until("the list", func() bool { return len(e.tg.Sent()) == 4 })
	if b, _ := os.ReadFile(prompts); strings.Contains(string(b), `"type":"prompt"`) {
		t.Fatalf("a member's turn started before the tap: %s", b)
	}
	for _, id := range []string{alpha, beta} {
		if f := e.hub.Factory(id); len(f.Items()) != 0 {
			t.Fatalf("a task before the tap: %+v", f.Items())
		}
	}

	e.tg.Press(standin.From{}, task.ID, task.Buttons[1])
	e.until("the task", func() bool { return len(e.hub.Factory(beta).Items()) == 1 })
	e.tg.Press(standin.From{}, said.ID, said.Buttons[1])
	e.until("the Lead's turn", func() bool {
		b, _ := os.ReadFile(prompts)
		return strings.Contains(string(b), "count the pages")
	})
	if n := len(e.hub.Factory(alpha).Items()); n != 0 {
		t.Fatalf("alpha has %d tasks", n)
	}
}

// The Phone window says where a message goes: the only team, the pinned one,
// or by the rules.
func TestThePhoneWindowSaysWhereAMessageGoes(t *testing.T) {
	src := pageScript(t)
	js := `
function h(tag, props, ...kids) {
  const flat = (x) => Array.isArray(x) ? x.map(flat).join('') : x == null || x === false ? '' : String(x);
  return flat(kids);
}
const SET_FIELD = '', S = {};
function closePhone() {}
function phoneAwake() {} // the keep-awake switch, not what this test reads
` + fn(t, src, "tmeLink") + fn(t, src, "webLink") + fn(t, src, "phoneReports") + fn(t, src, "para") + fn(t, src, "viewPhone") + `
const view = (p) => { S.phone = { set: true, paired: true, bot: 'my_bot', ...p }; return viewPhone(); };
console.log(JSON.stringify({ one: view({ teams: 1, team: 'Shop' }), pinned: view({ teams: 2, team: 'Shop' }), free: view({ teams: 2 }) }));
`
	var got map[string]string
	if err := json.Unmarshal([]byte(node(t, js)), &got); err != nil {
		t.Fatal(err)
	}
	for state, want := range map[string]string{"one": "goes to the Lead of Shop", "pinned": "You chose Shop with /team", "free": "the bot asks which team"} {
		if !strings.Contains(got[state], want) {
			t.Errorf("%s lacks %q: %s", state, want, got[state])
		}
	}
	for state, not := range map[string]string{"one": "/team", "pinned": "to keep to one team", "free": "You chose"} {
		if strings.Contains(got[state], not) {
			t.Errorf("%s says %q: %s", state, not, got[state])
		}
	}
}
