package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// --- tools and folders that outlive the container ---

// named is the owner's .env: a Debian package, and a command that installs
// into the home folder. The command ends in false, to show that a failing one
// does not keep rig-roll from starting.
const named = `RIGROLL_PACKAGES=cargo
RIGROLL_SETUP='mkdir -p ~/.local/bin; printf "#!/bin/sh\necho from-setup\n" > ~/.local/bin/from-setup; chmod +x ~/.local/bin/from-setup; false'
`

// install is what a member does for itself, without root: one tool each with
// cargo, npm and pip. The fake pi and rig-roll stand for older ones kept in
// the home folder.
const install = `cd /tmp
cargo init -q --vcs none --name kept-crate kept-crate
cargo install -q --path kept-crate
npm install -g --silent semver
pip install -q --user cowsay
for d in ~/.cargo/bin ~/.local/bin ~/go/bin; do
	mkdir -p $d
	for p in pi rig-roll; do printf '#!/bin/sh\necho an old one\n' > $d/$p; chmod +x $d/$p; done
done`

// stillThere runs each tool from the member's PATH.
const stillThere = `cargo --version
kept-crate
semver 1.2.3
cowsay -t kept
from-setup
test "$(command -v pi)" = /usr/local/bin/pi
test "$(command -v rig-roll)" = /usr/local/bin/rig-roll
pi --version`

// asMember runs a script with the environment of the Analyst's Pi.
func (t *try) asMember(script string) (string, error) {
	return t.compose("exec", "-T", "rig-roll", "sh", "-c",
		`p=$(grep -lzx 'RIGROLL_ROLE=analyst' /proc/[0-9]*/environ 2>/dev/null | head -n 1); test -n "$p" && xargs -0 sh -c 'exec env -i "$@" sh -ec "$0"' "$1" < "$p"`,
		"sh", script)
}

// kept tries, in one of the two ways, that what the owner named in .env and
// what a member installed in its home folder still run after down and up
// --build, and that the new image's rig-roll and Pi run, not older ones kept
// on a volume.
func (t *try) kept(work string, dev bool) error {
	if err := t.fake(work); err != nil {
		return err
	}
	env := filepath.Join(t.dir, ".env")
	if err := os.WriteFile(env, []byte(named), 0o600); err != nil {
		return err
	}
	defer os.Remove(env)
	if err := t.up(true); err != nil {
		return err
	}
	if logs, err := t.compose("logs"); err != nil || !strings.Contains(logs, "rig-roll starts all the same") {
		return fmt.Errorf("a failing RIGROLL_SETUP is not in the log: %v\n%s", err, logs)
	}
	fid, err := t.demo()
	if err != nil {
		return err
	}
	if err := t.tell(fid, "analyst", "Hello", "Done: Hello"); err != nil {
		return err
	}
	if out, err := t.asMember(install); err != nil {
		return fmt.Errorf("installing as a member: %w\n%s", err, out)
	}
	say("a member installed tools with cargo, npm -g and pip --user, without root")
	if err := t.keptFolders(dev); err != nil {
		return err
	}

	// A new image: rig-roll with another title.
	mark := "rig-roll, a new image " + strconv.FormatInt(time.Now().Unix(), 36)
	pagePath := filepath.Join(t.dir, "internal", "web", "page.html")
	src, err := os.ReadFile(pagePath)
	if err != nil {
		return err
	}
	if !bytes.Contains(src, []byte("<title>rig-roll</title>")) {
		return errors.New("page.html has no <title>rig-roll</title> to change")
	}
	os.WriteFile(pagePath, bytes.Replace(src, []byte("<title>rig-roll</title>"), []byte("<title>"+mark+"</title>"), 1), 0o644)
	defer os.WriteFile(pagePath, src, 0o644)
	if err := t.down(false); err != nil {
		return err
	}
	if err := t.up(true); err != nil {
		return err
	}
	if err := t.waitFor(mark, time.Minute); err != nil {
		return fmt.Errorf("the new image's rig-roll is not the one that runs: %w", err)
	}
	if err := t.tell(fid, "analyst", "Again", "Done: Again"); err != nil {
		return err
	}
	out, err := t.asMember(stillThere)
	if err != nil {
		return fmt.Errorf("after down and up --build: %w\n%s", err, out)
	}
	say("after down and up --build the named cargo, the member's tools, and the new image's rig-roll and Pi run:\n%s", out)
	return nil
}

// keptFolders checks which folders a new factory may be on.
func (t *try) keptFolders(dev bool) error {
	var words struct{ Error string }
	code, err := t.raw("POST", "/api/factories", "http://"+t.host, map[string]string{"name": "Lost", "project": "~/code", "template": "starter"}, &words)
	if err != nil || code == 200 || !strings.Contains(words.Error, "must be under /projects") {
		return fmt.Errorf("a factory on ~/code: %d %v %q", code, err, words.Error)
	}
	var src struct{ State string }
	if err := t.call("POST", "/api/folders", map[string]any{"path": "/rig-roll"}, &src); err != nil {
		return err
	}
	if (src.State != "bad") != dev {
		return fmt.Errorf("/rig-roll for a factory, development %v: %s", dev, src.State)
	}
	say("a new factory on ~/code is refused: %s", words.Error)
	return nil
}
