package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/mission"
	"rigroll/internal/pirun/pitest"
)

// fakeMx puts a fake mx first on PATH (and takes every real mx off it), so
// no test ever reaches a real mission store. With present false, PATH has
// no mx at all. The fake prints its arguments; "fail" exits with 3 and
// "big" prints more than the output limit. "show" prints mx's first line
// with the title $FAKEMX_TITLE when it is set, after $FAKEMX_SLEEP seconds,
// and counts its calls in $FAKEMX_COUNT.
func fakeMx(t *testing.T, present bool) {
	t.Helper()
	var keep []string
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(d, "mx")); err == nil {
			continue
		}
		keep = append(keep, d)
	}
	if present {
		dir := t.TempDir()
		script := "#!/bin/sh\necho \"ARGS:$*\"\n" +
			"if [ \"$1\" = fail ]; then echo broken; exit 3; fi\n" +
			"if [ \"$1\" = show ]; then\n" +
			"  if [ -n \"$FAKEMX_COUNT\" ]; then echo x >> \"$FAKEMX_COUNT\"; fi\n" +
			"  if [ -n \"$FAKEMX_SLEEP\" ]; then sleep \"$FAKEMX_SLEEP\"; fi\n" +
			"  if [ -n \"$FAKEMX_TITLE\" ]; then echo \"○ $2 · $FAKEMX_TITLE   [● P2 · OPEN]\"; echo \"  child line · not this\"; fi\n" +
			"fi\n" +
			"if [ \"$1\" = big ]; then i=0; while [ $i -lt 3000 ]; do echo 0123456789; i=$((i+1)); done; fi\n"
		if err := os.WriteFile(filepath.Join(dir, "mx"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		keep = append([]string{dir}, keep...)
	}
	t.Setenv("PATH", strings.Join(keep, string(os.PathListSeparator)))
	t.Setenv("MX_DB", filepath.Join(t.TempDir(), "mx.db"))
	// MX_BIN wins over ~/.local/bin/mx and PATH: the fake, or no file.
	t.Setenv("MX_BIN", filepath.Join(keep[0], "mx"))
	if !present {
		t.Setenv("MX_BIN", filepath.Join(t.TempDir(), "mx"))
	}
}

func openTools(t *testing.T, dir string) *Factory {
	t.Helper()
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, Env: func(string) []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}

func setMission(t *testing.T, f *Factory, id string) error {
	t.Helper()
	return f.PatchConfig(ConfigPatch{Mission: &id})
}

func TestTheMissionStoreSaysWhyItIsOff(t *testing.T) {
	fakeMx(t, true)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f := openTools(t, dir)
	if id, st := f.Mission(); id != "" || st != MissionNoID {
		t.Fatalf("no mission: %q %q", id, st)
	}
	if err := setMission(t, f, "mission a; rm"); err == nil || !strings.Contains(err.Error(), "like mission-abcd") {
		t.Fatalf("a bad id: %v", err)
	}
	if err := setMission(t, f, "-x"); err == nil || !strings.Contains(err.Error(), "starts with a letter or digit") {
		t.Fatalf("an id like a flag: %v", err)
	}
	if err := setMission(t, f, " mission-test "); err != nil {
		t.Fatal(err)
	}
	if id, st := f.Mission(); id != "mission-test" || st != MissionOn {
		t.Fatalf("on: %q %q", id, st)
	}
	if s := f.Summary(); s.Mission != "mission-test" || s.MissionState != MissionOn {
		t.Fatalf("summary: %q %q", s.Mission, s.MissionState)
	}
	fakeMx(t, false)
	if _, st := f.Mission(); st != MissionNoMx {
		t.Fatalf("without mx: %q", st)
	}
	if _, err := f.MxTool("lead", []string{"show", "mission-test"}, true); err == nil || !strings.Contains(err.Error(), "mx not found") {
		t.Fatalf("mx without mx: %v", err)
	}
	// The id stays across a restart, and "" clears it.
	f.Close()
	g := openTools(t, dir)
	if id, _ := g.Mission(); id != "mission-test" {
		t.Fatalf("after reopening: %q", id)
	}
	if err := setMission(t, g, ""); err != nil {
		t.Fatal(err)
	}
	if id, st := g.Mission(); id != "" || st != MissionNoID {
		t.Fatalf("cleared: %q %q", id, st)
	}
}

func TestOnlyTheLeadWritesToTheMissionStore(t *testing.T) {
	fakeMx(t, true)
	f := openTools(t, project(t, linear, "analyst:spec", "builder:implement"))
	if err := setMission(t, f, "mission-test"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.MxTool("builder", []string{"show", "mission-test"}, true); err == nil || !strings.Contains(err.Error(), "Only the Lead can use mx") {
		t.Fatalf("builder with mx: %v", err)
	}
	for _, args := range [][]string{{"show", "mission-test"}, {"--json", "children", "mission-test"}, {"search", "scaling", "--status", "all"}, {"memory", "lookup", "x"}, {"history", "mission-test.3"}} {
		out, err := f.MxTool("builder", args, false)
		if err != nil || !strings.Contains(out, "ARGS:"+strings.Join(args, " ")) {
			t.Fatalf("read %v: %q %v", args, out, err)
		}
	}
	for _, args := range [][]string{{"create", "[finding] x", "--parent", "mission-test"}, {"note", "mission-test", "hi"}, {"close", "mission-test.1"}, {"memory", "rebuild"}, {"memory"}, {"export", "-o", "x"}, {"--json"}, {}} {
		_, err := f.MxTool("builder", args, false)
		if err == nil || (len(args) > 0 && err.Error() != MxReadOnlyText) {
			t.Fatalf("read-only %v: %v", args, err)
		}
	}
	out, err := f.MxTool("lead", []string{"create", "[decision] x", "--parent", "mission-test"}, true)
	if err != nil || !strings.Contains(out, "ARGS:create [decision] x --parent mission-test") {
		t.Fatalf("lead create: %q %v", out, err)
	}
	// Arguments pass as a list, with no shell between.
	if out, _ := f.MxTool("lead", []string{"note", "mission-test", "$(echo hacked); `id`"}, true); !strings.Contains(out, "$(echo hacked); `id`") {
		t.Fatalf("shell: %q", out)
	}
	if _, err := f.MxTool("lead", []string{"fail"}, true); err == nil || !strings.Contains(err.Error(), "exit code 3") || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("failing mx: %v", err)
	}
	out, err = f.MxTool("lead", []string{"big"}, true)
	if err != nil || len(out) > mission.MaxOutput+200 || !strings.Contains(out, "(cut:") {
		t.Fatalf("long output: %d %v", len(out), err)
	}
}

func TestTheMissionSectionInThePrompt(t *testing.T) {
	fakeMx(t, true)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "analyst", "worker.md"),
		[]byte("---\nworkerRole: spec\nx-rig-roll:\n  tools: [read, grep, find, ls]\n---\n## Role\n\nYou plan.\n"), 0o644)
	f := openTools(t, dir)
	prompts := func() (lead, analyst, builder string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.composePrompt(f.member("lead"), f.work), f.composePrompt(f.member("analyst"), f.work), f.composePrompt(f.member("builder"), f.work)
	}
	if l, a, b := prompts(); strings.Contains(l+a+b, "mission store") {
		t.Fatal("a section without a mission")
	}
	setMission(t, f, "mission-test")
	lead, analyst, builder := prompts()
	for name, p := range map[string]string{"lead": lead, "analyst": analyst, "builder": builder} {
		if !strings.Contains(p, "## The mission store") || !strings.Contains(p, "The mission in focus is mission-test.") || !strings.Contains(p, "Search before you ask") {
			t.Fatalf("%s: %s", name, p)
		}
	}
	if !strings.Contains(lead, "Read it with mx ") || !strings.Contains(lead, "decisions log with log_add") || strings.Contains(lead, "[decision] <what>") || !strings.Contains(lead, "Context Snapshot: [\"note\", \"mission-test\"") || !strings.Contains(lead, "only member who writes") {
		t.Fatalf("lead: %s", lead)
	}
	if strings.Contains(lead, "hub_rebuild\n") || strings.Contains(lead, "before hub_rebuild") {
		t.Fatal("hub_rebuild for a team that does not rebuild")
	}
	if !strings.Contains(builder, "Read it with mx_read") || strings.Contains(builder, `"create"`) || !strings.Contains(builder, "Do not run mx commands that write") || !strings.Contains(builder, `"For the decisions log:"`) {
		t.Fatalf("builder: %s", builder)
	}
	if strings.Contains(analyst, "in bash") {
		t.Fatal("the read-only analyst was told about bash")
	}
	fakeMx(t, false)
	if l, a, b := prompts(); strings.Contains(l+a+b, "mission store") {
		t.Fatal("a section without mx")
	}
}

// The tool reaches only the members it is for, and none when the store is
// off; nothing fails either way.
func TestMissionToolsInTheArgs(t *testing.T) {
	for _, on := range []bool{true, false} {
		fakeMx(t, on)
		dir := project(t, linear, "analyst:spec", "builder:implement")
		os.WriteFile(filepath.Join(DefDir(dir), "workers", "analyst", "worker.md"),
			[]byte("---\nworkerRole: spec\nx-rig-roll:\n  tools: [read, grep, find, ls]\n---\n## Role\n\nYou plan.\n"), 0o644)
		os.WriteFile(filepath.Join(DefDir(dir), "workers", "lead", "worker.md"),
			[]byte("---\nworkerRole: foreman\nx-rig-roll:\n  tools: [read, grep, find, ls]\n---\n## Role\n\nYou lead.\n"), 0o644)
		pitest.Use(t)
		f := openTools(t, dir)
		if err := setMission(t, f, "mission-test"); err != nil {
			t.Fatal(err)
		}
		args := func(m string) string {
			var b []byte
			var err error
			waitFor(t, m+" started", func() bool {
				b, err = os.ReadFile(filepath.Join(dir, ".rig-roll", "sessions", "fake_test-"+m+".args.json"))
				return err == nil
			})
			return string(b)
		}
		f.Say("analyst", "hello", "")
		f.Say("lead", "hello", "")
		a, l := args("analyst"), args("lead")
		if on {
			if !strings.Contains(a, ",seat_remove,log_search,mx_read\"") || strings.Contains(a, ",mx\"") {
				t.Fatalf("analyst: %s", a)
			}
			if !strings.Contains(l, ",team_read,log_add,log_import,mx\"") || strings.Contains(l, "mx_read") {
				t.Fatalf("lead: %s", l)
			}
		} else if strings.Contains(a+l, "mx") {
			t.Fatalf("tools while off: %s %s", a, l)
		}
		if !strings.Contains(l, "team_seat,team_task") {
			t.Fatalf("the Lead lacks its grouped tools: %s", l)
		}
		f.Close()
	}
}
