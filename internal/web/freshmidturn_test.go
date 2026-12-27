package web

import "testing"

// What was asked for and is still to come says so on its menu entry, which is
// off; a fresh start stays on while only a compaction is asked.
func TestAnAskedForEntrySaysSo(t *testing.T) {
	js := chatBarJS(t) + `
S.moreOpen = true;
const say = (asked) => itemsOf(draw(seat(1, { copies: [Object.assign({}, BUILDER.copies[0], { asked })] }))).filter((b) => /^(Compact|Fresh start)/.test(text(b))).map((b) => text(b.kids[0]) + (b.props['aria-disabled'] ? ' off' : '')).join(', ');
console.log(say(''));
console.log(say('compact'));
console.log(say('fresh'));
`
	want := "Compact, Fresh start\n" +
		"Compact asked off, Fresh start\n" +
		"Compact off, Fresh start asked off"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
