package web

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestThePhoneWindowLinksToTelegram: the steps link to BotFather and to the
// owner's bot, the code travels in the bot's link only while it is shown, and
// no link holds the token.
func TestThePhoneWindowLinksToTelegram(t *testing.T) {
	src := pageScript(t)
	js := `
function h(tag, props, ...kids) {
  const a = Object.keys(props || {}).filter((k) => ['id', 'href', 'target', 'rel'].includes(k)).map((k) => ' ' + k + '="' + props[k] + '"').join('');
  const flat = (x) => Array.isArray(x) ? x.map(flat).join('') : x == null || x === false ? '' : String(x);
  return '<' + tag + a + '>' + flat(kids) + '</' + tag + '>';
}
const SET_FIELD = '', S = { phoneToken: 'SECRET' };
` + fn(t, src, "phoneAwake") + `
function closePhone() {}
` + fn(t, src, "tmeLink") + fn(t, src, "webLink") + fn(t, src, "phoneReports") + fn(t, src, "para") + fn(t, src, "viewPhone") + `
const view = (p) => { S.phone = p; return viewPhone(); };
console.log(JSON.stringify({
  none: view({}),
  noCode: view({ set: true, bot: 'my_bot' }),
  spent: view({ set: true, bot: 'my_bot', spent: 'old' }),
  code: view({ set: true, bot: 'my_bot', code: '012345', until: '2026-12-25T10:00:00Z' }),
}));
`
	var got map[string]string
	if err := json.Unmarshal([]byte(node(t, js)), &got); err != nil {
		t.Fatal(err)
	}
	a := func(id, href string) string {
		return `<a id="` + id + `" href="` + href + `" target="_blank" rel="noopener noreferrer">`
	}
	const web, signIn = "https://web.telegram.org/k/#?tgaddr=tg%3A%2F%2Fresolve%3Fdomain%3D", "Link Desktop Device"
	bot := a("phone-botlink-web", web+"my_bot")
	for state, want := range map[string][]string{
		"none": {a("phone-botfather", "https://t.me/BotFather"), a("phone-botfather-web", web+"BotFather"), signIn, "already",
			"on this computer", "check mark", "press Start", "/newbot", `ends in "bot"`, "123456789:AA"},
		"noCode": {a("phone-botlink", "https://t.me/my_bot"), bot, signIn, "is saved. One step is left", "Telegram account", "Show a code"},
		"spent":  {a("phone-botlink", "https://t.me/my_bot"), bot, "Show a new code"},
		"code": {a("phone-botlink", "https://t.me/my_bot?start=012345"), a("phone-botlink-web", web+"my_bot%26start%3D012345"), signIn, "Telegram account", "nothing to type",
			"six digits below in the bot's chat: an ordinary message with nothing else", "no pair button"},
	} {
		for _, w := range want {
			if !strings.Contains(strings.ToLower(got[state]), strings.ToLower(w)) {
				t.Errorf("%s lacks %q:\n%s", state, w, got[state])
			}
		}
		if strings.Contains(got[state], "SECRET") {
			t.Errorf("%s holds the token:\n%s", state, got[state])
		}
	}
}

// TestThePhoneButtonSaysWhatIsLeft: grey with no bot, warm while the bot is
// not paired, green once it is, red on a problem.
func TestThePhoneButtonSaysWhatIsLeft(t *testing.T) {
	src := pageScript(t)
	js := `
` + treeJS + `
function openPhone() {}
const S = {};
` + fn(t, src, "phoneButton") + `
const show = (p) => { S.phone = p; const b = phoneButton(); return [all(b, (n) => /background: /.test(n.props.style || ''))[0].props.style.split('background: ')[1], b.kids.map(text).join(': '), b.props.title].join(' | '); };
console.log(JSON.stringify([show({}), show({ set: true }), show({ set: true, paired: true }),
  show({ set: true, problem: 'Telegram refused it.' }), show({ set: true, paired: true, problem: 'Telegram refused it.' })]));
`
	var got []string
	if err := json.Unmarshal([]byte(node(t, js)), &got); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"var(--mute) | Phone: not set up | Talk to a team's Lead from your phone",
		"var(--you) | Phone: not paired yet | One step is left: pair it with your Telegram account",
		"var(--ok) | Phone: paired | A phone is paired",
		"var(--bad) | Phone: problem | Telegram refused it.",
		"var(--bad) | Phone: problem | Telegram refused it.",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
