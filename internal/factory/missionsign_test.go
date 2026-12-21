package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// One sign per state of the mission store, worded on the server.
func TestTheMissionSignPerState(t *testing.T) {
	long := strings.Repeat("ab ", 60)
	cases := []struct {
		name, id, state, title string
		want                   MissionSign
	}{
		{"with title", "mission-vuhq", MissionOn, "rig-roll hub", MissionSign{State: "on", Text: "Mission: rig-roll hub (mission-vuhq)", Title: "rig-roll hub"}},
		{"id alone", "mission-vuhq", MissionOn, "", MissionSign{State: "on", Text: "Mission: mission-vuhq"}},
		{"none", "", MissionNoID, "", MissionSign{State: "none", Text: "No mission in focus"}},
		{"mx missing", "mission-vuhq", MissionNoMx, "old title", MissionSign{State: "off", Text: "Mission: off (mx not found)"}},
		{"tools off", "", MissionNoTools, "", MissionSign{State: "off", Text: "Mission: off (rig-roll's tools are off)"}},
	}
	for _, c := range cases {
		got := missionSign(c.id, c.state, c.title)
		if got.State != c.want.State || got.Text != c.want.Text || got.Title != c.want.Title || got.Hint == "" {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if h := missionSign("mission-vuhq", MissionNoMx, "").Hint; !strings.Contains(h, "mx was not found") || !strings.Contains(h, "mission-vuhq") {
		t.Errorf("mx missing hint: %q", h)
	}
	got := missionSign("m-1", MissionOn, long)
	if n := utf8.RuneCountInString(got.Title); n != missionTitleMax || !strings.HasSuffix(got.Title, "…") {
		t.Errorf("a long title: %d %q", n, got.Title)
	}
}

func TestTheTitleFromMxShow(t *testing.T) {
	out := "ARGS:show mission-vuhq\n○ mission-vuhq · rig-roll: a hub   [● P2 · OPEN]\n  ├ mission-vuhq.1 · [decision] x   [✓]\n"
	if got := missionTitleOf("mission-vuhq", out); got != "rig-roll: a hub" {
		t.Fatalf("title: %q", got)
	}
	if got := missionTitleOf("mission-vuhq", "Error: not found\n"); got != "" {
		t.Fatalf("no title: %q", got)
	}
}

func showCalls(t *testing.T, file string) int {
	b, _ := os.ReadFile(file)
	return strings.Count(string(b), "x")
}

// The title is read from mx once when the mission is set, kept, and shown
// in the sign and the prompt; page updates never run mx.
func TestTheMissionTitleIsReadOnce(t *testing.T) {
	fakeMx(t, true)
	count := filepath.Join(t.TempDir(), "count")
	t.Setenv("FAKEMX_TITLE", "My title")
	t.Setenv("FAKEMX_COUNT", count)
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f := openTools(t, dir)
	if s := f.Summary().MissionSign; s.Text != "No mission in focus" || s.State != "none" {
		t.Fatalf("no mission: %+v", s)
	}
	if err := setMission(t, f, "mission-test"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the title", func() bool { return f.Summary().MissionSign.Text == "Mission: My title (mission-test)" })
	for i := 0; i < 5; i++ {
		f.Summary()
	}
	if n := showCalls(t, count); n != 1 {
		t.Fatalf("mx show ran %d times", n)
	}
	f.mu.Lock()
	p := f.composePrompt(f.member("builder"), f.work)
	f.mu.Unlock()
	if !strings.Contains(p, "The mission in focus is mission-test: My title.") {
		t.Fatalf("prompt: %s", p)
	}
	// A late answer for a mission no longer in focus is dropped.
	setMission(t, f, "mission-new")
	waitFor(t, "the new title", func() bool { return f.Summary().MissionSign.Text == "Mission: My title (mission-new)" })
	f.readMissionTitle("mission-test")
	if s := f.Summary().MissionSign; s.Text != "Mission: My title (mission-new)" {
		t.Fatalf("late title kept: %+v", s)
	}
	// Opening the team again reads it once more.
	f.Close()
	g := openTools(t, dir)
	waitFor(t, "the title after opening", func() bool { return g.Summary().MissionSign.Title == "My title" })
	if n := showCalls(t, count); n != 4 { // with the direct call above
		t.Fatalf("mx show ran %d times in all", n)
	}
	// Without mx the sign says so.
	fakeMx(t, false)
	if s := g.Summary().MissionSign; s.Text != "Mission: off (mx not found)" || s.State != "off" {
		t.Fatalf("without mx: %+v", s)
	}
}

// When mx fails or takes too long the sign shows the id alone.
func TestTheMissionSignWithoutATitle(t *testing.T) {
	old := mxTitleTimeout
	mxTitleTimeout = time.Second
	t.Cleanup(func() { mxTitleTimeout = old })
	fakeMx(t, true)
	count := filepath.Join(t.TempDir(), "count")
	t.Setenv("FAKEMX_COUNT", count)
	t.Setenv("FAKEMX_TITLE", "Slow")
	t.Setenv("FAKEMX_SLEEP", "3")
	f := openTools(t, project(t, linear, "analyst:spec", "builder:implement"))
	if err := setMission(t, f, "mission-slow"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "mx asked", func() bool { return showCalls(t, count) == 1 })
	time.Sleep(1500 * time.Millisecond)
	if s := f.Summary().MissionSign; s.Text != "Mission: mission-slow" {
		t.Fatalf("slow mx: %+v", s)
	}
	t.Setenv("FAKEMX_SLEEP", "")
	t.Setenv("FAKEMX_TITLE", "")
	setMission(t, f, "mission-none")
	waitFor(t, "mx asked again", func() bool { return showCalls(t, count) == 2 })
	time.Sleep(300 * time.Millisecond)
	if s := f.Summary().MissionSign; s.Text != "Mission: mission-none" {
		t.Fatalf("no title: %+v", s)
	}
}
