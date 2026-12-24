package web

import "testing"

// The member's row is one row (T-202): the same parts in the same order at
// the same distance from the edges on the Board and in Tasks, with the More
// menu under the same place. Only the task's id differs: the Board's title
// row above already names it.
func TestTheMembersRowIsTheSameOnTheBoardAndInTasks(t *testing.T) {
	js := chatRowJS(t) + `
const see = (row) => {
  console.log(row.kids.filter((k) => k && k.props.id !== 'more-menu').map(text).join('') + ' | ' + all(row, (n) => n.tag === 'button' && n.props.role !== 'menuitem').map((b) => b.props.id).join(',')
    + ' | ' + row.props.style.match(/padding: [^;]+/)[0] + ' | ' + find(row, (n) => n.props.id === 'more-menu').props.style.match(/right: [^;]+/)[0]);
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
// A seat's only copy is named on any task's panel, as in Tasks.
both(seat(1), 'T-6');
// The Lead at work on another task than the panel's names it.
both(Object.assign({}, LEAD, { copies: [{ name: 'lead', displayName: 'Lead', task: 'T-6', status: 'working' }] }), 'T-5');
// A task the board does not hold, or a board not loaded yet: the stage.
S.board = null;
both(seat(1), 'T-5');
S.board = BOARD; S.boardOpen = 'T-5';
const title = byData(panelOf(BUILDER), 'row', 'task');
console.log(all(title, (n) => n.tag === 'button').map((b) => b.props.id).join(',') + ' ' + title.props.style.match(/padding: [^;]+/)[0]);
`
	tail := " | more-btn,chat-full | padding: 6px 16px | right: 16px\n"
	want := "Builder-1building · 2 hopus-5-5 · 12k of 1M⋯" + tail +
		"Builder-1T-5 building · 2 hopus-5-5 · 12k of 1M⋯" + tail +
		"Leadidleopus-5-5 · 12k of 1M⋯" + tail +
		"Leadidleopus-5-5 · 12k of 1M⋯" + tail +
		"Builder-1T-5 building · 2 hopus-5-5 · 12k of 1M⋯" + tail +
		"Builder-1T-5 building · 2 hopus-5-5 · 12k of 1M⋯" + tail +
		"LeadT-6 waiting on you · 5 minopus-5-5 · 12k of 1M⋯" + tail +
		"LeadT-6 waiting on you · 5 minopus-5-5 · 12k of 1M⋯" + tail +
		"Builder-1buildopus-5-5 · 12k of 1M⋯" + tail +
		"Builder-1T-5 buildopus-5-5 · 12k of 1M⋯" + tail +
		"board-close padding: 10px 16px"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Tasks reads the board for the row's lane and time once a copy is on a
// task, and no team ever sees another team's board.
func TestTasksReadsTheBoardForTheRowAndForgetsItWithTheTeam(t *testing.T) {
	src := pageScript(t)
	js := chatRowJS(t) + fn(t, src, "loadFactory") + fn(t, src, "openFactory") + fn(t, src, "readAddress") + fn(t, src, "leaveFactory") + `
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
// show: the separator stands inside the model's clipped box, not beside the
// context.
func TestTheSeparatorGoesAwayWithTheModel(t *testing.T) {
	js := chatRowJS(t) + `
for (const mem of [seat(1), seat(1, { context: {} })]) {
  const [model, ctx] = cls(draw(mem), 'panel-quiet').kids;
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
