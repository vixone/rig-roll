package web

import "testing"

// The page's side of a member whose chat is compacted when full: where the
// mark stands, which of the two it names, and the words under a member whose
// model is too small.
func TestThePageSaysWhichComesWhenAChatIsFull(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "fullPoint") + fn(t, src, "freshWords") + fn(t, src, "freshNever") + fn(t, src, "tokensText") + fn(t, src, "ctxColor") + fn(t, src, "anHand") + `
const S = { models: [{ provider: 'a', id: 'big', contextWindow: 1000000 }, { provider: 'a', id: 'small', contextWindow: 200000 }] };
const mem = (model, when, at, tokens, window) => ({ name: 'b', model, whenFull: when, handoverTokens: at, context: { tokens, window } });
const point = (m) => { const p = fullPoint(m, m.context.window); return [p.at, p.compact ? 'compaction' : 'fresh', p.early].join(' '); };
console.log([mem('a/big', 'fresh', 175000, 0, 1000000), mem('a/big', 'compact', 367000, 0, 1000000),
  mem('a/small', 'compact', 367000, 0, 200000), mem('a/small', 'fresh', 190000, 0, 200000), mem('a/small', 'compact', 0, 0, 200000),
  mem('a/big', 'compact', 367000, 0, 0)].map(point).join('|'));
console.log(freshNever(mem('a/small', 'compact', 367000)));
console.log([freshNever(mem('a/big', 'compact', 367000)), freshNever(mem('a/small', 'compact', 183616))].join('') === '');
console.log([freshWords(367000, 'compact'), freshWords(175000, 'fresh'), freshWords(0, 'compact')].join('|'));
console.log([100000, 300000, 367000].map((n) => ctxColor(mem('a/big', 'compact', 367000, n, 1000000))).join('|'));
const members = () => [mem('a/big', 'compact', 367000), Object.assign(mem('a/big', 'fresh', 175000), { name: 'f' })];
let seat = 'b'; const an = () => ({ seat });
console.log(anHand() + ' ' + (seat = 'f', anHand()));
`
	want := "175000 fresh false|367000 compaction false|183616 compaction true|183616 compaction true|0 compaction false|367000 compaction false\n" +
		"This model holds 200k tokens, so Pi compacts the chat earlier, at about 184k.\n" +
		"true\n" +
		"Compact at 367k|Fresh at 175k|Never\n" +
		"var(--soft)|var(--you)|var(--bad)\n" +
		"0 175000"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The chat's bar and the More menu name what comes, and a compaction is never
// called a fresh start.
func TestTheChatBarSaysCompaction(t *testing.T) {
	src := pageScript(t)
	got := node(t, panelJS(t)+fn(t, src, "moreEntries")+fn(t, src, "ctxActs")+`
const m = Object.assign({}, BUILDER, { whenFull: 'compact', handoverTokens: 367000 });
const bar = ctxMeter(m);
console.log(text(bar));
console.log(labelled(bar, /^Context/)[0].props['aria-label']);
console.log(text(ctxMeter(BUILDER)));
for (const who of [m, BUILDER]) console.log(moreEntries(who, true, who.copies[0]).filter((e) => e.label === 'Compact' || e.label === 'Fresh start').map((e) => e.label + ' [' + e.small + ']').join(' '));
`)
	want := "12k of 1M · compacts at 367k\n" +
		"Context 12k of 1M tokens; compaction at 367k\n" +
		"12k of 1M · fresh at 175k\n" +
		"Compact [by itself at 367k] Fresh start []\n" +
		"Compact [] Fresh start [by itself at 175k]"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
