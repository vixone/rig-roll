//go:build unix

package builder

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// The builder's error file is its Pi's to write: rig-roll keeps none of it
// open, or each restart of that Pi leaves one more.
func TestTheBuildersErrorFileIsNotLeftOpen(t *testing.T) {
	b, _ := newBuilder(t)
	c, err := b.Open("factory")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.ensure(c.ID); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(b.dir, "run", "pi.stderr"))
	if err != nil {
		t.Fatal(err)
	}
	file := info.Sys().(*syscall.Stat_t)
	for fd := 3; fd < 1024; fd++ {
		var st syscall.Stat_t
		if syscall.Fstat(fd, &st) == nil && st.Dev == file.Dev && st.Ino == file.Ino {
			t.Fatalf("pi.stderr is still open here, as descriptor %d", fd)
		}
	}
}
