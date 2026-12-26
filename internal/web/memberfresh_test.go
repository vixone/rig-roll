package web

import (
	"strings"
	"testing"
)

// Settings, Members: each member has its own fresh start (T-281).

// The Lead sets a member's number, its own too, with team_seat and reads it
// in team_read; team_settings has no such number.
func TestTheLeadSetsAMembersFreshStart(t *testing.T) {
	e := startLead(t)
	e.lead("team_seat", map[string]any{"action": "set", "member": "lead", "handoverTokens": 90000, "reason": "a small model"})
	e.activity("The Lead changed Lead's settings (fresh start at 90000 tokens): a small model.")
	e.lead("team_seat", map[string]any{"action": "set", "member": "builder", "handoverTokens": 0, "reason": "never"})
	out := e.lead("team_read", map[string]any{})
	for _, want := range []string{`"handoverTokens":90000`, `"handoverTokens":0`, `"handoverTokens":175000`} {
		if !strings.Contains(out, want) {
			t.Errorf("team_read lacks %s: %s", want, out)
		}
	}
	e.refused("team_seat", map[string]any{"action": "set", "member": "builder", "handoverTokens": -1, "reason": "x"}, "Fresh start at is a number of tokens")
	e.refused("team_settings", map[string]any{"action": "set", "handoverTokens": 5, "reason": "x"}, "Say which setting to change.")
}

// The Fresh start window holds the member's own number and saves it to that
// member; a model whose window is at or below the number is said to never
// reach it.
func TestAMembersFreshStartFieldOnThePage(t *testing.T) {
	src := pageScript(t)
	got := node(t, tagJS+fn(t, src, "memberFresh")+fn(t, src, "freshNever")+fn(t, src, "cfgStep")+`
const S = { fid: 'f', models: [{ provider: 'a', id: 'small', contextWindow: 200000 }, { provider: 'a', id: 'big', contextWindow: 1000000 }] };
const tokensText = (n) => n / 1000 + 'k', render = () => {}, toast = () => {}, soon = (k, f) => f(), memberClose = () => {};
const saved = [], patchConfig = () => saved.push('config'), patchMember = async (n, p) => { saved.push(n + ' ' + JSON.stringify(p)); return true; };
let field; const numField = (o) => { field = o; return h('input'); };
const member = (model, at, context) => ({ name: 'builder', displayName: 'Builder', model, handoverTokens: at, context });
const warns = (...a) => freshNever(member(...a)).includes('will not come');
console.log([warns('a/small', 175000), warns('a/small', 200000), warns('a/small', 250000), warns('a/big', 250000), warns('a/small', 0),
  warns('a/unknown', 175000, { window: 128000 }), warns('a/unknown', 175000)].join(','));
console.log(freshNever(member('a/small', 250000)));
console.log(String(memberFresh(member('a/big', 175000))).split('<p>')[0]);
console.log(field.value + ' ' + field.label);
field.onCommit('90000');
console.log(saved.join(';'));
`)
	want := "false,true,true,false,false,true,false\n" +
		"This model holds 200k tokens, so the fresh start will not come. Pi's own compaction applies.\n" +
		`<div role="dialog" aria-label="Fresh start of Builder"><div><label for="mf-builder">Fresh start at</label><span><input></input><span>tokens</span></span></div>` + "\n" +
		"175000 Fresh start of Builder\n" +
		`builder {"handoverTokens":90000}`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The bar, the More menu and the Analytics seats each take the number of the
// member they show.
func TestThePageShowsEachMembersFreshStart(t *testing.T) {
	src := pageScript(t)
	for name, want := range map[string]string{
		"ctxColor":    "mem.handoverTokens",
		"ctxMeter":    "mem.handoverTokens",
		"moreEntries": "mem.handoverTokens",
		"anHand":      "x.name === an().seat",
		"anSeats":     "s.handoverTokens",
		"setMembers":  "memberFresh(m)",
	} {
		if !strings.Contains(fn(t, src, name), want) {
			t.Errorf("%s does not use %s", name, want)
		}
	}
	for _, gone := range []string{"S.fac.handoverTokens", "f.handoverTokens", "a.handoverTokens", "cfg-handover"} {
		if strings.Contains(src, gone) {
			t.Errorf("the page still has %q", gone)
		}
	}
	if work := fn(t, src, "setWork"); strings.Contains(work, "How sessions work") || strings.Contains(work, "Sessions and retros") {
		t.Error("How work runs still speaks of sessions")
	}
}
