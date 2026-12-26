package hub

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"rigroll/internal/factory"
)

// reformatted is a copy of a save file whose manifest has another format
// number, or with 0 none.
func reformatted(t *testing.T, file string, n int) string {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	first := true
	for tr := tar.NewReader(zr); ; first = false {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if first {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			delete(m, "format")
			if n > 0 {
				m["format"] = n
			}
			b, _ = json.Marshal(m)
			h.Size = int64(len(b))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		tw.Write(b)
	}
	tw.Close()
	zw.Close()
	to := filepath.Join(t.TempDir(), "old.rigroll")
	if err := os.WriteFile(to, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return to
}

func TestARestoreRefusesATeamFromBeforeTheFirstRelease(t *testing.T) {
	h, _, file := savedTeam(t)
	h.Close()
	h2 := otherHub(t)
	at := realDir(t)
	for _, n := range []int{0, factory.OldestFormat - 1} {
		old := reformatted(t, file, n)
		before := tree(t, at)
		_, err := h2.RestoreTeam(old, filepath.Join(at, "p"), false)
		want := old + " holds a team whose files are from before the first release of rig-roll. Nothing was changed. Start that team once with rig-roll v0.1.0 where it came from, then save it again with this rig-roll."
		if err == nil || err.Error() != want {
			t.Errorf("format %d: %v", n, err)
		}
		if tree(t, at) != before || len(h2.Entries()) != 0 {
			t.Errorf("format %d: something was written", n)
		}
	}
	// The same file with today's number is read: the rewrite is sound.
	if _, err := h2.RestoreTeam(reformatted(t, file, factory.OldestFormat), filepath.Join(at, "p"), false); err != nil {
		t.Fatal(err)
	}
}
