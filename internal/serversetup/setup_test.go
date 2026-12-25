package serversetup

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

// fake is a server that answers as told and keeps what it was asked to run.
type fake struct {
	check string            // what the check says
	teams string            // registry.json
	fail  map[string]string // a part of a command that fails, with what it says
	ran   []string
	in    []string // what came on stdin
}

const fresh = "id=ubuntu\nname=Ubuntu 24.04.1 LTS\narch=aarch64\nsystemd=yes\nuid=0\nfree=40000\n"

func (f *fake) run(_ context.Context, command string, stdin io.Reader, stdout io.Writer) error {
	f.ran = append(f.ran, command)
	if stdin != nil {
		b, _ := io.ReadAll(stdin)
		f.in = append(f.in, string(b))
	}
	for part, said := range f.fail {
		if strings.Contains(command, part) {
			io.WriteString(stdout, said+"\n")
			return errors.New("exit 1")
		}
	}
	switch {
	case strings.Contains(command, "/etc/os-release"):
		io.WriteString(stdout, f.check)
	case strings.Contains(command, "registry.json"):
		io.WriteString(stdout, f.teams)
	case strings.Contains(command, "cat /home/rigroll/rig-roll-save"):
		io.WriteString(stdout, "a saved team")
	}
	return nil
}

// ran says how many commands held part.
func (f *fake) count(part string) int {
	n := 0
	for _, c := range f.ran {
		if strings.Contains(c, part) {
			n++
		}
	}
	return n
}

func options(t *testing.T, f *fake, answers ...bool) (Options, *strings.Builder, *[]string) {
	t.Helper()
	var out strings.Builder
	var asked []string
	bin := filepath.Join(t.TempDir(), "rig-roll")
	os.WriteFile(bin, []byte("the binary"), 0o755)
	return Options{Run: f.run, Out: &out, GitName: "Ann O'Neil", GitEmail: "ann@example.com", Source: "/src/rig-roll",
		Build: func(_ context.Context, arch string) (string, func(), error) {
			if arch != "arm64" {
				t.Error("built for", arch)
			}
			return bin, func() {}, nil
		},
		Ask: func(q string, otherwise bool) (bool, error) {
			asked = append(asked, q)
			if len(answers) == 0 {
				return otherwise, nil
			}
			a := answers[0]
			answers = answers[1:]
			return a, nil
		},
	}, &out, &asked
}

func TestANoChangesNothingOnTheServer(t *testing.T) {
	f := &fake{check: fresh}
	o, out, asked := options(t, f, false)
	if err := Setup(context.Background(), o); !errors.Is(err, ErrNo) {
		t.Fatal(err)
	}
	if len(f.ran) != 1 || len(*asked) != 1 {
		t.Fatalf("ran %q, asked %q", f.ran, *asked)
	}
	for _, w := range []string{"Ubuntu 24.04.1 LTS", "git openssh-client", "Node " + NodeVersion, "Go " + GoVersion, "Pi " + PiVersion, "Chromium", "rigroll", "127.0.0.1:4600"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("what it will install does not say %q:\n%s", w, out)
		}
	}
}

func TestAServerThatWillNotDoIsRefusedBeforeTheQuestion(t *testing.T) {
	for check, want := range map[string]string{
		strings.Replace(fresh, "id=ubuntu", "id=fedora", 1):      "Ubuntu and Debian",
		strings.Replace(fresh, "arch=aarch64", "arch=armv7l", 1): "x86-64",
		strings.Replace(fresh, "systemd=yes\n", "", 1):           "systemd",
		strings.Replace(fresh, "uid=0", "uid=1000", 1):           "asks for a password",
		fresh + "user=yes\n":                                     "already a user named rigroll",
		fresh + "taken=/usr/local/bin/pi\n":                      "/usr/local/bin/pi",
		fresh + "port=taken\n":                                   "port 4600",
		strings.Replace(fresh, "free=40000", "free=900", 1):      "disk",
		"": "Ubuntu and Debian",
	} {
		f := &fake{check: check}
		o, _, asked := options(t, f)
		err := Setup(context.Background(), o)
		if err == nil || !strings.Contains(err.Error(), want) || len(f.ran) != 1 || len(*asked) != 0 {
			t.Errorf("%q: %v (ran %d, asked %q)", want, err, len(f.ran), *asked)
		}
	}
}

func TestAFailedStepIsNamedAndASecondRunGoesThroughThemAll(t *testing.T) {
	f := &fake{check: fresh, fail: map[string]string{"install-browser": "no space left"}}
	o, _, _ := options(t, f, true)
	err := Setup(context.Background(), o)
	if err == nil || !strings.Contains(err.Error(), `"Chromium"`) || !strings.Contains(err.Error(), "no space left") || !strings.Contains(err.Error(), "run the same command again") {
		t.Fatal(err)
	}
	if f.count("useradd") != 0 || f.count("systemctl enable") != 0 {
		t.Fatal("it went on after the failed step")
	}

	// The second run finds the half-made setup: its own user, not yet a service.
	f = &fake{check: fresh + "ours=yes\nuser=yes\n"}
	o, out, asked := options(t, f, true)
	if err := Setup(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 1 {
		t.Error("asked", *asked)
	}
	all := strings.Join(f.ran, "\n")
	for _, want := range []string{"apt-get install", "node-v" + NodeVersion + "-linux-arm64.tar.xz", "go" + GoVersion + ".linux-arm64.tar.gz",
		"pi-coding-agent@" + PiVersion, "install-browser chromium", "useradd", "Neil", "rig-roll.new", "systemctl enable rig-roll"} {
		if !strings.Contains(all, want) {
			t.Errorf("no step did %q", want)
		}
	}
	for _, c := range f.ran {
		if strings.HasPrefix(c, "sudo") {
			t.Error("root needs no sudo:", c)
		}
	}
	if len(f.in) != 1 || f.in[0] != "the binary" {
		t.Errorf("the binary went as %q", f.in)
	}
	if !strings.Contains(out.String(), "Chromium") {
		t.Error("the steps are not shown:", out)
	}
}

func TestSudoIsUsedForTheStepsAndNotForTheCheck(t *testing.T) {
	f := &fake{check: strings.Replace(fresh, "uid=0", "uid=1000\nsudo=yes", 1)}
	o, _, _ := options(t, f, true)
	if err := Setup(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for i, c := range f.ran {
		if got := strings.HasPrefix(c, "sudo -n sh -c "); got != (i > 0) {
			t.Errorf("command %d: sudo %v", i, got)
		}
	}
}

func TestUpdateNeedsASetupAndAsksNothing(t *testing.T) {
	f := &fake{check: fresh}
	o, _, _ := options(t, f)
	if err := Update(context.Background(), o); err == nil || !strings.Contains(err.Error(), "server setup") || len(f.ran) != 1 {
		t.Fatal(err, f.ran)
	}
	f = &fake{check: fresh + "installed=yes\nours=yes\nuser=yes\nport=taken\n"}
	o, _, asked := options(t, f)
	if err := Update(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 0 || f.count("rig-roll.new") != 1 || f.count("systemctl restart rig-roll") != 1 || f.count("userdel") != 0 {
		t.Fatal(*asked, f.ran)
	}
}

const two = `[{"id":"shop","name":"Demo shop","project":"/home/rigroll/shop"},{"id":"docs","name":"Docs","project":"/home/rigroll/docs"}]`

const installed = fresh + "installed=yes\nours=yes\nuser=yes\n"

func TestRemoveNamesTheTeamsAndRemovesNothingWithoutAYes(t *testing.T) {
	f := &fake{check: installed, teams: two}
	o, out, asked := options(t, f) // Enter alone: no
	gone, err := Remove(context.Background(), o, "box", t.TempDir())
	if gone || !errors.Is(err, ErrNo) {
		t.Fatal(gone, err)
	}
	for _, w := range []string{"Demo shop", "Docs", "/home/rigroll", "packages stay"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("no %q in:\n%s", w, out)
		}
	}
	if len(*asked) != 1 || f.count("systemctl stop") != 0 || f.count("userdel") != 0 || f.count("rig-roll save") != 0 {
		t.Fatal(*asked, f.ran)
	}
}

func TestNoAnswerToTheSaveQuestionRemovesNothing(t *testing.T) {
	f := &fake{check: installed, teams: two}
	o, _, _ := options(t, f)
	o.Ask = func(q string, _ bool) (bool, error) {
		if strings.HasPrefix(q, "Save") {
			return false, ErrNo
		}
		return true, nil
	}
	gone, err := Remove(context.Background(), o, "box", t.TempDir())
	if gone || !errors.Is(err, ErrNo) || f.count("systemctl stop") != 0 || f.count("userdel") != 0 {
		t.Fatal(gone, err, f.ran)
	}
}

func TestRemoveSavesTheTeamsFirst(t *testing.T) {
	f := &fake{check: installed, teams: two}
	o, _, asked := options(t, f, true) // yes, and Enter to the save
	dir := t.TempDir()
	gone, err := Remove(context.Background(), o, "box", dir)
	if !gone || err != nil || len(*asked) != 2 {
		t.Fatal(gone, err, *asked)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.tar.gz"))
	if len(files) != 2 {
		t.Fatal(files)
	}
	for _, p := range files {
		b, _ := os.ReadFile(p)
		fi, _ := os.Stat(p)
		if string(b) != "a saved team" || fi.Mode().Perm() != 0o600 {
			t.Error(p, string(b), fi.Mode())
		}
	}
	all := strings.Join(f.ran, "\n")
	stop, save, del := strings.Index(all, "systemctl stop rig-roll"), strings.LastIndex(all, "rig-roll save"), strings.Index(all, "userdel")
	if stop < 0 || save < stop || del < save {
		t.Error("stop, save, delete in this order:", stop, save, del)
	}
}

func TestAFailedSaveRemovesNothingAndStartsTheServerAgain(t *testing.T) {
	f := &fake{check: installed, teams: two, fail: map[string]string{"rig-roll save": "disk full"}}
	o, _, _ := options(t, f, true)
	dir := t.TempDir()
	gone, err := Remove(context.Background(), o, "box", dir)
	if gone || err == nil || !strings.Contains(err.Error(), "disk full") || !strings.Contains(err.Error(), "Nothing was removed") {
		t.Fatal(gone, err)
	}
	if f.count("userdel") != 0 || f.count("systemctl start rig-roll") != 1 {
		t.Fatal(f.ran)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Error("a file is left:", files)
	}
}

// Every script must at least be read by a shell.
func TestTheScriptsAreShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip(err)
	}
	all := append(steps("amd64", "a'b $(x)", "`y`", "abc"), step{"check", checkScript}, step{"remove", removeScript})
	for _, s := range all {
		if left := regexp.MustCompile(`@[A-Z]+@`).FindString(s.script); left != "" {
			t.Errorf("%s: %s was not filled in", s.name, left)
		}
		cmd := exec.Command(sh, "-n")
		cmd.Stdin = strings.NewReader(s.script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", s.name, err, out)
		}
	}
	for _, arch := range []string{"amd64", "arm64"} {
		for _, sum := range []string{nodeFiles[arch][1], goSums[arch]} {
			if len(sum) != 64 {
				t.Errorf("%s: a sha256 has 64 characters, %q has %d", arch, sum, len(sum))
			}
		}
	}
}

func TestTheVersionsAreTheDockerImagesAndTheModules(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	docker := read("Dockerfile")
	for _, want := range []string{"ARG PI_VERSION=" + PiVersion + "\n", "ARG PLAYWRIGHT_CLI_VERSION=" + PlaywrightVersion + "\n",
		"node:" + strings.Split(NodeVersion, ".")[0] + "-"} {
		if !strings.Contains(docker, want) {
			t.Errorf("the Dockerfile does not have %q", want)
		}
	}
	mod := regexp.MustCompile(`(?m)^go (\d+\.\d+)`).FindStringSubmatch(read("go.mod"))
	if !strings.HasPrefix(GoVersion, mod[1]+".") {
		t.Errorf("go.mod asks for Go %s, setup installs %s", mod[1], GoVersion)
	}
}

// Ctrl-C before anything is changed on the server says so.
func TestCtrlCBeforeAnythingChangesIsNoAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		at, check string
		command   func(context.Context, Options) error
	}{
		"setup, looking":   {"os-release", fresh, Setup},
		"update, looking":  {"os-release", installed, Update},
		"update, building": {"build", installed, Update},
		"remove, looking":  {"os-release", installed, func(ctx context.Context, o Options) error { _, err := Remove(ctx, o, "box", ""); return err }},
		"remove, listing":  {"registry.json", installed, func(ctx context.Context, o Options) error { _, err := Remove(ctx, o, "box", ""); return err }},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		f := &fake{check: c.check}
		o, _, _ := options(t, f)
		o.Run = func(ctx context.Context, command string, stdin io.Reader, stdout io.Writer) error {
			if strings.Contains(command, c.at) {
				cancel()
				return ctx.Err()
			}
			return f.run(ctx, command, stdin, stdout)
		}
		if c.at == "build" {
			o.Build = func(ctx context.Context, _ string) (string, func(), error) {
				cancel()
				return "", nil, ctx.Err()
			}
		}
		if err := c.command(ctx, o); err != ErrNo {
			t.Errorf("%s: %v", name, err)
		}
		cancel()
	}
}
