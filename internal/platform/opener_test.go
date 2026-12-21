package platform

import (
	"reflect"
	"strings"
	"testing"
)

func onPath(names ...string) func(string) bool {
	return func(n string) bool {
		for _, x := range names {
			if x == n {
				return true
			}
		}
		return false
	}
}

func TestTheBrowserOpenerIsChosenBySystem(t *testing.T) {
	cases := []struct {
		name string
		goos string
		wsl  bool
		have []string
		cmd  string
		args []string
		ok   bool
	}{
		{"mac", "darwin", false, nil, "open", []string{"http://x/"}, true},
		{"windows", "windows", false, nil, "rundll32", []string{"url.dll,FileProtocolHandler", "http://x/"}, true},
		{"linux with xdg-open", "linux", false, []string{"xdg-open"}, "xdg-open", []string{"http://x/"}, true},
		{"linux with nothing", "linux", false, nil, "", nil, false},
		{"linux ignores explorer.exe outside WSL", "linux", false, []string{"explorer.exe", "wslview"}, "", nil, false},
		{"wsl with wslview", "linux", true, []string{"wslview"}, "wslview", []string{"http://x/"}, true},
		{"wsl prefers wslview over xdg-open", "linux", true, []string{"xdg-open", "wslview"}, "wslview", []string{"http://x/"}, true},
		{"wsl with only xdg-open", "linux", true, []string{"xdg-open"}, "xdg-open", []string{"http://x/"}, true},
		{"wsl with only explorer.exe", "linux", true, []string{"explorer.exe"}, "explorer.exe", []string{"http://x/"}, true},
		{"wsl with nothing", "linux", true, nil, "", nil, false},
		{"freebsd with xdg-open", "freebsd", false, []string{"xdg-open"}, "xdg-open", []string{"http://x/"}, true},
	}
	for _, c := range cases {
		cmd, args, ok := chooseOpener(c.goos, c.wsl, onPath(c.have...), "http://x/")
		if cmd != c.cmd || !reflect.DeepEqual(args, c.args) || ok != c.ok {
			t.Errorf("%s: got %q %q %v, want %q %q %v", c.name, cmd, args, ok, c.cmd, c.args, c.ok)
		}
	}
}

func TestTheFolderOpenerIsChosenBySystem(t *testing.T) {
	winPath := func(p string) string { return `\\wsl.localhost\Ubuntu` + strings.ReplaceAll(p, "/", `\`) }
	cases := []struct {
		name string
		goos string
		wsl  bool
		have []string
		cmd  string
		args []string
		ok   bool
	}{
		{"mac", "darwin", false, nil, "open", []string{"-R", "/p/a.txt"}, true},
		{"windows", "windows", false, nil, "explorer", []string{"/select,", "/p/a.txt"}, true},
		{"linux with xdg-open", "linux", false, []string{"xdg-open"}, "xdg-open", []string{"/p"}, true},
		{"linux with nothing", "linux", false, nil, "", nil, false},
		{"wsl with wslview", "linux", true, []string{"wslview", "xdg-open"}, "wslview", []string{"/p"}, true},
		{"wsl with explorer.exe and wslpath", "linux", true, []string{"explorer.exe", "wslpath"}, "explorer.exe", []string{`\\wsl.localhost\Ubuntu\p`}, true},
		{"wsl with explorer.exe, no wslpath", "linux", true, []string{"explorer.exe"}, "explorer.exe", []string{"/p"}, true},
		{"wsl with only xdg-open", "linux", true, []string{"xdg-open"}, "xdg-open", []string{"/p"}, true},
		{"wsl with nothing", "linux", true, nil, "", nil, false},
	}
	for _, c := range cases {
		cmd, args, ok := chooseReveal(c.goos, c.wsl, onPath(c.have...), winPath, "/p/a.txt")
		if cmd != c.cmd || !reflect.DeepEqual(args, c.args) || ok != c.ok {
			t.Errorf("%s: got %q %q %v, want %q %q %v", c.name, cmd, args, ok, c.cmd, c.args, c.ok)
		}
	}
}

func TestWSLIsFoundFromTheKernelRelease(t *testing.T) {
	cases := map[string]bool{
		"5.15.153.1-microsoft-standard-WSL2\n": true,
		"4.4.0-19041-Microsoft":                true,
		"6.1.0-18-amd64":                       false,
		"":                                     false,
	}
	for s, want := range cases {
		if got := wslRelease(s); got != want {
			t.Errorf("wslRelease(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestWithNoOpenerTheErrorsArePlain(t *testing.T) {
	old := lookPath
	lookPath = func(string) (string, error) { return "", errNotFound }
	defer func() { lookPath = old }()
	if goos() == "darwin" || goos() == "windows" {
		t.Skip("macOS and Windows always have an opener")
	}
	err := OpenURL("http://127.0.0.1:4600/")
	if err == nil || err.Error() != "No desktop here: open http://127.0.0.1:4600/ yourself." {
		t.Fatalf("OpenURL: %v", err)
	}
	err = Reveal("/tmp/a.txt")
	if err == nil || !strings.HasPrefix(err.Error(), "No desktop here") {
		t.Fatalf("Reveal: %v", err)
	}
	if l := RevealLabel(); l != "" {
		t.Fatalf("RevealLabel = %q, want empty", l)
	}
}

func TestTheLabelNamesTheFileManager(t *testing.T) {
	cases := []struct {
		goos string
		wsl  bool
		have []string
		want string
	}{
		{"darwin", false, nil, "Show in Finder"},
		{"windows", false, nil, "Show in Explorer"},
		{"linux", false, []string{"xdg-open"}, "Show in folder"},
		{"linux", false, nil, ""},
		{"linux", true, []string{"explorer.exe"}, "Show in folder"},
		{"linux", true, nil, ""},
	}
	for _, c := range cases {
		if got := labelFor(c.goos, c.wsl, onPath(c.have...)); got != c.want {
			t.Errorf("%s wsl=%v %v: got %q, want %q", c.goos, c.wsl, c.have, got, c.want)
		}
	}
}
