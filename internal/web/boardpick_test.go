package web

import (
	"regexp"
	"strings"
	"testing"
)

// pickJS is pickMember and the address cut from the page, with the three
// ways the owner chooses a member: a click on its row in the team, the
// number key and the switcher's member card.
func pickJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	tab := regexp.MustCompile(`onclick: (\(\) => pickMember\(m\.name, several \? name : undefined\)),`).FindStringSubmatch(fn(t, src, "seatRow"))
	if tab == nil {
		t.Fatal("the team's rows do not call pickMember")
	}
	key := regexp.MustCompile(`if \(k >= '1' && k <= '9' && ms\[Number\(k\) - 1\]\) pickMember\(ms\[Number\(k\) - 1\]\.name\);`).FindString(src)
	if key == "" {
		t.Fatal("the number keys do not call pickMember")
	}
	code := ""
	for _, name := range []string{"pickMember", "firstShown", "openHolds", "lineOrder", "address", "curOpenId", "viewSwitcher", "swPick", "shortModel", "money"} {
		code += fn(t, src, name)
	}
	return treeJS + code + `
let draws = 0, pushed = [], keep = false;
function render() { draws++; }
function promptKeep() { return keep; }
function itemsOf() { return []; }
function loadItem() {}
function loadPrompt() {}
function openFactory() { throw new Error('another team'); }
function goHome() {}
function homeAll() { return [TEAM]; }
function hubFactory(id) { return id === 'team' ? TEAM : null; }
function statusOf() { return ['Idle', '#9AA6BA']; }
function memberLook() { return { color: '#3DD6C3', tint: '#000', list: 'Tasks' }; }
const location = { pathname: '/f/team', search: '?m=lead&view=board' };
const history = {
  pushState: (_, __, a) => { pushed.push(a + ' push'); setLoc(a); },
  replaceState: (_, __, a) => { pushed.push(a + ' replace'); setLoc(a); }
};
function setLoc(a) { const i = a.indexOf('?'); location.pathname = i < 0 ? a : a.slice(0, i); location.search = i < 0 ? '' : a.slice(i); }
` + fn(t, src, "syncAddress") + `
const MS = [{ name: 'lead', displayName: 'Lead', key: 1 }, { name: 'analyst', displayName: 'Analyst', key: 2 }, { name: 'builder', displayName: 'Builder', key: 3 }];
const TEAM = { id: 'team', name: 'Team', project: '/p', members: MS };
const S = { view: 'factory', fid: 'team', swFid: 'team', fac: null, m: 'lead', mode: 'board', open: {}, items: {}, copySel: {}, boardOpen: 'T-5', boardAsk: { card: 'T-5' }, switcher: false };
function onBoard() { S.mode = 'board'; S.boardOpen = 'T-5'; S.boardAsk = { card: 'T-5' }; setLoc(address()); }
function said() { return S.mode + ' ' + S.m + ' ' + location.pathname + location.search + ' [' + S.boardOpen + '] ' + S.boardAsk; }
const tabClick = (m, copy) => { const several = !!copy, name = copy; (` + tab[1] + `)(); };
const numberKey = (k, ms) => { ` + key + ` };
function switcherCard(name) { S.switcher = true; const b = all(viewSwitcher(), (n) => n.tag === 'button' && text(n).includes(MS.find((m) => m.name === name).displayName))[0]; b.props.onclick(); }
`
}

// Choosing a member, by its row, number key or switcher card, opens its
// chat, from any view; it closes the board's panel and question, and pushes
// the address so Back returns to where the owner was. A copy's row opens the
// chat of that copy.
func TestChoosingAMemberOpensItsChat(t *testing.T) {
	js := pickJS(t) + `
onBoard(); tabClick(MS[1]); console.log(said() + ' ' + pushed.pop());
onBoard(); numberKey('3', MS); console.log(said() + ' ' + pushed.pop());
onBoard(); switcherCard('lead'); console.log(said() + ' ' + pushed.pop() + ' ' + S.switcher);
S.mode = 'tasks'; setLoc(address()); tabClick(MS[2], 'builder-2'); console.log(said() + ' ' + pushed.pop() + ' ' + S.copySel.builder);
`
	want := []string{
		"chat analyst /f/team?m=analyst&view=chat [] null /f/team?m=analyst&view=chat push",
		"chat builder /f/team?m=builder&view=chat [] null /f/team?m=builder&view=chat push",
		"chat lead /f/team?m=lead&view=chat [] null /f/team?m=lead&view=chat push false",
		"chat builder /f/team?m=builder&view=chat [] null /f/team?m=builder&view=chat push builder-2",
	}
	if got := node(t, js); got != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

// In the Chat view choosing a member adds no step to Back; unsent prompt
// text the owner keeps stops the choice and the view.
func TestChoosingAMemberInChatAndKeptTextStaysOnTheBoard(t *testing.T) {
	js := pickJS(t) + `
S.mode = 'chat'; S.boardOpen = ''; S.boardAsk = null; tabClick(MS[2]); console.log(said() + ' ' + pushed.pop());
numberKey('1', MS); console.log(said());
onBoard(); keep = true; tabClick(MS[1]); console.log(said() + ' ' + pushed.length);
numberKey('3', MS); switcherCard('analyst'); console.log(said() + ' ' + pushed.length);
`
	want := []string{
		"chat builder /f/team?m=builder&view=chat [] null /f/team?m=builder&view=chat replace",
		"chat lead /f/team?m=lead&view=chat [] null",
		"board lead /f/team?m=lead&view=board [T-5] [object Object] 1",
		"board lead /f/team?m=lead&view=board [T-5] [object Object] 1",
	}
	if got := node(t, js); got != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}
