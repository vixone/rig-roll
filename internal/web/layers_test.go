package web

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The page's layers have one order, written once in :root: content, popovers,
// windows, the error message. Nothing on the page picks a z-index of its own.
func TestWindowsLieAboveThePage(t *testing.T) {
	src := string(page)
	layers := map[string]int{}
	defs := regexp.MustCompile(`(--z-[a-z]+):\s*(\d+)\s*[;}]`).FindAllStringSubmatch(src, -1)
	for _, m := range defs {
		if _, twice := layers[m[1]]; twice {
			t.Errorf("%s is set twice; the order belongs in one place", m[1])
		}
		layers[m[1]], _ = strconv.Atoi(m[2])
	}
	if n := len(regexp.MustCompile(`--z-[a-z]+:`).FindAllString(src, -1)); n != len(defs) {
		t.Errorf("%d layers are set but %d have a plain number", n, len(defs))
	}
	window, toast := layers["--z-window"], layers["--z-toast"]
	if window == 0 || toast <= window {
		t.Errorf("the error message (%d) must lie above the windows (%d)", toast, window)
	}
	for name, z := range layers {
		if name != "--z-window" && name != "--z-toast" && z >= window {
			t.Errorf("%s (%d) must lie below the windows (%d)", name, z, window)
		}
	}

	// The backdrop is the first element each window returns. Its class says
	// which layer it is on, and no variant of the class may say another.
	script := pageScript(t)
	backdrop := regexp.MustCompile(`return h\('div', \{ class: 'veil(?: [a-z]+)*'`)
	for _, name := range []string{"viewSettings", "viewSwitcher", "viewNewFactory", "viewRemove", "viewSkill", "viewKeys", "viewPhone", "viewPause", "viewCrew", "serverWindow"} {
		if !backdrop.MatchString(fn(t, script, name)) {
			t.Errorf("%s has no backdrop of the class veil", name)
		}
	}
	if !regexp.MustCompile(`\n\.veil\{[^}]*z-index:var\(--z-window\)`).MatchString(src) {
		t.Error("the windows' backdrop is not on the windows' layer")
	}
	if m := regexp.MustCompile(`\.veil\.[a-z]+\{[^}]*z-index`).FindString(src); m != "" {
		t.Errorf("a variant of the backdrop picks a layer of its own: %s", m)
	}
	if !regexp.MustCompile(`\n\.toast\{[^}]*z-index:var\(--z-toast\)`).MatchString(src) {
		t.Error("the error message is not on its own layer")
	}

	uses := regexp.MustCompile(`z-index:\s*([^;'"}]*)`).FindAllStringSubmatch(src, -1)
	if len(uses) == 0 {
		t.Error("the page has no z-index")
	}
	named := regexp.MustCompile(`^var\((--z-[a-z]+)\)$`)
	for _, u := range uses {
		if m := named.FindStringSubmatch(strings.TrimSpace(u[1])); m == nil || layers[m[1]] == 0 {
			t.Errorf("%q is not one of the page's layers", u[0])
		}
	}
	if strings.Contains(script, "zIndex") {
		t.Error("the script sets a z-index by hand; use a layer's name in the style")
	}
}
