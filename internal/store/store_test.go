package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

type big struct {
	N    int
	Fill string
}

// TestKillMidWriteLeavesAWholeFile kills a process that writes a large state
// file over and over; the file must still read as one whole version.
func TestKillMidWriteLeavesAWholeFile(t *testing.T) {
	if p := os.Getenv("STORE_WRITER"); p != "" {
		fill := strings.Repeat("x", 4<<20)
		for n := 1; ; n++ {
			WriteJSON(p, big{n, fill})
		}
	}
	path := filepath.Join(t.TempDir(), "state.json")
	if err := WriteJSON(path, big{0, "first"}); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 5; round++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestKillMidWriteLeavesAWholeFile$")
		// The writer flushes every save to disk, as a hub that runs for
		// real does: pitest.Main switched that off for the tests.
		cmd.Env = append(os.Environ(), "STORE_WRITER="+path, NoSyncEnv+"=")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(150+round*70) * time.Millisecond)
		cmd.Process.Kill()
		cmd.Wait()
		var v big
		ok, err := ReadJSON(path, &v)
		if !ok || err != nil {
			t.Fatalf("round %d: the file does not read: ok=%v err=%v", round, ok, err)
		}
	}
}

func TestReadMissingIsNotAnError(t *testing.T) {
	var v big
	ok, err := ReadJSON(filepath.Join(t.TempDir(), "none.json"), &v)
	if ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestTailDropsAnUnfinishedLine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log.jsonl")
	for i := 0; i < 5; i++ {
		if err := Append(p, map[string]int{"i": i}); err != nil {
			t.Fatal(err)
		}
	}
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"i":`)
	f.Close()
	lines, err := Tail(p, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 || string(lines[2]) != `{"i":4}` {
		t.Fatalf("%q", lines)
	}
}
