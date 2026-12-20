// Package platform holds everything that differs between operating systems:
// starting a process in the background, stopping a process and its children,
// and opening a page or a folder for the person at the machine.
package platform

import (
	"os/exec"
	"runtime"
)

// OpenURL opens an address in the default browser.
func OpenURL(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

// RevealLabel is what the button that shows a file is called on this system.
func RevealLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "Show in Finder"
	case "windows":
		return "Show in Explorer"
	default:
		return "Show in folder"
	}
}
