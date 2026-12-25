package web

import (
	"regexp"
	"testing"
)

// S4: an amber age says its lane's limit in hours or days, not in minutes.
func TestS4AnAmberAgeNamesItsLimit(t *testing.T) {
	js := boardJS(t) + `
for (const [late, since] of [[45, '2026-12-22T11:10:00Z'], [1440, '2026-12-21T09:00:00Z'], [4320, '2026-12-18T12:00:00Z'], [4320, '2026-12-20T12:00:00Z'], [0, '2026-10-01T12:00:00Z']]) {
  const card = boardCard({ id: 'T-1', title: 'Old', lane: 'x', owner: 'rig-roll', since, mayGo: [] }, NOW, late);
  const age = find(card, (n) => /bage/.test(n.props.class || '')), line = find(card, (n) => n.props.class === 'blate');
  console.log([age.props.class, age.props.title || '-', line ? text(line) : '-'].join(' | '));
}
`
	want := `bage late | Past 45 min in this lane | 50 min here, past 45 min
bage late | Past 24 h in this lane | 27 h here, past 24 h
bage late | Past 3 days in this lane | 4 days here, past 3 days
bage | - | -
bage | - | -`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// S7: a Backlog card says how old its text is and what was merged since.
func TestS7ABacklogCardSaysHowOldItsTextIs(t *testing.T) {
	js := boardJS(t) + `
for (const x of [{ written: '2026-11-11T12:00:00Z', merges: 12 }, { written: '2026-11-11T12:00:00Z', merges: 1 }, { written: '2026-12-22T09:00:00Z' }, { written: '2026-12-22T12:00:00Z' }, {}]) {
  const line = find(boardCard({ id: 'T-1', title: 'Idea', lane: 'backlog', owner: 'You', since: '2026-12-22T11:10:00Z', mayGo: [], ...x }, NOW, 0), (n) => /bwritten/.test(n.props.class || ''));
  console.log(line ? text(line) : '-');
}
`
	want := "Written 41 days ago, 12 merges since\nWritten 41 days ago, 1 merge since\nWritten 3 h ago\nWritten just now\n-"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// S4: the top bar's count shows the server's words and opens the board.
func TestS4TheTopBarCountOpensTheBoard(t *testing.T) {
	js := signJS + regexp.MustCompile(`(?m)^const SIGN = .*$`).FindString(pageScript(t)) + `
let mode = ''; function setMode(m) { mode = m; }
` + fn(t, pageScript(t), "lateSign") + `
const b = lateSign({ lateLine: '3 tasks waited on you over 7 days' });
b.onclick();
console.log(b.text + ' ' + mode + ' ' + lateSign({}));
`
	if got := node(t, js); got != "3 tasks waited on you over 7 days board null" {
		t.Fatalf("got %s", got)
	}
}

// S5: the card of a team with no Lead has its own heading.
func TestS5TheCardAboutOldTasksHasItsHeading(t *testing.T) {
	if got := node(t, fn(t, pageScript(t), "decHead")+`console.log(decHead({ kind: 'look' }, true, (x) => x));`); got != "Old tasks, for you to decide" {
		t.Fatalf("got %s", got)
	}
}
