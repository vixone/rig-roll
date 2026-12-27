package web

import "testing"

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
