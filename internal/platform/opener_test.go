package platform

import (
	"reflect"
	"runtime"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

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
		have []string
		cmd  string
		args []string
		ok   bool
	}{
		{"mac", "darwin", nil, "open", []string{"http://x/"}, true},
		{"linux with xdg-open", "linux", []string{"xdg-open"}, "xdg-open", []string{"http://x/"}, true},
		{"linux with nothing", "linux", nil, "", nil, false},
		{"freebsd with xdg-open", "freebsd", []string{"xdg-open"}, "xdg-open", []string{"http://x/"}, true},
	}
	for _, c := range cases {
		cmd, args, ok := chooseOpener(c.goos, onPath(c.have...), "http://x/")
		if cmd != c.cmd || !reflect.DeepEqual(args, c.args) || ok != c.ok {
			t.Errorf("%s: got %q %q %v, want %q %q %v", c.name, cmd, args, ok, c.cmd, c.args, c.ok)
		}
	}
}

func TestTheFolderOpenerIsChosenBySystem(t *testing.T) {
	cases := []struct {
		name string
		goos string
		have []string
		cmd  string
		args []string
		ok   bool
	}{
		{"mac", "darwin", nil, "open", []string{"-R", "/p/a.txt"}, true},
		{"linux with xdg-open", "linux", []string{"xdg-open"}, "xdg-open", []string{"/p"}, true},
		{"linux with nothing", "linux", nil, "", nil, false},
	}
	for _, c := range cases {
		cmd, args, ok := chooseReveal(c.goos, onPath(c.have...), "/p/a.txt")
		if cmd != c.cmd || !reflect.DeepEqual(args, c.args) || ok != c.ok {
			t.Errorf("%s: got %q %q %v, want %q %q %v", c.name, cmd, args, ok, c.cmd, c.args, c.ok)
		}
	}
}

func TestWithNoOpenerTheErrorsArePlain(t *testing.T) {
	old := lookPath
	lookPath = func(string) (string, error) { return "", errNotFound }
	defer func() { lookPath = old }()
	if runtime.GOOS == "darwin" {
		t.Skip("macOS always has an opener")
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
		have []string
		want string
	}{
		{"darwin", nil, "Show in Finder"},
		{"linux", []string{"xdg-open"}, "Show in folder"},
		{"linux", nil, ""},
	}
	for _, c := range cases {
		if got := labelFor(c.goos, onPath(c.have...)); got != c.want {
			t.Errorf("%s %v: got %q, want %q", c.goos, c.have, got, c.want)
		}
	}
}
