package update

import (
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

// The version is the tag, else the short commit, else "unknown", and says
// when the source had uncommitted changes.
func TestVersionWords(t *testing.T) {
	const rev = "d175b5e0123456789abcdef0123456789abcdef0"
	info := func(version, revision, modified string) *debug.BuildInfo {
		bi := &debug.BuildInfo{Main: debug.Module{Version: version}}
		if revision != "" {
			bi.Settings = []debug.BuildSetting{{Key: "vcs.revision", Value: revision}, {Key: "vcs.modified", Value: modified}}
		}
		return bi
	}
	for _, c := range []struct {
		name string
		bi   *debug.BuildInfo
		want string
	}{
		{"a tag", info("v0.1.0-beta.1", rev, "false"), "v0.1.0-beta.1"},
		{"a tag, changed source", info("v0.1.0-beta.1+dirty", rev, "true"), "v0.1.0-beta.1 with uncommitted changes"},
		{"no tag", info("v0.0.0-20261223101500-d175b5e01234", rev, "false"), "d175b5e"},
		{"no tag, changed source", info("v0.0.0-20261223101500-d175b5e01234+dirty", rev, "true"), "d175b5e with uncommitted changes"},
		{"after a pre-release tag", info("v0.1.0-beta.1.0.20261223101500-d175b5e01234", rev, "false"), "d175b5e"},
		{"after a release tag", info("v0.1.1-0.20261223101500-d175b5e01234", rev, "false"), "d175b5e"},
		{"no commit", info("(devel)", "", ""), "unknown"},
		{"no information", &debug.BuildInfo{}, "unknown"},
	} {
		if got := buildOf(c.bi).Words(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Status carries the words, and a ready-made program says how to update it
// where Rebuild would be.
func TestAReadyMadeProgramSaysHowToUpdate(t *testing.T) {
	u := New("/x/bin/rig-roll", filepath.Join(t.TempDir(), "main.go"), nil)
	u.Running = Build{Tag: "v0.1.0-beta.1"}
	if st := u.Status(); st.Version != "v0.1.0-beta.1" || st.ReadyMade {
		t.Fatalf("status %+v", st)
	}
	readyMade = "1"
	defer func() { readyMade = "" }()
	st := u.Status()
	for _, part := range []string{"ready-made program", "git pull", "scripts/release.sh", "rig-roll stop", "/x/bin/rig-roll", "rig-roll up"} {
		if !st.ReadyMade || !strings.Contains(st.Error, part) {
			t.Fatalf("no %q in %+v", part, st)
		}
	}
	if err := u.Rebuild(); err == nil || err.Error() != st.Error {
		t.Fatalf("rebuild: %v", err)
	}
}
