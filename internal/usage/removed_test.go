package usage

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// A session file that is deleted after Keep leaves every figure as it was,
// and is counted once while its file is still there.
func TestADeletedSessionStillCounts(t *testing.T) {
	dir, kept := t.TempDir(), filepath.Join(t.TempDir(), "kept")
	const a, b = "2026-12-22T10-00-00-000Z_team-builder-T-7.jsonl", "2026-12-23T10-00-00-000Z_team-builder-T-7.jsonl"
	write(t, dir, a, open1+system+owner+ask("a1", "2026-12-22T10:00:02Z", 1000, call)+result)
	write(t, dir, b, open1+ask("a1", "2026-12-23T10:00:02Z", 3000, "")) // the same id, started again
	read := func() []*Session {
		t.Helper()
		all, n, total := (&Index{Dir: dir, Removed: kept}).Sessions(20 * time.Second)
		if n != total || len(all) != 2 {
			t.Fatalf("%d sessions, %d of %d read", len(all), n, total)
		}
		if all[0].First.After(all[1].First) {
			all[0], all[1] = all[1], all[0]
		}
		return all
	}
	before := read()
	for _, name := range []string{a, b} {
		if err := Keep(filepath.Join(dir, name), kept); err != nil {
			t.Fatal(err)
		}
		if got := read(); !reflect.DeepEqual(got, before) {
			t.Fatalf("with both: %+v\nwant %+v", got, before)
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
		if got := read(); !reflect.DeepEqual(got, before) {
			t.Fatalf("without the file: %+v\nwant %+v", got, before)
		}
	}
	x := &Index{Dir: dir, Removed: kept}
	if _, err := x.Conversation("team-builder-T-7"); err != ErrRemoved {
		t.Fatalf("its text: %v", err)
	}
	if _, err := x.Conversation("team-builder-T-8"); err != ErrNoConversation {
		t.Fatalf("no such session: %v", err)
	}
}

func TestKeepSaysWhenItCannot(t *testing.T) {
	if err := Keep(filepath.Join(t.TempDir(), "2026-12-22T10-00-00-000Z_team-lead.jsonl"), t.TempDir()); err == nil {
		t.Fatal("a file that cannot be read was kept")
	}
}
