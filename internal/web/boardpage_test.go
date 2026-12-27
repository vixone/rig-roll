package web

import (
	"regexp"
	"strings"
	"testing"
)

// boardJS is the board's code cut from the page, with stubs for what it
// calls, a team of a Lead and a Builder, and a board the server could send.
func boardJS(t *testing.T) string {
	t.Helper()
	src := pageScript(t)
	consts := regexp.MustCompile(`(?m)^const (BOARD_SHOWN|VIEWS|LANE_UNDER) = .*$`).FindAllString(src, -1)
	if len(consts) != 3 {
		t.Fatalf("the board's constants: %v", consts)
	}
	code := strings.Join(consts, "\n") + "\nconst setPref = () => {};\n"
	for _, name := range []string{"facPath", "ageSpan", "ageText", "pastLate", "boardColumns", "boardHits", "jumpHit", "jumpWhole", "jumpClear", "jumpKeeps", "boardJump", "foundWords", "laneWord", "boardWaits", "loadBoard", "boardMove", "moveMenu", "waitList", "findCard", "boardStop", "boardCard", "boardLane", "boardCols", "boardLanes", "seatOf", "cardWord", "boardShown", "openCard", "closeCard", "cardAsPage", "toBoard", "backToCard", "followTask", "cardBeside", "stepCard", "closeButton", "curOpenId", "boardAskBox", "boardView", "viewOf", "setMode", "fullButton", "chatAlone", "setAlone",
		"boardTask", "chatCopy", "bareModel", "moreEntries", "morePick", "moreKey", "listKey", "menuBox", "moreButton", "moreOutside", "moreEscape", "shortModel", "tokensText", "fullPoint", "ctxColor", "ctxActs", "ctxAsked", "cardWhy"} {
		code += fn(t, src, name)
	}
	return treeJS + code + `
let draws = 0, toasts = [], calls = [], answers = [], focused = '';
function render() { draws++; }
function toast(m) { toasts.push(m); }
function syncAddress() {}
function focusAfterDraw(id) { focused = id; }
function loadItem() {}
function rereadList() {}
const document = { querySelector: () => null, getElementById: () => null };
const MEMBERS = [{ name: 'lead', lead: true, displayName: 'Lead', copies: [] }, { name: 'builder', displayName: 'Builder', copies: [{ name: 'builder-1', task: 'T-5', status: 'working' }] }];
function members() { return MEMBERS; }
function lead() { return 'lead'; }
function memberLook(m) { return { color: m.name === 'lead' ? '#FF8A7A' : '#3DD6C3' }; }
function centrePane() { return h('section', { id: 'page-of-' + curOpenId() }); }
function toEndButton() { return h('button', { id: 'to-end' }); }
let opened = [], settings = [], actions = [];
function openItem(m, id) { opened.push(m + ' ' + id); }
function openSettings(p) { settings.push(p); S.settings = p; }
function memberAction(name, what) { actions.push(what); }
async function api(method, path, body) {
  calls.push(method + ' ' + path + (body ? ' ' + JSON.stringify(body) : ''));
  const a = answers.shift();
  if (a && a.error) { const e = new Error(a.error); e.data = a; throw e; }
  return a || BOARD;
}
const BOARD = {
  lanes: [{ id: 'backlog', name: 'Backlog', kind: 'park', fold: true, acts: 'You or the Lead' }, { id: 'waiting', name: 'Waiting to start', acts: 'rig-roll starts it' }, { id: 'building', name: 'Building', acts: 'The Builder' },
    { id: 'owner', name: 'Waiting on you', acts: 'You' }, { id: 'done', name: 'Done', kind: 'end', fold: true }, { id: 'stopped', name: 'Stopped', kind: 'end', fold: true }],
  tasks: [
    { id: 'T-5', title: 'Make the parser <b>fast</b>', lane: 'building', why: 'Moved by you from Waiting to start to Building.', owner: 'Builder-1', ownerRole: 'builder', since: '2026-12-22T10:00:00Z', mayGo: ['planning', 'owner', 'stopped'], forYou: true },
    { id: 'T-6', title: 'Second', lane: 'owner', why: 'Its card D-3 waits on you.', owner: 'You', ownerRole: 'you', since: '2026-12-22T11:55:00Z', mayGo: ['building', 'stopped'], forYou: true },
    { id: 'T-7', title: 'Old', lane: 'done', why: 'Merged.', owner: 'Merged', since: '2026-12-20T09:00:00Z', mayGo: [], forYou: true },
    { id: 'T-8', title: 'Triage', lane: 'triage', why: 'A lane the page never saw.', owner: 'rig-roll', since: '2026-12-22T11:59:30Z', mayGo: [] },
    { id: 'T-9', title: 'Halted', lane: 'stopped', why: 'Stopped by you.', owner: 'rig-roll', since: '2026-12-20T08:00:00Z', mayGo: ['waiting', 'building'] }
  ]
};
const NOW = Date.parse('2026-12-22T12:00:00Z');
const S = { fid: 'team', m: 'lead', mode: 'board', jump: '', open: {}, items: {}, copySel: {}, board: BOARD, boardOpen: '', boardAsk: null, boardUnfold: {} };
const find = (n, ok) => all(n, ok)[0];
const byData = (n, k, v) => find(n, (x) => x.props['data-' + k] === v);
// lanes lists the board's lanes in their order: a folded one is a button.
const lanes = (v) => all(v, (n) => n.props['data-lane']).map((n) => n.props['data-lane'] + (n.tag === 'button' ? '(folded)' : ''));
`
}

// The board draws one column per lane the server lists, in its order and
// with its names, and a column for a lane id the page has never seen. A
// lane that folds is a button until it is opened.
func TestTheBoardHasAColumnForEveryLaneEvenAnUnknownOne(t *testing.T) {
	js := boardJS(t) + `
const v = boardView({ name: 'lead' }, {});
console.log(lanes(v).join(' ') + ' | ' + all(v, (n) => n.tag === 'section').map((s) => s.props['aria-label']).join(', '));
console.log(all(byData(v, 'lane', 'backlog'), (n) => n.tag === 'article').length + ' ' + text(byData(v, 'lane', 'triage')).includes('T-8'));
`
	want := "backlog(folded) waiting building owner done(folded) stopped(folded) triage | Waiting to start, Building, Waiting on you, triage\n0 true"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A card shows its id, title, owner, why and age, all as text; Done and
// Stopped start folded and open on a click.
func TestABoardCardShowsIdTitleOwnerWhyAndAge(t *testing.T) {
	js := boardJS(t) + `
const c = boardCard(BOARD.tasks[0], NOW);
const parts = (cls) => text(find(c, (n) => n.props.class === cls));
console.log([c.tag, c.props['data-card'], parts('brow'), parts('btitle'), parts('bwho'), parts('bwhy')].join(' | '));
console.log(ageText('2026-12-22T11:59:40Z', NOW) + ', ' + ageText('2026-12-22T11:00:00Z', NOW) + ', ' + ageText('2026-12-19T12:00:00Z', NOW) + ', ' + ageText('', NOW));
let done = boardLane(boardColumns(BOARD).find((x) => x.id === 'done'), NOW);
console.log(done.props.class + ' ' + done.props['aria-expanded'] + ' ' + text(done) + ' ' + all(done, (n) => n.tag === 'article').length);
done.props.onclick();
done = boardLane(boardColumns(BOARD).find((x) => x.id === 'done'), NOW);
console.log(all(done, (n) => n.tag === 'article').length);
`
	want := "article | T-5 | T-52 h here | Make the parser <b>fast</b> | Builder-1 | Moved by you from Waiting to start to Building.\n" +
		"just now, 1 h here, 3 days here, \n" +
		"bfold false Done1 0\n1"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The Move to menu in a card's top row lists only the lanes the server
// allows for that card, with the server's names.
func TestTheMoveMenuListsOnlyTheAllowedLanes(t *testing.T) {
	js := boardJS(t) + `
const m = find(boardCard(BOARD.tasks[1], NOW), (n) => n.tag === 'select');
console.log(m.props['aria-label'] + ': ' + all(m, (n) => n.tag === 'option').map((o) => (o.props.value || '-') + '=' + text(o)).join(', '));
console.log(String(find(boardCard(BOARD.tasks[3], NOW), (n) => n.tag === 'select')));
`
	want := "Move T-6 to another lane: -=Move to, building=Building, stopped=Stopped\nundefined"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A move sends the lane the card showed. When the server says it would
// stop a member's stage, the page asks; Move it sends it again with sure,
// Cancel sends nothing. Any other refusal is a toast.
func TestABoardMoveThatStopsAStageAsksAndSendsAgainWithSure(t *testing.T) {
	js := boardJS(t) + `
(async () => {
  const card = BOARD.tasks[0];
  answers = [{ error: 'Moving T-5 stops Builder-1\'s stage build. Its work so far stays on the branch. Move it again with sure to go on.', stops: true, question: 'Moving T-5 stops Builder-1\'s stage build. Its work so far stays on the branch. Move it to Waiting on you anyway?' }];
  const sel = find(boardCard(card, NOW), (n) => n.tag === 'select');
  const target = { value: 'owner' };
  await sel.props.onchange({ target });
  console.log(calls.join('\n') + '\n' + target.value + '|' + focused);
  const box = boardAskBox();
  console.log(box.props.role + ': ' + text(find(box, (n) => n.props.id === 'board-ask-text')));
  const v = boardView({ name: 'lead' }, {});
  console.log(!!find(v, (n) => n.props.id === 'board-ask'));
  calls = []; answers = [{ result: 'Moved.' }];
  await find(box, (n) => n.props.id === 'board-ask-yes').props.onclick();
  console.log(calls[0] + ' ' + S.boardAsk);
  answers = [{ error: 'T-5 is now in Reviewing.' }];
  await boardMove(card, 'owner', false);
  console.log(toasts.join() + ' ' + S.boardAsk);
})();
`
	want := `POST /api/f/team/items/T-5/lane {"lane":"owner","seen":"building","sure":false}
|board-ask-yes
alertdialog: Moving T-5 stops Builder-1's stage build. Its work so far stays on the branch. Move it to Waiting on you anyway?
true
POST /api/f/team/items/T-5/lane {"lane":"owner","seen":"building","sure":true} null
T-5 is now in Reviewing. null`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A click on a card opens the task over the Board, which stays drawn behind it
// but takes no keys or clicks. Full page opens the task's own page; Close and a
// press on the dark Board put it away.
func TestACardClickOpensTheTaskOverTheBoard(t *testing.T) {
	js := boardJS(t) + `
const view = () => boardView({ name: S.m }), id = (v, x) => find(v, (n) => n.props.id === x);
S.m = 'builder';
boardCard(BOARD.tasks[0], NOW).props.onclick();
console.log(S.boardOpen + ' ' + S.m + ' ' + S.open.lead + ' ' + focused);
let v = view();
console.log(id(v, 'board').props.inert === '', !!id(id(v, 'card-sheet'), 'page-of-T-5'), id(v, 'card-sheet').props['aria-label']);
console.log(all(id(v, 'card-sheet'), (n) => n.tag === 'button').map((b) => b.props.id).join(' '));
id(v, 'card-page').props.onclick(); console.log(opened.join());
id(v, 'card-close').props.onclick(); v = view();
console.log('[' + S.boardOpen + '] ' + !id(v, 'card-sheet') + ' ' + (id(v, 'board').props.inert === '') + ' ' + S.findNext);
boardCard(BOARD.tasks[1], NOW).props.onclick();
S.edit = { id: 'T-6' }; id(view(), 'card-veil').props.onclick(); console.log('editing', S.boardOpen);
S.edit = null; id(view(), 'card-veil').props.onclick(); console.log('[' + S.boardOpen + ']');
`
	want := "T-5 lead T-5 centre-scroll\ntrue true Task T-5\ncard-prev card-next card-page card-close to-end\nlead T-5\n[] true false T-5\nediting T-6\n[]"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Next and Previous go through the cards in the Board's order. A folded lane is
// passed by, but not the one the open task stands in; a text being edited stays.
func TestNextAndPreviousFollowTheBoardsOrder(t *testing.T) {
	js := boardJS(t) + `
const off = () => ['card-prev', 'card-next'].map((x) => find(boardView({ name: 'lead' }), (n) => n.props.id === x).props.disabled).join();
const walk = (id, d, n) => { openCard(id); const seen = [id]; while (n--) { stepCard(d); seen.push(S.boardOpen); } return seen.join(' ') + ' ' + off(); };
console.log(walk('T-5', 1, 3));
console.log(walk('T-8', -1, 3));
console.log(walk('T-7', -1, 1));
S.boardUnfold.done = true; console.log(walk('T-5', 1, 3));
openCard('T-6'); S.edit = { id: 'T-6' }; stepCard(1); console.log(S.boardOpen, off());
S.edit = null; openCard('T-404'); stepCard(1); console.log(S.boardOpen, off());
`
	want := "T-5 T-6 T-8 T-8 false,true\n" +
		"T-8 T-6 T-5 T-5 true,false\n" +
		"T-7 T-6 false,false\n" +
		"T-5 T-6 T-7 T-8 false,true\n" +
		"T-6 true,true\n" +
		"T-404 true,true"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A card that waits on the owner has the yellow edge in any lane, and
// its lane's header says so; in Done or Stopped it has none.
func TestTheYellowEdgeMarksACardThatWaitsOnYouInAnotherLane(t *testing.T) {
	js := boardJS(t) + `
S.boardUnfold.done = true;
const v = boardView({ name: 'lead' }, {});
const cls = (id) => byData(v, 'card', id).props.class;
console.log(cls('T-5') + ' | ' + cls('T-6') + ' | ' + cls('T-7') + ' | ' + cls('T-8'));
const hdr = (id) => text(find(byData(v, 'lane', id), (n) => n.tag === 'header'));
console.log(hdr('building') + ' | ' + hdr('owner') + ' | ' + hdr('done'));
`
	want := "bcard foryou | bcard foryou | bcard | bcard\nBuilding1The Builder · 1 waits on you | Waiting on you1You | Done1"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// The board sets task text as text, never as HTML.
func TestTheBoardSetsTextAsText(t *testing.T) {
	src := pageScript(t)
	for _, name := range []string{"boardView", "boardLane", "boardCard", "moveMenu", "boardAskBox", "boardColumns"} {
		if b := fn(t, src, name); strings.Contains(b, "innerHTML") || strings.Contains(b, "javascript:") {
			t.Errorf("%s writes HTML", name)
		}
	}
}

// A task in Done has no Reopen and no Run it on its page; a stopped one
// keeps Reopen (T-100).
func TestATaskInDoneHasNoReopen(t *testing.T) {
	js := fn(t, pageScript(t), "doneForGood") + `
console.log([{ lane: 'done', state: 'done' }, { lane: 'stopped', state: 'done' }, { lane: 'building', state: 'open' }, null].map(doneForGood).join(','));
`
	if got := node(t, js); got != "true,false,false,false" {
		t.Fatalf("got %s", got)
	}
}

// The task's own button: a finished task in Done has none; a stuck one,
// open in Done, keeps Close; a stopped one keeps Reopen (T-100 review).
func TestTheStateButtonOfADoneTask(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "doneForGood") + fn(t, src, "stateButton") + `
console.log([{ lane: 'done', state: 'done' }, { lane: 'done', state: 'open' }, { lane: 'stopped', state: 'done' }, { lane: 'building', state: 'open', active: 'running' }, { lane: 'waiting', state: 'open' }].map((it) => stateButton(it) || '-').join(','));
`
	if got := node(t, js); got != "-,Close,Reopen,Stop,Close" {
		t.Fatalf("got %s", got)
	}
}

// When every open column is empty, the board says so in their place, with
// the counts of the folded columns; once one open column holds a card, the
// line is gone.
func TestAnEmptyBoardSaysSoWithTheFoldedCounts(t *testing.T) {
	js := boardJS(t) + `
const closed = { lanes: BOARD.lanes, tasks: [
  { id: 'T-1', title: 'a', lane: 'done', owner: 'Merged', since: '', mayGo: [] },
  { id: 'T-2', title: 'b', lane: 'done', owner: 'Merged', since: '', mayGo: [] },
  { id: 'T-3', title: 'c', lane: 'stopped', owner: 'Stopped', since: '', mayGo: [] }] };
S.board = closed;
let v = boardView({ name: 'lead' }, {});
const line = find(v, (n) => n.props.id === 'board-empty');
console.log(text(line));
console.log(lanes(v).join(' '));
S.board = { lanes: BOARD.lanes, tasks: closed.tasks.concat([{ id: 'T-4', title: 'd', lane: 'backlog', owner: 'You', since: '', mayGo: [] }]) };
v = boardView({ name: 'lead' }, {});
console.log(text(find(v, (n) => n.props.id === 'board-empty')));
S.board = { lanes: BOARD.lanes, tasks: closed.tasks.concat([{ id: 'T-4', title: 'd', lane: 'building', owner: 'Builder', since: '', mayGo: [] }]) };
v = boardView({ name: 'lead' }, {});
console.log(String(find(v, (n) => n.props.id === 'board-empty')) + ' ' + lanes(v).length);
`
	want := "No task is open. 2 done, 1 stopped: click a folded column to open it.\nbacklog(folded) done(folded) stopped(folded)\nNo task is open. 1 backlog, 2 done, 1 stopped: click a folded column to open it.\nundefined 6"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// What the Jump box finds is all the Board shows: each lane says how many of
// its cards that is, a folded lane too. Enter goes to the first of them, in an
// open lane before a folded one, and opens the lane it is in.
func TestTheBoardShowsWhatTheJumpBoxFinds(t *testing.T) {
	js := boardJS(t) + `
const see = (q) => { S.jump = q; const v = boardView({ name: 'lead' }, {}); const line = find(v, (n) => n.props.id === 'board-empty');
  return all(v, (n) => n.props['data-lane']).map((l) => l.props['data-lane'] + ' ' + text(find(l, (n) => n.props.class === 'n'))).join(', ') + ' [' + all(v, (n) => n.props['data-card']).map((n) => n.props['data-card']).join(' ') + ']' + (line ? ' ' + text(line) : ''); };
console.log(see('')); console.log(see(' the PARSER')); console.log(see('t-7')); console.log(see('plum'));
const jump = (q) => { S.boardUnfold = {}; S.boardSel = ''; S.jump = q; return boardJump() + ' ' + S.boardSel + ' ' + JSON.stringify(S.boardUnfold); };
console.log(jump('l')); console.log(jump('t-9')); console.log(jump('plum'));
S.jump = 'parser'; console.log(foundWords(1)); showing({ id: 'T-5', title: 'Make the parser fast' }); showing({ id: 'T-9', title: 'Halted' });
function showing(c) { jumpKeeps(c); console.log(c.id + ' [' + S.jump + ']'); }
`
	want := "backlog 0, waiting 0, building 1, owner 1, done 1, stopped 1, triage 1 [T-5 T-6 T-8]\n" +
		"backlog 0, waiting 0, building 1 of 1, owner 0 of 1, done 0 of 1, stopped 0 of 1, triage 0 of 1 [T-5]\n" +
		"backlog 0, done 1 of 1, stopped 0 of 1 [] No open task holds “t-7”. 1 done: click a folded column to open it.\n" +
		"backlog 0, done 0 of 1, stopped 0 of 1 [] No open task holds “plum”.\n" +
		"true T-7 {\"done\":true}\ntrue T-9 {\"stopped\":true}\nfalse  {}\n" +
		"1 task holds “parser”\nT-5 [parser]\nT-9 []"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Backlog is the first column, folded at first; opened, it draws every
// card (Done and Stopped only the newest), and a card there that waits on
// the owner is marked.
func TestTheBacklogIsTheFirstColumnFoldedAndShowsEveryCard(t *testing.T) {
	js := boardJS(t) + `
const many = [];
for (let i = 1; i <= 40; i++) many.push({ id: 'T-' + i, title: 'Later ' + i, lane: 'backlog', owner: 'You or the Lead', since: '', mayGo: ['waiting', 'done'], forYou: i === 1 });
S.board = { lanes: BOARD.lanes, tasks: many };
const col = () => all(boardView({ name: 'lead' }, {}), (n) => n.props['data-lane'])[0];
console.log(col().props['data-lane'] + ' ' + text(col()) + ' ' + all(col(), (n) => n.tag === 'article').length);
col().props.onclick();
console.log(all(col(), (n) => n.tag === 'article').length + ' ' + byData(col(), 'card', 'T-1').props.class);
console.log(all(byData(col(), 'card', 'T-2'), (n) => n.tag === 'option').map(text).join(', '));
`
	want := "backlog Backlog40 0\n40 bcard foryou\nMove to, Waiting to start, Done"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Choosing Blocked asks which task it waits for; Move it sends that id as
// need, Cancel sends nothing, and a refusal is a toast with its plain error.
func TestABlockedMoveAsksWhichTaskItWaitsFor(t *testing.T) {
	js := boardJS(t) + `
(async () => {
  const card = BOARD.tasks[0];
  const sel = find(boardCard(card, NOW), (n) => n.tag === 'select');
  await sel.props.onchange({ target: { value: 'blocked' } });
  console.log(calls.length + ' ' + focused);
  let box = boardAskBox();
  const input = find(box, (n) => n.props.id === 'board-need');
  console.log(text(find(box, (n) => n.props.id === 'board-ask-text')) + ' | ' + input.tag + ' ' + input.props['aria-label']);
  find(box, (n) => text(n) === 'Cancel' && n.tag === 'button').props.onclick();
  console.log(calls.length + ' ' + S.boardAsk);
  await sel.props.onchange({ target: { value: 'blocked' } });
  box = boardAskBox();
  find(box, (n) => n.props.id === 'board-need').props.oninput({ target: { value: ' T-9 ' } });
  answers = [{ result: 'Moved.' }];
  await find(boardAskBox(), (n) => n.props.id === 'board-ask-yes').props.onclick();
  console.log(calls[0] + ' ' + S.boardAsk);
  calls = [];
  await sel.props.onchange({ target: { value: 'blocked' } });
  find(boardAskBox(), (n) => n.props.id === 'board-need').props.oninput({ target: { value: 'T-99' } });
  answers = [{ error: 'T-99 is not a task of this team.' }];
  await find(boardAskBox(), (n) => n.props.id === 'board-need').props.onkeydown({ key: 'Enter', preventDefault() {} });
  console.log(calls[0] + ' | ' + toasts.join() + ' ' + S.boardAsk);
})();
`
	want := `0 board-need
Which task does it wait for? | input Task it waits for, for example T-12
0 null
POST /api/f/team/items/T-5/lane {"lane":"blocked","seen":"building","sure":false,"need":"T-9"} null
POST /api/f/team/items/T-5/lane {"lane":"blocked","seen":"building","sure":false,"need":"T-99"} | T-99 is not a task of this team. null`
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// A card in Merging past the lane's late mark (the server's, 45 minutes)
// shows its age in amber; one inside it, and a lane with no mark, do not.
func TestAMergingCardPastItsLimitShowsItsAgeInAmber(t *testing.T) {
	js := boardJS(t) + `
const B = { lanes: [{ id: 'merging', name: 'Merging and check', acts: 'rig-roll, then the Lead', late: 45 }, { id: 'building', name: 'Building' }],
  tasks: [{ id: 'T-1', title: 'Old', lane: 'merging', owner: 'rig-roll', since: '2026-12-22T11:10:00Z', mayGo: [] },
    { id: 'T-2', title: 'New', lane: 'merging', owner: 'rig-roll', since: '2026-12-22T11:20:00Z', mayGo: [] },
    { id: 'T-3', title: 'Long', lane: 'building', owner: 'rig-roll', since: '2026-12-20T11:20:00Z', mayGo: [] }] };
const cols = boardColumns(B);
for (const col of cols) for (const c of col.cards) {
  const card = boardCard(c, NOW, col.late);
  const age = find(card, (n) => /bage/.test(n.props.class || ''));
  const line = find(card, (n) => n.props.class === 'blate');
  console.log(c.id + ' ' + age.props.class + ' ' + (line ? text(line) : '-'));
}
console.log(text(boardLane(cols[0], NOW)).includes('rig-roll, then the Lead'));
`
	want := "T-1 bage late 50 min here, past 45 min\nT-2 bage -\nT-3 bage -\ntrue"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
