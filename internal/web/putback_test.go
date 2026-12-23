package web

import (
	"net/http"
	"strings"
	"testing"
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

// The owner has no Put back: the page holds no part for removed seats and
// the old route is refused, so the seat stays removed.
func TestTheOwnerHasNoPutBack(t *testing.T) {
	e := start(t)
	id := e.create("Seats")
	f := addNearCopy(t, e, id)
	if _, err := f.RemoveSeat("owner", "builder2", ""); err != nil {
		t.Fatal(err)
	}
	if r, b := e.do("POST", "/api/f/"+id+"/retired/builder2", e.origin(), nil, nil); r.StatusCode != http.StatusNotFound {
		t.Fatalf("%d %s", r.StatusCode, b)
	}
	if rs := f.Summary().Removed; len(rs) != 1 || rs[0].Folder != "builder2" {
		t.Fatalf("removed: %+v", rs)
	}
	src := pageScript(t)
	for _, gone := range []string{"removedSeats", "putBackSeat", "Removed seats", "Put back", "'/retired/'"} {
		if strings.Contains(src, gone) {
			t.Errorf("the page still has %q", gone)
		}
	}
}
