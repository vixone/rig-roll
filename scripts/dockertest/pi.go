package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// --- the image's own Pi, with a stand-in model ---

// linuxBuild builds a program of the clone for the container.
func (t *try) linuxBuild(out, pkg string) error {
	arch, _ := sh("", "docker", "version", "-f", "{{.Server.Arch}}")
	_, err := shEnv(t.dir, []string{"GOOS=linux", "GOARCH=" + arch, "CGO_ENABLED=0"}, "go", "build", "-o", out, pkg)
	return err
}

// standin builds the stand-in model server, mounts it from a folder of the
// test and makes it every member's model. It stays out of the image.
func (t *try) standin(work string) error {
	dir := filepath.Join(work, "standin")
	if err := t.linuxBuild(filepath.Join(dir, "standin"), "./scripts/dockertest/standin"); err != nil {
		return err
	}
	override := filepath.Join(work, "compose.standin.yaml")
	os.WriteFile(override, fmt.Appendf(nil, `services:
  rig-roll:
    command: ["serve", "--listen", "0.0.0.0:4600", "--allow-host", "127.0.0.1:%d", "--model", "standin/stand-in"]
    volumes:
      - %s:/standin:ro
`, *port, dir), 0o644)
	t.files = append(t.files, override)
	return nil
}

// realPi runs one task on a Starter team with the image's Pi.
func (t *try) realPi(work string) error {
	if err := t.standin(work); err != nil {
		return err
	}
	if err := t.up(true); err != nil {
		return err
	}
	if _, err := t.compose("exec", "-d", "rig-roll", "sh", "-c", "exec /standin/standin >/tmp/standin.log 2>&1"); err != nil {
		return err
	}
	// Pi reaches it as a custom provider, in the agent directory rig-roll's
	// members run with. The key is a dummy: Pi wants one, nobody reads it.
	if _, err := t.exec(`set -e
for i in $(seq 50); do grep -q listening /tmp/standin.log 2>/dev/null && break; sleep 0.2; done
grep -q listening /tmp/standin.log
mkdir -p ~/.rig-roll/pi-agent
cat >~/.rig-roll/pi-agent/models.json <<'EOF'
{"providers": {"standin": {"baseUrl": "http://127.0.0.1:4700/v1", "api": "openai-completions", "apiKey": "dummy", "models": [{"id": "stand-in"}]}}}
EOF`); err != nil {
		return err
	}
	var setup struct {
		Pi, Tested string
		Fake       bool
	}
	if err := t.call("GET", "/api/setup", nil, &setup); err != nil {
		return err
	}
	if setup.Fake || setup.Pi == "" || setup.Pi != setup.Tested {
		return fmt.Errorf("the image's Pi: %+v", setup)
	}

	fid, err := t.demo()
	if err != nil {
		return err
	}
	if err := t.call("PATCH", "/api/f/"+fid+"/config", map[string]string{"check": "test -f parser.txt && go version"}, nil); err != nil {
		return err
	}
	var said struct{ Item string }
	if err := t.call("POST", "/api/f/"+fid+"/say", map[string]any{"member": "lead", "text": "Build the parser", "new": true}, &said); err != nil {
		return err
	}
	if err := t.runTask(fid, said.Item); err != nil {
		return err
	}

	// What the stand-in's tool calls left: the file, the commit and the note.
	text, err := t.exec(`git -C /projects/demo show main:parser.txt`)
	if err != nil || text != "parser, by the stand-in model" {
		return fmt.Errorf("parser.txt on main in /projects/demo: %q %v", text, err)
	}
	subjects, err := t.exec(`git -C /projects/demo log --format=%s main -- parser.txt`)
	if err != nil || !strings.Contains(subjects, "Add the parser (stand-in)") {
		return fmt.Errorf("the Builder's commit is not on main: %q %v", subjects, err)
	}
	// The page no longer serves notes, so they are read where they are kept.
	kept, err := t.exec(`cat /projects/demo/.rig-roll/notes/builder.json`)
	if err != nil {
		return err
	}
	var notes []struct{ Text string }
	if err := json.Unmarshal([]byte(kept), &notes); err != nil {
		return fmt.Errorf("the Builder's notes: %w: %s", err, kept)
	}
	if len(notes) != 1 || notes[0].Text != "The stand-in built the parser." {
		return fmt.Errorf("the Builder's notes: %+v", notes)
	}
	// Only a real Pi asks a model, so these requests show who ran.
	asked, err := t.exec(`cat /tmp/standin.log`)
	if err != nil {
		return err
	}
	stages := map[string]bool{}
	offered := false
	for _, l := range strings.Split(asked, "\n") {
		var r struct {
			Stage string
			Tools []string
		}
		if json.Unmarshal([]byte(l), &r) != nil {
			continue
		}
		stages[r.Stage] = true
		offered = offered || r.Stage == "build" && slices.Contains(r.Tools, "note_add")
	}
	if !stages["build"] || !stages["review"] || !offered {
		return errors.New("the stand-in was not asked for the build and review stages with rig-roll's tools:\n" + asked)
	}
	say("the image's Pi %s and a stand-in model: a Starter team took %s to the merge in /projects/demo, with a file written, a commit and a note_add", setup.Pi, said.Item)
	return nil
}

// piLogs prints what the stand-in was asked and what the members' Pi said.
func (t *try) piLogs() {
	out, _ := t.exec(`tail -n 40 /tmp/standin.log; cd /projects/demo/.rig-roll/logs/agents && tail -n 5 *.stderr.log *.jsonl | cut -c1-600`)
	fmt.Fprintln(os.Stderr, out)
}
