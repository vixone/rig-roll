package ofs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// failWrites makes the live writes for which fail is true (they count from
// 1) fail and leave the file as it was.
func failWrites(t *testing.T, fail func(n int) bool) {
	t.Helper()
	n := 0
	writeFile = func(p string, b []byte, m os.FileMode) error {
		if n++; fail(n) {
			return errors.New("disk full")
		}
		return os.WriteFile(p, b, m)
	}
	t.Cleanup(func() { writeFile = os.WriteFile })
}

func planned(t *testing.T) (p *UpdatePlan, live, backups string) {
	t.Helper()
	src, live, backups := twoDefs(t)
	p, err := PlanUpdate(src, live, false)
	if err != nil || len(p.Files) < 2 {
		t.Fatal(p, err)
	}
	return p, live, backups
}

func TestAFailedUpdateThatIsPutBackSaysNothingChanged(t *testing.T) {
	p, live, backups := planned(t)
	failWrites(t, func(n int) bool { return n == 2 })
	_, err := WriteUpdate(p, backups)
	if err == nil || !strings.Contains(err.Error(), NothingChanged) {
		t.Fatal(err)
	}
	for _, f := range p.Files {
		if read(t, live, f.Path) != string(f.Old) {
			t.Error("not put back:", f.Path)
		}
	}
}

func TestAFailedUpdateNamesTheFilesLeftChanged(t *testing.T) {
	p, _, backups := planned(t)
	failWrites(t, func(n int) bool { return n >= 2 })
	_, err := WriteUpdate(p, backups)
	if err == nil || strings.Contains(err.Error(), NothingChanged) ||
		!strings.Contains(err.Error(), "left changed: "+p.Files[0].Path+". ") || !strings.Contains(err.Error(), "kept in "+backups) {
		t.Fatal(err)
	}
}

func TestAFailedUndoThatIsPutBackSaysNothingChanged(t *testing.T) {
	p, live, backups := planned(t)
	if _, err := WriteUpdate(p, backups); err != nil {
		t.Fatal(err)
	}
	gone := p.Files[0].Path // not there before the undo, so not there after it
	for _, f := range p.Files {
		gone = max(gone, f.Path)
	}
	if err := os.Remove(filepath.Join(live, gone)); err != nil {
		t.Fatal(err)
	}
	failWrites(t, func(n int) bool { return n == 2 })
	_, _, err := UndoUpdate(live, backups)
	if err == nil || !strings.Contains(err.Error(), NothingChanged) {
		t.Fatal(err)
	}
	for _, f := range p.Files {
		if f.Path != gone && read(t, live, f.Path) != string(f.New) {
			t.Error("not put back:", f.Path)
		}
	}
	if _, err := os.Stat(filepath.Join(live, gone)); !os.IsNotExist(err) {
		t.Error("the undo left a file behind:", gone, err)
	}
}

func TestAFailedUndoNamesTheFilesLeftChanged(t *testing.T) {
	p, live, backups := planned(t)
	dir, err := WriteUpdate(p, backups)
	if err != nil {
		t.Fatal(err)
	}
	first := p.Files[0].Path
	for _, f := range p.Files {
		first = min(first, f.Path)
	}
	failWrites(t, func(n int) bool { return n >= 2 })
	_, _, err = UndoUpdate(live, backups)
	if err == nil || strings.Contains(err.Error(), NothingChanged) ||
		!strings.Contains(err.Error(), "left changed: "+first+". ") || !strings.Contains(err.Error(), "kept in "+dir) {
		t.Fatal(err)
	}
}

func TestARestoreNamesEveryFileItCouldNotPutBack(t *testing.T) {
	p, live, backups := planned(t)
	dir, err := WriteUpdate(p, backups)
	if err != nil {
		t.Fatal(err)
	}
	failWrites(t, func(int) bool { return true })
	err = RestoreBackup(dir, live)
	if err == nil {
		t.Fatal("no error")
	}
	for _, f := range p.Files {
		if !strings.Contains(err.Error(), f.Path) {
			t.Error("not named:", f.Path, err)
		}
	}
}
