package web

import (
	"regexp"
	"strings"
	"testing"
)

// In a narrow window the team column is one row, and what the stylesheet hides
// there must stay hidden: an inline display would win over the rule.
func TestTheNarrowTeamRowHidesWhatItsRuleNames(t *testing.T) {
	src := pageScript(t)
	css := string(page)
	at := strings.Index(css, "@media (max-width: 1475px){")
	if at < 0 {
		t.Fatal("no rule for windows of 1475px and narrower")
	}
	rule := regexp.MustCompile(`(?m)^([^{}\n]*\.tm-parts[^{}\n]*)\{display:none\}`).FindStringSubmatch(css[at:])
	if rule == nil {
		t.Fatal("the narrow rule does not hide the member's list")
	}
	// Above 1475px the list's layout comes from the stylesheet, ahead of the rule.
	if !strings.Contains(css[:at], "\n.tm-parts{display:flex;flex-direction:column") {
		t.Error("the member's list has no layout of its own ahead of the narrow rule")
	}
	js := treeJS + fn(t, src, "teamPane") + fn(t, src, "seatParts") + fn(t, src, "liveBox") + fn(t, src, "doneToday") + `
const PARTS_SHOWN = 6, S = { mode: 'chat', fac: {}, feeds: {}, partsAll: false };
const mem = { name: 'builder', displayName: 'Builder' };
const members = () => [], lead = () => 'lead', seatRow = () => null, openSettings = () => {};
const memberLook = () => ({ list: 'Builds', color: 'red' }), tokensText = String, pickMember = () => {};
const liveSeat = () => ({ mem, copy: { name: 'builder-1', displayName: 'Builder' } });
const lineOrder = (x) => x, slOf = () => ['At work'], waitsOnYou = () => false, curOpenId = () => '', openItem = () => {}, render = () => {};
const itemsOf = (name) => name === 'builder' ? [1, 2, 3, 4, 5, 6, 7].map((n) => ({ id: 'T-' + n, member: name, title: 'Part ' + n })) : [];
const pane = teamPane(mem);
const out = ` + "`" + rule[1] + "`" + `.split(',').map((sel) => {
  const found = sel === '.tm h2' ? all(pane, (n) => n.tag === 'h2') : all(pane, (n) => String(n.props.class || '').split(' ').includes(sel.slice(1)));
  if (!found.length) return sel + ': nothing to hide';
  return found.filter((n) => /(^|;)\s*display\s*:/.test(n.props.style || '')).map((n) => sel + ': inline display on ' + n.tag + ' "' + text(n).slice(0, 30) + '"').join('; ');
});
console.log(out.filter(Boolean).join('; ') || 'ok');
`
	if got := node(t, js); got != "ok" {
		t.Error(got)
	}
}
