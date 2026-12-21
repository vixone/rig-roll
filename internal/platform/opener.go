package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// lookPath finds a program on PATH; tests replace it to fake an empty PATH.
var lookPath = exec.LookPath

var errNotFound = errors.New("not found")

func goos() string { return runtime.GOOS }

func have(name string) bool {
	_, err := lookPath(name)
	return err == nil
}

// isWSL reports whether this Linux runs inside Windows (WSL). A kernel
// release that cannot be read counts as not WSL.
func isWSL() bool {
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	return err == nil && wslRelease(string(b))
}

// wslRelease reads the kernel release text: WSL kernels name Microsoft.
func wslRelease(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "microsoft") || strings.Contains(s, "wsl")
}

// chooseOpener picks the program that opens an address in a browser, from
// the system, whether it is WSL, and what is on PATH. ok is false when there
// is none.
func chooseOpener(goos string, wsl bool, have func(string) bool, url string) (string, []string, bool) {
	switch goos {
	case "darwin":
		return "open", []string{url}, true
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", url}, true
	}
	names := []string{"xdg-open"}
	if wsl {
		names = []string{"wslview", "xdg-open", "explorer.exe"}
	}
	for _, n := range names {
		if have(n) {
			return n, []string{url}, true
		}
	}
	return "", nil, false
}

// chooseReveal picks the program that shows a file's folder. winPath turns a
// Linux path into a Windows one for explorer.exe under WSL; it is used only
// when wslpath is on PATH. Without it explorer.exe gets the Linux path, which
// it may not understand, but that is still better than nothing.
func chooseReveal(goos string, wsl bool, have func(string) bool, winPath func(string) string, path string) (string, []string, bool) {
	switch goos {
	case "darwin":
		return "open", []string{"-R", path}, true
	case "windows":
		return "explorer", []string{"/select,", path}, true
	}
	dir := filepath.Dir(path)
	if wsl {
		if have("wslview") {
			return "wslview", []string{dir}, true
		}
		if have("explorer.exe") {
			if have("wslpath") {
				dir = winPath(dir)
			}
			return "explorer.exe", []string{dir}, true
		}
	}
	if have("xdg-open") {
		return "xdg-open", []string{dir}, true
	}
	return "", nil, false
}

// labelFor is what the button that shows a file is called, or "" when
// nothing here can show a folder.
func labelFor(goos string, wsl bool, have func(string) bool) string {
	switch goos {
	case "darwin":
		return "Show in Finder"
	case "windows":
		return "Show in Explorer"
	}
	if _, _, ok := chooseReveal(goos, wsl, have, func(s string) string { return s }, "/x"); !ok {
		return ""
	}
	return "Show in folder"
}

func wslWinPath(dir string) string {
	out, err := exec.Command("wslpath", "-w", dir).Output()
	if err != nil {
		return dir
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		return s
	}
	return dir
}

// OpenURL opens an address in the default browser. With no browser to open
// (a server with no desktop), it says so in plain words.
func OpenURL(url string) error {
	cmd, args, ok := chooseOpener(goos(), goos() == "linux" && isWSL(), have, url)
	if !ok {
		return fmt.Errorf("No desktop here: open %s yourself.", url)
	}
	return exec.Command(cmd, args...).Start()
}

// Reveal shows a file in the system's file manager.
func Reveal(path string) error {
	cmd, args, ok := chooseReveal(goos(), goos() == "linux" && isWSL(), have, wslWinPath, path)
	if !ok {
		return errors.New("No desktop here: this computer has no way to show a folder.")
	}
	return exec.Command(cmd, args...).Start()
}

// RevealLabel is what the button that shows a file is called on this
// system, or "" when nothing here can show a folder (the page then hides
// the button).
func RevealLabel() string {
	return labelFor(goos(), goos() == "linux" && isWSL(), have)
}
