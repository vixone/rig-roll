package platform

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
)

// lookPath finds a program on PATH; tests replace it to fake an empty PATH.
var lookPath = exec.LookPath

var errNotFound = errors.New("not found")

func goos() string { return runtime.GOOS }

func have(name string) bool {
	_, err := lookPath(name)
	return err == nil
}

// chooseOpener picks the program that opens an address in a browser, from
// the system and what is on PATH. ok is false when there is none.
func chooseOpener(goos string, have func(string) bool, url string) (string, []string, bool) {
	if goos == "darwin" {
		return "open", []string{url}, true
	}
	if have("xdg-open") {
		return "xdg-open", []string{url}, true
	}
	return "", nil, false
}

// chooseReveal picks the program that shows a file's folder.
func chooseReveal(goos string, have func(string) bool, path string) (string, []string, bool) {
	if goos == "darwin" {
		return "open", []string{"-R", path}, true
	}
	if have("xdg-open") {
		return "xdg-open", []string{filepath.Dir(path)}, true
	}
	return "", nil, false
}

// labelFor is what the button that shows a file is called, or "" when
// nothing here can show a folder.
func labelFor(goos string, have func(string) bool) string {
	if goos == "darwin" {
		return "Show in Finder"
	}
	if _, _, ok := chooseReveal(goos, have, "/x"); !ok {
		return ""
	}
	return "Show in folder"
}

// OpenURL opens an address in the default browser. With no browser to open
// (a server with no desktop), it says so in plain words.
func OpenURL(url string) error {
	cmd, args, ok := chooseOpener(goos(), have, url)
	if !ok {
		return fmt.Errorf("No desktop here: open %s yourself.", url)
	}
	return startAndReap(cmd, args...)
}

// Reveal shows a file in the system's file manager.
func Reveal(path string) error {
	cmd, args, ok := chooseReveal(goos(), have, path)
	if !ok {
		return errors.New("No desktop here: this computer has no way to show a folder.")
	}
	return startAndReap(cmd, args...)
}

// startAndReap starts a program and waits for it in the background, so no
// dead process stays behind.
func startAndReap(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// RevealLabel is what the button that shows a file is called on this
// system, or "" when nothing here can show a folder (the page then hides
// the button).
func RevealLabel() string {
	return labelFor(goos(), have)
}
