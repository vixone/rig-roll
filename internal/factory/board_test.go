package factory

import (
	"reflect"
	"testing"
)

func boardCard(t *testing.T, b Board, id string) *BoardCard {
	t.Helper()
	for _, c := range b.Tasks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("%s is not on the board", id)
	return nil
}

// The board lists the lanes in lanes.go's order, with their names, and
// each card's lanes to go to are laneMoves' row for its lane.
func TestTheBoardListsTheLanesInOrderAndTheTablesMoves(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	b := f.Board()
	var ids []string
	for _, l := range b.Lanes {
		ids = append(ids, l.ID)
		if l.Name == "" {
			t.Errorf("lane %s has no name", l.ID)
		}
	}
	want := dropName(append([]string(nil), Lanes...), LaneHanded) // shown only while a task is in it
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("lanes %v, want %v", ids, want)
	}
	if b.Lanes[0].Name != "Backlog" || b.Lanes[7].Name != "Waiting on you" {
		t.Fatalf("the owner's lane is %q, the first %q", b.Lanes[7].Name, b.Lanes[0].Name)
	}
	if len(b.Tasks) != 0 {
		t.Fatalf("tasks on an empty team: %+v", b.Tasks)
	}

	one, two := newTask(f, "First"), newTask(f, "Second")
	hand(t, f, one, LaneBuilding, HandMove{})
	b = f.Board()
	for _, id := range []string{one, two} {
		c := boardCard(t, b, id)
		may := dropName(f.movesFrom(c.LaneID), LaneHanded) // only a hand-over puts a task there
		if !reflect.DeepEqual(c.MayGo, may) {
			t.Errorf("%s in %s may go to %v, want %v", id, c.LaneID, c.MayGo, may)
		}
		if c.Since == "" || c.Why == "" || c.Title == "" {
			t.Errorf("card %+v lacks since, why or title", c)
		}
	}
	c := boardCard(t, b, two)
	if c.LaneID != LaneWaiting || c.Owner != "rig-roll" {
		t.Fatalf("waiting card %+v", c)
	}
	if c := boardCard(t, b, one); c.LaneID != LaneBuilding || c.Owner != "Builder" || c.OwnerRole != "builder" {
		t.Fatalf("building card %+v", c)
	}
}

// A card that waits on the owner says so in any lane but Done and
// Stopped; one that waits on the Lead does not.
func TestTheBoardMarksTheCardsThatWaitOnYou(t *testing.T) {
	f, _ := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	a, b := newTask(f, "Asks you"), newTask(f, "Asks the Lead")
	hand(t, f, a, LaneBuilding, HandMove{})
	hand(t, f, b, LaneBuilding, HandMove{})
	f.mu.Lock()
	f.items[a].Decisions = append(f.items[a].Decisions, &Decision{ID: "D-90", Kind: "ask", Question: "Which colour?"})
	f.items[b].Decisions = append(f.items[b].Decisions, &Decision{ID: "D-91", Kind: "ask", Question: "Which size?", To: "lead"})
	f.mu.Unlock()
	board := f.Board()
	if !boardCard(t, board, a).ForYou {
		t.Fatal("a card for the owner in Building is not marked")
	}
	if boardCard(t, board, b).ForYou {
		t.Fatal("a card held by the Lead is marked as the owner's")
	}
	hand(t, f, a, LaneStopped, HandMove{})
	if boardCard(t, f.Board(), a).ForYou {
		t.Fatal("a stopped task is marked as waiting on the owner")
	}
	hand(t, f, b, LaneOwner, HandMove{})
	if c := boardCard(t, f.Board(), b); !c.ForYou || c.Owner != "You" || c.OwnerRole != "you" {
		t.Fatalf("the owner's lane card %+v", c)
	}
}
