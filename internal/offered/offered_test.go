package offered

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

// entries are the names left in rig-roll's offered folder.
func entries(home string) []string {
	var out []string
	es, _ := os.ReadDir(filepath.Join(home, "offered"))
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestInstallAndRemove(t *testing.T) {
	pitest.Use(t)
	home := t.TempDir()
	var files []bool
	s := NewStore(home, func(_ string, f bool) { files = append(files, f) })
	defer s.Close()
	for _, e := range Extras {
		if err := s.Install(e.ID); err != nil {
			t.Fatal(err)
		}
		path, version := s.Find(e.ID)
		if !strings.HasPrefix(path, filepath.Join(home, "offered", e.ID, "npm", "node_modules")) || version != e.Version {
			t.Fatalf("%s: %q %q", e.ID, path, version)
		}
	}
	if got := entries(home); !slices.Equal(got, []string{"design", "web"}) {
		t.Fatalf("left behind: %v", got)
	}
	if err := s.Remove("web"); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Find("web"); p != "" {
		t.Fatalf("still there: %s", p)
	}
	if got := entries(home); !slices.Equal(got, []string{"design"}) {
		t.Fatalf("left behind: %v", got)
	}
	if err := s.Remove("web"); err != nil {
		t.Fatalf("removing what is not there: %v", err)
	}
	// Each operation says when it begins and when it has ended.
	if want := []bool{false, true, false, true, true, true}; !slices.Equal(files, want) {
		t.Fatalf("changes: %v", files)
	}
	if err := s.Install("nothing"); err == nil {
		t.Fatal("an unknown extra")
	}
}

// A failed install keeps the last line Pi said and leaves nothing that
// counts as installed; the next try works.
func TestAFailedInstall(t *testing.T) {
	pitest.Use(t)
	home := t.TempDir()
	s := NewStore(home, nil)
	defer s.Close()
	const last = "Error: npm install pi-web-access failed with code 1"
	t.Setenv("FAKEPI_INSTALL_FAIL", last)
	if err := s.Install("web"); err == nil || err.Error() != last {
		t.Fatalf("install: %v", err)
	}
	installing, failed := s.Status("web")
	if p, _ := s.Find("web"); p != "" || installing || failed != last || len(entries(home)) != 0 {
		t.Fatalf("after a failure: %q %v %q %v", p, installing, failed, entries(home))
	}
	t.Setenv("FAKEPI_INSTALL_FAIL", "")
	t.Setenv("FAKEPI_INSTALL_EMPTY", "1")
	if err := s.Install("web"); err == nil || !strings.Contains(err.Error(), "package is not there") || len(entries(home)) != 0 {
		t.Fatalf("Pi ended well with nothing: %v %v", err, entries(home))
	}
	t.Setenv("FAKEPI_INSTALL_EMPTY", "")
	if err := s.Install("web"); err != nil {
		t.Fatal(err)
	}
	if _, failed := s.Status("web"); failed != "" {
		t.Fatalf("the old failure stays: %s", failed)
	}
}

// Start returns at once; while it runs a second install and Remove are
// refused, and Close stops it.
func TestOneAtATime(t *testing.T) {
	pitest.Use(t)
	t.Setenv("FAKEPI_INSTALL_DELAY_MS", "60000")
	home := t.TempDir()
	s := NewStore(home, nil)
	if err := s.Start("web"); err != nil {
		t.Fatal(err)
	}
	if installing, _ := s.Status("web"); !installing {
		t.Fatal("not installing")
	}
	if err := s.Start("web"); err == nil {
		t.Fatal("a second install")
	}
	if err := s.Remove("web"); err == nil {
		t.Fatal("removed while it installs")
	}
	began := time.Now()
	s.Close()
	if time.Since(began) > 20*time.Second || len(entries(home)) != 0 {
		t.Fatalf("Close: %v, %v", time.Since(began), entries(home))
	}
	if err := s.Start("web"); err == nil {
		t.Fatal("an install after Close")
	}
}
