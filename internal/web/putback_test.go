package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

// The Lead puts a removed seat back with a reason, which shows in the
// team's activity; it finds the seat's folder with team_read.
func TestTheLeadPutsASeatBack(t *testing.T) {
	e := startLead(t)
	f := addNearCopy(t, e.env, e.id)
	if out := e.lead("team_read", map[string]any{"what": "team"}); strings.Contains(out, `"removed"`) {
		t.Fatalf("a removed seat before any removal: %s", out)
	}
	e.lead("seat_remove", map[string]any{"role": "builder2", "why": "the owner asked"})
	if out := e.lead("team_read", map[string]any{"what": "team"}); !strings.Contains(out, `"removed":[{"folder":"builder2","name":"builder2","displayName":"Builder2","at":"`) {
		t.Fatalf("team_read: %s", out)
	}
	e.refused("team_seat", map[string]any{"action": "put_back", "member": "builder2"}, "Say why")
	e.refused("team_seat", map[string]any{"action": "put_back", "reason": "x"}, "Name the removed seat")
	e.refused("team_seat", map[string]any{"action": "put_back", "member": "helper", "reason": "x"}, `There is no removed seat "helper". The removed seats are: builder2.`)
	if out := e.lead("team_seat", map[string]any{"action": "put_back", "member": "builder2", "reason": "the owner wants it back"}); !strings.HasPrefix(out, "Builder2 is back in the team as it was.") {
		t.Fatalf("result %q", out)
	}
	e.activity("The Lead put Builder2 back: the owner wants it back. To undo: Remove this seat in Settings, Members.")
	if f.Member("builder2") == nil {
		t.Fatal("Builder2 is not back")
	}
	if a := actionFor("team_seat", "put_back"); !strings.Contains(a.Say, "only when the owner asks") {
		t.Fatalf("says %q", a.Say)
	}
}

// The page's route: Origin checked, a refusal in plain words.
func TestTheOwnerPutsASeatBack(t *testing.T) {
	e := start(t)
	id := e.create("Seats")
	f := addNearCopy(t, e, id)
	if _, err := f.RemoveSeat("owner", "builder2", ""); err != nil {
		t.Fatal(err)
	}
	var sum factory.Summary
	_, b := e.do("GET", "/api/f/"+id, "", nil, nil)
	if json.Unmarshal(b, &sum); len(sum.Removed) != 1 || sum.Removed[0].Folder != "builder2" {
		t.Fatalf("the page's team: %s", b)
	}
	url := "/api/f/" + id + "/retired/builder2"
	if r, _ := e.do("POST", url, "", nil, nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("no Origin: %d", r.StatusCode)
	}
	if r, b := e.do("POST", url, e.origin(), nil, nil); r.StatusCode != 200 || !strings.Contains(string(b), "Builder2 is back in the team") {
		t.Fatalf("%d %s", r.StatusCode, b)
	}
	if r, b := e.do("POST", url, e.origin(), nil, nil); r.StatusCode != http.StatusConflict || !strings.Contains(string(b), "no removed seat to put back") {
		t.Fatalf("again: %d %s", r.StatusCode, b)
	}
}

// Members lists the removed seats, each with its date and Put back, and
// says that a seat gets no stage; without any there is no such part.
func TestMembersListsRemovedSeats(t *testing.T) {
	src := pageScript(t)
	js := panelJS(t) + fn(t, src, "setHead") + fn(t, src, "setRow") + fn(t, src, "removedSeats") + `
const SET_HELP = '', put = [];
Date.prototype.toLocaleString = function () { return 'on ' + this.toISOString().slice(0, 10); };
function putBackSeat(r) { put.push(r.folder); }
console.log(String(removedSeats()));
S.fac.removed = [];
console.log(String(removedSeats()));
S.fac.removed = [{ folder: 'builder2~2', name: 'builder2', displayName: 'Builder <b>2</b>', at: '2026-12-22T10:00:00Z' }, { folder: 'builder2', name: 'builder2', displayName: 'Builder2', at: '2026-12-21T10:00:00Z' }];
const box = removedSeats();
console.log(text(box.kids[0]));
all(box, (n) => /removed-row/.test(n.props.class || '')).forEach((n) => console.log(text(n)));
const bs = all(box, (n) => n.tag === 'button');
bs[1].props.onclick();
console.log(bs.map((b) => b.props['aria-label']).join(' | ') + ' ' + put.join());
`
	want := "null\nnull\n" +
		"Removed seatsPut back brings a seat back as it was, with its notes, logs, model and bounds. It gets no stage in the blueprint, so it has work only when someone writes to it, until a stage names it.\n" +
		"Builder <b>2</b>Removed on 2026-12-22 · .rig-roll/retired/builder2~2/Put back\n" +
		"Builder2Removed on 2026-12-21 · .rig-roll/retired/builder2/Put back\n" +
		"Put Builder <b>2</b> (builder2~2) back in the team | Put Builder2 (builder2) back in the team builder2"
	if got := node(t, js); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, want := range []string{"    removedSeats(),\n", "api('POST', '/api/f/' + encodeURIComponent(S.fid) + '/retired/' + encodeURIComponent(r.folder))"} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}
