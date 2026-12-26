package web

import "testing"

// The member's row in the Board's panel (T-202) and in Chat (T-319): who,
// what it does, its model and its context, then More. The panel names the
// task in its title row above, so its row has the state; Chat's has the
// task's name. The panel is narrow, so Compact and Fresh start are only in
// its More menu.
func TestTheMembersRowOnTheBoardAndInChat(t *testing.T) {
	js := chatRowJS(t) + `
const see = (row) => {
  console.log(row.kids.filter((k) => k && k.props.id !== 'more-menu').map(text).filter(Boolean).join('|') + ' > ' + all(row, (n) => n.tag === 'button' && n.props.role !== 'menuitem').map((b) => b.props.id).join(',')
    + ' ' + find(row, (n) => n.props.id === 'more-menu').props.style.match(/right: [^;]+/)[0]);
};
const both = (mem, task) => {
  S.moreOpen = true;
  S.mode = 'board'; S.m = mem.name; S.boardOpen = task;
  see(byData(panelOf(mem), 'row', 'who'));
  S.boardOpen = '';
  see(draw(mem).kids[0]);
};
both(seat(1), 'T-5');
both(LEAD, 'T-5');
// A seat's only copy is named on any task's panel, as in Chat.
both(seat(1), 'T-6');
// The Lead at work on another task than the panel's names it.
both(Object.assign({}, LEAD, { copies: [{ name: 'lead', displayName: 'Lead', task: 'T-6', status: 'working' }] }), 'T-5');
// A task the board does not hold, or a board not loaded yet: the stage.
S.board = null;
both(seat(1), 'T-5');
S.board = BOARD; S.boardOpen = 'T-5';
const title = byData(panelOf(BUILDER), 'row', 'task');
console.log(all(title, (n) => n.tag === 'button').map((b) => b.props.id).join(','));
`
	panel := "|opus-5-5 · 12k of 1M > more-btn,chat-full right: 16px\n"
	chat := func(name, does, ids string) string {
		return name + does + "· opus-5-5|12k of 1MCompactFresh start > " + ids + "ctx-compact,ctx-fresh,more-btn,chat-full right: 16px\n"
	}
	fast := chat("Builder", "T-5 Make the parser <b>fast</b>", "chat-task,")
	want := "Builder-1|building · 2 h" + panel +
		fast +
		"Lead|idle" + panel +
		chat("Lead", "idle", "") +
		"Builder-1|T-5 building · 2 h" + panel +
		fast +
		"Lead|T-6 waiting on you · 5 min" + panel +
		chat("Lead", "T-6 Second", "chat-task,") +
		"Builder-1|build" + panel +
		chat("Builder", "T-5", "chat-task,") +
		"panel-open,board-close"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Tasks reads the board for the row's lane and time once a copy is on a
// task, and no team ever sees another team's board.
func TestTasksReadsTheBoardForTheRowAndForgetsItWithTheTeam(t *testing.T) {
	src := pageScript(t)
	js := chatRowJS(t) + fn(t, src, "loadFactory") + fn(t, src, "openFactory") + fn(t, src, "readAddress") + fn(t, src, "leaveFactory") + fn(t, src, "forgetTeam") + `
function loadApp() {} function loadScale() {} function enter() {} function showColumns() {} function hubLead() {}
const location = { pathname: '/f/other', search: '' };
const reads = async (copies) => {
  calls = []; S.app = 1; S.fid = 'team'; S.mode = 'tasks'; S.m = 'lead'; S.open = { lead: '' };
  answers.push({ members: [{ name: 'lead', lead: true, copies }] });
  await loadFactory();
  return calls.join(', ');
};
(async () => {
  console.log(await reads([{ name: 'lead', task: '' }]));
  console.log(await reads([{ name: 'lead', task: 'T-5' }]));
  for (const change of [() => openFactory('b', '', ''), () => readAddress(), () => leaveFactory()]) {
    S.fid = 'team'; S.board = BOARD; change(); console.log(S.board);
  }
  S.fid = 'team'; S.board = BOARD; openFactory('team', '', ''); console.log(S.board === BOARD);
  // A board that comes after the team changed is dropped.
  S.board = null; const late = loadBoard(); S.fid = 'b'; await late; console.log(S.board);
})();
`
	want := "GET /api/f/team\n" +
		"GET /api/f/team, GET /api/f/team/board\n" +
		"null\nnull\nnull\ntrue\nnull"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A model cut to nothing takes no room, so the name, state and context
// show in the Board's panel: the separator stands inside the model's
// clipped box, not beside the context.
func TestTheSeparatorGoesAwayWithTheModel(t *testing.T) {
	js := chatRowJS(t) + `
for (const mem of [seat(1), seat(1, { context: {} })]) {
  const [model, ctx] = cls(panelWho(mem, LK, NOW), 'panel-quiet').kids;
  console.log(JSON.stringify(text(model)) + ' ' + JSON.stringify(ctx ? text(ctx) : null) + ' ' + model.props.style + ' | ' + model.kids[0].props.style);
}
`
	box := "flex: 1 1 0; width: 0; min-width: 0; overflow: hidden | display: block; text-align: right"
	want := `"opus-5-5 · " "12k of 1M" ` + box + "; margin-right: 6px\n" +
		`"opus-5-5" null ` + box
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
