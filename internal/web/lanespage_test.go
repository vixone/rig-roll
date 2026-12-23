package web

import (
	"regexp"
	"strings"
	"testing"
)

// The board of a team whose stages have names of their own: the page draws
// the lanes as the server lists them and folds the ones it marks.
func TestTheBoardDrawsAnyTeamsLanes(t *testing.T) {
	js := boardJS(t) + `
S.board = { lanes: [{ id: 'later', name: 'Later', kind: 'park', fold: true }, { id: 'cook', name: 'Cook', kind: 'work', role: 'chef', acts: 'The Chef' }, { id: 'taste', name: 'Taste', kind: 'work', role: 'critic', acts: 'The Critic' },
    { id: 'owner', name: 'Waiting on you', kind: 'ask', acts: 'You' }, { id: 'eaten', name: 'Eaten', kind: 'end', fold: true }],
  tasks: Array.from({ length: 35 }, (_, i) => ({ id: 'T-' + (i + 10), title: 'x', lane: 'eaten', owner: 'Merged', since: '', mayGo: [] }))
    .concat([{ id: 'T-1', title: 'Soup', lane: 'cook', owner: 'Chef-1', ownerRole: 'chef', since: '', mayGo: ['taste', 'owner'] }]) };
const v = () => boardView({ name: 'lead' }, {});
console.log(all(v(), (n) => n.tag === 'section').map((s) => s.props['aria-label'] + (s.props.style.includes('44px') ? ' folded' : '')).join(', '));
console.log(all(find(v(), (n) => n.tag === 'select'), (n) => n.tag === 'option').map(text).join(', '));
S.boardUnfold.eaten = true;
console.log(all(byData(v(), 'lane', 'eaten'), (n) => n.tag === 'article').length);
`
	want := "Later folded, Cook, Taste, Waiting on you, Eaten folded\nMove to, Taste, Waiting on you\n30"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// No lane of a team's own is named in the page.
func TestThePageHoldsNoListOfLanes(t *testing.T) {
	src := pageScript(t)
	if m := regexp.MustCompile(`['"](planning|reviewing|understand|investigate)['"]`).FindString(src); m != "" || strings.Contains(src, "BOARD_RAILS") {
		t.Errorf("the page names lanes itself: %s", m)
	}
}
