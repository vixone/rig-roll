package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// ShellQuote is s as one word of a shell command, taken as it is.
func ShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// ExpandHome turns a leading ~ ("~" alone, or before a slash) into the home
// folder. Any other path, and any path when there is no home folder, comes
// back as it was.
func ExpandHome(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`) {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p, err
	}
	return filepath.Join(home, p[1:]), nil
}
