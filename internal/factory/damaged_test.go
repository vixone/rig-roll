package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// damagedCards are the cards about damaged files, open or not.
func damagedCards(f *Factory) (out []*Item) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, it := range f.items {
		for _, d := range it.Decisions {
			if d.Kind == "damaged" {
				out = append(out, it)
			}
		}
	}
	return
}

func TestDamagedItemFilesAreMovedAndTheOwnerGetsOneCard(t *testing.T) {
	f, dir := held(t, reviewed, "analyst:spec", "builder:implement", "reviewer:review")
	yes := true // the card is the owner's in auto mode too
	if err := f.PatchConfig(ConfigPatch{Auto: &yes}); err != nil {
		t.Fatal(err)
	}
	good, bad, third := newTask(f, "Good"), newTask(f, "Bad"), newTask(f, "Third")
	hand(t, f, bad, LaneBuilding, HandMove{})
	f.Close()
	rr := filepath.Join(dir, ".rig-roll")
	// The damaged task's worktree has work in it.
	os.MkdirAll(filepath.Join(rr, "tasks", bad), 0o755)
	os.WriteFile(filepath.Join(rr, "tasks", bad, "half.txt"), []byte("half"), 0o644)
	breakIt := func(id, text string) {
		os.WriteFile(filepath.Join(rr, "items", id+".json"), []byte(text), 0o644)
	}
	breakIt(bad, `{"id": "T-2", "blo`)

	f = heldOpen(t, dir)
	if _, ok := f.Item(bad); ok {
		t.Fatal("the damaged task is open")
	}
	if !f.Summary().Auto {
		t.Fatal("auto mode is off")
	}
	item(t, f, good)
	item(t, f, third)
	gone(t, filepath.Join(rr, "items", bad+".json"))
	aside := filepath.Join(rr, "items", "damaged")
	if b, _ := os.ReadFile(filepath.Join(aside, bad+".json")); string(b) != `{"id": "T-2", "blo` {
		t.Fatalf("the moved file: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(rr, "tasks", bad, "half.txt")); string(b) != "half" {
		t.Fatal("the damaged task's worktree is gone")
	}
	cards := damagedCards(f)
	if len(cards) != 1 {
		t.Fatalf("%d cards", len(cards))
	}
	d := pending(cards[0])
	if d == nil || d.To != "" || !strings.Contains(d.Question, "1 saved file could not be read and was set aside") || !strings.Contains(d.Yes, ".rig-roll/items/damaged/") || !strings.HasPrefix(d.Evidence[0], bad+".json: ") {
		t.Fatalf("the card: %+v", d)
	}
	if w := f.Summary().Waiting; len(w) != 1 || w[0].Kind != "Damaged files" {
		t.Fatalf("waiting: %+v", w)
	}
	f.Close()

	// Another start: the same card. Another damaged file of the same name
	// and one more: the open card lists all three, and none is written over.
	breakIt(bad, "")
	breakIt(third, "null")
	f = heldOpen(t, dir)
	cards = damagedCards(f)
	if len(cards) != 1 || len(cards[0].Decisions) != 1 {
		t.Fatalf("%d cards after more files", len(cards))
	}
	d = pending(cards[0])
	if got := strings.Join(d.Listed, " "); got != bad+".2.json "+bad+".json "+third+".json" || !strings.HasPrefix(d.Question, "3 saved files could not") {
		t.Fatalf("listed %q: %s", got, d.Question)
	}
	if b, _ := os.ReadFile(filepath.Join(aside, bad+".json")); string(b) != `{"id": "T-2", "blo` {
		t.Fatal("the first file was written over")
	}
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if it := item(t, f, cards[0].ID); it.State != "done" {
		t.Fatalf("answered, the card is %s", it.State)
	}
	f.Close()

	// Answered: no new card at the next start, one for a new file only.
	f = heldOpen(t, dir)
	if n := len(damagedCards(f)); n != 1 {
		t.Fatalf("%d cards after an answer", n)
	}
	f.Close()
	breakIt(good, "{}")
	f = heldOpen(t, dir)
	if n := len(damagedCards(f)); n != 2 {
		t.Fatalf("%d cards after a new file", n)
	}
	if w := f.Summary().Waiting; len(w) != 1 || !strings.HasPrefix(w[0].Question, "1 saved file ") {
		t.Fatalf("waiting: %+v", w)
	}
}

// A crash after the file was moved and before its card was saved: the next
// start makes the card.
func TestAFileMovedBeforeACrashStillGetsItsCard(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	f.Close()
	aside := filepath.Join(dir, ".rig-roll", "items", "damaged")
	os.MkdirAll(aside, 0o755)
	os.WriteFile(filepath.Join(aside, "T-4.json"), []byte("{"), 0o644)
	f = heldOpen(t, dir)
	if len(damagedCards(f)) != 1 {
		t.Fatal("no card")
	}
}

// A file that cannot be read may be whole: the team does not open without
// it, and nothing is moved.
func TestAnItemFileThatCannotBeReadStopsTheOpen(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	pitest.Use(t)
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	id := newTask(f, "One")
	f.Close()
	p := filepath.Join(dir, ".rig-roll", "items", id+".json")
	os.Chmod(p, 0)
	if g, err := Open(Options{ID: "test", Name: "Test", Project: dir}); err == nil {
		g.Close()
		t.Fatal("opened without a file it could not read")
	}
	os.Chmod(p, 0o644)
	gone(t, lockPath(filepath.Join(dir, ".rig-roll")))
	item(t, heldOpen(t, dir), id)
}
