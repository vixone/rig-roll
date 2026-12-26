package hub

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"rigroll/internal/factory"
)

func TestWhatAnotherComputerSendsKeepsItsLettersWhole(t *testing.T) {
	got := checked(factory.Passed{Title: strings.Repeat("ä", 300), Nothing: "a  " + strings.Repeat("ä", 600)})
	if want := strings.Repeat("ä", 199) + "…"; got.Title != want {
		t.Errorf("title %q", got.Title)
	}
	if want := "a " + strings.Repeat("ä", 497) + "…"; got.Nothing != want {
		t.Errorf("nothing %q", got.Nothing)
	}
}

func TestTheInstallLogKeepsItsLettersWhole(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in npm is a shell script")
	}
	dir := t.TempDir()
	// 4001 bytes: the last 3000 start in the middle of a letter.
	if err := os.WriteFile(filepath.Join(dir, "out"), []byte(strings.Repeat("ä", 2000)+"a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "npm"), []byte("#!/bin/sh\n/bin/cat \""+dir+"/out\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	h := &Hub{}
	if err := h.InstallPi(); err != nil {
		t.Fatal(err)
	}
	for range 500 {
		h.imu.Lock()
		busy, log := h.installing, h.installLog
		h.imu.Unlock()
		if !busy {
			if !utf8.ValidString(log) || !strings.HasSuffix(log, "äa") {
				t.Errorf("valid %v, %d bytes", utf8.ValidString(log), len(log))
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the install did not end")
}
