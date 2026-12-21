package mission

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fake writes a fake mx with the given shell body into a temp folder and
// points MX_BIN at it. It also takes every real mx off PATH, sends HOME to
// a temp folder (so ~/.local/bin/mx is not the owner's) and sets MX_DB to a
// temp path, so no test reaches a real mission store. An empty body leaves
// no mx anywhere; MX_BIN then names a file that does not exist.
func fake(t *testing.T, body string) string {
	t.Helper()
	var keep []string
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(d, "mx")); err == nil {
			continue
		}
		keep = append(keep, d)
	}
	t.Setenv("PATH", strings.Join(keep, string(os.PathListSeparator)))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MX_DB", filepath.Join(t.TempDir(), "mx.db"))
	bin := filepath.Join(t.TempDir(), "mx")
	if body != "" {
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MX_BIN", bin)
	return bin
}

const echoArgs = "echo \"ARGS:$*\"\n"

func TestFindLooksAtMxBinThenHomeThenPath(t *testing.T) {
	bin := fake(t, echoArgs)
	if p, err := Find(); err != nil || p != bin {
		t.Fatalf("MX_BIN: %q %v", p, err)
	}
	// MX_BIN set to a missing file: not found, even with mx elsewhere.
	os.Remove(bin)
	if _, err := Find(); err == nil {
		t.Fatal("a missing MX_BIN was found")
	}
	t.Setenv("MX_BIN", "")
	home := os.Getenv("HOME")
	os.MkdirAll(filepath.Join(home, ".local", "bin"), 0o755)
	local := filepath.Join(home, ".local", "bin", "mx")
	os.WriteFile(local, []byte("#!/bin/sh\n"+echoArgs), 0o755)
	if p, err := Find(); err != nil || p != local {
		t.Fatalf("~/.local/bin: %q %v", p, err)
	}
	os.Remove(local)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mx"), []byte("#!/bin/sh\n"+echoArgs), 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if p, err := Find(); err != nil || p != filepath.Join(dir, "mx") {
		t.Fatalf("PATH: %q %v", p, err)
	}
	// A file that cannot be run is not mx.
	t.Setenv("MX_BIN", filepath.Join(dir, "plain"))
	os.WriteFile(filepath.Join(dir, "plain"), []byte("x"), 0o644)
	if _, err := Find(); err == nil {
		t.Fatal("a file that cannot run was found")
	}
}

func TestStateOnAndOffForEachReason(t *testing.T) {
	fake(t, echoArgs)
	var l Link
	if st := l.State(false, "mission-test"); st != NoTools {
		t.Fatalf("tools off: %q", st)
	}
	if st := l.State(true, ""); st != NoID {
		t.Fatalf("no id: %q", st)
	}
	if st := l.State(true, "mission-test"); st != On {
		t.Fatalf("on: %q", st)
	}
	fake(t, "")
	if st := l.State(true, "mission-test"); st != NoMx {
		t.Fatalf("no mx: %q", st)
	}
	if On != "on" || NoMx != "mx not found" || NoID != "no mission set" || NoTools != "rig-roll's tools are off" {
		t.Fatal("the words changed")
	}
}

func TestTheLinkTurnsOnWhenMxAppears(t *testing.T) {
	bin := fake(t, "")
	old := RecheckEvery
	t.Cleanup(func() { RecheckEvery = old })
	RecheckEvery = time.Hour
	var l Link
	if st := l.State(true, "mission-test"); st != NoMx {
		t.Fatalf("before: %q", st)
	}
	os.WriteFile(bin, []byte("#!/bin/sh\n"+echoArgs), 0o755)
	// Off, and checked a moment ago: it waits for the next check.
	if st := l.State(true, "mission-test"); st != NoMx {
		t.Fatalf("checked too soon: %q", st)
	}
	// Recheck (start, a new mission) looks at once.
	l.Recheck()
	if st := l.State(true, "mission-test"); st != On {
		t.Fatalf("after Recheck: %q", st)
	}
	// Off again, then on by itself once the wait is over.
	os.Remove(bin)
	if st := l.State(true, "mission-test"); st != NoMx {
		t.Fatalf("gone: %q", st)
	}
	os.WriteFile(bin, []byte("#!/bin/sh\n"+echoArgs), 0o755)
	RecheckEvery = 20 * time.Millisecond
	time.Sleep(30 * time.Millisecond)
	if st := l.State(true, "mission-test"); st != On {
		t.Fatalf("after the wait: %q", st)
	}
}

func TestTheIDCheck(t *testing.T) {
	for _, bad := range []string{"-x", "--json", "a b", "", " mission", "$(x)", "mission;rm", "a/b"} {
		if ValidID(bad) {
			t.Errorf("%q passed", bad)
		}
	}
	for _, good := range []string{"mission-vuhq", "mission-vuhq.61", "mission-0hna.3.1", "M_1"} {
		if !ValidID(good) {
			t.Errorf("%q refused", good)
		}
	}
	fake(t, echoArgs)
	if _, err := Show(context.Background(), t.TempDir(), "-x"); err == nil || !strings.Contains(err.Error(), "is not a mission id") {
		t.Fatalf("show -x: %v", err)
	}
	if err := Note(context.Background(), t.TempDir(), "a b", "hi"); err == nil {
		t.Fatal("note with a space in the id")
	}
}

func TestRunPassesArgumentsAsAListAndTextOnStdin(t *testing.T) {
	fake(t, echoArgs+"echo \"STDIN:$(cat)\"\n")
	dir := t.TempDir()
	out, err := Run(context.Background(), dir, []string{"note", "mission-test", "--stdin"}, "-rf --x $(id)")
	if err != nil || !strings.Contains(out, "ARGS:note mission-test --stdin\n") || !strings.Contains(out, "STDIN:-rf --x $(id)") {
		t.Fatalf("run: %q %v", out, err)
	}
	if err := Note(context.Background(), dir, "mission-test", "-rf --x"); err != nil {
		t.Fatal(err)
	}
	if err := Comment(context.Background(), dir, "mission-test.2", "--json"); err != nil {
		t.Fatal(err)
	}
	// The helpers keep the text out of the arguments.
	log := filepath.Join(dir, "log")
	fake(t, "echo \"$*|$(cat)\" >> "+log+"\n")
	Note(context.Background(), dir, "mission-test", "-rf --x")
	Comment(context.Background(), dir, "mission-test.2", "--json")
	b, _ := os.ReadFile(log)
	if string(b) != "note mission-test --stdin|-rf --x\ncomment mission-test.2 --stdin|--json\n" {
		t.Fatalf("log: %q", b)
	}
	// The folder is the one given.
	fake(t, "pwd\n")
	if out, _ := Run(context.Background(), dir, []string{"x"}, ""); !strings.Contains(out, filepath.Base(dir)) {
		t.Fatalf("folder: %q", out)
	}
	// MX_DB passes through.
	fake(t, "echo \"DB:$MX_DB\"\n")
	if out, _ := Run(context.Background(), dir, []string{"x"}, ""); !strings.Contains(out, "DB:"+os.Getenv("MX_DB")) {
		t.Fatalf("MX_DB: %q", out)
	}
}

func TestRunErrors(t *testing.T) {
	dir := t.TempDir()
	fake(t, "echo broken; exit 3\n")
	if _, err := Run(context.Background(), dir, []string{"x"}, ""); err == nil || !strings.Contains(err.Error(), "mx failed (exit code 3):\nbroken") {
		t.Fatalf("exit 3: %v", err)
	}
	fake(t, ":\n")
	if out, err := Run(context.Background(), dir, []string{"x"}, ""); err != nil || out != "(mx printed nothing)" {
		t.Fatalf("nothing: %q %v", out, err)
	}
	fake(t, "")
	if _, err := Run(context.Background(), dir, []string{"x"}, ""); err == nil || !strings.Contains(err.Error(), "mx could not be run") {
		t.Fatalf("no mx: %v", err)
	}
}

func TestTheTimeLimit(t *testing.T) {
	fake(t, "echo started\nsleep 5\n")
	old := Timeout
	t.Cleanup(func() { Timeout = old })
	Timeout = 200 * time.Millisecond
	start := time.Now()
	_, err := Run(context.Background(), t.TempDir(), []string{"x"}, "")
	if err == nil || !strings.Contains(err.Error(), "mx took longer than 200ms and was stopped") {
		t.Fatalf("limit: %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestTheOutputCut(t *testing.T) {
	fake(t, "i=0; while [ $i -lt 300 ]; do echo 0123456789; i=$((i+1)); done\n")
	old := MaxOutput
	t.Cleanup(func() { MaxOutput = old })
	MaxOutput = 100
	out, err := Run(context.Background(), t.TempDir(), []string{"x"}, "")
	if err != nil || !strings.HasPrefix(out, strings.Repeat("0123456789\n", 9)) || !strings.Contains(out, "\n(cut: the output was longer than 100 characters; ask for less, for example with --limit)") || len(out) > 300 {
		t.Fatalf("cut: %d %q %v", len(out), out, err)
	}
}

func TestParseShowChildrenAndList(t *testing.T) {
	dir := t.TempDir()
	fake(t, `case "$1" in
show) echo '[{"id":"'$2'","title":"The plan","description":"d","status":"open","issue_type":"epic","labels":["x"],"priority":2,"new_field":{"a":1}}]';;
children) echo '[{"id":"m-a.1","title":"[decision] one","status":"closed","issue_type":"task","parent":"m-a"},{"id":"m-a.2","title":"[question] two","status":"open","issue_type":"task","parent":"m-a"}]';;
list) echo '[{"id":"m-b","title":"Other","status":"open","issue_type":"epic"}]'; echo "ARGS:$*" >&2;;
bad) echo 'not json';;
esac
`)
	ctx := context.Background()
	it, err := Show(ctx, dir, "m-a")
	if err != nil || it.ID != "m-a" || it.Title != "The plan" || it.Status != "open" || it.Type != "epic" || it.Description != "d" || len(it.Labels) != 1 {
		t.Fatalf("show: %+v %v", it, err)
	}
	kids, err := Children(ctx, dir, "m-a")
	if err != nil || len(kids) != 2 || kids[1].ID != "m-a.2" || kids[1].Parent != "m-a" || kids[0].Status != "closed" {
		t.Fatalf("children: %+v %v", kids, err)
	}
	all, err := List(ctx, dir, "--all", "--type", "epic")
	if err != nil || len(all) != 1 || all[0].ID != "m-b" {
		t.Fatalf("list: %+v %v", all, err)
	}
	if _, err := parse[[]Item]("bad", []byte("not json\n")); err == nil || !strings.Contains(err.Error(), "mx bad gave an answer rig-roll could not read") {
		t.Fatalf("bad json: %v", err)
	}
	fake(t, "echo '[]'\n")
	if _, err := Show(ctx, dir, "m-a"); err == nil || !strings.Contains(err.Error(), "mx has no m-a") {
		t.Fatalf("show of nothing: %v", err)
	}
	fake(t, "echo 'not json'\n")
	if _, err := Children(ctx, dir, "m-a"); err == nil || !strings.Contains(err.Error(), "could not read") {
		t.Fatalf("children not json: %v", err)
	}
	fake(t, "echo nope >&2; exit 2\n")
	if _, err := List(ctx, dir); err == nil || !strings.Contains(err.Error(), "exit code 2") || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("list fails: %v", err)
	}
}
